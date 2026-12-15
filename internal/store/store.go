// Package store keeps probe results in SQLite.
//
// SQLite fits the load: one writer, about 50k rows a day, read by a
// dashboard on the same machine. WAL mode lets the dashboard read while the
// collector writes, and Litestream (in deployment) streams the WAL to object
// storage for backups. See docs/design.md for the comparison with Postgres.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"time"

	_ "modernc.org/sqlite" // pure-Go driver: no cgo, easy cross-compiles

	"github.com/nichofons/latency-observatory/internal/wire"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Store is a handle on the database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the database at path and applies any
// pending migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks the database is reachable.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// migrate applies migrations/NNNN_*.sql in order, tracking progress in
// SQLite's user_version so each runs exactly once.
func (s *Store) migrate(ctx context.Context) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	for i := version; i < len(names); i++ {
		body, err := migrations.ReadFile(names[i])
		if err != nil {
			return err
		}
		if err := s.inTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, string(body)); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
			return err
		}); err != nil {
			return fmt.Errorf("migration %s: %w", names[i], err)
		}
	}
	return nil
}

func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	return tx.Commit()
}

// InsertBatch stores every result in b in one transaction. Results already
// stored (same target, region and start time) are skipped, so a retried
// delivery is harmless. It returns how many rows were new.
func (s *Store) InsertBatch(ctx context.Context, b wire.Batch, receivedAt time.Time) (int, error) {
	inserted := 0
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx, `
			INSERT INTO probes (
				target, region, started_at, received_at,
				dns_us, tcp_us, tls_us, ttfb_us, download_us, total_us,
				status, ok, proto, tls_version, remote_ip, bytes,
				error_phase, error_timeout, error_message, probe_version
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (target, region, started_at) DO NOTHING`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, r := range b.Results {
			var ePhase, eMsg sql.NullString
			var eTimeout sql.NullBool
			if r.Error != nil {
				ePhase = sql.NullString{String: r.Error.Phase, Valid: true}
				eMsg = sql.NullString{String: r.Error.Message, Valid: true}
				eTimeout = sql.NullBool{Bool: r.Error.Timeout, Valid: true}
			}
			res, err := stmt.ExecContext(ctx,
				r.Target, b.Region, r.StartedAt.UnixMilli(), receivedAt.UnixMilli(),
				r.DNSUs, r.TCPUs, r.TLSUs, r.TTFBUs, r.DownloadUs, r.TotalUs,
				r.Status, r.OK(), r.Proto, r.TLSVersion, r.RemoteIP, r.Bytes,
				ePhase, eTimeout, eMsg, b.ProbeVersion)
			if err != nil {
				return fmt.Errorf("insert %s/%s: %w", b.Region, r.Target, err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			inserted += int(n)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return inserted, nil
}

// Count returns the number of stored results.
func (s *Store) Count(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM probes").Scan(&n)
	return n, err
}

// Row is a stored result as read back.
type Row struct {
	Target     string
	Region     string
	StartedAt  time.Time
	ReceivedAt time.Time
	DNSUs      *int64
	TLSUs      *int64
	TTFBUs     *int64
	TotalUs    int64
	Status     int
	OK         bool
	ErrorPhase *string
}

// Recent returns the newest results, newest first.
func (s *Store) Recent(ctx context.Context, limit int) ([]Row, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT target, region, started_at, received_at, dns_us, tls_us, ttfb_us,
		       total_us, status, ok, error_phase
		FROM probes ORDER BY started_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		var r Row
		var started, received int64
		if err := rows.Scan(&r.Target, &r.Region, &started, &received, &r.DNSUs, &r.TLSUs,
			&r.TTFBUs, &r.TotalUs, &r.Status, &r.OK, &r.ErrorPhase); err != nil {
			return nil, err
		}
		r.StartedAt = time.UnixMilli(started).UTC()
		r.ReceivedAt = time.UnixMilli(received).UTC()
		out = append(out, r)
	}
	return out, rows.Err()
}
