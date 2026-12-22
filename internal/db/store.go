// Package db is the SQLite store: one connection, the schema, transactions, entities and sync.
package db

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	// Registers the "sqlite" driver. Pure Go, which allows Windows to build with CGO_ENABLED=0.
	_ "modernc.org/sqlite"

	"schemo/internal/platform"

	"schemo/internal/domain"
)

// sidecarSuffixes contains temporary WAL and SHM file suffixes created alongside SQLite DB.
var sidecarSuffixes = []string{"", "-wal", "-shm"}

// vacuumPages is how many pages one incremental vacuum frees, keeping it to the tail just emptied.
const vacuumPages = 256

// vacuum is that trim as the statement that runs. It is built once because the count is a SQL
// literal rather than a bound parameter, and PRAGMA takes no parameters at all.
var vacuum = fmt.Sprintf("PRAGMA incremental_vacuum(%d)", vacuumPages)

// Store provides access to the SQLite database.
type Store struct {
	db   *sql.DB
	path string
	dsn  string
	// wake notifies external components about workspace data changes for instant sync trigger.
	wake func(workspaceID string)
	// notify announces committed entity changes; see SetNotify.
	notify func(domain.Changed)
}

// SetWake sets the workspace change notification callback.
func (s *Store) SetWake(wake func(workspaceID string)) { s.wake = wake }

// SetNotify receives, after each commit, the kinds of entity changed and their workspace, whoever
// made the change.
func (s *Store) SetNotify(notify func(domain.Changed)) { s.notify = notify }

// versionUnagreed represents the initial sync version for newly created local rows.
const versionUnagreed = 0

// NewStore initializes a new Store with database configuration pragmas.
func NewStore(dataDir platform.DataDir) (*Store, error) {
	path := dataDir.DatabasePath()

	// Configure SQLite pragmas via DSN to ensure settings persist across connection pool resets.
	location := url.URL{Path: filepath.ToSlash(path)}
	dsn := "file:" + location.EscapedPath() + "?" + strings.Join([]string{
		"_pragma=journal_mode(WAL)",
		"_pragma=foreign_keys(1)",
		"_pragma=busy_timeout(5000)",
		"_pragma=synchronous(NORMAL)",
		"_pragma=auto_vacuum(INCREMENTAL)",
	}, "&")

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}

	// Restrict to a single connection to eliminate SQLITE_BUSY concurrency conflicts.
	db.SetMaxOpenConns(1)
	return &Store{db: db, path: path, dsn: dsn}, nil
}

// Open verifies connection health and secures database file permissions.
func (s *Store) Open(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("connecting to %s: %w", s.path, err)
	}
	s.restrictPermissions()
	return nil
}

//go:embed schema.sql
var schema string

const schemaVersion = 8

// ErrNewerSchema is a database written by a newer build. It is left alone: moving it aside would
// hide everything in it that has not reached the server, and that build reads it again.
var ErrNewerSchema = errors.New("the database was saved by a newer version of the application")

