package transformer_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/springstreet/prisma-backend/internal/etl/transformer"
	"github.com/springstreet/prisma-backend/internal/etl/fetcher"
	"github.com/springstreet/prisma-backend/internal/models"
)

func TestQuoteToSnapshot(t *testing.T) {
	price := 279.45
	marketCap := 1.5e12
	q := &fetcher.QuoteResult{
		Ticker:    "VTI",
		Name:      "Vanguard Total Stock Market ETF",
		Price:     &price,
		MarketCap: &marketCap,
		Currency:  "USD",
		FetchedAt: time.Now(),
	}

	instID := uuid.New()
	date := time.Now().Truncate(24 * time.Hour)
	snap := transformer.QuoteToSnapshot(q, instID, date)

	if snap.FundInstrumentID != instID {
		t.Errorf("expected instrument id %s, got %s", instID, snap.FundInstrumentID)
	}
	if snap.Price == nil || *snap.Price != price {
		t.Errorf("expected price %f, got %v", price, snap.Price)
	}
	if snap.Currency != "USD" {
		t.Errorf("expected currency USD, got %s", snap.Currency)
	}
	if snap.Source != "yahoo_finance" {
		t.Errorf("expected source yahoo_finance, got %s", snap.Source)
	}
}

func TestHoldingsToModels(t *testing.T) {
	instID := uuid.New()
	date := time.Now().Truncate(24 * time.Hour)

	raw := []fetcher.HoldingResult{
		{Rank: 1, Ticker: "AAPL", Name: "Apple Inc.", WeightPct: 6.47, Sector: "Technology", Country: "United States"},
		{Rank: 2, Ticker: "MSFT", Name: "Microsoft Corp.", WeightPct: 5.89, Sector: "Technology", Country: "United States"},
		{Rank: 3, Ticker: "NVDA", Name: "NVIDIA Corp.", WeightPct: 4.21, Sector: "Technology", Country: "United States"},
	}

	holdings := transformer.HoldingsToModels(raw, instID, date)

	if len(holdings) != 3 {
		t.Fatalf("expected 3 holdings, got %d", len(holdings))
	}
	if holdings[0].Ticker != "AAPL" {
		t.Errorf("expected AAPL at rank 1, got %s", holdings[0].Ticker)
	}
	if holdings[0].AssetClass != "equity" {
		t.Errorf("expected asset_class equity, got %s", holdings[0].AssetClass)
	}
	for _, h := range holdings {
		if h.FundInstrumentID != instID {
			t.Errorf("instrument id mismatch: %s", h.FundInstrumentID)
		}
	}
}

func TestAggregateSectorExposure(t *testing.T) {
	productID := uuid.New()
	instID := uuid.New()
	date := time.Now().Truncate(24 * time.Hour)

	instruments := []models.FundInstrument{
		{ID: instID, WeightPct: 100.0},
	}

	holdings := map[uuid.UUID][]models.Holding{
		instID: {
			{Rank: 1, WeightPct: 30.0, Sector: "Technology"},
			{Rank: 2, WeightPct: 20.0, Sector: "Financials"},
			{Rank: 3, WeightPct: 15.0, Sector: "Technology"}, // should aggregate with rank 1
			{Rank: 4, WeightPct: 10.0, Sector: "Health Care"},
		},
	}

	exposures := transformer.AggregateSectorExposure(productID, date, instruments, holdings)

	sectorMap := make(map[string]float64)
	for _, e := range exposures {
		sectorMap[e.Sector] = e.WeightPct
	}

	// Technology should be 30 + 15 = 45% (instrument weight = 100% = 1.0 multiplier)
	if sectorMap["Technology"] != 45.0 {
		t.Errorf("expected Technology 45.0, got %f", sectorMap["Technology"])
	}
	if sectorMap["Financials"] != 20.0 {
		t.Errorf("expected Financials 20.0, got %f", sectorMap["Financials"])
	}
	if sectorMap["Health Care"] != 10.0 {
		t.Errorf("expected Health Care 10.0, got %f", sectorMap["Health Care"])
	}
}

func TestAggregateCountryExposure_RegionMapping(t *testing.T) {
	productID := uuid.New()
	instID := uuid.New()
	date := time.Now().Truncate(24 * time.Hour)

	instruments := []models.FundInstrument{
		{ID: instID, WeightPct: 100.0},
	}

	holdings := map[uuid.UUID][]models.Holding{
		instID: {
			{Rank: 1, WeightPct: 60.0, Country: "United States"},
			{Rank: 2, WeightPct: 10.0, Country: "Japan"},
			{Rank: 3, WeightPct: 5.0, Country: "Germany"},
		},
	}

	exposures := transformer.AggregateCountryExposure(productID, date, instruments, holdings)

	regionMap := make(map[string]string)
	for _, e := range exposures {
		regionMap[e.Country] = e.Region
	}

	if regionMap["United States"] != "North America" {
		t.Errorf("expected United States → North America, got %s", regionMap["United States"])
	}
	if regionMap["Japan"] != "Asia-Pacific" {
		t.Errorf("expected Japan → Asia-Pacific, got %s", regionMap["Japan"])
	}
	if regionMap["Germany"] != "Europe" {
		t.Errorf("expected Germany → Europe, got %s", regionMap["Germany"])
	}
}

func TestAggregateMarketCapExposure_SumTo100(t *testing.T) {
	productID := uuid.New()
	date := time.Now().Truncate(24 * time.Hour)

	// Use VTI with 100% weight so the total should sum to ~100%
	instruments := []models.FundInstrument{
		{ID: uuid.New(), Ticker: "VTI", WeightPct: 100.0},
	}

	exposures := transformer.AggregateMarketCapExposure(productID, date, instruments, nil)

	total := 0.0
	for _, e := range exposures {
		total += e.WeightPct
	}

	// Should be approximately 100 (within floating point rounding)
	if total < 99.0 || total > 101.0 {
		t.Errorf("market cap bands should sum to ~100, got %f", total)
	}
}
