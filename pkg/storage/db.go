// Package storage provides SQLite-backed persistence for heap dump metadata.
// It handles database initialization, schema migrations, and CRUD operations for dumps.
package storage

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// DB wraps a SQLite database connection
type DB struct {
	conn *sql.DB
	path string
}

// NewDB creates a new database connection and initializes the schema
func NewDB(dbPath string) (*DB, error) {
	// Ensure the directory exists
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("creating db directory: %w", err)
	}

	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}

	// Enable foreign keys
	if _, err := conn.Exec("PRAGMA foreign_keys = ON"); err != nil {
		conn.Close()
		return nil, fmt.Errorf("enabling foreign keys: %w", err)
	}

	// Set pragmas for better performance
	pragmas := []string{
		"PRAGMA journal_mode = WAL",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA cache_size = -64000", // 64MB cache
		"PRAGMA busy_timeout = 5000",
	}
	for _, pragma := range pragmas {
		if _, err := conn.Exec(pragma); err != nil {
			conn.Close()
			return nil, fmt.Errorf("setting pragma: %w", err)
		}
	}

	db := &DB{
		conn: conn,
		path: dbPath,
	}

	// Initialize schema
	if err := db.initSchema(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("initializing schema: %w", err)
	}

	// Run migrations
	if err := db.runMigrations(); err != nil {
		conn.Close()
		return nil, fmt.Errorf("running migrations: %w", err)
	}

	return db, nil
}

// Close closes the database connection
func (db *DB) Close() error {
	return db.conn.Close()
}

// initSchema creates the database schema if it doesn't exist
func (db *DB) initSchema() error {
	schema := `
	CREATE TABLE IF NOT EXISTS dumps (
		id TEXT PRIMARY KEY,
		filename TEXT NOT NULL,
		namespace TEXT NOT NULL,
		pod_name TEXT NOT NULL,
		deployment_name TEXT,
		container_name TEXT,
		node_name TEXT,
		restart_count INTEGER,
		memory_percent REAL NOT NULL,
		memory_usage_bytes INTEGER,
		memory_limit_bytes INTEGER,
		file_size INTEGER NOT NULL,
		file_path TEXT NOT NULL,
		captured_at TIMESTAMP NOT NULL,
		uploaded_at TIMESTAMP NOT NULL,

		k8s_labels TEXT,
		annotations TEXT,
		git_commit TEXT,
		git_branch TEXT,
		app_version TEXT,

		total_alloc_bytes INTEGER,
		heap_objects_count INTEGER,
		top_allocator TEXT
	);

	CREATE INDEX IF NOT EXISTS idx_namespace ON dumps(namespace);
	CREATE INDEX IF NOT EXISTS idx_pod_name ON dumps(pod_name);
	CREATE INDEX IF NOT EXISTS idx_deployment ON dumps(deployment_name);
	CREATE INDEX IF NOT EXISTS idx_captured_at ON dumps(captured_at);
	CREATE INDEX IF NOT EXISTS idx_memory_percent ON dumps(memory_percent);

	CREATE TABLE IF NOT EXISTS tags (
		dump_id TEXT NOT NULL,
		tag TEXT NOT NULL,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		PRIMARY KEY (dump_id, tag),
		FOREIGN KEY (dump_id) REFERENCES dumps(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS annotations (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		dump_id TEXT NOT NULL,
		user TEXT,
		comment TEXT NOT NULL,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (dump_id) REFERENCES dumps(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS retention_policies (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		rule_name TEXT NOT NULL,
		namespace_pattern TEXT,
		deployment_pattern TEXT,
		retention_days INTEGER NOT NULL,
		max_dumps_per_pod INTEGER,
		enabled BOOLEAN DEFAULT TRUE
	);
	`

	if _, err := db.conn.Exec(schema); err != nil {
		return fmt.Errorf("creating schema: %w", err)
	}

	// Create migrations table
	migrationTable := `
	CREATE TABLE IF NOT EXISTS schema_migrations (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version TEXT NOT NULL UNIQUE,
		applied_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);
	`
	if _, err := db.conn.Exec(migrationTable); err != nil {
		return fmt.Errorf("creating migrations table: %w", err)
	}

	return nil
}

