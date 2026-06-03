package migrator

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// AppliedMigration represents a row in the schema_migrations table.
type AppliedMigration struct {
	ID           int64
	Version      string
	Name         string
	State        string // "applied" or "failed"
	AppliedAt    time.Time
	ChecksumUp   string
	ChecksumDown string
}

// Migrator orchestrates migration execution against a database.
type Migrator struct {
	db   *sql.DB
	conn *sql.Conn // dedicated connection that holds the advisory lock
}

// New creates a Migrator, acquires an advisory lock, and ensures the tracking table exists.
// Call Close() when done to release the lock.
func New(db *sql.DB) (*Migrator, error) {
	conn, err := db.Conn(context.Background())
	if err != nil {
		return nil, fmt.Errorf("creating dedicated connection: %w", err)
	}

	if err := AcquireAdvisoryLock(conn); err != nil {
		conn.Close()
		return nil, err
	}

	if err := EnsureMigrationsTable(db); err != nil {
		ReleaseAdvisoryLock(conn)
		conn.Close()
		return nil, fmt.Errorf("ensuring migrations table: %w", err)
	}

	return &Migrator{db: db, conn: conn}, nil
}

// Close releases the advisory lock and the dedicated connection.
func (m *Migrator) Close() {
	ReleaseAdvisoryLock(m.conn)
	m.conn.Close()
}

// GetApplied returns all rows from schema_migrations ordered by version ascending.
func (m *Migrator) GetApplied() ([]AppliedMigration, error) {
	rows, err := m.db.QueryContext(context.Background(),
		`SELECT id, version, name, state, applied_at, checksum_up, checksum_down
		 FROM schema_migrations ORDER BY version ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []AppliedMigration
	for rows.Next() {
		var a AppliedMigration
		if err := rows.Scan(&a.ID, &a.Version, &a.Name, &a.State, &a.AppliedAt, &a.ChecksumUp, &a.ChecksumDown); err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

// CheckDirtyState returns an error if any migration is in the "failed" state.
func (m *Migrator) CheckDirtyState() error {
	var count int
	err := m.db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM schema_migrations WHERE state = 'failed'`).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf(
			"found %d failed migration(s) — resolve dirty state before proceeding\n"+
				"  run 'migrate validate' for details",
			count,
		)
	}
	return nil
}

// CheckOutOfOrder returns an error if any pending file has a version older than the
// latest applied migration. This prevents out-of-order application.
func (m *Migrator) CheckOutOfOrder(files []MigrationFile, applied []AppliedMigration) error {
	if len(applied) == 0 {
		return nil
	}

	maxApplied := applied[len(applied)-1].Version
	appliedSet := make(map[string]bool, len(applied))
	for _, a := range applied {
		appliedSet[a.Version] = true
	}

	for _, f := range files {
		if !appliedSet[f.Version] && f.Version < maxApplied {
			return fmt.Errorf(
				"out-of-order migration detected: %s has version older than latest applied (%s)\n"+
					"  use 'migrate mark-applied %s' if it was already run manually",
				f.FullName(), maxApplied, f.Version,
			)
		}
	}
	return nil
}

// Up applies up to n pending migrations. If n <= 0, all pending migrations are applied.
// Returns the number of migrations applied.
func (m *Migrator) Up(files []MigrationFile, applied []AppliedMigration, n int) (int, error) {
	if err := m.CheckDirtyState(); err != nil {
		return 0, err
	}
	if err := m.CheckOutOfOrder(files, applied); err != nil {
		return 0, err
	}

	appliedSet := make(map[string]bool, len(applied))
	for _, a := range applied {
		appliedSet[a.Version] = true
	}

	var pending []MigrationFile
	for _, f := range files {
		if !appliedSet[f.Version] {
			pending = append(pending, f)
		}
	}

	if n > 0 && n < len(pending) {
		pending = pending[:n]
	}

	for i, f := range pending {
		fmt.Printf("[%d/%d] Applying %s ... ", i+1, len(pending), f.FullName())
		if err := m.applyOne(f); err != nil {
			fmt.Println("✗ FAILED")
			return i, err
		}
		fmt.Println("✓")
	}

	return len(pending), nil
}

