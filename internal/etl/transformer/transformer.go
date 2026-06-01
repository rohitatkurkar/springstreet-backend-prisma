// Package transformer converts raw external data into clean domain models
// ready to be persisted.  All business logic around data normalisation,
// derived calculations (sector/country aggregation, cap-band buckets, etc.)
// lives here – keeping fetcher and loader dumb.
package transformer

import (
	"time"

	"github.com/springstreet/prisma-backend/internal/etl/fetcher"
	"github.com/springstreet/prisma-backend/internal/models"

	"github.com/google/uuid"
)

// QuoteToSnapshot converts a fetcher.QuoteResult into a models.MarketSnapshot
// ready for upsert.
func QuoteToSnapshot(q *fetcher.QuoteResult, instrumentID uuid.UUID, date time.Time) models.MarketSnapshot {
	return models.MarketSnapshot{
		FundInstrumentID: instrumentID,
		SnapshotDate:     date,
		Price:            q.Price,
		MarketCap:        q.MarketCap,
		PERatio:          q.PERatio,
		DayHigh:          q.DayHigh,
		DayLow:           q.DayLow,
		Week52High:       q.Week52High,
		Week52Low:        q.Week52Low,
		YTDReturnPct:     q.YTDReturnPct,
		OneYrReturnPct:   q.OneYrReturnPct,
		ExpenseRatioPct:  q.ExpenseRatioPct,
		AUMUSD:           q.AUMUSD,
		Currency:         q.Currency,
		Source:           "yahoo_finance",
		FetchedAt:        q.FetchedAt,
	}
}

// HoldingsToModels converts []fetcher.HoldingResult for a given instrument/date.
func HoldingsToModels(
	holdings []fetcher.HoldingResult,
	instrumentID uuid.UUID,
	asOfDate time.Time,
) []models.Holding {
	out := make([]models.Holding, 0, len(holdings))
	for _, h := range holdings {
		out = append(out, models.Holding{
			FundInstrumentID: instrumentID,
			AsOfDate:         asOfDate,
			Rank:             h.Rank,
			Ticker:           h.Ticker,
			Name:             h.Name,
			WeightPct:        h.WeightPct,
			MarketValueUSD:   h.MarketValueUSD,
			Sector:           h.Sector,
			Country:          h.Country,
			AssetClass:       coalesce(h.AssetClass, "equity"),
			Source:           "yahoo_finance",
			FetchedAt:        time.Now().UTC(),
		})
	}
	return out
}

// AggregateSectorExposure rolls up individual ETF holdings into product-level
// sector weights, weighted by each ETF's allocation within the product.
//
// instruments: map[instrumentID] → ETF weight in product (0–100)
// holdingsByInstrument: map[instrumentID] → that ETF's holdings
func AggregateSectorExposure(
	productID uuid.UUID,
	asOfDate time.Time,
	instruments []models.FundInstrument,
	holdingsByInstrument map[uuid.UUID][]models.Holding,
) []models.SectorExposure {
	sectorWeights := make(map[string]float64)

	for _, inst := range instruments {
		holdings := holdingsByInstrument[inst.ID]
		etfWeight := inst.WeightPct / 100.0

		for _, h := range holdings {
			if h.Sector == "" {
				h.Sector = "Unknown"
			}
			// Contribute this holding's weight, scaled by ETF weight in the product
			sectorWeights[h.Sector] += h.WeightPct * etfWeight
		}
	}

	out := make([]models.SectorExposure, 0, len(sectorWeights))
	for sector, w := range sectorWeights {
		out = append(out, models.SectorExposure{
			ProductID: productID,
			AsOfDate:  asOfDate,
			Sector:    sector,
			WeightPct: roundPct(w),
			Source:    "derived",
			FetchedAt: time.Now().UTC(),
		})
	}
	return out
}

// AggregateCountryExposure rolls up holdings into country/region weights.
func AggregateCountryExposure(
	productID uuid.UUID,
	asOfDate time.Time,
	instruments []models.FundInstrument,
	holdingsByInstrument map[uuid.UUID][]models.Holding,
) []models.CountryExposure {
	type entry struct {
		weight float64
		region string
	}
	countryMap := make(map[string]*entry)

	for _, inst := range instruments {
		holdings := holdingsByInstrument[inst.ID]
		etfWeight := inst.WeightPct / 100.0

		for _, h := range holdings {
			country := coalesce(h.Country, "Unknown")
			region := countryToRegion(country)
			w := h.WeightPct * etfWeight

			if e, ok := countryMap[country]; ok {
				e.weight += w
			} else {
				countryMap[country] = &entry{weight: w, region: region}
			}
		}
	}

	out := make([]models.CountryExposure, 0, len(countryMap))
	for country, e := range countryMap {
		out = append(out, models.CountryExposure{
			ProductID: productID,
			AsOfDate:  asOfDate,
			Country:   country,
			Region:    e.region,
			WeightPct: roundPct(e.weight),
			Source:    "derived",
			FetchedAt: time.Now().UTC(),
		})
	}
	return out
}

