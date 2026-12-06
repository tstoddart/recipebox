package db

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
	path       string
	backupsDir string
}

func Open(dbPath, backupsDir string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0755); err != nil {
		return nil, fmt.Errorf("creating db directory: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)", dbPath)
	dbConn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening sqlite database: %w", err)
	}

	dbConn.SetMaxOpenConns(10)
	dbConn.SetMaxIdleConns(5)
	dbConn.SetConnMaxLifetime(time.Hour)

	db := &DB{
		DB:         dbConn,
		path:       dbPath,
		backupsDir: backupsDir,
	}

	if err := db.initSchema(); err != nil {
		dbConn.Close()
		return nil, fmt.Errorf("initializing db schema: %w", err)
	}

	_ = os.Chmod(dbPath, 0600)
	return db, nil
}

func (db *DB) initSchema() error {
	schema := `
	CREATE TABLE IF NOT EXISTS recipes (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		description TEXT DEFAULT '',
		image_filename TEXT DEFAULT '',
		source_url TEXT DEFAULT '',
		prep_time_minutes INTEGER DEFAULT 0,
		cook_time_minutes INTEGER DEFAULT 0,
		total_time_minutes INTEGER DEFAULT 0,
		recipe_yield TEXT DEFAULT '',
		recipe_category TEXT DEFAULT '',
		recipe_cuisine TEXT DEFAULT '',
		ingredients TEXT NOT NULL DEFAULT '[]',
		instructions TEXT NOT NULL DEFAULT '[]',
		nutrition TEXT DEFAULT '{}',
		keywords TEXT DEFAULT '[]',
		notes TEXT DEFAULT '',
		rating INTEGER DEFAULT 0,
		favorite INTEGER DEFAULT 0,
		is_ai_image INTEGER DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS meal_plan (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		date TEXT NOT NULL,
		slot TEXT NOT NULL,
		recipe_id TEXT,
		custom_title TEXT,
		servings INTEGER DEFAULT 2,
		notes TEXT DEFAULT '',
		completed INTEGER DEFAULT 0,
		created_at TEXT NOT NULL,
		FOREIGN KEY (recipe_id) REFERENCES recipes(id) ON DELETE SET NULL
	);
	CREATE INDEX IF NOT EXISTS idx_meal_plan_date ON meal_plan(date);

	CREATE TABLE IF NOT EXISTS grocery_items (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		quantity REAL DEFAULT NULL,
		unit TEXT DEFAULT '',
		aisle TEXT NOT NULL DEFAULT 'Other',
		checked INTEGER DEFAULT 0,
		is_pantry_staple INTEGER DEFAULT 0,
		recipe_id TEXT,
		created_at TEXT NOT NULL,
		FOREIGN KEY (recipe_id) REFERENCES recipes(id) ON DELETE SET NULL
	);
	CREATE INDEX IF NOT EXISTS idx_grocery_checked ON grocery_items(checked);
	`

	if _, err := db.Exec(schema); err != nil {
		return err
	}

	// Migration: Ensure is_ai_image column exists
	var colCount int
	row := db.QueryRow("SELECT COUNT(*) FROM pragma_table_info('recipes') WHERE name = 'is_ai_image'")
	if err := row.Scan(&colCount); err == nil && colCount == 0 {
		_, _ = db.Exec("ALTER TABLE recipes ADD COLUMN is_ai_image INTEGER DEFAULT 0;")
	}

	// Setup FTS5 Search Index & Triggers
	ftsSchema := `
	CREATE VIRTUAL TABLE IF NOT EXISTS recipes_fts USING fts5(
		id UNINDEXED,
		name,
		description,
		ingredients,
		recipe_category,
		recipe_cuisine,
		keywords,
		tokenize = 'porter unicode61'
	);

	DROP TRIGGER IF EXISTS recipes_ai;
	CREATE TRIGGER recipes_ai AFTER INSERT ON recipes BEGIN
		INSERT INTO recipes_fts(id, name, description, ingredients, recipe_category, recipe_cuisine, keywords)
		VALUES (new.id, new.name, new.description, new.ingredients, new.recipe_category, new.recipe_cuisine, new.keywords);
	END;

	DROP TRIGGER IF EXISTS recipes_ad;
	CREATE TRIGGER recipes_ad AFTER DELETE ON recipes BEGIN
		DELETE FROM recipes_fts WHERE id = old.id;
	END;

	DROP TRIGGER IF EXISTS recipes_au;
	CREATE TRIGGER recipes_au AFTER UPDATE ON recipes BEGIN
		DELETE FROM recipes_fts WHERE id = old.id;
		INSERT INTO recipes_fts(id, name, description, ingredients, recipe_category, recipe_cuisine, keywords)
		VALUES (new.id, new.name, new.description, new.ingredients, new.recipe_category, new.recipe_cuisine, new.keywords);
	END;
	`
	if _, err := db.Exec(ftsSchema); err != nil {
		return err
	}

	return nil
}

// EnsureDailyBackup creates at most one atomic SQLite snapshot per UTC day
// (safe to call on startup and from a periodic 6-hour ticker) and prunes backups older than 7 days.
func (db *DB) EnsureDailyBackup() error {
	if db.backupsDir == "" {
		return nil
	}
	_ = os.MkdirAll(db.backupsDir, 0700)

	todayStr := time.Now().UTC().Format("20060102")
	backupPath := filepath.Join(db.backupsDir, fmt.Sprintf("mealplanner_backup_%s.db", todayStr))
	if _, err := os.Stat(backupPath); err == nil {
		return nil // Already backed up today
	}

	// Use VACUUM INTO to create an atomic snapshot
	query := fmt.Sprintf("VACUUM INTO '%s';", strings.ReplaceAll(backupPath, "'", "''"))
	if _, err := db.Exec(query); err != nil {
		return fmt.Errorf("creating vacuum backup: %w", err)
	}
	_ = os.Chmod(backupPath, 0600)
	log.Printf("[INFO] mealplanner.db: Created daily database backup at %s", backupPath)

	// Prune backups older than 7 days
	cutoff := time.Now().UTC().AddDate(0, 0, -7)
	entries, err := os.ReadDir(db.backupsDir)
	if err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "mealplanner_backup_") && strings.HasSuffix(e.Name(), ".db") {
				datePart := strings.TrimSuffix(strings.TrimPrefix(e.Name(), "mealplanner_backup_"), ".db")
				if t, err := time.Parse("20060102", datePart); err == nil && t.Before(cutoff) {
					oldPath := filepath.Join(db.backupsDir, e.Name())
					_ = os.Remove(oldPath)
					log.Printf("[INFO] mealplanner.db: Pruned old backup %s", e.Name())
				}
			}
		}
	}

	return nil
}
