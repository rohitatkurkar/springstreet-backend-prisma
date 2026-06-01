// Package service contains the core business logic:
//   - FactsheetService: reads structured factsheet data from the DB
//   - PipelineService: orchestrates the full ETL refresh cycle
package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"

	"github.com/springstreet/prisma-backend/internal/config"
	"github.com/springstreet/prisma-backend/internal/etl/fetcher"
	"github.com/springstreet/prisma-backend/internal/etl/loader"
	"github.com/springstreet/prisma-backend/internal/etl/transformer"
	"github.com/springstreet/prisma-backend/internal/models"

	"github.com/google/uuid"
)

// ─── FactsheetService ─────────────────────────────────────────────────────────

// FactsheetService provides all read operations for the API layer.
type FactsheetService struct {
	db *pgxpool.Pool
}

// NewFactsheetService creates a FactsheetService backed by the given pool.
func NewFactsheetService(db *pgxpool.Pool) *FactsheetService {
	return &FactsheetService{db: db}
}

// GetProduct returns a product by its URL slug.
func (s *FactsheetService) GetProduct(ctx context.Context, slug string) (*models.Product, error) {
	row := s.db.QueryRow(ctx, `
		SELECT id, slug, name, description, category, currency,
		       inception_date, benchmark, is_active, created_at, updated_at
		FROM products WHERE slug = $1 AND is_active = true
	`, slug)

	var p models.Product
	err := row.Scan(
		&p.ID, &p.Slug, &p.Name, &p.Description, &p.Category, &p.Currency,
		&p.InceptionDate, &p.Benchmark, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get product %s: %w", slug, err)
	}
	return &p, nil
}

