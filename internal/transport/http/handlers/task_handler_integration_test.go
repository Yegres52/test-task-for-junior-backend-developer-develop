package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	infrastructurepostgres "example.com/taskservice/internal/infrastructure/postgres"
	postgresrepo "example.com/taskservice/internal/repository/postgres"
	transporthttp "example.com/taskservice/internal/transport/http"
	swaggerdocs "example.com/taskservice/internal/transport/http/docs"
	httphandlers "example.com/taskservice/internal/transport/http/handlers"
	taskusecase "example.com/taskservice/internal/usecase/task"
)

type taskAPIResponse struct {
	ID         int64                  `json:"id"`
	Title      string                 `json:"title"`
	Status     string                 `json:"status"`
	Recurrence *taskRecurrencePayload `json:"recurrence,omitempty"`
}

type taskRecurrencePayload struct {
	Type     string `json:"type"`
	Timezone string `json:"timezone"`
}

func TestTaskHTTPCreateAndUpdateRecurrenceTimezone(t *testing.T) {
	env := newTaskHTTPTestEnv(t)
	t.Cleanup(env.close)

	createBody := map[string]any{
		"title":       "Daily calls",
		"description": "Patients",
		"status":      "new",
		"recurrence": map[string]any{
			"type":         "daily",
			"every_n_days": 1,
			"timezone":     "Asia/Tokyo",
		},
	}

	status, created := env.doJSON(t, http.MethodPost, "/api/v1/tasks", createBody)
	if status != http.StatusCreated {
		t.Fatalf("unexpected create status: got %d, want %d", status, http.StatusCreated)
	}
	if created.Recurrence == nil || created.Recurrence.Timezone != "Asia/Tokyo" {
		t.Fatalf("unexpected created recurrence: %#v", created.Recurrence)
	}

	updateBody := map[string]any{
		"title":       "Inventory",
		"description": "Warehouse",
		"status":      "in_progress",
		"recurrence": map[string]any{
			"type":         "monthly_day",
			"day_of_month": 25,
			"timezone":     "Europe/Moscow",
		},
	}

	status, updated := env.doJSON(t, http.MethodPut, fmt.Sprintf("/api/v1/tasks/%d", created.ID), updateBody)
	if status != http.StatusOK {
		t.Fatalf("unexpected update status: got %d, want %d", status, http.StatusOK)
	}
	if updated.Recurrence == nil || updated.Recurrence.Type != "monthly_day" || updated.Recurrence.Timezone != "Europe/Moscow" {
		t.Fatalf("unexpected updated recurrence: %#v", updated.Recurrence)
	}

	status, fetched := env.doJSON(t, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", created.ID), nil)
	if status != http.StatusOK {
		t.Fatalf("unexpected get status: got %d, want %d", status, http.StatusOK)
	}
	if fetched.Recurrence == nil || fetched.Recurrence.Timezone != "Europe/Moscow" {
		t.Fatalf("unexpected fetched recurrence: %#v", fetched.Recurrence)
	}
}

func TestTaskHTTPPauseResumeAndDeleteSeries(t *testing.T) {
	env := newTaskHTTPTestEnv(t)
	t.Cleanup(env.close)

	createBody := map[string]any{
		"title":       "Daily calls",
		"description": "Patients",
		"status":      "new",
		"recurrence": map[string]any{
			"type":         "daily",
			"every_n_days": 2,
			"timezone":     "UTC",
		},
	}

	status, created := env.doJSON(t, http.MethodPost, "/api/v1/tasks", createBody)
	if status != http.StatusCreated {
		t.Fatalf("unexpected create status: got %d, want %d", status, http.StatusCreated)
	}

	status, _ = env.doJSON(t, http.MethodPatch, fmt.Sprintf("/api/v1/tasks/%d/series/pause", created.ID), nil)
	if status != http.StatusNoContent {
		t.Fatalf("unexpected pause status: got %d, want %d", status, http.StatusNoContent)
	}

	status, _ = env.doJSON(t, http.MethodPatch, fmt.Sprintf("/api/v1/tasks/%d/series/resume", created.ID), nil)
	if status != http.StatusNoContent {
		t.Fatalf("unexpected resume status: got %d, want %d", status, http.StatusNoContent)
	}

	status, _ = env.doJSON(t, http.MethodDelete, fmt.Sprintf("/api/v1/tasks/%d?scope=series", created.ID), nil)
	if status != http.StatusNoContent {
		t.Fatalf("unexpected delete-series status: got %d, want %d", status, http.StatusNoContent)
	}

	status, listBody := env.doRawJSON(t, http.MethodGet, "/api/v1/tasks", nil)
	if status != http.StatusOK {
		t.Fatalf("unexpected list status: got %d, want %d", status, http.StatusOK)
	}

	var list []taskAPIResponse
	if err := json.Unmarshal(listBody, &list); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected empty tasks list after delete series, got %d", len(list))
	}
}

type taskHTTPTestEnv struct {
	pool   *pgxpool.Pool
	server *httptest.Server
}

func newTaskHTTPTestEnv(t *testing.T) *taskHTTPTestEnv {
	t.Helper()

	pool := openIntegrationPoolOrSkip(t)
	applyMigrationsForTests(t, pool)
	truncateTaskTables(t, pool)

	repo := postgresrepo.New(pool)
	usecase := taskusecase.NewService(repo)
	handler := httphandlers.NewTaskHandler(usecase)
	docs := swaggerdocs.NewHandler()
	router := transporthttp.NewRouter(handler, docs, nil)

	return &taskHTTPTestEnv{
		pool:   pool,
		server: httptest.NewServer(router),
	}
}

func (e *taskHTTPTestEnv) close() {
	e.server.Close()
	e.pool.Close()
}

func (e *taskHTTPTestEnv) doJSON(t *testing.T, method, path string, payload any) (int, taskAPIResponse) {
	t.Helper()

	status, body := e.doRawJSON(t, method, path, payload)
	if status == http.StatusNoContent {
		return status, taskAPIResponse{}
	}

	var out taskAPIResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode response body: %v, raw=%s", err, string(body))
	}

	return status, out
}

func (e *taskHTTPTestEnv) doRawJSON(t *testing.T, method, path string, payload any) (int, []byte) {
	t.Helper()

	var body bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&body).Encode(payload); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}

	req, err := http.NewRequest(method, e.server.URL+path, &body)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := e.server.Client().Do(req)
	if err != nil {
		t.Fatalf("execute request: %v", err)
	}
	defer resp.Body.Close()

	responseBody, err := ioReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}

	return resp.StatusCode, responseBody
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

	return filepath.Clean(filepath.Join(filepath.Dir(file), "../../../../migrations"))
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

func ioReadAll(r io.Reader) ([]byte, error) {
	return io.ReadAll(r)
}
