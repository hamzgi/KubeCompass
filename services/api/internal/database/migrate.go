package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
)

// Migrate applies all embedded scripts atomically while holding a transaction lock.
// Scripts must not contain transaction control and applied scripts must not change.
func Migrate(ctx context.Context, db *sql.DB, files fs.FS) error {
	names, err := fs.Glob(files, "*.sql")
	if err != nil || len(names) == 0 {
		return errors.New("no migrations found")
	}
	sort.Strings(names)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errors.New("could not start migration transaction")
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(565991254305)`); err != nil {
		return errors.New("could not acquire migration lock")
	}
	if _, err = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS kubecompass_schema_migrations (name text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return errors.New("could not initialize migration history")
	}
	known := make(map[string]bool, len(names))
	for _, name := range names {
		known[name] = true
	}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM kubecompass_schema_migrations`)
	if err != nil {
		return errors.New("could not read migration history")
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return errors.New("could not read migration history")
		}
		if !known[name] {
			rows.Close()
			return fmt.Errorf("database has unknown migration %q", name)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return errors.New("could not read migration history")
	}
	rows.Close()
	for _, name := range names {
		script, err := fs.ReadFile(files, name)
		if err != nil || len(strings.TrimSpace(string(script))) == 0 {
			return fmt.Errorf("could not read migration %q", name)
		}
		sum := sha256.Sum256(script)
		checksum := hex.EncodeToString(sum[:])
		var old string
		err = tx.QueryRowContext(ctx, `SELECT checksum FROM kubecompass_schema_migrations WHERE name = $1`, name).Scan(&old)
		if err == nil {
			if old != checksum {
				return fmt.Errorf("migration %q has changed since it was applied", name)
			}
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return errors.New("could not read migration history")
		}
		if _, err = tx.ExecContext(ctx, string(script)); err != nil {
			return fmt.Errorf("failed applying migration %q; database may already contain tables or the migration may be invalid", name)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO kubecompass_schema_migrations(name, checksum) VALUES ($1, $2)`, name, checksum); err != nil {
			return fmt.Errorf("could not record migration %q", name)
		}
	}
	if err := tx.Commit(); err != nil {
		return errors.New("could not commit migrations")
	}
	return nil
}
