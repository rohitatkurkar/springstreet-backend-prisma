// Package models defines the core domain types used across the application.
// Every struct maps 1-to-1 to a database table; additional computed/view
// types live in the api/handlers package.
package models

import (
	"time"

	"github.com/google/uuid"
)

// ─── Product ──────────────────────────────────────────────────────────────────

// Product represents one Prisma factsheet / investment product.
type Product struct {
	ID            uuid.UUID  `json:"id"`
	Slug          string     `json:"slug"`
	Name          string     `json:"name"`
	Description   string     `json:"description"`
	Category      string     `json:"category"`
	Currency      string     `json:"currency"`
	InceptionDate *time.Time `json:"inception_date,omitempty"`
	Benchmark     string     `json:"benchmark"`
	IsActive      bool       `json:"is_active"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// ─── FundInstrument ───────────────────────────────────────────────────────────

// FundInstrument is an individual ETF/fund that makes up part of a Product.
type FundInstrument struct {
	ID         uuid.UUID `json:"id"`
	ProductID  uuid.UUID `json:"product_id"`
	Ticker     string    `json:"ticker"`
	Name       string    `json:"name"`
	ISIN       string    `json:"isin,omitempty"`
	Exchange   string    `json:"exchange,omitempty"`
	WeightPct  float64   `json:"weight_pct"`
	DataSource string    `json:"data_source"`
	IsActive   bool      `json:"is_active"`
	CreatedAt  time.Time `json:"created_at"`
}

// ─── MarketSnapshot ───────────────────────────────────────────────────────────

// MarketSnapshot holds the daily price/NAV data fetched from Yahoo Finance.
type MarketSnapshot struct {
	ID               uuid.UUID  `json:"id"`
	FundInstrumentID uuid.UUID  `json:"fund_instrument_id"`
	SnapshotDate     time.Time  `json:"snapshot_date"`
	Price            *float64   `json:"price,omitempty"`
	NAV              *float64   `json:"nav,omitempty"`
	Volume           *int64     `json:"volume,omitempty"`
	MarketCap        *float64   `json:"market_cap,omitempty"`
	PERatio          *float64   `json:"pe_ratio,omitempty"`
	DayHigh          *float64   `json:"day_high,omitempty"`
	DayLow           *float64   `json:"day_low,omitempty"`
	Week52High       *float64   `json:"week_52_high,omitempty"`
	Week52Low        *float64   `json:"week_52_low,omitempty"`
	YTDReturnPct     *float64   `json:"ytd_return_pct,omitempty"`
	OneYrReturnPct   *float64   `json:"one_yr_return_pct,omitempty"`
	ExpenseRatioPct  *float64   `json:"expense_ratio_pct,omitempty"`
	AUMUSD           *float64   `json:"aum_usd,omitempty"`
	Currency         string     `json:"currency"`
	Source           string     `json:"source"`
	FetchedAt        time.Time  `json:"fetched_at"`
}

// ─── Holding ──────────────────────────────────────────────────────────────────

// Holding is one line in an ETF's holdings list (e.g. Apple = 6.4%).
type Holding struct {
	ID               uuid.UUID  `json:"id"`
	FundInstrumentID uuid.UUID  `json:"fund_instrument_id"`
	AsOfDate         time.Time  `json:"as_of_date"`
	Rank             int        `json:"rank"`
	Ticker           string     `json:"ticker,omitempty"`
	Name             string     `json:"name"`
	ISIN             string     `json:"isin,omitempty"`
	WeightPct        float64    `json:"weight_pct"`
	MarketValueUSD   *float64   `json:"market_value_usd,omitempty"`
	Shares           *int64     `json:"shares,omitempty"`
	Sector           string     `json:"sector,omitempty"`
	Country          string     `json:"country,omitempty"`
	AssetClass       string     `json:"asset_class"`
	Source           string     `json:"source"`
	FetchedAt        time.Time  `json:"fetched_at"`
}

// ─── Exposure types ───────────────────────────────────────────────────────────

// SectorExposure is the aggregate sector breakdown for a product on a given day.
type SectorExposure struct {
	ID        uuid.UUID `json:"id"`
	ProductID uuid.UUID `json:"product_id"`
	AsOfDate  time.Time `json:"as_of_date"`
	Sector    string    `json:"sector"`
	WeightPct float64   `json:"weight_pct"`
	Source    string    `json:"source"`
	FetchedAt time.Time `json:"fetched_at"`
}

// CountryExposure is the geographic breakdown for a product on a given day.
type CountryExposure struct {
	ID        uuid.UUID `json:"id"`
	ProductID uuid.UUID `json:"product_id"`
	AsOfDate  time.Time `json:"as_of_date"`
	Country   string    `json:"country"`
	Region    string    `json:"region,omitempty"`
	WeightPct float64   `json:"weight_pct"`
	Source    string    `json:"source"`
	FetchedAt time.Time `json:"fetched_at"`
}

// MarketCapExposure is the market-cap band breakdown for a product on a given day.
type MarketCapExposure struct {
	ID        uuid.UUID `json:"id"`
	ProductID uuid.UUID `json:"product_id"`
	AsOfDate  time.Time `json:"as_of_date"`
	CapBand   string    `json:"cap_band"` // large | mid | small | micro
	WeightPct float64   `json:"weight_pct"`
	Source    string    `json:"source"`
	FetchedAt time.Time `json:"fetched_at"`
}

// ─── PerformanceSeries ────────────────────────────────────────────────────────

// PerformanceSeries is one data-point in the NAV/benchmark charting series.
type PerformanceSeries struct {
	ID             uuid.UUID `json:"id"`
	ProductID      uuid.UUID `json:"product_id"`
	SeriesDate     time.Time `json:"series_date"`
	NAVValue       float64   `json:"nav_value"`
	BenchmarkValue *float64  `json:"benchmark_value,omitempty"`
	Source         string    `json:"source"`
	FetchedAt      time.Time `json:"fetched_at"`
}

// ─── RefreshJob ───────────────────────────────────────────────────────────────

// RefreshJob is the audit record for one ETL pipeline execution.
type RefreshJob struct {
	ID              uuid.UUID  `json:"id"`
	ProductID       *uuid.UUID `json:"product_id,omitempty"`
	JobType         string     `json:"job_type"`   // full_refresh | incremental | manual
	Status          string     `json:"status"`     // pending | running | success | failed
	StartedAt       *time.Time `json:"started_at,omitempty"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
	RecordsUpserted int        `json:"records_upserted"`
	ErrorMsg        string     `json:"error_msg,omitempty"`
	TriggeredBy     string     `json:"triggered_by"` // scheduler | api | manual
}
