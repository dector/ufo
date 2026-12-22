# UFO glossary

- **Harness** — Coordinates conversations, runs accepted turns through a runner, and records their outcomes in a store. Different conversations can run concurrently.
- **Conversation** — A container for turns with a stable UID. It can be empty, and a conversation in a file-backed store can be reopened after the harness restarts.
- **Thread** — The demo’s label for a conversation. It does not imply a fork or a separate API type.
- **Submission** — A request to start a turn. Acceptance means the input was saved, not that the runner finished. A busy conversation rejects new submissions rather than queueing them.
- **Turn** — One accepted input and the work it triggers, including any tool calls and the final reply or failure. A conversation is busy until the turn finishes finalizing.
- **Step** — An ordered record within a turn: assistant output (text, tool calls, or both) or a tool result.
- **Transcript** — The recorded input and ordered steps of a conversation’s turns. `History` returns only completed turns.
- **Saved part** — A committed piece of a live turn, exposed as assistant text or a tool call paired with its result.
- **Live event** — A transient progress notification, such as a tool starting or assistant text streaming. Live events are not transcript records.
- **Runner** — The application-provided component that takes an input and prior history and produces the turn’s steps. UFO itself does not execute tools.
- **Store** — The backend that keeps conversations, turns, and their steps. UFO provides in-memory and file-backed SQLite stores.

**Session** is not a UFO API term. Use *conversation* for a transcript container; do not use *session* as a synonym.
