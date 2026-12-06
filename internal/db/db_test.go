package db

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDBInitializationAndFTS5(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "chef_test_*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	backupsDir := filepath.Join(tempDir, "backups")

	database, err := Open(dbPath, backupsDir)
	if err != nil {
		t.Fatalf("failed to open database: %v", err)
	}
	defer database.Close()

	// Verify tables exist
	var count int
	row := database.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('recipes', 'meal_plan', 'grocery_items', 'recipes_fts');")
	if err := row.Scan(&count); err != nil || count != 4 {
		t.Fatalf("expected 4 tables, got %d (err: %v)", count, err)
	}

	// Insert test recipe and verify FTS5 trigger fires
	insertSQL := `
	INSERT INTO recipes (id, name, description, ingredients, instructions, created_at, updated_at)
	VALUES ('test-1', 'Classic Miso Ramen', 'Warm delicious ramen noodles', '["miso", "ramen noodles"]', '["boil water", "serve"]', '2026-11-01', '2026-11-01');
	`
	if _, err := database.Exec(insertSQL); err != nil {
		t.Fatalf("failed to insert recipe: %v", err)
	}

	// Query FTS5
	var ftsCount int
	ftsRow := database.QueryRow("SELECT COUNT(*) FROM recipes_fts WHERE recipes_fts MATCH 'miso*';")
	if err := ftsRow.Scan(&ftsCount); err != nil || ftsCount != 1 {
		t.Fatalf("expected 1 match in FTS5, got %d (err: %v)", ftsCount, err)
	}

	// Test daily backup
	if err := database.EnsureDailyBackup(); err != nil {
		t.Fatalf("failed to ensure daily backup: %v", err)
	}
}
