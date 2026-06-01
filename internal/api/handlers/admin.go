package handlers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"

	"github.com/springstreet/prisma-backend/internal/service"
)

// AdminHandler handles admin/operational endpoints.
type AdminHandler struct {
	factsheet *service.FactsheetService
	pipeline  *service.PipelineService
}

// NewAdminHandler creates an AdminHandler.
func NewAdminHandler(fs *service.FactsheetService, ps *service.PipelineService) *AdminHandler {
	return &AdminHandler{factsheet: fs, pipeline: ps}
}

// TriggerRefresh godoc
// POST /v1/admin/refresh
// Body: { "slug": "global-growth-prisma" }
// Triggers an on-demand ETL refresh for a product. This runs asynchronously.
func (h *AdminHandler) TriggerRefresh(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Slug string `json:"slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Slug == "" {
		writeError(w, http.StatusBadRequest, "request body must contain a valid 'slug' field")
		return
	}

	// Launch in background; the endpoint returns immediately.
	go func() {
		ctx := r.Context()
		if err := h.pipeline.RunRefresh(ctx, body.Slug, "api"); err != nil {
			log.Error().Err(err).Str("slug", body.Slug).Msg("manual refresh failed")
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]string{
		"message": "refresh triggered",
		"slug":    body.Slug,
	})
}

// GetRefreshJobs godoc
// GET /v1/admin/jobs?limit=20
// Returns the most recent refresh job records.
func (h *AdminHandler) GetRefreshJobs(w http.ResponseWriter, r *http.Request) {
	limit := 20
	jobs, err := h.factsheet.GetRefreshJobs(r.Context(), limit)
	if err != nil {
		log.Error().Err(err).Msg("get refresh jobs")
		writeError(w, http.StatusInternalServerError, "could not retrieve jobs")
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}

// Health godoc
// GET /v1/health
// Returns service health. Used by Docker healthchecks and load balancers.
func Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":    "ok",
		"timestamp": time.Now().UTC(),
	})
}

// ─── Shared helpers ───────────────────────────────────────────────────────────

func parseDateParam(r *http.Request, key string) (time.Time, error) {
	s := r.URL.Query().Get(key)
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse("2006-01-02", s)
}
