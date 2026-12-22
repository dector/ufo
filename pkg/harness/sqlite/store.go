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

type sqliteStore struct {
	db *sql.DB
}

// Store is a store backed by SQLite. Call Close when done using it.
type Store interface {
	harness.Store
	Close() error
}

// NewInMemory creates a private, empty SQLite database in memory.
func NewInMemory() (Store, error) {
	return New(":memory:")
}

// New opens or creates a SQLite database at path. Use ":memory:" for a private in-memory database.
func New(path string) (Store, error) {
	dsn := "file::memory:"
	if path != ":memory:" {
		if path == "" {
			return nil, errors.New("ufo: SQLite path is empty")
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("ufo: resolve SQLite path: %w", err)
		}
		dsn = (&url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}).String()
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
	case 0:
		if _, err := tx.Exec(sqliteSchema); err != nil {
			return err
		}
		// Before lifecycle tracking, every stored turn was already completed.
		if _, err := tx.Exec(`
			ALTER TABLE turns ADD COLUMN status TEXT NOT NULL DEFAULT 'completed'
				CHECK (status IN ('accepted', 'running', 'completed', 'failed', 'interrupted'));
			ALTER TABLE turns ADD COLUMN failure TEXT;
			PRAGMA user_version = 1;
		`); err != nil {
			return err
		}
	case 1:
	default:
		return fmt.Errorf("unsupported schema version %d", version)
	}
	return tx.Commit()
}

func (s *sqliteStore) Close() error {
	return s.db.Close()
}

func (s *sqliteStore) CreateSession(ctx context.Context) (string, error) {
	return insertUID(func(id string) error {
		var saved string
		return s.db.QueryRowContext(ctx, `
			INSERT INTO sessions(uid) VALUES (?) ON CONFLICT(uid) DO NOTHING RETURNING uid`, id).Scan(&saved)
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

func (s *sqliteStore) AcceptTurn(ctx context.Context, sessionUID, input string) (string, error) {
	return insertUID(func(id string) error {
		result, err := s.db.ExecContext(ctx, `
			INSERT INTO turns(uid, session_uid, input, status) VALUES (?, ?, ?, 'accepted')
			ON CONFLICT(uid) DO NOTHING`, id, sessionUID, input)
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
	if err := insertSteps(ctx, tx, seq, steps); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqliteStore) AppendTurn(ctx context.Context, sessionUID string, turn harness.CompletedTurn) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var seq int64
	if _, err := insertUID(func(id string) error {
		return tx.QueryRowContext(ctx, `
			INSERT INTO turns(uid, session_uid, input, status) VALUES (?, ?, ?, 'completed')
			ON CONFLICT(uid) DO NOTHING RETURNING seq`, id, sessionUID, turn.Input).Scan(&seq)
	}); err != nil {
		return err
	}
	if err := insertSteps(ctx, tx, seq, turn.Steps); err != nil {
		return err
	}
	return tx.Commit()
}

func insertSteps(ctx context.Context, tx *sql.Tx, seq int64, steps []harness.TurnStep) error {
	for pos, step := range steps {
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

func (s *sqliteStore) History(ctx context.Context, sessionUID string) ([]harness.HistoryTurn, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.uid, t.input, s.position, s.kind, s.assistant_text,
		       s.call_uid, s.result_status, s.result_summary, s.result_output,
		       c.call_uid, c.name, c.arguments
		  FROM turns t
		  LEFT JOIN turn_steps s ON s.turn_seq = t.seq
		  LEFT JOIN tool_calls c ON c.turn_seq = s.turn_seq AND c.step_pos = s.position
		 WHERE t.session_uid = ? AND t.status = 'completed'
		 ORDER BY t.seq, s.position, c.call_pos`, sessionUID)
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
