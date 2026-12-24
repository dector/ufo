# UFO glossary

- **Harness** — Coordinates conversations, runs accepted turns through a runner, and records their outcomes in a store. Different conversations can run concurrently.
- **Conversation** — The whole transcript tree, with a stable UID. It starts with a root system message and a default thread. A file-backed conversation can be reopened after the harness restarts.
- **Thread** — A path with a stable UID in a conversation. Its head points to an entry, and its history follows parent links to the root. Threads can share entries. The API currently exposes only the default thread.
- **Submission** — A request to start a turn. Acceptance means the input was saved, not that the runner finished. A busy conversation rejects new submissions rather than queueing them.
- **Turn** — One accepted input and the work it triggers, including any tool calls and the final reply or failure. A conversation is busy until the turn finishes finalizing.
- **Step** — An ordered record within a turn: assistant output (text, tool calls, or both) or a tool result.
- **Transcript** — The system, user, assistant, and tool-result entries on a thread. `Thread.History` returns completed, failed, and abandoned turns with their committed steps; `Thread.SystemMessages` returns prompt history.
- **Saved part** — A committed piece of a live turn, exposed as assistant text or a tool call paired with its result.
- **Live event** — A transient progress notification, such as a tool starting or assistant text streaming. Live events are not transcript records.
- **Runner** — Takes an input and prior history and produces the turn’s steps. UFO supplies a default runner for `WithModelBackend`; `WithRunner` lets an application replace it.
- **Engine** — The default runner’s internal implementation. It calls the model, runs selected tools, and reports steps to the harness.
- **Model backend** — Adapts model requests and streamed replies to a provider’s API. UFO ships an OpenAI Responses adapter.
- **Store** — The backend that keeps conversations, turns, and their steps. UFO provides in-memory and file-backed SQLite stores.
- **Session** — Fixed model settings and the default prompt for newly created conversations. A session creates or reopens conversations.
