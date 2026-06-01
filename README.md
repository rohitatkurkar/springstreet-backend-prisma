# Prisma Factsheet Backend

A production-grade backend system powering the [Spring Street Prisma](https://springstreet.in/products/prisma/global-growth-prisma) factsheet/product experience. Built with **Go**, **PostgreSQL**, and **Docker**.

---

## Table of Contents

- [Architecture Overview](#architecture-overview)
- [Project Structure](#project-structure)
- [Prerequisites](#prerequisites)
- [Quick Start (Docker)](#quick-start-docker)
- [Local Development (without Docker)](#local-development-without-docker)
- [Environment Variables](#environment-variables)
- [API Endpoints](#api-endpoints)
- [How the ETL Pipeline Works](#how-the-etl-pipeline-works)
- [Database Schema](#database-schema)
- [Data Sources](#data-sources)
- [Assumptions & Limitations](#assumptions--limitations)

---

## Architecture Overview

The system consists of **two independent binaries** backed by one PostgreSQL database:

```
Yahoo Finance API
      │
      ▼
┌─────────────────────────────┐
│   ETL Worker  (cmd/worker)  │  ← scheduled daily at 06:00 UTC
│                             │  ← also triggerable via API
│  Fetcher → Transformer      │
│        → Loader (upserts)   │
└──────────────┬──────────────┘
               │
        PostgreSQL DB
               │
┌──────────────▼──────────────┐
│   API Server  (cmd/server)  │  ← stateless, horizontally scalable
│                             │
│  chi Router → Handlers      │
│           → FactsheetService│
└─────────────────────────────┘
               │
           REST API
         (port 8080)
```

**Separation of concerns:**

| Component | Responsibility |
|-----------|----------------|
| `cmd/server` | Serve REST API; read from DB only |
| `cmd/worker` | Run ETL pipeline; write to DB |
| `internal/etl/fetcher` | Talk to Yahoo Finance (swappable) |
| `internal/etl/transformer` | Normalise & aggregate raw data |
| `internal/etl/loader` | Idempotent upserts into PostgreSQL |
| `internal/service` | Business logic shared by API and pipeline |
| `internal/scheduler` | Daily cron wrapper (robfig/cron) |

See [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) for full system diagrams (Mermaid ERD + pipeline flowchart).

---

## Project Structure

```
prisma-backend/
├── cmd/
│   ├── server/          # API server binary
│   │   └── main.go
│   └── worker/          # ETL worker binary
│       └── main.go
├── internal/
│   ├── api/
│   │   ├── handlers/    # HTTP request handlers
│   │   │   ├── products.go   # factsheet, holdings, exposures
│   │   │   ├── admin.go      # refresh trigger, job history
│   │   │   └── response.go   # JSON envelope helpers
│   │   └── middleware/  # logging, recovery
│   ├── config/          # env-based configuration
│   ├── db/              # pgxpool connection factory
│   ├── etl/
│   │   ├── fetcher/     # Yahoo Finance HTTP client
│   │   ├── transformer/ # data normalisation & aggregation
│   │   └── loader/      # idempotent DB upserts
│   ├── models/          # domain structs (1:1 with DB tables)
│   ├── scheduler/       # cron scheduler
│   └── service/         # FactsheetService + PipelineService
├── migrations/
│   └── 001_schema.sql   # schema + seed data (auto-applied by Docker)
├── docs/
│   ├── ARCHITECTURE.md  # system diagrams + design decisions
│   └── example_responses.json
├── docker-compose.yml
├── Dockerfile
├── Makefile
├── go.mod
└── .env.example
```

---

## Prerequisites

| Tool | Version | Install |
|------|---------|---------|
| Docker | 24+ | https://docs.docker.com/get-docker/ |
| Docker Compose | 2.x | included with Docker Desktop |
| Go | 1.22+ | https://go.dev/dl/ (local dev only) |
| make | any | pre-installed on macOS/Linux |

---

## Quick Start (Docker)

This is the recommended way to run the project. Everything spins up in three containers.

```bash
# 1. Clone the repository
git clone https://github.com/your-username/prisma-backend.git
cd prisma-backend

# 2. Copy and review environment variables
cp .env.example .env
# Edit .env if you want to change ports or credentials

# 3. Start all services (Postgres + API + Worker)
docker compose up --build -d

# 4. Confirm everything is running
docker compose ps
# Expected: prisma_db ✓  prisma_api ✓  prisma_worker ✓

# 5. Check the API is healthy
curl http://localhost:8080/v1/health
# → {"data":{"status":"ok","timestamp":"..."}}

# 6. Fetch the Prisma Global Growth factsheet
curl http://localhost:8080/v1/products/global-growth-prisma/factsheet | jq .

# 7. Trigger a manual ETL refresh
curl -X POST http://localhost:8080/v1/admin/refresh \
  -H "Content-Type: application/json" \
  -d '{"slug":"global-growth-prisma"}'

# 8. Check ETL job history
curl http://localhost:8080/v1/admin/jobs | jq .

# 9. View logs
docker compose logs -f api
docker compose logs -f worker

# 10. Tear down
docker compose down
```

> **Note on seed data:** The migration (`migrations/001_schema.sql`) is applied automatically by PostgreSQL's `docker-entrypoint-initdb.d` mechanism on first boot. It seeds the `global-growth-prisma` product and its 7 underlying ETFs. Market data is populated when you trigger a refresh.

---

## Local Development (without Docker)

You still need a running PostgreSQL instance. You can start just Postgres with Docker:

```bash
docker compose up -d postgres
```

Then in two separate terminals:

```bash
# Terminal 1 – API server
cp .env.example .env
# Edit .env: DB_HOST=localhost
go run ./cmd/server

# Terminal 2 – Run one ETL refresh immediately
RUN_NOW=true go run ./cmd/worker

# Or start the worker in scheduler mode
go run ./cmd/worker
```

Other useful `make` targets:

```bash
make run-api      # start API server
make run-worker   # start worker (scheduler mode)
make refresh      # one-shot ETL refresh (RUN_NOW=true)
make test         # run all tests
make build        # compile both binaries to ./bin/
make db-shell     # psql into the Postgres container
make help         # list all targets
```

---

## Environment Variables

Copy `.env.example` to `.env` and adjust as needed.

| Variable | Default | Description |
|----------|---------|-------------|
| `DB_HOST` | `localhost` | PostgreSQL host |
| `DB_PORT` | `5432` | PostgreSQL port |
| `DB_USER` | `prisma` | PostgreSQL user |
| `DB_PASSWORD` | `prisma_secret` | PostgreSQL password |
| `DB_NAME` | `prismadb` | Database name |
| `DB_SSLMODE` | `disable` | `disable` for local, `require` for prod |
| `DB_MAX_OPEN_CONNS` | `10` | Max open DB connections |
| `DB_MAX_IDLE_CONNS` | `5` | Max idle DB connections |
| `SERVER_PORT` | `8080` | HTTP port for the API server |
| `ENV` | `development` | `development` enables pretty console logs |
| `LOG_LEVEL` | `info` | `debug` \| `info` \| `warn` \| `error` |
| `CRON_SCHEDULE` | `0 6 * * *` | Cron expression for daily refresh (UTC) |
| `FETCH_TIMEOUT_SECS` | `30` | HTTP timeout for Yahoo Finance requests |
| `HOLDINGS_LIMIT` | `50` | Max holdings to fetch per ETF |
| `YAHOO_BASE_URL` | `https://query1.finance.yahoo.com` | Yahoo Finance base URL |

---

## API Endpoints

Base URL: `http://localhost:8080`

### Public Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `GET` | `/v1/health` | Health check — returns `{"status":"ok"}` |
| `GET` | `/v1/products` | List all active products |
| `GET` | `/v1/products/:slug` | Product metadata by slug |
| `GET` | `/v1/products/:slug/factsheet` | **Full compound factsheet** (recommended for frontend) |
| `GET` | `/v1/products/:slug/instruments` | Underlying ETF basket with weights |
| `GET` | `/v1/products/:slug/holdings` | Top holdings (`?limit=10`) |
| `GET` | `/v1/products/:slug/exposure/sectors` | Sector breakdown |
| `GET` | `/v1/products/:slug/exposure/countries` | Country / region breakdown |
| `GET` | `/v1/products/:slug/exposure/marketcap` | Market-cap band breakdown |
| `GET` | `/v1/products/:slug/performance` | NAV time-series (`?from=2024-01-01&to=2025-01-01`) |

### Admin Endpoints

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/v1/admin/refresh` | Trigger ETL refresh — body: `{"slug":"global-growth-prisma"}` |
| `GET` | `/v1/admin/jobs` | ETL job history (last 20 runs) |

**Key design choice — `/factsheet` compound endpoint:**  
Rather than forcing the frontend to make 6+ round-trips, `/factsheet` fetches all sub-entities in a single request and returns a unified JSON object. Individual sub-endpoints remain available for targeted queries or partial page updates.

### Example response: `GET /v1/products/global-growth-prisma/factsheet`

```json
{
  "data": {
    "product": {
      "slug": "global-growth-prisma",
      "name": "Global Growth Prisma",
      "currency": "USD",
      "benchmark": "MSCI All Country World Index (ACWI)"
    },
    "instruments": [
      { "ticker": "VTI",  "name": "Vanguard Total Stock Market ETF",       "weight_pct": 30.0 },
      { "ticker": "VXUS", "name": "Vanguard Total International Stock ETF","weight_pct": 25.0 },
      { "ticker": "QQQ",  "name": "Invesco QQQ Trust (Nasdaq-100)",        "weight_pct": 15.0 }
    ],
    "latest_snapshots": [
      { "ticker_ref": "VTI", "price": 279.45, "ytd_return_pct": 8.32, "aum_usd": 398000000000 }
    ],
    "top_holdings": [
      { "rank": 1, "ticker": "AAPL", "name": "Apple Inc.",      "weight_pct": 6.47, "sector": "Technology" },
      { "rank": 2, "ticker": "MSFT", "name": "Microsoft Corp.", "weight_pct": 5.89, "sector": "Technology" }
    ],
    "sector_exposure": [
      { "sector": "Technology",   "weight_pct": 26.80 },
      { "sector": "Financials",   "weight_pct": 14.20 }
    ],
    "country_exposure": [
      { "country": "United States", "region": "North America", "weight_pct": 62.40 },
      { "country": "Japan",         "region": "Asia-Pacific",  "weight_pct":  6.10 }
    ],
    "market_cap_exposure": [
      { "cap_band": "large", "weight_pct": 74.20 },
      { "cap_band": "mid",   "weight_pct": 17.80 }
    ]
  }
}
```

See [`docs/example_responses.json`](docs/example_responses.json) for full response shapes.

---

## How the ETL Pipeline Works

### Daily Schedule

The worker runs a full refresh at **06:00 UTC** every day (after US market close + overnight processing). This is configurable via `CRON_SCHEDULE`.

### Pipeline Steps

```
1. Load product + active instruments from DB
        │
        ▼
2. For each ETF (parallel, max 3 concurrent):
   a. FetchQuote(ticker)    → Yahoo Finance v8 quoteSummary API
   b. FetchHoldings(ticker) → Yahoo Finance topHoldings module
        │
        ▼
3. Transform raw data:
   - QuoteToSnapshot()      → MarketSnapshot domain model
   - HoldingsToModels()     → []Holding domain models
        │
        ▼
4. Persist (all upserts are idempotent):
   - UpsertSnapshot()       → market_snapshots table
   - UpsertHoldings()       → holdings table (DELETE+INSERT per instrument/date)
        │
        ▼
5. Aggregate exposures from holdings:
   - AggregateSectorExposure()    → sector_exposures table
   - AggregateCountryExposure()   → country_exposures table
   - AggregateMarketCapExposure() → marketcap_exposures table
        │
        ▼
6. Update refresh_jobs record (status: success/failed, records_upserted)
```

### Idempotency

Every write uses `ON CONFLICT … DO UPDATE`. Running the pipeline twice for the same date produces identical results. Safe to re-run after crashes or network timeouts.

### Manual Trigger

```bash
# Via API (async — returns immediately):
curl -X POST http://localhost:8080/v1/admin/refresh \
  -H "Content-Type: application/json" \
  -d '{"slug":"global-growth-prisma"}'

# Via CLI (sync — blocks until complete):
RUN_NOW=true SLUG=global-growth-prisma go run ./cmd/worker
```

### Job Monitoring

```bash
curl http://localhost:8080/v1/admin/jobs | jq .
```

Each job record includes: `status`, `started_at`, `finished_at`, `records_upserted`, `error_msg`, `triggered_by`.

---

## Database Schema

Nine tables cover the full factsheet data model:

| Table | Description |
|-------|-------------|
| `products` | One row per Prisma product/factsheet (slug, name, currency, benchmark) |
| `fund_instruments` | ETFs that make up each product, with their weight % |
| `market_snapshots` | Daily price/NAV/AUM snapshot per ETF |
| `holdings` | Top-N individual stock holdings per ETF per day |
| `sector_exposures` | Aggregated sector breakdown per product per day |
| `country_exposures` | Aggregated country/region breakdown per product per day |
| `marketcap_exposures` | Large/mid/small/micro cap breakdown per product per day |
| `performance_series` | NAV time-series for charting (normalised to 100 at inception) |
| `refresh_jobs` | Full audit log of every ETL run |

Key design choices:
- **UUIDs** for all primary keys (future-proof for distributed systems)
- **Unique constraints** on `(instrument, date)` and `(product, date, dimension)` enable upserts
- **DISTINCT ON** queries in the service layer always return the latest data without needing a separate "current" table
- **JSONB metadata** column on `refresh_jobs` for extensible job context

Full DDL: [`migrations/001_schema.sql`](migrations/001_schema.sql)

---

## Data Sources

### Yahoo Finance (primary)

The fetcher calls Yahoo Finance's unofficial `v8/finance/quoteSummary` JSON API — the same endpoint used by the popular `yfinance` Python library. It requires no API key.

**Modules used:**
- `price` — real-time price, volume, market cap
- `summaryDetail` — P/E ratio, 52-week range
- `defaultKeyStatistics` — YTD return, 1-year return, AUM
- `fundProfile` — expense ratio
- `topHoldings` — top-N holdings by weight

**Fetched per ETF:** VTI, VXUS, QQQ, VWO, VEA, SCHD, GLD

### Public datasets (extensible)

The transformer layer is designed to accept additional data sources:

| Data point | Recommended source |
|------------|-------------------|
| Sector/country per holding | iShares ETF holdings CSVs (public), Morningstar |
| Cap-band breakdown | ETF provider factsheets (Vanguard, iShares publish CSVs) |
| Historical NAV | Yahoo Finance historical data endpoint |
| ISIN / security master | OpenFIGI (free API) |

---

## Assumptions & Limitations

1. **Yahoo Finance rate limits:** The unofficial API may return HTTP 429 for aggressive scrapers. We cap concurrency to 3 parallel requests and use a browser-like User-Agent. For high-frequency or production use, replace with a licensed provider (Polygon.io, Intrinio, Alpha Vantage).

2. **Holdings enrichment:** Yahoo's `topHoldings` does not consistently return sector or country data per individual holding. The sector/country exposure aggregations in this implementation are best-effort — the fields are stored when available. For reliable exposure data, integrate iShares/Vanguard CSV downloads or Morningstar.

3. **Market-cap bands:** The `AggregateMar­ketCapExposure()` function uses pre-coded heuristics per ETF ticker (e.g. QQQ ≈ 92% large-cap). A production system should pull this from the ETF provider's published factsheet.

4. **Performance series:** The `performance_series` table and `/performance` API endpoint are fully implemented but not yet populated by the ETL (Yahoo historical data requires a separate fetch flow). The schema and API are ready for a follow-up integration.

5. **Admin authentication:** `/v1/admin/*` endpoints have no auth guard. In production, add JWT or API-key middleware.

6. **Single product:** The seed data contains one product (`global-growth-prisma`). The schema and pipeline are designed to support multiple products — add rows to `products` and `fund_instruments` to extend.

7. **Currency:** All values are stored and returned in USD. INR conversion (for Indian investor display) would be applied at the API response layer using a live FX rate.

---

## Running Tests

```bash
go test ./... -v
```

Unit tests cover the transformer package (aggregation logic). Integration tests require a live Postgres instance.

---

## Tech Stack

| Layer | Technology |
|-------|-----------|
| Language | Go 1.22 |
| Web framework | chi v5 |
| Database | PostgreSQL 16 |
| DB driver | pgx/v5 (pgxpool) |
| Scheduler | robfig/cron v3 |
| Logging | zerolog |
| Config | godotenv |
| Concurrency | golang.org/x/sync/errgroup |
| Containerisation | Docker + Docker Compose |

---

## Author

Built for the Spring Street Backend Engineering Internship assignment.  
Stack: Go + PostgreSQL + Docker | Data: Yahoo Finance
