package postgres

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	taskdomain "example.com/taskservice/internal/domain/task"
	infrastructurepostgres "example.com/taskservice/internal/infrastructure/postgres"
)

func TestRepositoryRecurrenceTimezoneRoundtrip(t *testing.T) {
	pool := openIntegrationPoolOrSkip(t)
	defer pool.Close()

	applyMigrationsForTests(t, pool)
	truncateTaskTables(t, pool)

	repo := New(pool)
	now := time.Now().UTC().Truncate(time.Second)
	startDate := dateOnlyTest(now)
	nextRun := startDate.AddDate(0, 0, 1)

	rule, err := repo.CreateRecurrenceRule(context.Background(), &taskdomain.RecurrenceRule{
		Title:       "Daily calls",
		Description: "Patients",
		Status:      taskdomain.StatusNew,
		Schedule: taskdomain.Recurrence{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 1,
			Timezone:   "Pacific/Kiritimati",
			StartDate:  startDate,
		},
		NextRunDate: &nextRun,
		Active:      true,
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		t.Fatalf("create recurrence rule: %v", err)
	}
	if rule.Schedule.Timezone != "Pacific/Kiritimati" {
		t.Fatalf("unexpected timezone on created rule: %q", rule.Schedule.Timezone)
	}

	dueDate := startDate
	task, err := repo.Create(context.Background(), &taskdomain.Task{
		Title:        "Daily calls",
		Description:  "Patients",
		Status:       taskdomain.StatusNew,
		DueDate:      &dueDate,
		RecurrenceID: &rule.ID,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}

	fetched, err := repo.GetByID(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("get task by id: %v", err)
	}
	if fetched.Recurrence == nil || fetched.Recurrence.Timezone != "Pacific/Kiritimati" {
		t.Fatalf("unexpected recurrence on fetched task: %#v", fetched.Recurrence)
	}

	rules, err := repo.ListDueRecurrenceRules(context.Background(), nextRun, 10)
	if err != nil {
		t.Fatalf("list due recurrence rules: %v", err)
	}
	if len(rules) != 1 || rules[0].Schedule.Timezone != "Pacific/Kiritimati" {
		t.Fatalf("unexpected listed rules: %#v", rules)
	}

	updatedNextRun := nextRun.AddDate(0, 0, 1)
	_, err = repo.UpdateRecurrenceRule(context.Background(), &taskdomain.RecurrenceRule{
		ID:          rule.ID,
		Title:       "Daily calls",
		Description: "Patients",
		Status:      taskdomain.StatusInProgress,
		Schedule: taskdomain.Recurrence{
			Type:       taskdomain.RecurrenceTypeDaily,
			EveryNDays: 1,
			Timezone:   "Asia/Tokyo",
			StartDate:  startDate,
		},
		NextRunDate: &updatedNextRun,
		Active:      true,
		UpdatedAt:   now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("update recurrence rule: %v", err)
	}

	fetched, err = repo.GetByID(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("get task by id after update: %v", err)
	}
	if fetched.Recurrence == nil || fetched.Recurrence.Timezone != "Asia/Tokyo" {
		t.Fatalf("unexpected recurrence timezone after update: %#v", fetched.Recurrence)
	}
}

func openIntegrationPoolOrSkip(t *testing.T) *pgxpool.Pool {
	t.Helper()

	dsn := integrationDSN()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := infrastructurepostgres.Open(ctx, dsn)
	if err != nil {
		t.Skipf("integration postgres is unavailable: %v", err)
	}

	return pool
}

func applyMigrationsForTests(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := infrastructurepostgres.ApplyMigrations(ctx, pool, testMigrationsDir(t)); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
}

func truncateTaskTables(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := pool.Exec(ctx, `TRUNCATE TABLE tasks, task_recurrence_dates, task_recurrences RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate task tables: %v", err)
	}
}

func testMigrationsDir(t *testing.T) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve caller path")
	}

	return filepath.Clean(filepath.Join(filepath.Dir(file), "../../../migrations"))
}

func integrationDSN() string {
	if value := os.Getenv("TEST_DATABASE_DSN"); value != "" {
		return value
	}
	if value := os.Getenv("DATABASE_DSN"); value != "" {
		return value
	}
	return "postgres://postgres:postgres@localhost:5432/taskservice?sslmode=disable"
}

func dateOnlyTest(value time.Time) time.Time {
	y, m, d := value.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
