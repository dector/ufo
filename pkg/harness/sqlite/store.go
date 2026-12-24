package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"

	_ "modernc.org/sqlite"

	"github.com/dector/ufo/internal/uid"
	"github.com/dector/ufo/pkg/harness/internal/core"
)

//go:embed schema.sql
var sqliteSchema string

type sqliteStore struct {
	db *sql.DB
}

var _ core.PartsStore = (*sqliteStore)(nil)

// Store is a store backed by SQLite. Call Close when done using it.
type Store interface {
	core.Store
	core.AbandonmentStore
	Close() error
}

// ReadOnlyStore reads conversations and transcript history from an existing SQLite database.
// Call Close when done using it.
type ReadOnlyStore interface {
	core.HistoryStore
	core.ConversationLookupStore
	Close() error
}

// NewReadOnly opens an existing SQLite database without initializing the schema.
func NewReadOnly(path string) (ReadOnlyStore, error) {
	dsn, err := fileDSN(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("ufo: open read-only SQLite: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ufo: open read-only SQLite: %w", err)
	}
	return readOnlyStore{store: &sqliteStore{db: db}}, nil
}

type readOnlyStore struct {
	store *sqliteStore
}

func (s readOnlyStore) History(ctx context.Context, threadUID string) ([]core.HistoryTurn, error) {
	return s.store.History(ctx, threadUID)
}

func (s readOnlyStore) SystemMessages(ctx context.Context, threadUID string) ([]core.SystemMessage, error) {
	return s.store.SystemMessages(ctx, threadUID)
}

func (s readOnlyStore) LookupConversation(ctx context.Context, uid string) (core.ConversationInfo, error) {
	return s.store.LookupConversation(ctx, uid)
}

func (s readOnlyStore) Close() error { return s.store.Close() }

func fileDSN(path string) (string, error) {
	if path == "" {
		return "", errors.New("ufo: SQLite path is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("ufo: resolve SQLite path: %w", err)
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String(), nil
}

// NewInMemory creates a private, empty SQLite database in memory.
func NewInMemory() (Store, error) {
	return New(":memory:")
}

// New opens or creates a SQLite database at path. Use ":memory:" for a private in-memory database.
func New(path string) (Store, error) {
	dsn := "file::memory:"
	if path != ":memory:" {
		var err error
		dsn, err = fileDSN(path)
		if err != nil {
			return nil, err
		}
	}

	db, err := sql.Open("sqlite", dsn+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("ufo: open SQLite: %w", err)
	}
	// Keep a private in-memory database on one connection and serialize writes.
	db.SetMaxOpenConns(1)

	if err := initSQLite(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("ufo: initialize SQLite: %w", err)
	}
	return &sqliteStore{db: db}, nil
}

func initSQLite(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(sqliteSchema); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) Close() error {
	return s.db.Close()
}

func insertUID(insert func(string) error) (string, error) {
	for range 3 {
		id, err := uid.New()
		if err != nil {
			return "", err
		}
		switch err := insert(id); {
		case err == nil:
			return id, nil
		case !errors.Is(err, sql.ErrNoRows):
			return "", err
		}
	}
	return "", errors.New("ufo: unable to allocate a unique UID")
}

func (s *sqliteStore) StartTurn(ctx context.Context, turnUID string) error {
	return requireTurnUpdate(s.db.ExecContext(ctx, `
		UPDATE turns SET status = 'running' WHERE uid = ? AND status = 'accepted'`, turnUID))
}

func (s *sqliteStore) MarkAbandonedIfNeeded(ctx context.Context, conversationUID string) (int64, error) {
	result, err := s.db.ExecContext(ctx, `
		UPDATE turns SET status = 'abandoned'
		WHERE conversation_uid = ? AND status = 'running'`, conversationUID)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqliteStore) FailTurn(ctx context.Context, turnUID, reason string) error {
	return requireTurnUpdate(s.db.ExecContext(ctx, `
		UPDATE turns SET status = 'failed', failure = ?
		WHERE uid = ? AND status IN ('accepted', 'running')`, reason, turnUID))
}

func requireTurnUpdate(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("turn not found or in unexpected state")
	}
	return nil
}
