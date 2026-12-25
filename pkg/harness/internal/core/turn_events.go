package core

import (
	"context"
	"iter"
	"slices"
	"sync"

	"github.com/dector/ufo/pkg/ai"
)

const turnEventQueueSize = 64

type turnEvents struct {
	mu          sync.Mutex
	unfinished  []TurnEvent
	subscribers map[*eventSubscriber]struct{}
	ended       bool
	latestUsage *ai.TokenUsage
}

type eventSubscriber struct {
	queue             chan TurnEvent
	includeTextDeltas bool
	lagged            bool // Read only after queue is closed and drained.
}

func (e *turnEvents) publish(event TurnEvent) {
	e.mu.Lock()
	defer e.mu.Unlock()

	switch event := event.(type) {
	case AssistantStarted, ToolStarted:
		e.unfinished = append(e.unfinished, event)
	case AssistantFinished:
		e.latestUsage = event.Step.ContextWindow.Usage
		e.unfinished = slices.DeleteFunc(e.unfinished, func(start TurnEvent) bool {
			assistant, ok := start.(AssistantStarted)
			return ok && assistant.AssistantID == event.AssistantID
		})
	case ToolFinished:
		e.unfinished = slices.DeleteFunc(e.unfinished, func(start TurnEvent) bool {
			tool, ok := start.(ToolStarted)
			return ok && tool.Call.ID == event.Tool.Call.ID
		})
	case TurnCompleted, TurnFailed:
		e.ended = true
		e.unfinished = nil
	}

	_, isDelta := event.(AssistantTextDelta)
	for sub := range e.subscribers {
		if isDelta && !sub.includeTextDeltas {
			continue
		}
		select {
		case sub.queue <- event:
			if !e.ended {
				continue
			}
		default:
			sub.lagged = true
		}
		close(sub.queue)
		delete(e.subscribers, sub)
	}
}

func (t *runningTurn) EventsIter(ctx context.Context, opts EventOptions) iter.Seq2[TurnEvent, error] {
	return func(yield func(TurnEvent, error) bool) {
		if err := ctx.Err(); err != nil {
			yield(nil, err)
			return
		}
		e := &t.events
		sub := &eventSubscriber{
			queue:             make(chan TurnEvent, turnEventQueueSize),
			includeTextDeltas: opts.IncludeTextDeltas,
		}
		e.mu.Lock()
		if e.ended {
			e.mu.Unlock()
			return
		}
		// Capture the replay and register for live events under the same lock.
		var replay []TurnEvent
		if opts.ReplayUnfinished {
			replay = slices.Clone(e.unfinished)
		}
		if e.subscribers == nil {
			e.subscribers = make(map[*eventSubscriber]struct{})
		}
		e.subscribers[sub] = struct{}{}
		e.mu.Unlock()
		defer func() {
			e.mu.Lock()
			delete(e.subscribers, sub)
			e.mu.Unlock()
		}()

		deliver := func(event TurnEvent) bool {
			if err := ctx.Err(); err != nil {
				yield(nil, err)
				return false
			}
			if !opts.IncludeTextDeltas {
				switch assistant := event.(type) {
				case AssistantStarted:
					assistant.AssistantID = 0
					event = assistant
				case AssistantFinished:
					assistant.AssistantID = 0
					event = assistant
				}
			}
			return yield(cloneEvent(event), nil)
		}
		for _, event := range replay {
			if !deliver(event) {
				return
			}
		}
		for {
			select {
			case <-ctx.Done():
				yield(nil, ctx.Err())
				return
			case event, ok := <-sub.queue:
				if !ok {
					if err := ctx.Err(); err != nil {
						yield(nil, err)
					} else if sub.lagged {
						yield(nil, ErrTurnEventsLagged)
					}
					return
				}
				if !deliver(event) {
					return
				}
			}
		}
	}
}

// progressReporter tracks saved declarations so a finish can include both the
// call and its result, including for runners that do not report starts.
type progressReporter struct {
	events        *turnEvents
	calls         map[string]ToolCall
	lastAssistant AssistantID
	assistant     AssistantID
}

func (p *progressReporter) AssistantStarted() {
	p.lastAssistant++
	p.assistant = p.lastAssistant
	p.events.publish(AssistantStarted{AssistantID: p.assistant})
}

func (p *progressReporter) AssistantTextDelta(text string) {
	if p.assistant != 0 && text != "" {
		p.events.publish(AssistantTextDelta{AssistantID: p.assistant, Text: text})
	}
}

func (p *progressReporter) ToolStarted(call ToolCall) {
	call.Arguments = slices.Clone(call.Arguments)
	p.events.publish(ToolStarted{Call: call})
}

func (p *progressReporter) stepSaved(step TurnStep) {
	switch step := step.(type) {
	case AssistantStep:
		step = cloneAssistant(step)
		if len(step.ToolCalls) != 0 && p.calls == nil {
			p.calls = make(map[string]ToolCall)
		}
		for _, call := range step.ToolCalls {
			p.calls[call.ID] = call
		}
		p.events.publish(AssistantFinished{Step: step, AssistantID: p.assistant})
		p.assistant = 0
	case ToolResultStep:
		if call, ok := p.calls[step.CallID]; ok {
			delete(p.calls, step.CallID)
			step.Output = slices.Clone(step.Output)
			p.events.publish(ToolFinished{Tool: FinishedTool{Call: call, Result: step}})
		}
	case *AssistantStep:
		if step != nil {
			p.stepSaved(*step)
		}
	case *ToolResultStep:
		if step != nil {
			p.stepSaved(*step)
		}
	}
}

// Isolate each consumer's mutable payload from other readers and the replay state.
func cloneEvent(event TurnEvent) TurnEvent {
	switch event := event.(type) {
	case AssistantFinished:
		event.Step = cloneAssistant(event.Step)
		return event
	case ToolStarted:
		event.Call.Arguments = slices.Clone(event.Call.Arguments)
		return event
	case ToolFinished:
		event.Tool.Call.Arguments = slices.Clone(event.Tool.Call.Arguments)
		event.Tool.Result.Output = slices.Clone(event.Tool.Result.Output)
		return event
	default:
		return event
	}
}

func cloneUsage(usage *ai.TokenUsage) *ai.TokenUsage {
	if usage == nil {
		return nil
	}
	cloned := *usage
	if usage.CachedInputTokens != nil {
		cached := *usage.CachedInputTokens
		cloned.CachedInputTokens = &cached
	}
	return &cloned
}

func cloneAssistant(step AssistantStep) AssistantStep {
	step.ContextWindow.Usage = cloneUsage(step.ContextWindow.Usage)
	step.ToolCalls = slices.Clone(step.ToolCalls)
	for i := range step.ToolCalls {
		step.ToolCalls[i].Arguments = slices.Clone(step.ToolCalls[i].Arguments)
	}
	return step
}
