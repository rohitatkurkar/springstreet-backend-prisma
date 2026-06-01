// Package handlers contains the HTTP handler functions for the REST API.
// All handlers follow the same pattern:
//  1. Parse path/query params
//  2. Call service
//  3. Write JSON response via writeJSON / writeError
package handlers

import (
	"encoding/json"
	"net/http"
	"time"
)

// ─── Envelope types (used as API response wrappers) ───────────────────────────

// Response is the standard API envelope.
type Response struct {
	Data      interface{} `json:"data"`
	Meta      *Meta       `json:"meta,omitempty"`
	Error     string      `json:"error,omitempty"`
}

// Meta holds pagination / staleness metadata.
type Meta struct {
	Total       int        `json:"total,omitempty"`
	LastUpdated *time.Time `json:"last_updated,omitempty"`
	Source      string     `json:"source,omitempty"`
}

// FactsheetResponse is the compound response for GET /products/:slug/factsheet.
// It bundles all data a frontend needs to render the full factsheet page.
type FactsheetResponse struct {
	Product          interface{} `json:"product"`
	Instruments      interface{} `json:"instruments"`
	LatestSnapshots  interface{} `json:"latest_snapshots"`
	TopHoldings      interface{} `json:"top_holdings"`
	SectorExposure   interface{} `json:"sector_exposure"`
	CountryExposure  interface{} `json:"country_exposure"`
	MarketCapExposure interface{} `json:"market_cap_exposure"`
	LastRefreshed    *time.Time  `json:"last_refreshed,omitempty"`
}

// ─── JSON helpers ─────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(Response{Data: data})
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(Response{Error: msg})
}
