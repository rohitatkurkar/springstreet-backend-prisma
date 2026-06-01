// Package loader contains all database write operations for the ETL pipeline.
// Every function is idempotent: re-running with the same data produces the
// same result (ON CONFLICT … DO UPDATE).
package loader

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"

	"github.com/springstreet/prisma-backend/internal/models"
)

// Loader wraps a db pool and exposes idempotent upsert methods.
type Loader struct {
	db *pgxpool.Pool
}

// New creates a Loader backed by the given pool.
func New(db *pgxpool.Pool) *Loader {
	return &Loader{db: db}
}

// UpsertSnapshot inserts or updates a market snapshot for one instrument/date.
func (l *Loader) UpsertSnapshot(ctx context.Context, s models.MarketSnapshot) error {
	q := `
		INSERT INTO market_snapshots (
			fund_instrument_id, snapshot_date, price, nav, volume, market_cap,
			pe_ratio, day_high, day_low, week_52_high, week_52_low,
			ytd_return_pct, one_yr_return_pct, expense_ratio_pct, aum_usd,
			currency, source, fetched_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18
		)
		ON CONFLICT (fund_instrument_id, snapshot_date) DO UPDATE SET
			price             = EXCLUDED.price,
			nav               = EXCLUDED.nav,
			volume            = EXCLUDED.volume,
			market_cap        = EXCLUDED.market_cap,
			pe_ratio          = EXCLUDED.pe_ratio,
			day_high          = EXCLUDED.day_high,
			day_low           = EXCLUDED.day_low,
			week_52_high      = EXCLUDED.week_52_high,
			week_52_low       = EXCLUDED.week_52_low,
			ytd_return_pct    = EXCLUDED.ytd_return_pct,
			one_yr_return_pct = EXCLUDED.one_yr_return_pct,
			expense_ratio_pct = EXCLUDED.expense_ratio_pct,
			aum_usd           = EXCLUDED.aum_usd,
			currency          = EXCLUDED.currency,
			source            = EXCLUDED.source,
			fetched_at        = EXCLUDED.fetched_at
	`
	_, err := l.db.Exec(ctx, q,
		s.FundInstrumentID, s.SnapshotDate,
		s.Price, s.NAV, s.Volume, s.MarketCap, s.PERatio,
		s.DayHigh, s.DayLow, s.Week52High, s.Week52Low,
		s.YTDReturnPct, s.OneYrReturnPct, s.ExpenseRatioPct, s.AUMUSD,
		s.Currency, s.Source, s.FetchedAt,
	)
	return err
}

// UpsertHoldings replaces all holdings for a given instrument/date in one
// transaction.  Existing rows for that (instrument, date) are deleted first
// so stale rank entries don't accumulate.
func (l *Loader) UpsertHoldings(ctx context.Context, instrumentID interface{}, date interface{}, holdings []models.Holding) (int, error) {
	tx, err := l.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Clear old data for this instrument+date to ensure idempotency.
	_, err = tx.Exec(ctx,
		`DELETE FROM holdings WHERE fund_instrument_id = $1 AND as_of_date = $2`,
		instrumentID, date,
	)
	if err != nil {
		return 0, fmt.Errorf("delete stale holdings: %w", err)
	}

	count := 0
	for _, h := range holdings {
		_, err = tx.Exec(ctx, `
			INSERT INTO holdings (
				fund_instrument_id, as_of_date, rank, ticker, name, isin,
				weight_pct, market_value_usd, shares, sector, country,
				asset_class, source, fetched_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		`,
			h.FundInstrumentID, h.AsOfDate, h.Rank, h.Ticker, h.Name, h.ISIN,
			h.WeightPct, h.MarketValueUSD, h.Shares, h.Sector, h.Country,
			h.AssetClass, h.Source, h.FetchedAt,
		)
		if err != nil {
			return count, fmt.Errorf("insert holding rank %d: %w", h.Rank, err)
		}
		count++
	}

	return count, tx.Commit(ctx)
}