// runMigrations applies database migrations
func (db *DB) runMigrations() error {
	migrations := []migration{
		{
			version: "001_add_restart_count",
			up: func(tx *sql.Tx) error {
				// Check if column already exists
				var count int
				err := tx.QueryRow(`
					SELECT COUNT(*)
					FROM pragma_table_info('dumps')
					WHERE name='restart_count'
				`).Scan(&count)
				if err != nil {
					return err
				}

				// Add column if it doesn't exist
				if count == 0 {
					_, err := tx.Exec(`ALTER TABLE dumps ADD COLUMN restart_count INTEGER`)
					return err
				}
				return nil
			},
		},
		{
			version: "002_add_prune_config",
			up: func(tx *sql.Tx) error {
				// Check if table already exists
				var count int
				err := tx.QueryRow(`
					SELECT COUNT(*)
					FROM sqlite_master
					WHERE type='table' AND name='prune_config'
				`).Scan(&count)
				if err != nil {
					return err
				}

				if count > 0 {
					return nil // Table already exists
				}

				// Create prune_config table
				_, err = tx.Exec(`
					CREATE TABLE prune_config (
						id INTEGER PRIMARY KEY CHECK (id = 1),
						enabled BOOLEAN NOT NULL DEFAULT 0,
						interval_minutes INTEGER NOT NULL DEFAULT 60,
						keep_before_restart INTEGER NOT NULL DEFAULT 3,
						prune_current_restart BOOLEAN NOT NULL DEFAULT 1,
						prune_nonexistent_pods BOOLEAN NOT NULL DEFAULT 0,
						max_age_days INTEGER,
						max_total_size_mb INTEGER,
						namespace_filter TEXT,
						pod_filter TEXT,
						min_dumps_per_pod INTEGER NOT NULL DEFAULT 1,
						dry_run BOOLEAN NOT NULL DEFAULT 0,
						last_run_at TIMESTAMP,
						last_deleted_count INTEGER NOT NULL DEFAULT 0,
						last_deleted_bytes INTEGER NOT NULL DEFAULT 0,
						last_error TEXT,
						retention_strategy TEXT NOT NULL DEFAULT 'hybrid',
						max_deletes_per_run INTEGER,
						created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
						updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
					)
				`)
				if err != nil {
					return err
				}

				// Insert default configuration
				_, err = tx.Exec(`
					INSERT INTO prune_config (id) VALUES (1)
				`)
				return err
			},
		},
		{
			version: "003_add_cleanup_config",
			up: func(tx *sql.Tx) error {
				// Check if table already exists
				var count int
				err := tx.QueryRow(`
					SELECT COUNT(*)
					FROM sqlite_master
					WHERE type='table' AND name='cleanup_config'
				`).Scan(&count)
				if err != nil {
					return err
				}

				if count > 0 {
					return nil // Table already exists
				}

				// Create cleanup_config table for nonexistent pod cleanup
				_, err = tx.Exec(`
					CREATE TABLE cleanup_config (
						id INTEGER PRIMARY KEY CHECK (id = 1),
						enabled BOOLEAN NOT NULL DEFAULT 0,
						interval_minutes INTEGER NOT NULL DEFAULT 1440,
						namespace_filter TEXT,
						pod_filter TEXT,
						dry_run BOOLEAN NOT NULL DEFAULT 0,
						last_run_at TIMESTAMP,
						last_deleted_count INTEGER NOT NULL DEFAULT 0,
						last_deleted_bytes INTEGER NOT NULL DEFAULT 0,
						last_error TEXT,
						created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
						updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
					)
				`)
				if err != nil {
					return err
				}

				// Insert default configuration
				_, err = tx.Exec(`
					INSERT INTO cleanup_config (id) VALUES (1)
				`)
				return err
			},
		},
		{
			version: "004_add_cleanup_min_age",
			up: func(tx *sql.Tx) error {
				// Check if column already exists
				var count int
				err := tx.QueryRow(`
					SELECT COUNT(*)
					FROM pragma_table_info('cleanup_config')
					WHERE name='min_age_hours'
				`).Scan(&count)
				if err != nil {
					return err
				}

				if count == 0 {
					_, err := tx.Exec(`ALTER TABLE cleanup_config ADD COLUMN min_age_hours INTEGER`)
					return err
				}
				return nil
			},
		},
		{
			version: "005_add_rapid_growth",
			up: func(tx *sql.Tx) error {
				// Check if rapid_growth column already exists
				var count int
				err := tx.QueryRow(`
					SELECT COUNT(*)
					FROM pragma_table_info('dumps')
					WHERE name='rapid_growth'
				`).Scan(&count)
				if err != nil {
					return err
				}

				if count == 0 {
					if _, err := tx.Exec(`ALTER TABLE dumps ADD COLUMN rapid_growth BOOLEAN NOT NULL DEFAULT 0`); err != nil {
						return err
					}
				}

				// Check if growth_rate column already exists
				err = tx.QueryRow(`
					SELECT COUNT(*)
					FROM pragma_table_info('dumps')
					WHERE name='growth_rate'
				`).Scan(&count)
				if err != nil {
					return err
				}

				if count == 0 {
					if _, err := tx.Exec(`ALTER TABLE dumps ADD COLUMN growth_rate REAL`); err != nil {
						return err
					}
				}

				return nil
			},
		},
	}

	for _, m := range migrations {
		if err := db.applyMigration(m); err != nil {
			return fmt.Errorf("applying migration %s: %w", m.version, err)
		}
	}

	return nil
}

// migration represents a database schema migration
type migration struct {
	version string
	up      func(*sql.Tx) error
}

// applyMigration applies a single migration if it hasn't been applied yet
func (db *DB) applyMigration(m migration) error {
	// Check if migration has already been applied
	var count int
	err := db.conn.QueryRow(
		"SELECT COUNT(*) FROM schema_migrations WHERE version = ?",
		m.version,
	).Scan(&count)
	if err != nil {
		return fmt.Errorf("checking migration status: %w", err)
	}

	if count > 0 {
		// Migration already applied
		return nil
	}

	// Apply migration in a transaction
	tx, err := db.conn.Begin()
	if err != nil {
		return fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Run migration
	if err := m.up(tx); err != nil {
		return fmt.Errorf("running migration: %w", err)
	}

	// Record migration as applied
	_, err = tx.Exec(
		"INSERT INTO schema_migrations (version) VALUES (?)",
		m.version,
	)
	if err != nil {
		return fmt.Errorf("recording migration: %w", err)
	}

	// Commit transaction
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing migration: %w", err)
	}

	fmt.Printf("Applied migration: %s\n", m.version)
	return nil
}

// Conn returns the underlying sql.DB connection for custom queries
func (db *DB) Conn() *sql.DB {
	return db.conn
}