func (m *Migrator) applyOne(f MigrationFile) error {
	content, err := f.UpContent()
	if err != nil {
		return fmt.Errorf("reading %s: %w", f.UpPath, err)
	}

	checksumUp, err := f.ChecksumUp()
	if err != nil {
		return err
	}
	checksumDown, err := f.ChecksumDown()
	if err != nil {
		return err
	}

	// Insert with state='failed' first — if the process dies mid-migration, dirty state
	// is detectable. We update to 'applied' only after the SQL executes successfully.
	_, err = m.db.ExecContext(context.Background(),
		`INSERT INTO schema_migrations (version, name, state, checksum_up, checksum_down)
		 VALUES (?, ?, 'failed', ?, ?)`,
		f.Version, f.Name, checksumUp, checksumDown,
	)
	if err != nil {
		return fmt.Errorf("recording migration start for %s: %w", f.FullName(), err)
	}

	if _, err := m.db.ExecContext(context.Background(), string(content)); err != nil {
		// Row remains as state='failed', signalling dirty state.
		return fmt.Errorf("executing %s: %w", f.FullName(), err)
	}

	_, err = m.db.ExecContext(context.Background(),
		`UPDATE schema_migrations SET state = 'applied', applied_at = NOW() WHERE version = ?`,
		f.Version,
	)
	if err != nil {
		return fmt.Errorf("marking %s as applied: %w", f.FullName(), err)
	}

	return nil
}

// Down rolls back n applied migrations in reverse order (default 1).
// Returns the number of migrations rolled back.
func (m *Migrator) Down(applied []AppliedMigration, files []MigrationFile, n int) (int, error) {
	if err := m.CheckDirtyState(); err != nil {
		return 0, err
	}

	if n <= 0 {
		n = 1
	}

	fileMap := make(map[string]MigrationFile, len(files))
	for _, f := range files {
		fileMap[f.Version] = f
	}

	// Collect last n applied migrations in reverse order.
	var toRollback []AppliedMigration
	for i := len(applied) - 1; i >= 0 && len(toRollback) < n; i-- {
		if applied[i].State == "applied" {
			toRollback = append(toRollback, applied[i])
		}
	}

	if len(toRollback) == 0 {
		return 0, nil
	}

	// Validate all down files exist before running any rollback.
	for _, a := range toRollback {
		f, ok := fileMap[a.Version]
		if !ok {
			return 0, fmt.Errorf("migration file not found for version %s — cannot rollback", a.Version)
		}
		if f.DownPath == "" {
			return 0, fmt.Errorf(
				"no .down.sql file for %s_%s — cannot rollback\n"+
					"  note: rollbacks are best-effort; destructive DDL may not be reversible",
				a.Version, a.Name,
			)
		}
	}

	for i, a := range toRollback {
		f := fileMap[a.Version]
		fmt.Printf("[%d/%d] Rolling back %s_%s ... ", i+1, len(toRollback), a.Version, a.Name)
		if err := m.rollbackOne(a, f); err != nil {
			fmt.Println("✗ FAILED")
			return i, err
		}
		fmt.Println("✓")
	}

	return len(toRollback), nil
}

func (m *Migrator) rollbackOne(a AppliedMigration, f MigrationFile) error {
	content, err := f.DownContent()
	if err != nil {
		return fmt.Errorf("reading %s: %w", f.DownPath, err)
	}

	if _, err := m.db.ExecContext(context.Background(), string(content)); err != nil {
		return fmt.Errorf("executing rollback for %s_%s: %w", a.Version, a.Name, err)
	}

	_, err = m.db.ExecContext(context.Background(),
		`DELETE FROM schema_migrations WHERE version = ?`, a.Version)
	return err
}

// MarkApplied records a migration as applied without executing its SQL.
// Used to baseline migrations that were already applied manually.
func (m *Migrator) MarkApplied(f MigrationFile) error {
	checksumUp, err := f.ChecksumUp()
	if err != nil {
		return err
	}
	checksumDown, err := f.ChecksumDown()
	if err != nil {
		return err
	}

	result, err := m.db.ExecContext(context.Background(),
		`INSERT IGNORE INTO schema_migrations (version, name, state, applied_at, checksum_up, checksum_down)
		 VALUES (?, ?, 'applied', NOW(), ?, ?)`,
		f.Version, f.Name, checksumUp, checksumDown,
	)
	if err != nil {
		return err
	}

	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("migration %s is already tracked in schema_migrations", f.FullName())
	}
	return nil
}
