package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/dector/ufo/pkg/harness/internal/core"
)

// Depth is computed for ordering reads; it is not stored on transcript entries.
const threadPath = `WITH RECURSIVE path(uid, depth) AS (
    SELECT head_entry_uid, 0 FROM threads WHERE uid = ?
    UNION ALL
    SELECT e.parent_uid, path.depth + 1 FROM path
    JOIN conversation_entries e ON e.uid = path.uid WHERE e.parent_uid IS NOT NULL
)`

func (s *sqliteStore) SystemMessages(ctx context.Context, thread string) ([]core.SystemMessage, error) {
	rows, err := s.db.QueryContext(ctx, threadPath+`
		SELECT e.uid, COALESCE(e.parent_uid, ''), e.payload
		FROM path JOIN conversation_entries e ON e.uid = path.uid
		WHERE e.kind = 'system' ORDER BY path.depth DESC`, thread)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var messages []core.SystemMessage
	for rows.Next() {
		var message core.SystemMessage
		var data []byte
		if err := rows.Scan(&message.UID, &message.ParentUID, &data); err != nil {
			return nil, err
		}
		var payload entryPayload
		if err := json.Unmarshal(data, &payload); err != nil {
			return nil, err
		}
		message.Prompt = core.NewSystemPromptBuilder().WithBase(payload.Base).Build()
		messages = append(messages, message)
	}
	return messages, rows.Err()
}

func (s *sqliteStore) History(ctx context.Context, thread string) ([]core.HistoryTurn, error) {
	rows, err := s.db.QueryContext(ctx, threadPath+`
		SELECT e.uid, e.turn_uid, e.kind, e.payload, COALESCE(e.result_call_uid, ''), c.call_uid, c.name, c.arguments,
		       t.status, COALESCE(t.failure, '')
		FROM path JOIN conversation_entries e ON e.uid = path.uid
		JOIN turns t ON t.uid = e.turn_uid AND t.status IN ('completed', 'failed', 'abandoned')
		LEFT JOIN tool_calls c ON c.entry_uid = e.uid
		ORDER BY path.depth DESC, c.call_order`, thread)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	history := []core.HistoryTurn{}
	var lastEntry string
	for rows.Next() {
		var entry, turnID, kind, resultID, failure string
		var status core.HistoryTurnStatus
		var callID, name sql.NullString
		var data, arguments []byte
		if err := rows.Scan(&entry, &turnID, &kind, &data, &resultID, &callID, &name, &arguments, &status, &failure); err != nil {
			return nil, err
		}
		if entry != lastEntry {
			lastEntry = entry
			var payload entryPayload
			if err := json.Unmarshal(data, &payload); err != nil {
				return nil, err
			}
			if kind == "user" {
				history = append(history, core.HistoryTurn{UID: turnID, Input: payload.Text, Status: status, Failure: failure})
				continue
			}
			if len(history) == 0 || history[len(history)-1].UID != turnID {
				return nil, fmt.Errorf("step %q is not preceded by its turn input", entry)
			}
			turn := &history[len(history)-1]
			switch kind {
			case "assistant":
				turn.Steps = append(turn.Steps, payload.assistant())
			case "tool_result":
				turn.Steps = append(turn.Steps, payload.toolResult(resultID))
			default:
				return nil, fmt.Errorf("invalid stored step kind %q", kind)
			}
		}
		if callID.Valid {
			steps := history[len(history)-1].Steps
			last := len(steps) - 1
			step := steps[last].(core.AssistantStep)
			step.ToolCalls = append(step.ToolCalls, core.ToolCall{ID: callID.String, Name: name.String, Arguments: arguments})
			steps[last] = step
		}
	}
	return history, rows.Err()
}

func (p entryPayload) assistant() core.AssistantStep {
	return core.AssistantStep{Text: p.Text, ContextWindow: core.ContextWindow{MaxTokens: p.ContextWindowTokens, Usage: p.Usage}}
}

func (p entryPayload) toolResult(id string) core.ToolResultStep {
	return core.ToolResultStep{CallID: id, Status: p.Status, Summary: p.Summary, Output: p.Output}
}

func (s *sqliteStore) ReadTurnParts(ctx context.Context, turn string, afterPosition int64) ([]core.SavedPart, error) {
	// Follow only this turn's children. The input is not a part, so the first
	// step has position zero. Positions are cursors, not entry identities.
	rows, err := s.db.QueryContext(ctx, `WITH RECURSIVE steps(uid, position) AS (
			SELECT uid, -1 FROM conversation_entries WHERE turn_uid = ? AND kind = 'user'
			UNION ALL
			SELECT e.uid, steps.position + 1 FROM steps
			JOIN conversation_entries e ON e.parent_uid = steps.uid AND e.turn_uid = ?
		)
		SELECT steps.position, e.kind, e.payload, COALESCE(e.result_call_uid, ''), COALESCE(c.name, ''), c.arguments
		FROM steps JOIN conversation_entries e ON e.uid = steps.uid
		LEFT JOIN tool_calls c ON c.turn_uid = e.turn_uid AND c.call_uid = e.result_call_uid
		WHERE steps.position >= 0 AND steps.position > ?
		AND (e.kind = 'tool_result' OR COALESCE(json_extract(e.payload, '$.text'), '') <> ''
		     OR NOT EXISTS (SELECT 1 FROM tool_calls declared WHERE declared.entry_uid = e.uid))
		ORDER BY steps.position LIMIT 32`, turn, turn, afterPosition)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var parts []core.SavedPart
	for rows.Next() {
		var part core.SavedPart
		var kind, id, name string
		var data, arguments []byte
		if err := rows.Scan(&part.Position, &kind, &data, &id, &name, &arguments); err != nil {
			return nil, err
		}
		var payload entryPayload
		if err := json.Unmarshal(data, &payload); err != nil {
			return nil, err
		}
		switch kind {
		case "assistant":
			step := payload.assistant()
			part.Assistant = &step
		case "tool_result":
			part.Tool = &core.FinishedTool{
				Call:   core.ToolCall{ID: id, Name: name, Arguments: arguments},
				Result: payload.toolResult(id),
			}
		default:
			return nil, fmt.Errorf("invalid stored step kind %q", kind)
		}
		parts = append(parts, part)
	}
	return parts, rows.Err()
}
