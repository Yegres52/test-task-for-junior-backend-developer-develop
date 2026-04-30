package postgres

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseMigrationVersion(t *testing.T) {
	tests := []struct {
		name     string
		fileName string
		ok       bool
		version  int64
	}{
		{name: "valid", fileName: "0003_normalize_recurrence_dates.up.sql", ok: true, version: 3},
		{name: "invalid suffix", fileName: "0003_normalize_recurrence_dates.sql", ok: false},
		{name: "invalid prefix", fileName: "abc_normalize.up.sql", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			version, ok := parseMigrationVersion(tt.fileName)
			if ok != tt.ok {
				t.Fatalf("ok mismatch: got %v, want %v", ok, tt.ok)
			}
			if version != tt.version {
				t.Fatalf("version mismatch: got %d, want %d", version, tt.version)
			}
		})
	}
}

func TestListMigrationFilesSortedAndFiltered(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"0002_add_task_recurrence.up.sql",
		"0001_create_tasks.up.sql",
		"README.md",
		"0003_normalize_recurrence_dates.up.sql",
	}

	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, files[i]), []byte("-- test"), 0o644); err != nil {
			t.Fatalf("write file %s: %v", files[i], err)
		}
	}

	result, err := listMigrationFiles(dir)
	if err != nil {
		t.Fatalf("listMigrationFiles: %v", err)
	}

	if len(result) != 3 {
		t.Fatalf("expected 3 migration files, got %d", len(result))
	}

	if result[0].Version != 1 || result[1].Version != 2 || result[2].Version != 3 {
		t.Fatalf("unexpected order: %+v", result)
	}
}

func TestListMigrationFilesDuplicateVersion(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"0001_first.up.sql",
		"0001_second.up.sql",
	}
	for i := range files {
		if err := os.WriteFile(filepath.Join(dir, files[i]), []byte("-- test"), 0o644); err != nil {
			t.Fatalf("write file %s: %v", files[i], err)
		}
	}

	_, err := listMigrationFiles(dir)
	if err == nil {
		t.Fatal("expected duplicate version error")
	}
}
