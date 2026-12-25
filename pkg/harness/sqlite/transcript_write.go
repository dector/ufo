package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/dector/ufo/pkg/ai"
	"github.com/dector/ufo/pkg/harness/internal/core"
)

type entryPayload struct {
	Text    string              `json:"text,omitempty"`
	Base    string              `json:"base,omitempty"`
	Status  core.ToolCallStatus `json:"status,omitempty"`
	Summary string              `json:"summary,omitempty"`
	Output  []byte              `json:"output,omitempty"`
	// The root holds the model override; assistant entries hold the effective limit and counts.
	ContextWindowTokens int            `json:"context_window_tokens,omitempty"`
	Usage               *ai.TokenUsage `json:"usage,omitempty"`
}

func (s *sqliteStore) LookupConversation(ctx context.Context, uid string) (core.ConversationInfo, error) {
	var info core.ConversationInfo
	var toolIDs string
	err := s.db.QueryRowContext(ctx, `
		SELECT t.uid, c.model_provider, c.model_id, c.model_effort, c.tool_ids, c.workdir,
		       COALESCE(json_extract(root.payload, '$.context_window_tokens'), 0)
		FROM conversations c JOIN threads t ON t.conversation_uid = c.uid AND t.is_default = 1
		LEFT JOIN conversation_entries root ON root.conversation_uid = c.uid AND root.parent_uid IS NULL
		WHERE c.uid = ?`, uid).
		Scan(&info.ThreadUID, &info.Model.Provider, &info.Model.ID, &info.Model.Effort, &toolIDs, &info.Workdir, &info.Model.ContextWindowTokens)
	if errors.Is(err, sql.ErrNoRows) {
		return core.ConversationInfo{}, core.ErrConversationNotFound
	}
	if err != nil {
		return core.ConversationInfo{}, err
	}
	if err := json.Unmarshal([]byte(toolIDs), &info.ToolIDs); err != nil {
		return core.ConversationInfo{}, fmt.Errorf("decode conversation tool IDs: %w", err)
	}
	return info, nil
}

func (s *sqliteStore) CreateConversation(ctx context.Context, options core.ConversationOptions) (core.ConversationIDs, error) {
	// JSON preserves the difference between inheriting (null) and disabling ([]).
	toolIDs, err := json.Marshal(options.ToolIDs)
	if err != nil {
		return core.ConversationIDs{}, fmt.Errorf("encode conversation tool IDs: %w", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return core.ConversationIDs{}, err
	}
	defer tx.Rollback()
	conversationID, err := insertUID(func(id string) error {
		var saved string
		return tx.QueryRowContext(ctx, `
			INSERT INTO conversations(uid, model_provider, model_id, model_effort, tool_ids, workdir)
			VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(uid) DO NOTHING RETURNING uid`,
			id, options.Model.Provider, options.Model.ID, options.Model.Effort, string(toolIDs), options.Workdir).Scan(&saved)
	})
	if err != nil {
		return core.ConversationIDs{}, err
	}
	root, err := insertEntry(ctx, tx, conversationID, "", "", "system", "", entryPayload{Base: options.SystemPrompt.Text(), ContextWindowTokens: options.Model.ContextWindowTokens})
	if err != nil {
		return core.ConversationIDs{}, err
	}
	threadID, err := insertUID(func(id string) error {
		var saved string
		return tx.QueryRowContext(ctx, `
			INSERT INTO threads(uid, conversation_uid, head_entry_uid, is_default) VALUES (?, ?, ?, 1)
			ON CONFLICT(uid) DO NOTHING RETURNING uid`, id, conversationID, root).Scan(&saved)
	})
	if err != nil {
		return core.ConversationIDs{}, err
	}
	if err := tx.Commit(); err != nil {
		return core.ConversationIDs{}, err
	}
	return core.ConversationIDs{ConversationUID: conversationID, ThreadUID: threadID}, nil
}

func insertEntry(ctx context.Context, tx *sql.Tx, conversation, parent, turn, kind, call string, payload entryPayload) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return insertUID(func(id string) error {
		var saved string
		return tx.QueryRowContext(ctx, `
			INSERT INTO conversation_entries(uid, conversation_uid, parent_uid, turn_uid, kind, result_call_uid, payload)
			VALUES (?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
			ON CONFLICT(uid) DO NOTHING RETURNING uid`, id, conversation, parent, turn, kind, resultCallID(kind, call), string(data)).Scan(&saved)
	})
}

func resultCallID(kind, call string) any {
	if kind == "tool_result" {
		return call
	}
	return nil
}

// entryWriter appends inside one transaction and publishes just the final head.
type entryWriter struct {
	tx                   *sql.Tx
	thread, conversation string
	head                 string
}

func openEntryWriter(ctx context.Context, tx *sql.Tx, thread string) (*entryWriter, error) {
	w := &entryWriter{tx: tx, thread: thread}
	err := tx.QueryRowContext(ctx, `SELECT conversation_uid, head_entry_uid FROM threads WHERE uid = ?`, thread).Scan(&w.conversation, &w.head)
	return w, err
}

