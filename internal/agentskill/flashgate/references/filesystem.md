# Filesystem

Bind the intended root before interpreting any path. Use the client-visible root discovery surface when the root or its capabilities are unknown. Treat returned capabilities as descriptions of the current view. Every subsequent operation still requires authorization. Keep relative paths relative to the selected root, including the independent source and destination of copy or move operations.

Choose metadata or a narrow listing when file contents are unnecessary. Ask for the needed fields, range or page if that exact tool supports selection. Prefer a supported batch for independent items with the same authorized intent. Treat a boundary, partial page or skipped entry according to the returned contract and report the resulting coverage.

For a concrete current read example, check that the installed server and
negotiated revision expose `read_file` with `max_bytes`. In a read-only
session with an admitted root named `work` and a small UTF-8 `notes.txt` below
it, use the tool with these arguments.

```json
{"root_id":"work","path":"notes.txt","max_bytes":64}
```

The current whole-file read reports an error for an oversized file. Choose
the bound for the task and use a range only if the live schema supports one.
If the root or tool is denied or missing, stop this example. The admitted
read conveys no permission to write.

Before any authorized write, review both the expected prior state and the desired result. Use an admitted precondition where available. Observe actual success or a verified receipt before reporting the change. Use [identity and verification](identity-verification.md) when the outcome is uncertain.
