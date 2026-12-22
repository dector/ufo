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

	"ufo/internal/uid"
	"ufo/pkg/harness"
)

//go:embed schema.sql
var sqliteSchema string

const sqliteSchemaVersion = 2

type sqliteStore struct {
	db *sql.DB
}

var _ harness.PartsStore = (*sqliteStore)(nil)

// Store is a store backed by SQLite. Call Close when done using it.
type Store interface {
	harness.Store
	Close() error
}

// ReadOnlyStore reads completed history from an existing SQLite database.
// Call Close when done using it.
type ReadOnlyStore interface {
	harness.HistoryStore
	Close() error
}

// NewReadOnly opens an existing SQLite database with the current schema.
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
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		db.Close()
		return nil, fmt.Errorf("ufo: open read-only SQLite: %w", err)
	}
	if version != sqliteSchemaVersion {
		db.Close()
		return nil, unsupportedSchemaVersion(version)
	}
	return readOnlyStore{store: &sqliteStore{db: db}}, nil
}

type readOnlyStore struct {
	store *sqliteStore
}

func (s readOnlyStore) History(ctx context.Context, conversationID string) ([]harness.HistoryTurn, error) {
	return s.store.History(ctx, conversationID)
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
	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	switch version {
	case sqliteSchemaVersion:
		return tx.Commit()
	case 0:
		// SQLite also reports version zero for populated databases with no version set.
		var populated bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE name NOT GLOB 'sqlite_*')`).Scan(&populated); err != nil {
			return err
		}
		if populated {
			return unsupportedSchemaVersion(version)
		}
	default:
		return unsupportedSchemaVersion(version)
	}
	if _, err := tx.Exec(sqliteSchema); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", sqliteSchemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

func unsupportedSchemaVersion(version int) error {
	return fmt.Errorf("unsupported SQLite schema version %d (want %d); use a new database file", version, sqliteSchemaVersion)
}

func (s *sqliteStore) Close() error {
	return s.db.Close()
}

func (s *sqliteStore) CreateConversation(ctx context.Context) (string, error) {
	return insertUID(func(id string) error {
		var saved string
		return s.db.QueryRowContext(ctx, `
			INSERT INTO conversations(uid) VALUES (?) ON CONFLICT(uid) DO NOTHING RETURNING uid`, id).Scan(&saved)
	})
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

func (s *sqliteStore) AcceptTurn(ctx context.Context, conversationUID, input string) (string, error) {
	return insertUID(func(id string) error {
		result, err := s.db.ExecContext(ctx, `
			INSERT INTO turns(uid, conversation_uid, input, status) VALUES (?, ?, ?, 'accepted')
			ON CONFLICT(uid) DO NOTHING`, id, conversationUID, input)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return sql.ErrNoRows
		}
		return nil
	})
}

func (s *sqliteStore) StartTurn(ctx context.Context, turnUID string) error {
	return requireTurnUpdate(s.db.ExecContext(ctx, `
		UPDATE turns SET status = 'running' WHERE uid = ? AND status = 'accepted'`, turnUID))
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

func (s *sqliteStore) CompleteTurn(ctx context.Context, turnUID string, steps []harness.TurnStep) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var seq int64
	if err := tx.QueryRowContext(ctx, `
		UPDATE turns SET status = 'completed' WHERE uid = ? AND status = 'running'
		RETURNING seq`, turnUID).Scan(&seq); err != nil {
		return err
	}
	pos, err := nextStepPosition(ctx, tx, seq)
	if err != nil {
		return err
	}
	if err := insertSteps(ctx, tx, seq, pos, steps); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) AppendTurn(ctx context.Context, conversationUID string, turn harness.CompletedTurn) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var seq int64
	if _, err := insertUID(func(id string) error {
		return tx.QueryRowContext(ctx, `
			INSERT INTO turns(uid, conversation_uid, input, status) VALUES (?, ?, ?, 'completed')
			ON CONFLICT(uid) DO NOTHING RETURNING seq`, id, conversationUID, turn.Input).Scan(&seq)
	}); err != nil {
		return err
	}
	if err := insertSteps(ctx, tx, seq, 0, turn.Steps); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) AppendTurnStep(ctx context.Context, turnUID string, step harness.TurnStep) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var seq int64
	if err := tx.QueryRowContext(ctx, `SELECT seq FROM turns WHERE uid = ? AND status = 'running'`, turnUID).Scan(&seq); err != nil {
		return err
	}
	pos, err := nextStepPosition(ctx, tx, seq)
	if err != nil {
		return err
	}
	if err := insertStep(ctx, tx, seq, pos, step); err != nil {
		return fmt.Errorf("step %d: %w", pos, err)
	}
	return tx.Commit()
}

func nextStepPosition(ctx context.Context, tx *sql.Tx, seq int64) (int, error) {
	var pos int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position) + 1, 0) FROM turn_steps WHERE turn_seq = ?`, seq).Scan(&pos)
	return pos, err
}

func insertSteps(ctx context.Context, tx *sql.Tx, seq int64, start int, steps []harness.TurnStep) error {
	for i, step := range steps {
		pos := start + i
		if err := insertStep(ctx, tx, seq, pos, step); err != nil {
			return fmt.Errorf("step %d: %w", pos, err)
		}
	}
	return nil
}

