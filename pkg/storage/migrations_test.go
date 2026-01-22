package storage

import (
	"path/filepath"
	"testing"
)

func TestMigration_AddRestartCount(t *testing.T) {
	// Create a temporary database
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	// Create database without restart_count column (old schema)
	db, err := NewDB(dbPath)
	if err != nil {
		t.Fatalf("Failed to create database: %v", err)
	}
	defer db.Close()

	// Verify restart_count column exists
	var count int
	err = db.conn.QueryRow(`
		SELECT COUNT(*)
		FROM pragma_table_info('dumps')
		WHERE name='restart_count'
	`).Scan(&count)
	if err != nil {
		t.Fatalf("Failed to check for restart_count column: %v", err)
	}

	if count != 1 {
		t.Errorf("Expected restart_count column to exist, but it doesn't")
	}

	// Verify migration was recorded
	var migrationCount int
	err = db.conn.QueryRow(`
		SELECT COUNT(*)
		FROM schema_migrations
		WHERE version='001_add_restart_count'
	`).Scan(&migrationCount)
	if err != nil {
		t.Fatalf("Failed to check migration status: %v", err)
	}

	if migrationCount != 1 {
		t.Errorf("Expected migration to be recorded, but it wasn't")
	}
}

func TestMigration_Idempotent(t *testing.T) {
	// Create a temporary database
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	// Create database (runs migrations)
	db1, err := NewDB(dbPath)
	if err != nil {
		t.Fatalf("Failed to create database: %v", err)
	}
	db1.Close()

	// Re-open database (should not fail on existing migrations)
	db2, err := NewDB(dbPath)
	if err != nil {
		t.Fatalf("Failed to re-open database: %v", err)
	}
	defer db2.Close()

	// Verify migration is only recorded once
	var migrationCount int
	err = db2.conn.QueryRow(`
		SELECT COUNT(*)
		FROM schema_migrations
		WHERE version='001_add_restart_count'
	`).Scan(&migrationCount)
	if err != nil {
		t.Fatalf("Failed to check migration status: %v", err)
	}

	if migrationCount != 1 {
		t.Errorf("Expected migration to be recorded exactly once, got %d", migrationCount)
	}
}

func TestMigration_OldDatabase(t *testing.T) {
	// Create a temporary database
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")

	// Manually create an old schema without restart_count
	db, err := NewDB(dbPath)
	if err != nil {
		t.Fatalf("Failed to create database: %v", err)
	}

	// Drop the restart_count column to simulate old database
	_, err = db.conn.Exec(`
		CREATE TABLE dumps_backup AS SELECT
			id, filename, namespace, pod_name, deployment_name,
			container_name, node_name, memory_percent,
			memory_usage_bytes, memory_limit_bytes, file_size,
			file_path, captured_at, uploaded_at, k8s_labels,
			annotations, git_commit, git_branch, app_version,
			total_alloc_bytes, heap_objects_count, top_allocator
		FROM dumps;
		DROP TABLE dumps;
		ALTER TABLE dumps_backup RENAME TO dumps;
	`)
	if err != nil {
		t.Fatalf("Failed to simulate old schema: %v", err)
	}

	// Remove migration record to force re-run
	_, err = db.conn.Exec(`DELETE FROM schema_migrations WHERE version='001_add_restart_count'`)
	if err != nil {
		t.Fatalf("Failed to remove migration record: %v", err)
	}

	db.Close()

	// Re-open database (should run migration)
	db2, err := NewDB(dbPath)
	if err != nil {
		t.Fatalf("Failed to re-open database: %v", err)
	}
	defer db2.Close()

	// Verify restart_count column was added
	var count int
	err = db2.conn.QueryRow(`
		SELECT COUNT(*)
		FROM pragma_table_info('dumps')
		WHERE name='restart_count'
	`).Scan(&count)
	if err != nil {
		t.Fatalf("Failed to check for restart_count column: %v", err)
	}

	if count != 1 {
		t.Errorf("Expected restart_count column to be added by migration, but it wasn't")
	}
}