// UpsertSectorExposures replaces sector exposures for a product/date.
func (l *Loader) UpsertSectorExposures(ctx context.Context, exposures []models.SectorExposure) (int, error) {
	if len(exposures) == 0 {
		return 0, nil
	}

	count := 0
	for _, e := range exposures {
		_, err := l.db.Exec(ctx, `
			INSERT INTO sector_exposures (product_id, as_of_date, sector, weight_pct, source, fetched_at)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (product_id, as_of_date, sector) DO UPDATE SET
				weight_pct = EXCLUDED.weight_pct,
				source     = EXCLUDED.source,
				fetched_at = EXCLUDED.fetched_at
		`, e.ProductID, e.AsOfDate, e.Sector, e.WeightPct, e.Source, e.FetchedAt)
		if err != nil {
			return count, fmt.Errorf("upsert sector %s: %w", e.Sector, err)
		}
		count++
	}

	log.Debug().Int("sectors", count).Msg("sector exposures upserted")
	return count, nil
}

// UpsertCountryExposures replaces country exposures for a product/date.
func (l *Loader) UpsertCountryExposures(ctx context.Context, exposures []models.CountryExposure) (int, error) {
	if len(exposures) == 0 {
		return 0, nil
	}

	count := 0
	for _, e := range exposures {
		_, err := l.db.Exec(ctx, `
			INSERT INTO country_exposures (product_id, as_of_date, country, region, weight_pct, source, fetched_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (product_id, as_of_date, country) DO UPDATE SET
				region     = EXCLUDED.region,
				weight_pct = EXCLUDED.weight_pct,
				source     = EXCLUDED.source,
				fetched_at = EXCLUDED.fetched_at
		`, e.ProductID, e.AsOfDate, e.Country, e.Region, e.WeightPct, e.Source, e.FetchedAt)
		if err != nil {
			return count, fmt.Errorf("upsert country %s: %w", e.Country, err)
		}
		count++
	}

	log.Debug().Int("countries", count).Msg("country exposures upserted")
	return count, nil
}

// UpsertMarketCapExposures replaces market-cap band exposures for a product/date.
func (l *Loader) UpsertMarketCapExposures(ctx context.Context, exposures []models.MarketCapExposure) (int, error) {
	if len(exposures) == 0 {
		return 0, nil
	}

	count := 0
	for _, e := range exposures {
		_, err := l.db.Exec(ctx, `
			INSERT INTO marketcap_exposures (product_id, as_of_date, cap_band, weight_pct, source, fetched_at)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (product_id, as_of_date, cap_band) DO UPDATE SET
				weight_pct = EXCLUDED.weight_pct,
				source     = EXCLUDED.source,
				fetched_at = EXCLUDED.fetched_at
		`, e.ProductID, e.AsOfDate, e.CapBand, e.WeightPct, e.Source, e.FetchedAt)
		if err != nil {
			return count, fmt.Errorf("upsert cap band %s: %w", e.CapBand, err)
		}
		count++
	}

	return count, nil
}

// CreateRefreshJob inserts a new refresh job row and returns its ID.
func (l *Loader) CreateRefreshJob(ctx context.Context, job models.RefreshJob) (string, error) {
	var id string
	err := l.db.QueryRow(ctx, `
		INSERT INTO refresh_jobs (product_id, job_type, status, triggered_by)
		VALUES ($1, $2, $3, $4)
		RETURNING id::text
	`, job.ProductID, job.JobType, job.Status, job.TriggeredBy).Scan(&id)
	return id, err
}

// UpdateRefreshJob updates status, timestamps, and counts on a refresh job.
func (l *Loader) UpdateRefreshJob(ctx context.Context, id string, status string, records int, errMsg string) error {
	_, err := l.db.Exec(ctx, `
		UPDATE refresh_jobs SET
			status           = $2,
			finished_at      = NOW(),
			records_upserted = $3,
			error_msg        = NULLIF($4, '')
		WHERE id = $1::uuid
	`, id, status, records, errMsg)
	return err
}

// MarkRefreshJobStarted sets started_at and status to running.
func (l *Loader) MarkRefreshJobStarted(ctx context.Context, id string) error {
	_, err := l.db.Exec(ctx, `
		UPDATE refresh_jobs SET status = 'running', started_at = NOW()
		WHERE id = $1::uuid
	`, id)
	return err
}