func insertStep(ctx context.Context, tx *sql.Tx, seq int64, pos int, step harness.TurnStep) error {
	switch step := step.(type) {
	case harness.AssistantStep:
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO turn_steps(turn_seq, position, kind, assistant_text)
			VALUES (?, ?, 'assistant', ?)`, seq, pos, step.Text); err != nil {
			return err
		}
		for i, call := range step.ToolCalls {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO tool_calls(turn_seq, step_pos, call_pos, call_uid, name, arguments)
				VALUES (?, ?, ?, ?, ?, ?)`, seq, pos, i, call.ID, call.Name, []byte(call.Arguments)); err != nil {
				return err
			}
		}
		return nil
	case *harness.AssistantStep:
		if step != nil {
			return insertStep(ctx, tx, seq, pos, *step)
		}
	case harness.ToolResultStep:
		_, err := tx.ExecContext(ctx, `
			INSERT INTO turn_steps(turn_seq, position, kind, call_uid, result_status, result_summary, result_output)
			VALUES (?, ?, 'tool_result', ?, ?, ?, ?)`, seq, pos, step.CallID, string(step.Status), step.Summary, step.Output)
		return err
	case *harness.ToolResultStep:
		if step != nil {
			return insertStep(ctx, tx, seq, pos, *step)
		}
	}
	return fmt.Errorf("invalid step type %T", step)
}

func (s *sqliteStore) ReadTurnParts(ctx context.Context, turnUID string, afterPosition int64) ([]harness.SavedPart, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT s.position, s.kind, COALESCE(s.assistant_text, ''),
		       COALESCE(s.call_uid, ''), COALESCE(s.result_status, ''), COALESCE(s.result_summary, ''), s.result_output,
		       COALESCE(c.name, ''), c.arguments
		  FROM turns t
		  JOIN turn_steps s ON s.turn_seq = t.seq
		  LEFT JOIN tool_calls c ON c.turn_seq = s.turn_seq AND c.call_uid = s.call_uid
		 WHERE t.uid = ? AND s.position > ?
		   AND (s.kind = 'tool_result' OR s.assistant_text <> '' OR NOT EXISTS (
		       SELECT 1 FROM tool_calls declared WHERE declared.turn_seq = s.turn_seq AND declared.step_pos = s.position
		   ))
		 ORDER BY s.position LIMIT 32`, turnUID, afterPosition)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var parts []harness.SavedPart
	for rows.Next() {
		var part harness.SavedPart
		var kind, text, id, status, summary, name string
		var output, arguments []byte
		if err := rows.Scan(&part.Position, &kind, &text, &id, &status, &summary, &output, &name, &arguments); err != nil {
			return nil, err
		}
		switch kind {
		case "assistant":
			part.Assistant = &harness.AssistantStep{Text: text}
		case "tool_result":
			part.Tool = &harness.FinishedTool{
				Call:   harness.ToolCall{ID: id, Name: name, Arguments: arguments},
				Result: harness.ToolResultStep{CallID: id, Status: harness.ToolCallStatus(status), Summary: summary, Output: output},
			}
		default:
			return nil, fmt.Errorf("invalid stored step kind %q", kind)
		}
		parts = append(parts, part)
	}
	return parts, rows.Err()
}

func (s *sqliteStore) History(ctx context.Context, conversationUID string) ([]harness.HistoryTurn, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.uid, t.input, s.position, s.kind, s.assistant_text,
		       s.call_uid, s.result_status, s.result_summary, s.result_output,
		       c.call_uid, c.name, c.arguments
		  FROM turns t
		  LEFT JOIN turn_steps s ON s.turn_seq = t.seq
		  LEFT JOIN tool_calls c ON c.turn_seq = s.turn_seq AND c.step_pos = s.position
		 WHERE t.conversation_uid = ? AND t.status = 'completed'
		 ORDER BY t.seq, s.position, c.call_pos`, conversationUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	history := []harness.HistoryTurn{}
	var stepPos int64
	for rows.Next() {
		var id, input string
		var pos sql.NullInt64
		var kind, text, resultID, status, summary, callID, name sql.NullString
		var output, arguments []byte
		if err := rows.Scan(&id, &input, &pos, &kind, &text, &resultID, &status, &summary, &output, &callID, &name, &arguments); err != nil {
			return nil, err
		}
		if len(history) == 0 || history[len(history)-1].UID != id {
			history = append(history, harness.HistoryTurn{UID: id, Input: input})
			stepPos = -1
		}
		turn := &history[len(history)-1]
		if !pos.Valid {
			continue
		}
		if pos.Int64 != stepPos {
			stepPos = pos.Int64
			switch kind.String {
			case "assistant":
				turn.Steps = append(turn.Steps, harness.AssistantStep{Text: text.String})
			case "tool_result":
				turn.Steps = append(turn.Steps, harness.ToolResultStep{
					CallID: resultID.String, Status: harness.ToolCallStatus(status.String), Summary: summary.String, Output: output,
				})
			default:
				return nil, fmt.Errorf("invalid stored step kind %q", kind.String)
			}
		}
		if kind.String == "assistant" && callID.Valid {
			last := len(turn.Steps) - 1
			step := turn.Steps[last].(harness.AssistantStep)
			step.ToolCalls = append(step.ToolCalls, harness.ToolCall{ID: callID.String, Name: name.String, Arguments: arguments})
			turn.Steps[last] = step
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return history, nil
}
