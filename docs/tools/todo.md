# Tools TODO

## Improvements - Read

- Add a sandboxed Read variant with an explicit filesystem root. Resolve absolute model paths against that root, enforce the boundary at open time (including symlinks), and fail closed. Keep it separate from host Read.
- Consider safer defaults and per-session or per-conversation consent for reads, especially before host Read can reach secrets. Make it clear what is sent to the provider and what is saved or exported.
- Build on explicit line ranges with continuation and a byte-range fallback for a single line over 64 KiB. Never silently truncate a whole-file read.
- Consider configurable byte limits and a configurable per-turn output budget.
- Consider support for binary files, other text encodings, and images. Choose explicit encodings or provider-native attachments instead of silently replacing bytes.
- Add retention, redaction, and export controls for file paths and file contents in transcripts.
- Decide whether to replay saved tool call/result pairs on later turns. If enabled, replay saved results rather than rereading the file.
- Consider stable snapshots or change detection when another process writes a file during the read.
- Add focused checks for the exact size boundary, empty files, special files, and sandbox boundary escapes. Verify the Responses round trip uses the matching call ID and exact text, including failure, cancellation, and call-limit cases. Verify `store: false` continuation with a supported real model, including reasoning models.
