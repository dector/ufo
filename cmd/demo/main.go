package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"ufo"
)

type chatState uint8

const (
	noThread chatState = iota
	threadReady
	turnRunning
)

func main() {
	if err := runChat(context.Background(), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

func runChat(ctx context.Context, in io.Reader, out io.Writer) error {
	store, err := ufo.NewInMemoryStore()
	if err != nil {
		return err
	}
	defer store.Close()
	harness, err := ufo.NewBuilder().WithStore(store).WithRunner(echoRunner{}).Build()
	if err != nil {
		return err
	}

	scanner := bufio.NewScanner(in)
	state := noThread
	var threadID string
	var session ufo.Session
	var pending ufo.Turn

	fmt.Fprintln(out, "Shuffled echo demo. Use /new to start, /close to end a thread, or Ctrl+D to exit.")
	for {
		switch state {
		case noThread:
			fmt.Fprint(out, "[/new] > ")
		case threadReady:
			fmt.Fprintf(out, "[%s] > ", threadID)
		case turnRunning:
			err := showTurn(ctx, out, store, threadID, pending)
			if err != nil {
				fmt.Fprintln(out, "Error:", err)
			}
			pending = nil
			state = threadReady
			continue
		}

		if !scanner.Scan() {
			fmt.Fprintln(out)
			return scanner.Err()
		}
		input := scanner.Text()
		switch command := strings.TrimSpace(input); {
		case command == "":
		case state == noThread && command == "/new":
			created, err := harness.Session(ctx)
			if err != nil {
				fmt.Fprintln(out, "Error:", err)
				continue
			}
			session = created
			threadID = session.UID()
			state = threadReady
			fmt.Fprintf(out, "Opened %s. Send a message or use /close.\n", threadID)
		case state == threadReady && command == "/close":
			fmt.Fprintf(out, "Closed %s.\n", threadID)
			session = nil
			state = noThread
		case state == noThread:
			fmt.Fprintln(out, "No open thread. Use /new first.")
		case command == "/new":
			fmt.Fprintln(out, "A thread is already open. Use /close first.")
		case strings.HasPrefix(command, "/"):
			fmt.Fprintln(out, "Unknown command. Use /close to end this thread.")
		default:
			turn, err := session.TrySubmit(ctx, input).Turn()
			if err != nil {
				fmt.Fprintln(out, "Error:", err)
				continue
			}
			pending = turn
			state = turnRunning
		}
	}
}

func showTurn(ctx context.Context, out io.Writer, store ufo.Store, threadID string, turn ufo.Turn) error {
	reply, err := turn.Wait(ctx)
	if err != nil {
		return err
	}
	history, err := store.History(ctx, threadID)
	if err != nil {
		return fmt.Errorf("read saved turn: %w", err)
	}

	toolNames := make(map[string]string)
	for _, step := range history[len(history)-1].Steps {
		switch step := step.(type) {
		case ufo.AssistantStep:
			for _, call := range step.ToolCalls {
				toolNames[call.ID] = call.Name
			}
		case ufo.ToolResultStep:
			fmt.Fprintf(out, "  Tool  %-8s  %s\n", toolNames[step.CallID], step.Summary)
		}
	}
	fmt.Fprintf(out, "  Echo  %s\n", reply)
	return nil
}