func (w *entryWriter) append(ctx context.Context, turn, kind, call string, payload entryPayload) error {
	id, err := insertEntry(ctx, w.tx, w.conversation, w.head, turn, kind, call, payload)
	if err == nil {
		w.head = id
	}
	return err
}

func (w *entryWriter) commit(ctx context.Context) error {
	if _, err := w.tx.ExecContext(ctx, `UPDATE threads SET head_entry_uid = ? WHERE uid = ?`, w.head, w.thread); err != nil {
		return err
	}
	return w.tx.Commit()
}

func (s *sqliteStore) SetSystemPrompt(ctx context.Context, thread string, prompt core.SystemPrompt) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	w, err := openEntryWriter(ctx, tx, thread)
	if err != nil {
		return err
	}
	if err := w.append(ctx, "", "system", "", entryPayload{Base: prompt.Text()}); err != nil {
		return err
	}
	return w.commit(ctx)
}

func (s *sqliteStore) AcceptTurn(ctx context.Context, thread, input string) (string, error) {
	return s.saveTurn(ctx, thread, input, "accepted", nil)
}

func (s *sqliteStore) AppendTurn(ctx context.Context, thread string, turn core.CompletedTurn) error {
	_, err := s.saveTurn(ctx, thread, turn.Input, "completed", turn.Steps)
	return err
}

func (s *sqliteStore) saveTurn(ctx context.Context, thread, input, status string, steps []core.TurnStep) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	w, err := openEntryWriter(ctx, tx, thread)
	if err != nil {
		return "", err
	}
	turn, err := insertUID(func(id string) error {
		var saved string
		return tx.QueryRowContext(ctx, `
			INSERT INTO turns(uid, conversation_uid, thread_uid, status) VALUES (?, ?, ?, ?)
			ON CONFLICT(uid) DO NOTHING RETURNING uid`, id, w.conversation, thread, status).Scan(&saved)
	})
	if err != nil {
		return "", err
	}
	if err := w.append(ctx, turn, "user", "", entryPayload{Text: input}); err != nil {
		return "", err
	}
	if err := w.appendSteps(ctx, turn, steps); err != nil {
		return "", err
	}
	if err := w.commit(ctx); err != nil {
		return "", err
	}
	return turn, nil
}

func (s *sqliteStore) CompleteTurn(ctx context.Context, turn string, steps []core.TurnStep) error {
	return s.saveSteps(ctx, turn, steps, true)
}

func (s *sqliteStore) AppendTurnStep(ctx context.Context, turn string, step core.TurnStep) error {
	return s.saveSteps(ctx, turn, []core.TurnStep{step}, false)
}

func (s *sqliteStore) saveSteps(ctx context.Context, turn string, steps []core.TurnStep, complete bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var thread string
	if err := tx.QueryRowContext(ctx, `
		SELECT t.thread_uid FROM turns t
		JOIN threads th ON th.uid = t.thread_uid
		JOIN conversation_entries e ON e.uid = th.head_entry_uid
		WHERE t.uid = ? AND t.status = 'running' AND e.turn_uid = t.uid`, turn).Scan(&thread); err != nil {
		return err
	}
	w, err := openEntryWriter(ctx, tx, thread)
	if err != nil {
		return err
	}
	if err := w.appendSteps(ctx, turn, steps); err != nil {
		return err
	}
	if complete {
		if _, err := tx.ExecContext(ctx, `UPDATE turns SET status = 'completed' WHERE uid = ?`, turn); err != nil {
			return err
		}
	}
	return w.commit(ctx)
}

func (w *entryWriter) appendSteps(ctx context.Context, turn string, steps []core.TurnStep) error {
	for i, step := range steps {
		if err := w.appendStep(ctx, turn, step); err != nil {
			return fmt.Errorf("step %d: %w", i, err)
		}
	}
	return nil
}

func (w *entryWriter) appendStep(ctx context.Context, turn string, step core.TurnStep) error {
	switch step := step.(type) {
	case core.AssistantStep:
		if err := w.append(ctx, turn, "assistant", "", entryPayload{Text: step.Text, ContextWindowTokens: step.ContextWindow.MaxTokens, Usage: step.ContextWindow.Usage}); err != nil {
			return err
		}
		for i, call := range step.ToolCalls {
			if _, err := w.tx.ExecContext(ctx, `
				INSERT INTO tool_calls(turn_uid, entry_uid, call_order, call_uid, name, arguments)
				VALUES (?, ?, ?, ?, ?, ?)`, turn, w.head, i, call.ID, call.Name, []byte(call.Arguments)); err != nil {
				return err
			}
		}
		return nil
	case *core.AssistantStep:
		if step != nil {
			return w.appendStep(ctx, turn, *step)
		}
	case core.ToolResultStep:
		return w.append(ctx, turn, "tool_result", step.CallID, entryPayload{
			Status: step.Status, Summary: step.Summary, Output: step.Output,
		})
	case *core.ToolResultStep:
		if step != nil {
			return w.appendStep(ctx, turn, *step)
		}
	}
	return fmt.Errorf("invalid step type %T", step)
}
