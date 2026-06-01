# Architecture Design — Prisma Factsheet Backend

## Overview

This document explains the design decisions behind the backend that powers the
Prisma Global Growth factsheet page.

---

## System Components

```
┌──────────────────────────────────────────────────────────────────┐
│                        External Sources                          │
│   Yahoo Finance (quotes, holdings)   Public ETF datasets         │
└────────────────────────┬─────────────────────────────────────────┘
                         │  HTTP / JSON
                         ▼
┌──────────────────────────────────────────────────────────────────┐
│                     ETL Worker (cmd/worker)                      │
│                                                                  │
│  ┌─────────────┐  ┌──────────────────┐  ┌────────────────────┐  │
│  │  Scheduler  │  │  Fetcher Layer   │  │ Transformer Layer  │  │
│  │ (cron 6AM)  │─▶│  yahoo.go        │─▶│  transformer.go    │  │
│  └─────────────┘  │  (quote+holdings)│  │  (normalise,       │  │
│                   └──────────────────┘  │   aggregate)       │  │
│                                         └────────────────────┘  │
│                                                  │               │
│                                         ┌────────▼───────────┐  │
│                                         │  Loader Layer      │  │
│                                         │  (upsert / pgx)    │  │
│                                         └────────────────────┘  │
└──────────────────────────────────────────────────────────────────┘
                         │
                         ▼  PostgreSQL (Docker)
┌──────────────────────────────────────────────────────────────────┐
│                        Database Layer                            │
│                                                                  │
│  products  fund_instruments  market_snapshots  holdings          │
│  sector_exposures  country_exposures  marketcap_exposures        │
│  performance_series  refresh_jobs                                │
└──────────────────────────────────────────────────────────────────┘
                         ▲
                         │  pgxpool
┌──────────────────────────────────────────────────────────────────┐
│                  API Server (cmd/server)                         │
│                                                                  │
│  chi Router  →  Handlers  →  FactsheetService  →  DB queries    │
│  CORS  |  Logger middleware  |  Recoverer                        │
└──────────────────────────────────────────────────────────────────┘
                         ▲
                         │  HTTP/JSON
                    Frontend / Clients
```

---

## ETL Pipeline Flow (Mermaid)

```mermaid
flowchart TD
    CRON["⏰ Cron: 06:00 UTC"] --> START
    API_TRIGGER["POST /v1/admin/refresh"] --> START

    START["scheduler.RunRefresh(slug)"] --> JOB_CREATE["Create refresh_job\n(status: pending → running)"]
    JOB_CREATE --> LOAD_PROD["Load product + instruments from DB"]
    LOAD_PROD --> PARALLEL["For each instrument (parallel, max 3)"]

    PARALLEL --> FETCH_Q["FetchQuote(ticker)\nYahoo v8 API"]
    PARALLEL --> FETCH_H["FetchHoldings(ticker)\nYahoo topHoldings"]

    FETCH_Q --> XFORM_Q["transformer.QuoteToSnapshot()"]
    FETCH_H --> XFORM_H["transformer.HoldingsToModels()"]

    XFORM_Q --> UPSERT_SNAP["loader.UpsertSnapshot()"]
    XFORM_H --> UPSERT_HOLD["loader.UpsertHoldings()"]

    UPSERT_SNAP --> AGG
    UPSERT_HOLD --> AGG["Aggregate exposures\n(sector / country / cap-band)"]

    AGG --> SECT["loader.UpsertSectorExposures()"]
    AGG --> CTRY["loader.UpsertCountryExposures()"]
    AGG --> MCAP["loader.UpsertMarketCapExposures()"]

    SECT --> DONE
    CTRY --> DONE
    MCAP --> DONE["Update refresh_job\n(success / failed + record count)"]
```

---

## Database Schema (Mermaid ERD)

