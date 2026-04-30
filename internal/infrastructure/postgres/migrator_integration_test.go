package postgres

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestApplyMigrationsFromScratchIncludesTimezone(t *testing.T) {
	adminPool := openIntegrationPoolOrSkip(t)
	defer adminPool.Close()

	schemaName := fmt.Sprintf("it_migrations_%d", time.Now().UTC().UnixNano())
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := adminPool.Exec(ctx, fmt.Sprintf(`CREATE SCHEMA "%s"`, schemaName)); err != nil {
		t.Fatalf("create schema %s: %v", schemaName, err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, fmt.Sprintf(`DROP SCHEMA IF EXISTS "%s" CASCADE`, schemaName))
	})

	schemaPool := openPoolWithSearchPath(t, integrationDSN(), schemaName)
	defer schemaPool.Close()

	if err := ApplyMigrations(ctx, schemaPool, testMigrationsDir(t)); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}

	rows, err := schemaPool.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("select schema_migrations versions: %v", err)
	}
	defer rows.Close()

	versions := make([]int64, 0)
	for rows.Next() {
		var version int64
		if err := rows.Scan(&version); err != nil {
			t.Fatalf("scan schema_migrations version: %v", err)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate schema_migrations versions: %v", err)
	}

	expected := []int64{1, 2, 3, 4}
	if len(versions) != len(expected) {
		t.Fatalf("unexpected migrations count: got %d, want %d (%v)", len(versions), len(expected), versions)
	}
	for i := range expected {
		if versions[i] != expected[i] {
			t.Fatalf("unexpected migrations sequence: got %v, want %v", versions, expected)
		}
	}

	var isNullable string
	var columnDefault *string
	err = schemaPool.QueryRow(ctx, `
		SELECT is_nullable, column_default
		FROM information_schema.columns
		WHERE table_schema = $1
			AND table_name = 'task_recurrences'
			AND column_name = 'timezone'
	`, schemaName).Scan(&isNullable, &columnDefault)
	if err != nil {
		t.Fatalf("select timezone column metadata: %v", err)
	}

	if isNullable != "NO" {
		t.Fatalf("timezone column must be NOT NULL, got is_nullable=%s", isNullable)
	}
	if columnDefault == nil || !strings.Contains(*columnDefault, "UTC") {
		t.Fatalf("timezone column default must contain UTC, got %v", columnDefault)
	}

	var specificDatesColumns int
	err = schemaPool.QueryRow(ctx, `
		SELECT COUNT(1)
		FROM information_schema.columns
		WHERE table_schema = $1
			AND table_name = 'task_recurrences'
			AND column_name = 'specific_dates'
	`, schemaName).Scan(&specificDatesColumns)
	if err != nil {
		t.Fatalf("check specific_dates column: %v", err)
	}
	if specificDatesColumns != 0 {
		t.Fatalf("specific_dates column must be removed, got count=%d", specificDatesColumns)
	}
}

func openIntegrationPoolOrSkip(t *testing.T) *pgxpool.Pool {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := Open(ctx, integrationDSN())
	if err != nil {
		t.Skipf("integration postgres is unavailable: %v", err)
	}

	return pool
}

func openPoolWithSearchPath(t *testing.T, dsn, searchPath string) *pgxpool.Pool {
	t.Helper()

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = searchPath

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("open pool with search_path=%s: %v", searchPath, err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		t.Fatalf("ping pool with search_path=%s: %v", searchPath, err)
	}

	return pool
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
