package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	_ "modernc.org/sqlite"
)

// Store manages the active SQLite write connection and concurrent read-only pool,
// supporting safe hot-swapping during backup restore.
type Store struct {
	mu     sync.RWMutex
	db     *sql.DB
	readDB *sql.DB
	dbPath string
}

// Open opens and configures a SQLite database with WAL mode, foreign keys,
// a single writer connection, and a concurrent read-only pool.
func Open(dbPath string) (*Store, error) {
	conn, err := openConn(dbPath)
	if err != nil {
		return nil, err
	}
	if err := RunMigrations(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	readConn, err := openReadConn(dbPath)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &Store{
		db:     conn,
		readDB: readConn,
		dbPath: dbPath,
	}, nil
}

func openConn(dbPath string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
	}
	for _, p := range pragmas {
		if _, err := conn.Exec(p); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

func buildReadOnlyDSN(dbPath string) string {
	const readPragmas = "_pragma=query_only(ON)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	trimmed := strings.TrimSpace(dbPath)
	if strings.HasPrefix(strings.ToLower(trimmed), "file:") {
		if strings.Contains(trimmed, "?") {
			return trimmed + "&" + readPragmas
		}
		return trimmed + "?" + readPragmas
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		absPath = trimmed
	}
	slashed := filepath.ToSlash(absPath)
	encoded := strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(slashed)
	if strings.HasPrefix(encoded, "/") {
		return "file:" + encoded + "?" + readPragmas
	}
	return "file:" + encoded + "?" + readPragmas
}

func openReadConn(dbPath string) (*sql.DB, error) {
	lower := strings.ToLower(strings.TrimSpace(dbPath))
	if lower == "" || lower == ":memory:" || strings.Contains(lower, "mode=memory") {
		return nil, nil
	}
	dsn := buildReadOnlyDSN(dbPath)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(4)
	conn.SetMaxIdleConns(4)

	var queryOnly int
	if err := conn.QueryRow(`PRAGMA query_only;`).Scan(&queryOnly); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("failed to verify read-only pool pragma: %w", err)
	}
	if queryOnly != 1 {
		_ = conn.Close()
		return nil, fmt.Errorf("expected read-only pool query_only=1, got %d", queryOnly)
	}
	return conn, nil
}

// DB returns the underlying single-writer *sql.DB safely.
func (s *Store) DB() *sql.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.db
}

// ReadDB returns the concurrent read-only *sql.DB pool, falling back to DB() if unavailable.
func (s *Store) ReadDB() *sql.DB {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.readDB != nil {
		return s.readDB
	}
	return s.db
}

// AcquireRead returns the active writer *sql.DB while holding a read lock until release is called.
// Callers must invoke release() when finished to avoid blocking backup restore hot-swaps.
func (s *Store) AcquireRead() (*sql.DB, func(), error) {
	s.mu.RLock()
	if s.db == nil {
		s.mu.RUnlock()
		return nil, func() {}, errors.New("database is not available")
	}
	return s.db, s.mu.RUnlock, nil
}

// AcquireReadPool returns the concurrent read-only *sql.DB pool while holding a read lock until release is called.
// Falls back safely to the writer *sql.DB when the read pool is not configured (e.g. in-memory DB).
func (s *Store) AcquireReadPool() (*sql.DB, func(), error) {
	s.mu.RLock()
	if s.readDB != nil {
		return s.readDB, s.mu.RUnlock, nil
	}
	if s.db != nil {
		return s.db, s.mu.RUnlock, nil
	}
	s.mu.RUnlock()
	return nil, func() {}, errors.New("database is not available")
}

// Ping verifies database connectivity safely under the Store lock.
func (s *Store) Ping(ctx context.Context) error {
	conn, release, err := s.AcquireReadPool()
	if err != nil {
		return err
	}
	defer release()
	var one int
	return conn.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
}

// Checkpoint flushes and truncates the SQLite WAL file cleanly.
func (s *Store) Checkpoint() error {
	conn, release, err := s.AcquireRead()
	if err != nil {
		return err
	}
	defer release()
	_, err = conn.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
	return err
}

// DBPath returns the path to the SQLite database file.
func (s *Store) DBPath() string {
	return s.dbPath
}

// Close closes both the read-only pool and the writer database connection.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var readErr, writeErr error
	if s.readDB != nil {
		readErr = s.readDB.Close()
		s.readDB = nil
	}
	if s.db != nil {
		writeErr = s.db.Close()
		s.db = nil
	}
	return errors.Join(readErr, writeErr)
}

func (s *Store) closeAllLocked() {
	if s.readDB != nil {
		_ = s.readDB.Close()
		s.readDB = nil
	}
	if s.db != nil {
		_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		_ = s.db.Close()
		s.db = nil
	}
}

// WithWriteLock executes fn while holding an exclusive lock on the Store connection lifecycle.
func (s *Store) WithWriteLock(fn func(currentDB **sql.DB) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&s.db)
}

// Reopen opens both writer and read-only pools at dbPath and runs migrations. Caller must hold Store write lock.
func (s *Store) Reopen() error {
	s.closeAllLocked()
	conn, err := openConn(s.dbPath)
	if err != nil {
		return err
	}
	if err := RunMigrations(conn); err != nil {
		_ = conn.Close()
		return err
	}
	readConn, err := openReadConn(s.dbPath)
	if err != nil {
		_ = conn.Close()
		return err
	}
	s.db = conn
	s.readDB = readConn
	return nil
}

// isCJK reports whether r belongs to Han, Hiragana, Katakana, or Hangul Unicode scripts.
func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

// SegmentCJK isolates every CJK character with spaces while preserving ASCII/Latin words intact.
// Writing and querying FTS5 symmetrically with this function ensures 1-2 character Chinese searches hit reliably.
func SegmentCJK(text string) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(text) + len(text)/2)
	prevSpace := true
	for _, r := range text {
		if isCJK(r) {
			if !prevSpace {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			b.WriteByte(' ')
			prevSpace = true
		} else if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		} else {
			b.WriteRune(r)
			prevSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}

// BuildFTSQuery sanitizes user input, segments CJK characters, and wraps tokens in FTS5 double quotes
// so punctuation or reserved keywords never trigger FTS5 syntax errors.
func BuildFTSQuery(raw string) string {
	seg := SegmentCJK(raw)
	if seg == "" {
		return ""
	}
	fields := strings.Fields(seg)
	var terms []string
	for _, f := range fields {
		cleaned := strings.TrimFunc(f, func(r rune) bool {
			return unicode.IsControl(r) || (!unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_')
		})
		cleaned = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, cleaned)
		if cleaned == "" {
			continue
		}
		escaped := strings.ReplaceAll(cleaned, `"`, `""`)
		terms = append(terms, `"`+escaped+`"`)
	}
	return strings.Join(terms, " ")
}