```mermaid
erDiagram
    products {
        uuid id PK
        text slug UK
        text name
        text category
        text currency
        date inception_date
        text benchmark
        bool is_active
    }

    fund_instruments {
        uuid id PK
        uuid product_id FK
        text ticker
        text name
        numeric weight_pct
        text data_source
    }

    market_snapshots {
        uuid id PK
        uuid fund_instrument_id FK
        date snapshot_date
        numeric price
        numeric market_cap
        numeric ytd_return_pct
        numeric aum_usd
        text source
    }

    holdings {
        uuid id PK
        uuid fund_instrument_id FK
        date as_of_date
        int rank
        text ticker
        text name
        numeric weight_pct
        text sector
        text country
    }

    sector_exposures {
        uuid id PK
        uuid product_id FK
        date as_of_date
        text sector
        numeric weight_pct
    }

    country_exposures {
        uuid id PK
        uuid product_id FK
        date as_of_date
        text country
        text region
        numeric weight_pct
    }

    marketcap_exposures {
        uuid id PK
        uuid product_id FK
        date as_of_date
        text cap_band
        numeric weight_pct
    }

    performance_series {
        uuid id PK
        uuid product_id FK
        date series_date
        numeric nav_value
        numeric benchmark_value
    }

    refresh_jobs {
        uuid id PK
        uuid product_id FK
        text status
        text job_type
        timestamptz started_at
        int records_upserted
        text error_msg
    }

    products ||--o{ fund_instruments : "has"
    products ||--o{ sector_exposures : "has"
    products ||--o{ country_exposures : "has"
    products ||--o{ marketcap_exposures : "has"
    products ||--o{ performance_series : "has"
    products ||--o{ refresh_jobs : "logs"
    fund_instruments ||--o{ market_snapshots : "has"
    fund_instruments ||--o{ holdings : "has"
```

---

## API Contract Summary

| Method | Path | Description |
|--------|------|-------------|
| GET | /v1/health | Health check |
| GET | /v1/products | List all products |
| GET | /v1/products/:slug | Product metadata |
| GET | /v1/products/:slug/factsheet | **Full compound response** |
| GET | /v1/products/:slug/instruments | ETF basket |
| GET | /v1/products/:slug/holdings | Top holdings |
| GET | /v1/products/:slug/exposure/sectors | Sector breakdown |
| GET | /v1/products/:slug/exposure/countries | Country breakdown |
| GET | /v1/products/:slug/exposure/marketcap | Cap-band breakdown |
| GET | /v1/products/:slug/performance | NAV time-series |
| POST | /v1/admin/refresh | Trigger manual ETL |
| GET | /v1/admin/jobs | ETL job history |

---

## Key Design Decisions

### Separate API server and ETL worker processes
Two binaries means the API can be scaled horizontally without running multiple
scheduler instances. The worker is a single-instance stateful process; the API
is stateless.

### Idempotent upserts everywhere
All ETL writes use `ON CONFLICT … DO UPDATE`. Running the pipeline twice for
the same date produces identical results. This makes the scheduler safe to
restart after crashes.

### Bounded parallelism in ETL (semaphore pattern)
Yahoo Finance rate-limits aggressive scrapers. We cap concurrent requests to 3
using a buffered channel semaphore. Non-fatal fetch errors (network blip on one
ticker) are logged and skipped rather than aborting the whole run.

### Compound /factsheet endpoint
The frontend needs data from 6+ tables to render one page. A single endpoint
fetches all of them and returns a unified JSON object, eliminating waterfall
round-trips. Individual sub-endpoints are still available for targeted queries.

### Source tracking and refresh history
Every row records its `source` and `fetched_at`. `refresh_jobs` gives a full
audit trail of every ETL run, including record counts and error messages.

### Abstraction layer around Yahoo Finance
`fetcher.YahooFetcher` is the only place that knows about Yahoo's API shape.
Swapping to a licensed provider (Polygon.io, Intrinio) only requires a new
implementation of the same interface pattern—nothing in the transformer or
loader changes.

---

## Limitations and Assumptions

1. **Yahoo Finance**: The unofficial API used here may return 429 (rate limit)
   or break if Yahoo changes their JSON schema. For production, use a licensed
   data vendor.

2. **Holdings enrichment**: Yahoo does not reliably return sector/country per
   holding. In this implementation the sector/country aggregations are derived
   from whatever Yahoo returns. A Morningstar or FactSet integration would
   provide richer data.

3. **Market-cap band**: The cap-band breakdown uses pre-coded heuristics per
   ETF ticker. A real implementation would pull this from the ETF provider's
   published factsheet data.

4. **Performance series**: The `performance_series` table is populated by a
   future integration (e.g. pulling historical NAV from Yahoo Finance's
   historical data endpoint). The schema and API endpoint are already in place.

5. **Authentication**: Admin endpoints have no authentication. In production,
   add JWT or API-key middleware to `/v1/admin/*`.
