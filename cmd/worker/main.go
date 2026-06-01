// cmd/worker is the ETL pipeline process.
// It runs the daily refresh scheduler and, optionally, an immediate refresh
// on startup (useful during development).
//
// Environment flags:
//   RUN_NOW=true   - run one refresh immediately on startup, then exit
//   SLUG=...       - product slug to refresh (default: global-growth-prisma)
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"

	"github.com/springstreet/prisma-backend/internal/config"
	"github.com/springstreet/prisma-backend/internal/db"
	"github.com/springstreet/prisma-backend/internal/scheduler"
	"github.com/springstreet/prisma-backend/internal/service"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	setupLogger(cfg.LogLevel, cfg.Env)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	pool := db.MustConnect(ctx, cfg.DB)
	defer pool.Close()

	pipelineSvc := service.NewPipelineService(pool, cfg.ETL)

	slug := os.Getenv("SLUG")
	if slug == "" {
		slug = "global-growth-prisma"
	}

	// RUN_NOW=true: run one refresh immediately then exit.
	// Useful for docker run prisma_worker to test the pipeline manually.
	if os.Getenv("RUN_NOW") == "true" {
		log.Info().Str("slug", slug).Msg("RUN_NOW: starting immediate refresh")
		if err := pipelineSvc.RunRefresh(ctx, slug, "manual"); err != nil {
			log.Error().Err(err).Msg("immediate refresh failed")
			os.Exit(1)
		}
		log.Info().Msg("immediate refresh complete")
		return
	}

	// Normal mode: start the scheduler and wait for a signal.
	sched := scheduler.New(cfg.ETL.CronSchedule, pipelineSvc, slug)
	if err := sched.Start(ctx); err != nil {
		log.Fatal().Err(err).Msg("failed to start scheduler")
	}

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info().Msg("worker shutting down…")
	sched.Stop()
	log.Info().Msg("worker stopped")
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
