package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	infrastructurepostgres "example.com/taskservice/internal/infrastructure/postgres"
	postgresrepo "example.com/taskservice/internal/repository/postgres"
	transporthttp "example.com/taskservice/internal/transport/http"
	swaggerdocs "example.com/taskservice/internal/transport/http/docs"
	httphandlers "example.com/taskservice/internal/transport/http/handlers"
	"example.com/taskservice/internal/usecase/task"
)

const recurrenceGenerationLockKey int64 = 935414

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	cfg := loadConfig()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := infrastructurepostgres.Open(ctx, cfg.DatabaseDSN)
	if err != nil {
		logger.Error("open postgres", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := infrastructurepostgres.ApplyMigrations(ctx, pool, cfg.MigrationsDir); err != nil {
		logger.Error("apply migrations", "error", err)
		os.Exit(1)
	}

	taskRepo := postgresrepo.New(pool)
	taskUsecase := task.NewService(taskRepo)
	taskHandler := httphandlers.NewTaskHandler(taskUsecase)
	recurrenceObserver := newRecurrenceGenerationObserver(func() time.Time { return time.Now().UTC() })
	recurrenceHealthHandler := httphandlers.NewRecurrenceHealthHandler(recurrenceObserver)
	docsHandler := swaggerdocs.NewHandler()
	router := transporthttp.NewRouter(taskHandler, docsHandler, recurrenceHealthHandler)

	go func() {
		runGeneration := func() {
			startedAt := time.Now().UTC()
			recurrenceObserver.markStart(startedAt)

			var generationStats task.GenerationStats
			locked, err := infrastructurepostgres.TryWithAdvisoryLock(
				ctx,
				pool,
				recurrenceGenerationLockKey,
				func(runCtx context.Context) error {
					stats, err := taskUsecase.GenerateRecurringTasksWithStats(runCtx)
					if err != nil {
						return err
					}
					generationStats = stats
					return nil
				},
			)
			if err != nil {
				recurrenceObserver.markError(startedAt, err)
				logger.Error("generate recurring tasks", "error", err)
				return
			}
			if !locked {
				recurrenceObserver.markLockSkipped(startedAt)
				return
			}

			recurrenceObserver.markSuccess(startedAt, generationStats.ProcessedSeries)
		}

		runGeneration()
		ticker := time.NewTicker(cfg.RecurrenceGenerationInterval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runGeneration()
			}
		}
	}()

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()

		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error("shutdown http server", "error", err)
		}
	}()

	logger.Info("http server started", "addr", cfg.HTTPAddr)

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("listen and serve", "error", err)
		os.Exit(1)
	}
}

type config struct {
	HTTPAddr                     string
	DatabaseDSN                  string
	MigrationsDir                string
	RecurrenceGenerationInterval time.Duration
}

func loadConfig() config {
	recurrenceGenerationInterval := parseDurationOrPanic(
		"RECURRENCE_GENERATION_INTERVAL",
		envOrDefault("RECURRENCE_GENERATION_INTERVAL", "1h"),
	)

	cfg := config{
		HTTPAddr:                     envOrDefault("HTTP_ADDR", ":8080"),
		DatabaseDSN:                  envOrDefault("DATABASE_DSN", "postgres://postgres:postgres@localhost:5432/taskservice?sslmode=disable"),
		MigrationsDir:                envOrDefault("MIGRATIONS_DIR", "migrations"),
		RecurrenceGenerationInterval: recurrenceGenerationInterval,
	}

	if cfg.DatabaseDSN == "" {
		panic(fmt.Errorf("DATABASE_DSN is required"))
	}

	return cfg
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}

	return fallback
}

func parseDurationOrPanic(name, raw string) time.Duration {
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		panic(fmt.Errorf("%s must be a positive duration, got %q", name, raw))
	}
	return value
}