// ListProducts returns all active products.
func (s *FactsheetService) ListProducts(ctx context.Context) ([]models.Product, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, slug, name, description, category, currency,
		       inception_date, benchmark, is_active, created_at, updated_at
		FROM products WHERE is_active = true ORDER BY name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var products []models.Product
	for rows.Next() {
		var p models.Product
		if err := rows.Scan(
			&p.ID, &p.Slug, &p.Name, &p.Description, &p.Category, &p.Currency,
			&p.InceptionDate, &p.Benchmark, &p.IsActive, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		products = append(products, p)
	}
	return products, rows.Err()
}

// GetInstruments returns all active fund instruments for a product.
func (s *FactsheetService) GetInstruments(ctx context.Context, productID uuid.UUID) ([]models.FundInstrument, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, product_id, ticker, name, isin, exchange, weight_pct,
		       data_source, is_active, created_at
		FROM fund_instruments
		WHERE product_id = $1 AND is_active = true
		ORDER BY weight_pct DESC
	`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var instruments []models.FundInstrument
	for rows.Next() {
		var fi models.FundInstrument
		if err := rows.Scan(
			&fi.ID, &fi.ProductID, &fi.Ticker, &fi.Name, &fi.ISIN, &fi.Exchange,
			&fi.WeightPct, &fi.DataSource, &fi.IsActive, &fi.CreatedAt,
		); err != nil {
			return nil, err
		}
		instruments = append(instruments, fi)
	}
	return instruments, rows.Err()
}

// GetLatestSnapshot returns the most recent market snapshot for each instrument.
func (s *FactsheetService) GetLatestSnapshots(ctx context.Context, productID uuid.UUID) ([]models.MarketSnapshot, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT ON (ms.fund_instrument_id)
			ms.id, ms.fund_instrument_id, ms.snapshot_date,
			ms.price, ms.nav, ms.volume, ms.market_cap, ms.pe_ratio,
			ms.day_high, ms.day_low, ms.week_52_high, ms.week_52_low,
			ms.ytd_return_pct, ms.one_yr_return_pct, ms.expense_ratio_pct,
			ms.aum_usd, ms.currency, ms.source, ms.fetched_at
		FROM market_snapshots ms
		JOIN fund_instruments fi ON fi.id = ms.fund_instrument_id
		WHERE fi.product_id = $1
		ORDER BY ms.fund_instrument_id, ms.snapshot_date DESC
	`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snaps []models.MarketSnapshot
	for rows.Next() {
		var ms models.MarketSnapshot
		if err := rows.Scan(
			&ms.ID, &ms.FundInstrumentID, &ms.SnapshotDate,
			&ms.Price, &ms.NAV, &ms.Volume, &ms.MarketCap, &ms.PERatio,
			&ms.DayHigh, &ms.DayLow, &ms.Week52High, &ms.Week52Low,
			&ms.YTDReturnPct, &ms.OneYrReturnPct, &ms.ExpenseRatioPct,
			&ms.AUMUSD, &ms.Currency, &ms.Source, &ms.FetchedAt,
		); err != nil {
			return nil, err
		}
		snaps = append(snaps, ms)
	}
	return snaps, rows.Err()
}

// GetHoldings returns the latest top-N holdings for a product across all its ETFs.
func (s *FactsheetService) GetHoldings(ctx context.Context, productID uuid.UUID, limit int) ([]models.Holding, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT ON (h.fund_instrument_id, h.rank)
			h.id, h.fund_instrument_id, h.as_of_date, h.rank,
			h.ticker, h.name, h.isin, h.weight_pct,
			h.market_value_usd, h.shares, h.sector, h.country,
			h.asset_class, h.source, h.fetched_at
		FROM holdings h
		JOIN fund_instruments fi ON fi.id = h.fund_instrument_id
		WHERE fi.product_id = $1
		ORDER BY h.fund_instrument_id, h.rank, h.as_of_date DESC
		LIMIT $2
	`, productID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var holdings []models.Holding
	for rows.Next() {
		var h models.Holding
		if err := rows.Scan(
			&h.ID, &h.FundInstrumentID, &h.AsOfDate, &h.Rank,
			&h.Ticker, &h.Name, &h.ISIN, &h.WeightPct,
			&h.MarketValueUSD, &h.Shares, &h.Sector, &h.Country,
			&h.AssetClass, &h.Source, &h.FetchedAt,
		); err != nil {
			return nil, err
		}
		holdings = append(holdings, h)
	}
	return holdings, rows.Err()
}

// GetSectorExposures returns the latest sector breakdown for a product.
func (s *FactsheetService) GetSectorExposures(ctx context.Context, productID uuid.UUID) ([]models.SectorExposure, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT ON (sector)
			id, product_id, as_of_date, sector, weight_pct, source, fetched_at
		FROM sector_exposures
		WHERE product_id = $1
		ORDER BY sector, as_of_date DESC
	`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var exposures []models.SectorExposure
	for rows.Next() {
		var e models.SectorExposure
		if err := rows.Scan(
			&e.ID, &e.ProductID, &e.AsOfDate, &e.Sector, &e.WeightPct, &e.Source, &e.FetchedAt,
		); err != nil {
			return nil, err
		}
		exposures = append(exposures, e)
	}
	return exposures, rows.Err()
}

// GetCountryExposures returns the latest country breakdown for a product.
func (s *FactsheetService) GetCountryExposures(ctx context.Context, productID uuid.UUID) ([]models.CountryExposure, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT ON (country)
			id, product_id, as_of_date, country, region, weight_pct, source, fetched_at
		FROM country_exposures
		WHERE product_id = $1
		ORDER BY country, as_of_date DESC
	`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var exposures []models.CountryExposure
	for rows.Next() {
		var e models.CountryExposure
		if err := rows.Scan(
			&e.ID, &e.ProductID, &e.AsOfDate, &e.Country, &e.Region, &e.WeightPct, &e.Source, &e.FetchedAt,
		); err != nil {
			return nil, err
		}
		exposures = append(exposures, e)
	}
	return exposures, rows.Err()
}

// GetMarketCapExposures returns the latest cap-band breakdown for a product.
func (s *FactsheetService) GetMarketCapExposures(ctx context.Context, productID uuid.UUID) ([]models.MarketCapExposure, error) {
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT ON (cap_band)
			id, product_id, as_of_date, cap_band, weight_pct, source, fetched_at
		FROM marketcap_exposures
		WHERE product_id = $1
		ORDER BY cap_band, as_of_date DESC
	`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var exposures []models.MarketCapExposure
	for rows.Next() {
		var e models.MarketCapExposure
		if err := rows.Scan(
			&e.ID, &e.ProductID, &e.AsOfDate, &e.CapBand, &e.WeightPct, &e.Source, &e.FetchedAt,
		); err != nil {
			return nil, err
		}
		exposures = append(exposures, e)
	}
	return exposures, rows.Err()
}

// GetPerformanceSeries returns the NAV time-series for a product.
// from/to are inclusive date boundaries; pass zero values for no filter.
func (s *FactsheetService) GetPerformanceSeries(ctx context.Context, productID uuid.UUID, from, to time.Time) ([]models.PerformanceSeries, error) {
	q := `
		SELECT id, product_id, series_date, nav_value, benchmark_value, source, fetched_at
		FROM performance_series
		WHERE product_id = $1
	`
	args := []interface{}{productID}
	if !from.IsZero() {
		args = append(args, from)
		q += fmt.Sprintf(" AND series_date >= $%d", len(args))
	}
	if !to.IsZero() {
		args = append(args, to)
		q += fmt.Sprintf(" AND series_date <= $%d", len(args))
	}
	q += " ORDER BY series_date ASC"

	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var series []models.PerformanceSeries
	for rows.Next() {
		var ps models.PerformanceSeries
		if err := rows.Scan(
			&ps.ID, &ps.ProductID, &ps.SeriesDate, &ps.NAVValue, &ps.BenchmarkValue, &ps.Source, &ps.FetchedAt,
		); err != nil {
			return nil, err
		}
		series = append(series, ps)
	}
	return series, rows.Err()
}

// GetRefreshJobs returns the N most recent refresh jobs.
func (s *FactsheetService) GetRefreshJobs(ctx context.Context, limit int) ([]models.RefreshJob, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, product_id, job_type, status, started_at, finished_at,
		       records_upserted, error_msg, triggered_by
		FROM refresh_jobs
		ORDER BY started_at DESC NULLS LAST
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []models.RefreshJob
	for rows.Next() {
		var j models.RefreshJob
		if err := rows.Scan(
			&j.ID, &j.ProductID, &j.JobType, &j.Status,
			&j.StartedAt, &j.FinishedAt, &j.RecordsUpserted, &j.ErrorMsg, &j.TriggeredBy,
		); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

// ─── PipelineService ──────────────────────────────────────────────────────────

// PipelineService orchestrates the full ETL refresh cycle for a product.
type PipelineService struct {
	db        *pgxpool.Pool
	fetcher   *fetcher.YahooFetcher
	loader    *loader.Loader
	etlCfg    config.ETLConfig
	factsheet *FactsheetService
}

// NewPipelineService creates a PipelineService.
func NewPipelineService(db *pgxpool.Pool, cfg config.ETLConfig) *PipelineService {
	return &PipelineService{
		db:        db,
		fetcher:   fetcher.New(cfg.YahooBaseURL, cfg.FetchTimeout),
		loader:    loader.New(db),
		etlCfg:    cfg,
		factsheet: NewFactsheetService(db),
	}
}

// RunRefresh executes a full refresh for one product slug.
// Steps:
//  1. Create a refresh_job record (pending → running)
//  2. Fetch quotes for all active instruments (parallel, bounded)
//  3. Fetch holdings for each instrument
//  4. Transform & aggregate sector/country/cap exposures
//  5. Persist everything (all upserts are idempotent)
//  6. Mark job success or failure
func (s *PipelineService) RunRefresh(ctx context.Context, slug string, triggeredBy string) error {
	today := time.Now().UTC().Truncate(24 * time.Hour)

	product, err := s.factsheet.GetProduct(ctx, slug)
	if err != nil {
		return fmt.Errorf("product not found: %w", err)
	}

	// Create audit record
	jobID, err := s.loader.CreateRefreshJob(ctx, models.RefreshJob{
		ProductID:   &product.ID,
		JobType:     "full_refresh",
		Status:      "pending",
		TriggeredBy: triggeredBy,
	})
	if err != nil {
		return fmt.Errorf("create refresh job: %w", err)
	}

	log.Info().Str("product", slug).Str("job_id", jobID).Msg("refresh started")

	if err := s.loader.MarkRefreshJobStarted(ctx, jobID); err != nil {
		log.Warn().Err(err).Msg("could not mark job started")
	}

	totalRecords, runErr := s.doRefresh(ctx, product, today)

	status := "success"
	errMsg := ""
	if runErr != nil {
		status = "failed"
		errMsg = runErr.Error()
		log.Error().Err(runErr).Str("job_id", jobID).Msg("refresh failed")
	} else {
		log.Info().
			Str("product", slug).
			Str("job_id", jobID).
			Int("records", totalRecords).
			Msg("refresh completed")
	}

	_ = s.loader.UpdateRefreshJob(ctx, jobID, status, totalRecords, errMsg)
	return runErr
}

func (s *PipelineService) doRefresh(ctx context.Context, product *models.Product, today time.Time) (int, error) {
	instruments, err := s.factsheet.GetInstruments(ctx, product.ID)
	if err != nil {
		return 0, fmt.Errorf("list instruments: %w", err)
	}
	if len(instruments) == 0 {
		return 0, fmt.Errorf("no instruments configured for product %s", product.Slug)
	}

	var (
		mu                    sync.Mutex
		totalRecords          int
		holdingsByInstrument  = make(map[uuid.UUID][]models.Holding)
		snapshotsByInstrument = make(map[uuid.UUID]models.MarketSnapshot)
	)

	// ── Step 1: Fetch quotes and holdings in parallel ─────────────────────────
	g, gCtx := errgroup.WithContext(ctx)
	// Limit concurrency to avoid Yahoo rate-limiting
	sem := make(chan struct{}, 3)

	for _, inst := range instruments {
		inst := inst // capture for goroutine
		g.Go(func() error {
			sem <- struct{}{}
			defer func() { <-sem }()

			// Fetch quote
			q, err := s.fetcher.FetchQuote(gCtx, inst.Ticker)
			if err != nil {
				log.Warn().Err(err).Str("ticker", inst.Ticker).Msg("quote fetch failed, skipping")
				return nil // non-fatal: skip this ticker
			}

			snap := transformer.QuoteToSnapshot(q, inst.ID, today)

			if err := s.loader.UpsertSnapshot(gCtx, snap); err != nil {
				return fmt.Errorf("upsert snapshot %s: %w", inst.Ticker, err)
			}

			mu.Lock()
			snapshotsByInstrument[inst.ID] = snap
			totalRecords++
			mu.Unlock()

			// Fetch holdings
			rawHoldings, err := s.fetcher.FetchHoldings(gCtx, inst.Ticker, s.etlCfg.HoldingsLimit)
			if err != nil {
				log.Warn().Err(err).Str("ticker", inst.Ticker).Msg("holdings fetch failed, skipping")
				return nil
			}

			holdings := transformer.HoldingsToModels(rawHoldings, inst.ID, today)
			count, err := s.loader.UpsertHoldings(gCtx, inst.ID, today, holdings)
			if err != nil {
				return fmt.Errorf("upsert holdings %s: %w", inst.Ticker, err)
			}

			mu.Lock()
			holdingsByInstrument[inst.ID] = holdings
			totalRecords += count
			mu.Unlock()

			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return totalRecords, err
	}

	// ── Step 2: Aggregate and persist exposures ───────────────────────────────
	sectorExp := transformer.AggregateSectorExposure(product.ID, today, instruments, holdingsByInstrument)
	n, err := s.loader.UpsertSectorExposures(ctx, sectorExp)
	if err != nil {
		return totalRecords, fmt.Errorf("sector exposures: %w", err)
	}
	totalRecords += n

	countryExp := transformer.AggregateCountryExposure(product.ID, today, instruments, holdingsByInstrument)
	n, err = s.loader.UpsertCountryExposures(ctx, countryExp)
	if err != nil {
		return totalRecords, fmt.Errorf("country exposures: %w", err)
	}
	totalRecords += n

	capExp := transformer.AggregateMarketCapExposure(product.ID, today, instruments, snapshotsByInstrument)
	n, err = s.loader.UpsertMarketCapExposures(ctx, capExp)
	if err != nil {
		return totalRecords, fmt.Errorf("marketcap exposures: %w", err)
	}
	totalRecords += n

	return totalRecords, nil
}
