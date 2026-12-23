package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"

	"github.com/dector/ufo/pkg/harness"
	"github.com/dector/ufo/pkg/tools"
	"github.com/dector/ufo/pkg/tools/bash"
	"github.com/dector/ufo/pkg/tools/edit"
	"github.com/dector/ufo/pkg/tools/listfiles"
	"github.com/dector/ufo/pkg/tools/read"
)

type chatState uint8

const (
	noConversation chatState = iota
	conversationReady
	turnRunning
)

func main() {
	real := flag.Bool("real", false, "use the model backend configured in .env.local")
	flag.Parse()
	if err := runDemo(context.Background(), os.Stdin, os.Stdout, *real); err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

func runDemo(ctx context.Context, in io.Reader, out io.Writer, real bool) error {
	if !real {
		return runChat(ctx, in, out)
	}
	client, model, err := loadOpenAIClient(".env.local")
	if err != nil {
		return err
	}
	codeMode, err := newDemoCodeMode()
	if err != nil {
		return err
	}
	selection := []tools.Tool{read.New(), listfiles.New(), bash.New(), edit.New(), codeMode}
	builder := ufo.NewBuilder().WithModelBackend(client).WithToolRegistry(ufo.NewToolRegistry(selection...))
	fmt.Fprintln(out, "Host Read, ListFiles, Bash, and Edit are enabled. Bash and Edit run with your permissions, without confirmation. Tool arguments and output may be sent to the model provider and saved in the transcript.")
	fmt.Fprintln(out, "Sandboxed CodeMode is enabled. Its $.print(...) output is displayed locally and not saved in the transcript.")
	return runChatWithBuilder(ctx, in, out, builder, llmSessionOptions(model, selection...), "LLM demo", "LLM", true)
}

func llmSessionOptions(model ufo.Model, selection ...tools.Tool) ufo.SessionOptions {
	return ufo.SessionOptions{
		Model:        model,
		SystemPrompt: ufo.NewSystemPromptBuilder().WithBase("You are a minimalistic AI-based assistant.").Build(),
		Tools:        selection,
	}
}

func runChat(ctx context.Context, in io.Reader, out io.Writer) error {
	builder := ufo.NewBuilder().WithRunner(echoRunner{})
	return runChatWithBuilder(ctx, in, out, builder, ufo.SessionOptions{}, "Shuffled echo demo", "Echo", false)
}

func runChatWithBuilder(ctx context.Context, in io.Reader, out io.Writer, builder ufo.HarnessBuilder, options ufo.SessionOptions, title, replyLabel string, real bool) error {
	harness, err := builder.WithInMemoryStore().Build()
	if err != nil {
		return err
	}
	defer harness.Close(context.WithoutCancel(ctx))
	session := harness.Session(options)

	scanner := bufio.NewScanner(in)
	state := noConversation
	var conversationID string
	var thread ufo.Thread
	var pending ufo.LiveTurn
	var pendingCtx context.Context

	fmt.Fprintf(out, "%s. Use /new to start, /export to print completed turns as JSON, /close to end a thread, Ctrl+C to cancel an active turn, or Ctrl+D to exit.\n", title)
	for {
		switch state {
		case noConversation:
			fmt.Fprint(out, "[/new] > ")
		case conversationReady:
			fmt.Fprintf(out, "[%s] > ", thread.UID())
		case turnRunning:
			err := showTurn(pendingCtx, out, pending, replyLabel, real)
			if err == ufo.ErrTurnCanceled {
				fmt.Fprintln(out, "Turn canceled.")
			} else if err != nil {
				fmt.Fprintln(out, "Error:", err)
			}
			pending = nil
			pendingCtx = nil
			state = conversationReady
			continue
		}

		if !scanner.Scan() {
			fmt.Fprintln(out)
			return scanner.Err()
		}
		input := scanner.Text()
		switch command := strings.TrimSpace(input); {
		case command == "":
		case state == noConversation && command == "/new":
			created, err := session.ConversationBuilder().Build(ctx)
			if err != nil {
				fmt.Fprintln(out, "Error:", err)
				continue
			}
			thread = created.DefaultThread()
			conversationID = created.UID()
			state = conversationReady
			fmt.Fprintf(out, "Opened thread %s. Send a message or use /close.\n", thread.UID())
		case state == conversationReady && command == "/export":
			if err := exportConversation(ctx, out, thread, conversationID); err != nil {
				fmt.Fprintln(out, "Error:", err)
			}
		case state == conversationReady && command == "/close":
			fmt.Fprintf(out, "Closed %s.\n", thread.UID())
			thread = nil
			state = noConversation
		case state == noConversation:
			fmt.Fprintln(out, "No open thread. Use /new first.")
		case command == "/new":
			fmt.Fprintln(out, "A thread is already open. Use /close first.")
		case strings.HasPrefix(command, "/"):
			fmt.Fprintln(out, "Unknown command. Use /export to print completed turns or /close to end this thread.")
		default:
			turnCtx := ctx
			if real {
				turnCtx = context.WithValue(ctx, codeModeTurnKey{}, &codeModeOutput{})
			}
			turn, err := thread.TrySubmit(turnCtx, input).LiveTurn()
			if err != nil {
				fmt.Fprintln(out, "Error:", err)
				continue
			}
			pending, pendingCtx = turn, turnCtx
			state = turnRunning
		}
	}
}

func showTurn(ctx context.Context, out io.Writer, turn ufo.LiveTurn, replyLabel string, real bool) error {
	if cancelable, ok := turn.(ufo.CancelableTurn); ok {
		interrupts := make(chan os.Signal, 1)
		finished := make(chan struct{})
		signal.Notify(interrupts, os.Interrupt)
		defer signal.Stop(interrupts)
		defer close(finished)
		go func() {
			select {
			case <-interrupts:
				cancelable.Cancel()
			case <-finished:
			}
		}()
	}

	var events sync.WaitGroup
	if live, ok := turn.(ufo.EventTurn); ok {
		dim := canDim(out)
		if real && dim {
			if preview := newReplyPreview(out); preview != nil {
				// Use one writer while the preview owns the terminal line.
				showEvents(ctx, out, live, dim, preview, false)
				return showParts(ctx, out, turn, replyLabel)
			}
		}
		shared := &turnOutput{out: out}
		out = shared
		events.Go(func() { showEvents(ctx, shared, live, dim, nil, real) })
	}
	err := showParts(ctx, out, turn, replyLabel)
	events.Wait() // Keep this turn's debug lines above the next prompt.
	return err
}

func showParts(ctx context.Context, out io.Writer, turn ufo.LiveTurn, replyLabel string) error {
	for part, err := range turn.PartsIter(ctx) {
		if err != nil {
			return err
		}
		if part.Tool != nil {
			fmt.Fprintf(out, "  Tool  %-8s  %s\n", part.Tool.Call.Name, part.Tool.Result.Summary)
		} else if part.Assistant != nil {
			fmt.Fprintf(out, "  %s  %s\n", replyLabel, part.Assistant.Text)
		}
	}
	return nil
}

func showEvents(ctx context.Context, out io.Writer, turn ufo.EventTurn, dim bool, preview *replyPreview, hideAssistantStart bool) {
	if preview != nil {
		defer preview.clear()
	}
	line := "  [event] %s\n"
	if dim {
		line = "\x1b[2m  [event] %s\x1b[0m\n"
	}
	opts := ufo.EventOptions{ReplayUnfinished: true, IncludeTextDeltas: preview != nil}
	for event, err := range turn.EventsIter(ctx, opts) {
		if err != nil {
			if preview != nil {
				preview.clear()
			}
			if ctx.Err() == nil {
				fmt.Fprintf(out, line, err.Error())
			}
			return
		}
		var text string
		var codeModeFinished bool
		switch event := event.(type) {
		case ufo.TurnStarted:
			text = "Turn started"
		case ufo.AssistantStarted:
			if hideAssistantStart {
				continue
			}
			text = "Assistant started"
		case ufo.AssistantTextDelta:
			if preview != nil {
				preview.append(event)
			}
			continue
		case ufo.AssistantFinished:
			text = "Assistant finished"
		case ufo.ToolStarted:
			text = fmt.Sprintf("Tool %s started", event.Call.Name)
			if event.Call.Name == "Read" || event.Call.Name == "ListFiles" {
				var args bytes.Buffer
				if json.Compact(&args, event.Call.Arguments) == nil {
					text += " with " + args.String()
				} else {
					text += " (arguments unavailable)"
				}
			}
		case ufo.ToolFinished:
			text = fmt.Sprintf("Tool %s finished (%s)", event.Tool.Call.Name, event.Tool.Result.Status)
			codeModeFinished = event.Tool.Call.Name == "CodeMode"
		case ufo.TurnCompleted:
			text = "Turn completed"
		case ufo.TurnFailed:
			if errors.Is(event.Err, ufo.ErrTurnCanceled) {
				continue // showParts reports the cancellation after draining saved parts.
			}
			text = "Turn failed"
		default:
			continue
		}
		if preview != nil {
			preview.clear()
		}
		if codeModeFinished {
			showCodeModeOutput(ctx, out)
		}
		fmt.Fprintf(out, line, text)
	}
}

func canDim(out io.Writer) bool {
	if _, disabled := os.LookupEnv("NO_COLOR"); disabled || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := out.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// turnOutput serializes the live debug and saved transcript lines.
type turnOutput struct {
	mu  sync.Mutex
	out io.Writer
}

func (o *turnOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.out.Write(p)
}
