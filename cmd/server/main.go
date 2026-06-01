// cmd/server is the HTTP API server process.
// It connects to the database and serves the REST API.
// It does NOT run the ETL pipeline – that is the worker's job.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/springstreet/prisma-backend/internal/api/handlers"
	"github.com/springstreet/prisma-backend/internal/api/middleware"
	"github.com/springstreet/prisma-backend/internal/config"
	"github.com/springstreet/prisma-backend/internal/db"
	"github.com/springstreet/prisma-backend/internal/service"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	setupLogger(cfg.LogLevel, cfg.Env)

	ctx := context.Background()
	pool := db.MustConnect(ctx, cfg.DB)
	defer pool.Close()

	// ── Services ─────────────────────────────────────────────────────────────
	factsheetSvc := service.NewFactsheetService(pool)
	pipelineSvc := service.NewPipelineService(pool, cfg.ETL)

	// ── Handlers ─────────────────────────────────────────────────────────────
	productH := handlers.NewProductHandler(factsheetSvc)
	adminH := handlers.NewAdminHandler(factsheetSvc, pipelineSvc)

	// ── Router ───────────────────────────────────────────────────────────────
	r := chi.NewRouter()

	// Global middleware
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Content-Type", "Authorization"},
		AllowCredentials: false,
	}))
	r.Use(middleware.Recoverer)
	r.Use(middleware.Logger)
	r.Use(chimw.RequestID)
	r.Use(chimw.Timeout(30 * time.Second))

	// ── Routes ───────────────────────────────────────────────────────────────
	r.Get("/v1/health", handlers.Health)

	r.Route("/v1/products", func(r chi.Router) {
		r.Get("/", productH.ListProducts)
		r.Get("/{slug}", productH.GetProduct)
		r.Get("/{slug}/factsheet", productH.GetFactsheet)
		r.Get("/{slug}/instruments", productH.GetInstruments)
		r.Get("/{slug}/holdings", productH.GetHoldings)
		r.Get("/{slug}/exposure/sectors", productH.GetSectorExposure)
		r.Get("/{slug}/exposure/countries", productH.GetCountryExposure)
		r.Get("/{slug}/exposure/marketcap", productH.GetMarketCapExposure)
		r.Get("/{slug}/performance", productH.GetPerformance)
	})

	r.Route("/v1/admin", func(r chi.Router) {
		r.Post("/refresh", adminH.TriggerRefresh)
		r.Get("/jobs", adminH.GetRefreshJobs)
	})

	// ── HTTP Server ──────────────────────────────────────────────────────────
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:      r,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Graceful shutdown on SIGINT / SIGTERM
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		log.Info().Int("port", cfg.Server.Port).Msg("API server listening")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Err(err).Msg("server failed")
		}
	}()

	<-quit
	log.Info().Msg("shutting down API server…")

	shutCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		log.Error().Err(err).Msg("server shutdown error")
	}
	log.Info().Msg("server stopped")
}

func setupLogger(level, env string) {
	if env == "development" {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	}

	lvl, err := zerolog.ParseLevel(level)
	if err != nil {
		lvl = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(lvl)
}
