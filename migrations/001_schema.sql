-- =============================================================================
-- 001_schema.sql  –  Prisma Factsheet Backend — initial schema
-- Run order: this file is sourced automatically by docker-entrypoint-initdb.d
-- =============================================================================

-- Enable useful extensions
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";
CREATE EXTENSION IF NOT EXISTS "pg_trgm";   -- fast LIKE/ILIKE on text fields

-- ─────────────────────────────────────────────────────────────────────────────
-- PRODUCTS  (one row per Prisma product / factsheet)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE products (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    slug          TEXT NOT NULL UNIQUE,          -- e.g. "global-growth-prisma"
    name          TEXT NOT NULL,                  -- display name
    description   TEXT,
    category      TEXT NOT NULL DEFAULT 'equity', -- equity | bond | mixed
    currency      TEXT NOT NULL DEFAULT 'USD',
    inception_date DATE,
    benchmark     TEXT,                           -- e.g. "MSCI All Country World"
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ─────────────────────────────────────────────────────────────────────────────
-- UNDERLYING ETFs / FUNDS  (instruments tracked per product)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE fund_instruments (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    product_id    UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    ticker        TEXT NOT NULL,                  -- Yahoo Finance ticker, e.g. "VTI"
    name          TEXT NOT NULL,
    isin          TEXT,
    exchange      TEXT,
    weight_pct    NUMERIC(7,4) NOT NULL DEFAULT 0, -- product-level weight of this ETF
    data_source   TEXT NOT NULL DEFAULT 'yahoo_finance',
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (product_id, ticker)
);

-- ─────────────────────────────────────────────────────────────────────────────
-- MARKET SNAPSHOTS  (daily price / NAV snapshots per instrument)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE market_snapshots (
    id                UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    fund_instrument_id UUID NOT NULL REFERENCES fund_instruments(id) ON DELETE CASCADE,
    snapshot_date     DATE NOT NULL,
    price             NUMERIC(18,6),
    nav               NUMERIC(18,6),
    volume            BIGINT,
    market_cap        NUMERIC(22,2),
    pe_ratio          NUMERIC(10,4),
    day_high          NUMERIC(18,6),
    day_low           NUMERIC(18,6),
    week_52_high      NUMERIC(18,6),
    week_52_low       NUMERIC(18,6),
    ytd_return_pct    NUMERIC(10,4),
    one_yr_return_pct NUMERIC(10,4),
    expense_ratio_pct NUMERIC(8,4),
    aum_usd           NUMERIC(22,2),
    currency          TEXT NOT NULL DEFAULT 'USD',
    source            TEXT NOT NULL DEFAULT 'yahoo_finance',
    fetched_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (fund_instrument_id, snapshot_date)
);

CREATE INDEX idx_market_snapshots_instrument_date
    ON market_snapshots(fund_instrument_id, snapshot_date DESC);

-- ─────────────────────────────────────────────────────────────────────────────
-- HOLDINGS  (top-N individual stock/bond holdings per ETF per day)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE holdings (
    id                UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    fund_instrument_id UUID NOT NULL REFERENCES fund_instruments(id) ON DELETE CASCADE,
    as_of_date        DATE NOT NULL,
    rank              SMALLINT NOT NULL,          -- 1 = largest holding
    ticker            TEXT,
    name              TEXT NOT NULL,
    isin              TEXT,
    weight_pct        NUMERIC(8,4) NOT NULL,
    market_value_usd  NUMERIC(22,2),
    shares            BIGINT,
    sector            TEXT,
    country           TEXT,
    asset_class       TEXT DEFAULT 'equity',
    source            TEXT NOT NULL DEFAULT 'yahoo_finance',
    fetched_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (fund_instrument_id, as_of_date, rank)
);

CREATE INDEX idx_holdings_instrument_date ON holdings(fund_instrument_id, as_of_date DESC);

-- ─────────────────────────────────────────────────────────────────────────────
-- SECTOR EXPOSURE  (aggregated per product per day)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE sector_exposures (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    product_id   UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    as_of_date   DATE NOT NULL,
    sector       TEXT NOT NULL,
    weight_pct   NUMERIC(8,4) NOT NULL,
    source       TEXT NOT NULL DEFAULT 'derived',
    fetched_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (product_id, as_of_date, sector)
);

CREATE INDEX idx_sector_exposures_product_date
    ON sector_exposures(product_id, as_of_date DESC);

-- ─────────────────────────────────────────────────────────────────────────────
-- COUNTRY / REGION EXPOSURE
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE country_exposures (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    product_id   UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    as_of_date   DATE NOT NULL,
    country      TEXT NOT NULL,
    region       TEXT,                            -- North America | Europe | Asia-Pacific …
    weight_pct   NUMERIC(8,4) NOT NULL,
    source       TEXT NOT NULL DEFAULT 'derived',
    fetched_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (product_id, as_of_date, country)
);

CREATE INDEX idx_country_exposures_product_date
    ON country_exposures(product_id, as_of_date DESC);

-- ─────────────────────────────────────────────────────────────────────────────
-- MARKET CAP EXPOSURE  (large / mid / small / micro breakdown)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE marketcap_exposures (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    product_id   UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    as_of_date   DATE NOT NULL,
    cap_band     TEXT NOT NULL,                   -- large | mid | small | micro
    weight_pct   NUMERIC(8,4) NOT NULL,
    source       TEXT NOT NULL DEFAULT 'derived',
    fetched_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (product_id, as_of_date, cap_band)
);

-- ─────────────────────────────────────────────────────────────────────────────
-- PERFORMANCE SERIES  (NAV / index time-series for charting)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE performance_series (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    product_id   UUID NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    series_date  DATE NOT NULL,
    nav_value    NUMERIC(18,6) NOT NULL,           -- normalised to 100 at inception
    benchmark_value NUMERIC(18,6),
    source       TEXT NOT NULL DEFAULT 'derived',
    fetched_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (product_id, series_date)
);

CREATE INDEX idx_performance_series_product_date
    ON performance_series(product_id, series_date DESC);

-- ─────────────────────────────────────────────────────────────────────────────
-- REFRESH JOBS  (audit log of every ETL run)
-- ─────────────────────────────────────────────────────────────────────────────
CREATE TABLE refresh_jobs (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    product_id   UUID REFERENCES products(id) ON DELETE SET NULL,
    job_type     TEXT NOT NULL,                   -- full_refresh | incremental | manual
    status       TEXT NOT NULL DEFAULT 'pending', -- pending | running | success | failed
    started_at   TIMESTAMPTZ,
    finished_at  TIMESTAMPTZ,
    records_upserted INT DEFAULT 0,
    error_msg    TEXT,
    triggered_by TEXT NOT NULL DEFAULT 'scheduler', -- scheduler | api | manual
    metadata     JSONB
);

CREATE INDEX idx_refresh_jobs_product ON refresh_jobs(product_id, started_at DESC);
CREATE INDEX idx_refresh_jobs_status  ON refresh_jobs(status, started_at DESC);

-- ─────────────────────────────────────────────────────────────────────────────
-- TRIGGER: auto-update updated_at on products
-- ─────────────────────────────────────────────────────────────────────────────
CREATE OR REPLACE FUNCTION set_updated_at()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_products_updated_at
    BEFORE UPDATE ON products
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ─────────────────────────────────────────────────────────────────────────────
-- SEED: Prisma Global Growth product + its underlying ETF basket
-- ─────────────────────────────────────────────────────────────────────────────
INSERT INTO products (slug, name, description, category, currency, inception_date, benchmark)
VALUES (
    'global-growth-prisma',
    'Global Growth Prisma',
    'A globally diversified equity portfolio targeting long-term capital growth through a basket of best-in-class ETFs spanning US, international developed, and emerging markets.',
    'equity',
    'USD',
    '2022-01-01',
    'MSCI All Country World Index (ACWI)'
);

-- The product is modelled as a basket of ETFs; weights reflect a plausible
-- allocation and are updated daily by the ETL pipeline.
INSERT INTO fund_instruments (product_id, ticker, name, exchange, weight_pct, data_source)
SELECT
    p.id,
    v.ticker,
    v.name,
    v.exchange,
    v.weight_pct,
    'yahoo_finance'
FROM products p, (VALUES
    ('VTI',  'Vanguard Total Stock Market ETF',           'NYSE Arca', 30.00),
    ('VXUS', 'Vanguard Total International Stock ETF',    'NASDAQ',    25.00),
    ('QQQ',  'Invesco QQQ Trust (Nasdaq-100)',             'NASDAQ',    15.00),
    ('VWO',  'Vanguard FTSE Emerging Markets ETF',        'NYSE Arca', 10.00),
    ('VEA',  'Vanguard FTSE Developed Markets ETF',       'NYSE Arca', 10.00),
    ('SCHD', 'Schwab US Dividend Equity ETF',             'NYSE Arca',  5.00),
    ('GLD',  'SPDR Gold Shares',                          'NYSE Arca',  5.00)
) AS v(ticker, name, exchange, weight_pct)
WHERE p.slug = 'global-growth-prisma';