// AggregateMarketCapExposure produces large/mid/small/micro breakdown.
// Since Yahoo Finance doesn't provide per-holding cap-band data, we use
// the ETF's published cap-band breakdown where available, or derive it
// from the ETF's own market-cap metadata.
//
// As a practical approximation this function uses the ETF's asset-category
// labels.  In production, integrate a provider like Morningstar or
// iShares that publishes per-fund cap-band weightings.
func AggregateMarketCapExposure(
	productID uuid.UUID,
	asOfDate time.Time,
	instruments []models.FundInstrument,
	snapshotsByInstrument map[uuid.UUID]models.MarketSnapshot,
) []models.MarketCapExposure {
	// Derive cap-band allocation from ETF type (heuristic).
	capWeights := map[string]float64{
		"large": 0,
		"mid":   0,
		"small": 0,
		"micro": 0,
	}

	for _, inst := range instruments {
		etfWeight := inst.WeightPct / 100.0
		large, mid, small, micro := etfCapBandHeuristic(inst.Ticker)

		capWeights["large"] += large * etfWeight
		capWeights["mid"] += mid * etfWeight
		capWeights["small"] += small * etfWeight
		capWeights["micro"] += micro * etfWeight
	}

	out := make([]models.MarketCapExposure, 0, 4)
	for band, w := range capWeights {
		out = append(out, models.MarketCapExposure{
			ProductID: productID,
			AsOfDate:  asOfDate,
			CapBand:   band,
			WeightPct: roundPct(w * 100),
			Source:    "heuristic",
			FetchedAt: time.Now().UTC(),
		})
	}
	return out
}

// ─── Reference data helpers ───────────────────────────────────────────────────

// etfCapBandHeuristic returns approximate cap-band weights (as fractions
// summing to 1) for well-known ETFs.  Replace with a real data provider.
func etfCapBandHeuristic(ticker string) (large, mid, small, micro float64) {
	heuristics := map[string][4]float64{
		// large, mid, small, micro
		"VTI":  {0.72, 0.18, 0.08, 0.02},
		"VXUS": {0.70, 0.20, 0.08, 0.02},
		"QQQ":  {0.92, 0.07, 0.01, 0.00},
		"VWO":  {0.62, 0.25, 0.11, 0.02},
		"VEA":  {0.74, 0.18, 0.07, 0.01},
		"SCHD": {0.84, 0.14, 0.02, 0.00},
		"GLD":  {1.00, 0.00, 0.00, 0.00}, // commodity – treat as "large"
	}
	if h, ok := heuristics[ticker]; ok {
		return h[0], h[1], h[2], h[3]
	}
	// Fallback: assume mostly large cap
	return 0.70, 0.20, 0.08, 0.02
}

// countryToRegion maps an ISO country name to a broad geographic region.
func countryToRegion(country string) string {
	regions := map[string]string{
		"United States": "North America",
		"Canada":        "North America",
		"Mexico":        "North America",
		"United Kingdom": "Europe",
		"Germany":       "Europe",
		"France":        "Europe",
		"Netherlands":   "Europe",
		"Switzerland":   "Europe",
		"Sweden":        "Europe",
		"Denmark":       "Europe",
		"Norway":        "Europe",
		"Spain":         "Europe",
		"Italy":         "Europe",
		"Japan":         "Asia-Pacific",
		"China":         "Asia-Pacific",
		"South Korea":   "Asia-Pacific",
		"Taiwan":        "Asia-Pacific",
		"Australia":     "Asia-Pacific",
		"Hong Kong":     "Asia-Pacific",
		"India":         "Asia-Pacific",
		"Singapore":     "Asia-Pacific",
		"Brazil":        "Latin America",
		"South Africa":  "Africa",
	}
	if r, ok := regions[country]; ok {
		return r
	}
	return "Other"
}

func coalesce(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func roundPct(f float64) float64 {
	return float64(int(f*100+0.5)) / 100
}
