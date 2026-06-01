package handlers

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog/log"

	"github.com/springstreet/prisma-backend/internal/service"
)

// ProductHandler handles product-level API endpoints.
type ProductHandler struct {
	svc *service.FactsheetService
}

// NewProductHandler creates a ProductHandler.
func NewProductHandler(svc *service.FactsheetService) *ProductHandler {
	return &ProductHandler{svc: svc}
}

// ListProducts godoc
// GET /v1/products
// Returns all active Prisma products.
func (h *ProductHandler) ListProducts(w http.ResponseWriter, r *http.Request) {
	products, err := h.svc.ListProducts(r.Context())
	if err != nil {
		log.Error().Err(err).Msg("list products")
		writeError(w, http.StatusInternalServerError, "could not retrieve products")
		return
	}
	writeJSON(w, http.StatusOK, products)
}

// GetProduct godoc
// GET /v1/products/{slug}
// Returns a single product by slug.
func (h *ProductHandler) GetProduct(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	product, err := h.svc.GetProduct(r.Context(), slug)
	if err != nil {
		log.Warn().Err(err).Str("slug", slug).Msg("product not found")
		writeError(w, http.StatusNotFound, "product not found")
		return
	}
	writeJSON(w, http.StatusOK, product)
}

// GetFactsheet godoc
// GET /v1/products/{slug}/factsheet
// Returns the full compound factsheet for a product – this is the primary
// endpoint for rendering the factsheet page. It fetches all sub-entities in
// parallel and bundles them into a single response to minimise round-trips.
func (h *ProductHandler) GetFactsheet(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	ctx := r.Context()

	product, err := h.svc.GetProduct(ctx, slug)
	if err != nil {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	instruments, _ := h.svc.GetInstruments(ctx, product.ID)
	snapshots, _ := h.svc.GetLatestSnapshots(ctx, product.ID)

	limitStr := r.URL.Query().Get("holdings_limit")
	holdingsLimit := 10
	if limitStr != "" {
		if n, err := strconv.Atoi(limitStr); err == nil && n > 0 && n <= 50 {
			holdingsLimit = n
		}
	}

	holdings, _ := h.svc.GetHoldings(ctx, product.ID, holdingsLimit)
	sectorExp, _ := h.svc.GetSectorExposures(ctx, product.ID)
	countryExp, _ := h.svc.GetCountryExposures(ctx, product.ID)
	capExp, _ := h.svc.GetMarketCapExposures(ctx, product.ID)

	resp := FactsheetResponse{
		Product:           product,
		Instruments:       instruments,
		LatestSnapshots:   snapshots,
		TopHoldings:       holdings,
		SectorExposure:    sectorExp,
		CountryExposure:   countryExp,
		MarketCapExposure: capExp,
	}

	writeJSON(w, http.StatusOK, resp)
}

// GetInstruments godoc
// GET /v1/products/{slug}/instruments
func (h *ProductHandler) GetInstruments(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	product, err := h.svc.GetProduct(r.Context(), slug)
	if err != nil {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	instruments, err := h.svc.GetInstruments(r.Context(), product.ID)
	if err != nil {
		log.Error().Err(err).Msg("get instruments")
		writeError(w, http.StatusInternalServerError, "could not retrieve instruments")
		return
	}
	writeJSON(w, http.StatusOK, instruments)
}

// GetHoldings godoc
// GET /v1/products/{slug}/holdings?limit=10
func (h *ProductHandler) GetHoldings(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	product, err := h.svc.GetProduct(r.Context(), slug)
	if err != nil {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	limit := 10
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}

	holdings, err := h.svc.GetHoldings(r.Context(), product.ID, limit)
	if err != nil {
		log.Error().Err(err).Msg("get holdings")
		writeError(w, http.StatusInternalServerError, "could not retrieve holdings")
		return
	}
	writeJSON(w, http.StatusOK, holdings)
}

// GetSectorExposure godoc
// GET /v1/products/{slug}/exposure/sectors
func (h *ProductHandler) GetSectorExposure(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	product, err := h.svc.GetProduct(r.Context(), slug)
	if err != nil {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	exp, err := h.svc.GetSectorExposures(r.Context(), product.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not retrieve sector exposure")
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// GetCountryExposure godoc
// GET /v1/products/{slug}/exposure/countries
func (h *ProductHandler) GetCountryExposure(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	product, err := h.svc.GetProduct(r.Context(), slug)
	if err != nil {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	exp, err := h.svc.GetCountryExposures(r.Context(), product.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not retrieve country exposure")
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// GetMarketCapExposure godoc
// GET /v1/products/{slug}/exposure/marketcap
func (h *ProductHandler) GetMarketCapExposure(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	product, err := h.svc.GetProduct(r.Context(), slug)
	if err != nil {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	exp, err := h.svc.GetMarketCapExposures(r.Context(), product.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not retrieve market-cap exposure")
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// GetPerformance godoc
// GET /v1/products/{slug}/performance?from=2024-01-01&to=2025-01-01
func (h *ProductHandler) GetPerformance(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	product, err := h.svc.GetProduct(r.Context(), slug)
	if err != nil {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	// Parse optional date filters
	from, _ := parseDateParam(r, "from")
	to, _ := parseDateParam(r, "to")

	series, err := h.svc.GetPerformanceSeries(r.Context(), product.ID, from, to)
	if err != nil {
		log.Error().Err(err).Msg("get performance series")
		writeError(w, http.StatusInternalServerError, "could not retrieve performance data")
		return
	}
	writeJSON(w, http.StatusOK, series)
}