// Migrate creates the schema in a fresh database and brings one of a recent version up to date. It
// reports the path an incompatible database was moved to, if it had to move one.
func (s *Store) Migrate(ctx context.Context) (string, error) {
	var version, tables int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return "", fmt.Errorf("reading the schema version: %w", err)
	}
	if version == schemaVersion {
		return "", nil
	}
	if version > schemaVersion {
		return "", fmt.Errorf("%w (schema %d, this build reads up to %d): update it to open this data",
			ErrNewerSchema, version, schemaVersion)
	}
	if version >= 2 && version < schemaVersion {
		return "", s.upgrade(ctx, version)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type = 'table'`).
		Scan(&tables); err != nil {
		return "", fmt.Errorf("reading the schema: %w", err)
	}
	moved := ""
	if tables > 0 {
		var err error
		if moved, err = s.moveAside(ctx); err != nil {
			return "", err
		}
	}
	err := s.toCurrent(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, schema)
		return err
	})
	if err != nil {
		return moved, fmt.Errorf("creating the schema: %w", err)
	}
	return moved, nil
}

// upgrades[v] brings a database of version v to the next one.
var upgrades = map[int]func(context.Context, *sql.Tx) error{
	2: execUpgrade(`ALTER TABLE records ADD COLUMN protocol_json TEXT NOT NULL DEFAULT '{}'`),
	3: execUpgrade(`ALTER TABLE records ADD COLUMN sender_id TEXT NOT NULL DEFAULT ''`),
	4: func(ctx context.Context, tx *sql.Tx) error {
		if err := rebuild(ctx, tx, "record_bodies"); err != nil {
			return err
		}
		return markBinaryBodies(ctx, tx)
	},
	5: execUpgrade(`ALTER TABLE publications ADD COLUMN noted_hash TEXT NOT NULL DEFAULT ''`),
	// The pause was a state of every workspace before it became one setting.
	6: execUpgrade(`
	INSERT INTO settings (key, value, updated_at)
	SELECT 'sync.paused', '1', 0
	WHERE EXISTS (SELECT 1 FROM workspace_sync WHERE state = 'paused');
	ALTER TABLE workspace_sync DROP COLUMN state;
	ALTER TABLE workspace_sync DROP COLUMN error;
	ALTER TABLE workspace_sync DROP COLUMN attempts`),
	7: execUpgrade(`
	ALTER TABLE workspaces ADD COLUMN shelved INTEGER NOT NULL DEFAULT 0 CHECK (shelved IN (0, 1));
	DROP INDEX workspaces_remote_account;
	DROP INDEX workspaces_remote_id_uq;
	CREATE UNIQUE INDEX workspaces_remote_uq
	    ON workspaces(remote_account, remote_workspace_id)
	    WHERE remote_workspace_id <> '';
	UPDATE settings
	SET key = 'sync.historyCleared:' || w.remote_account || '/' || w.remote_workspace_id
	FROM workspaces w
	WHERE w.remote_workspace_id <> '' AND settings.key = 'sync.historyCleared:' || w.remote_workspace_id`),
}

func (s *Store) upgrade(ctx context.Context, version int) error {
	err := s.toCurrent(ctx, func(tx *sql.Tx) error {
		for ; version < schemaVersion; version++ {
			if err := upgrades[version](ctx, tx); err != nil {
				return fmt.Errorf("from version %d: %w", version, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("upgrading the schema: %w", err)
	}
	return nil
}

// toCurrent runs a change of the schema and stamps the current version in the same transaction.
func (s *Store) toCurrent(ctx context.Context, change func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := change(tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

func execUpgrade(statement string) func(context.Context, *sql.Tx) error {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, statement)
		return err
	}
}

// rebuild recreates a table as schema.sql defines it, keeping the columns both versions have.
func rebuild(ctx context.Context, tx *sql.Tx, table string) error {
	at := strings.Index(schema, "CREATE TABLE "+table+" (")
	if at < 0 {
		return fmt.Errorf("schema.sql has no table %s", table)
	}
	create := schema[at : at+strings.Index(schema[at:], ";")]
	if _, err := tx.ExecContext(ctx, `ALTER TABLE `+table+` RENAME TO old_`+table+`; `+create); err != nil {
		return err
	}
	columns, err := queryAll(ctx, tx, scanString, `
	SELECT name
	FROM pragma_table_info(?)
	WHERE name IN (SELECT name FROM pragma_table_info(?))`, table, "old_"+table)
	if err != nil {
		return err
	}
	kept := strings.Join(columns, ", ")
	_, err = tx.ExecContext(ctx, `
	INSERT INTO `+table+` (`+kept+`)
	SELECT `+kept+` FROM old_`+table+`;
	DROP TABLE old_`+table)
	return err
}

func markBinaryBodies(ctx context.Context, tx *sql.Tx) error {
	type body struct {
		id, size int64
		sample   []byte
	}
	bodies, err := queryAll(ctx, tx, func(row rowScanner) (body, error) {
		var b body
		return b, row.Scan(&b.id, &b.size, &b.sample)
	}, `SELECT rowid, size, substr(content, 1, ?) FROM record_bodies`, domain.BodySniffBytes)
	if err != nil {
		return err
	}
	for _, b := range bodies {
		if !domain.BinarySample(string(b.sample), b.size) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE record_bodies SET is_binary = 1 WHERE rowid = ?`, b.id); err != nil {
			return err
		}
	}
	return nil
}

// moveAside renames a database of another schema next to itself and reopens an empty one.
func (s *Store) moveAside(ctx context.Context) (string, error) {
	if err := s.db.Close(); err != nil {
		return "", fmt.Errorf("closing the old database: %w", err)
	}
	backup := fmt.Sprintf("%s.old-%d", s.path, time.Now().Unix())
	for _, suffix := range sidecarSuffixes {
		if err := os.Rename(s.path+suffix, backup+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("moving the old database aside: %w", err)
		}
	}
	db, err := sql.Open("sqlite", s.dsn)
	if err != nil {
		return "", fmt.Errorf("reopening %s: %w", s.path, err)
	}
	db.SetMaxOpenConns(1)
	s.db = db
	return backup, s.Open(ctx)
}

// Close closes the underlying database connection pool.
func (s *Store) Close() error {
	return s.db.Close()
}

// DB returns the underlying database handle.
func (s *Store) DB() *sql.DB {
	return s.db
}

// Path returns the filesystem path to the database file.
func (s *Store) Path() string {
	return s.path
}

// restrictPermissions limits the database files to the owner (0600). A refusal is logged, not
// returned: some filesystems carry no modes, but the file holds secrets in plain text.
func (s *Store) restrictPermissions() {
	for _, suffix := range sidecarSuffixes {
		err := os.Chmod(s.path+suffix, 0o600)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("[storage] %s could not be made private: %v", s.path+suffix, err)
		}
	}
}
