// Package scheduler wraps robfig/cron to schedule the daily ETL refresh.
package scheduler

import (
	"context"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/rs/zerolog/log"

	"github.com/springstreet/prisma-backend/internal/service"
)

// Scheduler wraps a cron runner and a set of product slugs to refresh.
type Scheduler struct {
	cron     *cron.Cron
	pipeline *service.PipelineService
	slugs    []string
	schedule string
}

// New creates a new Scheduler.
// schedule: standard cron expression, e.g. "0 6 * * *" = 06:00 UTC daily.
// slugs: list of product slugs to refresh on each run.
func New(schedule string, pipeline *service.PipelineService, slugs ...string) *Scheduler {
	return &Scheduler{
		cron:     cron.New(cron.WithLocation(time.UTC)),
		pipeline: pipeline,
		slugs:    slugs,
		schedule: schedule,
	}
}

// Start registers the cron job and begins the scheduler.
// It returns immediately; the cron runs in its own goroutine.
func (s *Scheduler) Start(ctx context.Context) error {
	_, err := s.cron.AddFunc(s.schedule, func() {
		log.Info().Str("schedule", s.schedule).Msg("cron: daily refresh triggered")
		for _, slug := range s.slugs {
			if err := s.pipeline.RunRefresh(ctx, slug, "scheduler"); err != nil {
				log.Error().Err(err).Str("slug", slug).Msg("cron: refresh failed")
			}
		}
	})
	if err != nil {
		return err
	}

	s.cron.Start()
	log.Info().Str("schedule", s.schedule).Strs("slugs", s.slugs).Msg("scheduler started")
	return nil
}

// Stop gracefully shuts down the scheduler.
func (s *Scheduler) Stop() {
	ctx := s.cron.Stop()
	<-ctx.Done()
	log.Info().Msg("scheduler stopped")
}
