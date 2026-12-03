# Error Handling Guidelines

Last reviewed: 2026-12-02

Freshness source: `cmd/bd/*.go`, especially command error exits and JSON error
helpers in `cmd/bd/errors.go`.

`cmd/bd` handles errors in three patterns. Pick by what the failure means for
the command, not by habit; the helpers are in `cmd/bd/errors.go`.

| Pattern | Use when | Output | Effect |
|---|---|---|---|
| A. Return a fatal error | the command cannot do its core job: bad input, unmet precondition, storage or filesystem failure | `Error:` (and `Hint:`) on stderr; a JSON error on stdout under `--json` for the `RespectJSON` variants | `RunE` returns an `*exitError`; `main()` exits 1 |
| B. Warn and continue | the operation is optional or auxiliary: config files, hook installation, tracking metadata, a `chmod` after the file was written | `Warning:` plus what failed, on stderr | the command goes on |
| C. Ignore | best-effort cleanup where the primary error is already reported or failure does not matter: `_ = f.Close()`, `_ = os.Remove(tmp)` | none | none |

```go
// A
if err := store.CreateIssue(ctx, issue, actor); err != nil {
    return HandleError("%v", err)
}
// B
if err := createConfigYaml(beadsDir, false, ""); err != nil {
    WarnError("failed to create config.yaml: %v", err)
}
// C
defer func() {
    _ = tempFile.Close()
    if writeErr != nil {
        _ = os.Remove(tempPath)
    }
}()
```

Never use C on a critical operation (`_ = store.CreateIssue(...)`), never exit on
an auxiliary one (a failed git-hook install warns and names the fix, `bd doctor
--fix`), and treat similar operations alike: two config files written side by
side both warn, or both fail.

## Helpers (`cmd/bd/errors.go`)

- `HandleError(format, args...)`: prints `Error: ...`, returns `*exitError{Code: 1}`.
- `HandleErrorRespectJSON`: same, with a structured JSON error on stdout under `--json`.
- `HandleErrorWithHint(message, hint)` and `HandleErrorWithHintRespectJSON`: add a `Hint:` line.
- `SilentExit()`: exit 1 with no message, for an error already reported.
- `WarnError(format, args...)`: pattern B; prints `Warning: ...`, returns nothing.
- `CheckReadonly` and `exitRefused`: process-level gates (read-only mode, the
  migration freeze) that refuse a write command before it runs.

## Why return, not `os.Exit`

`os.Exit` in a handler skips every deferred function: the root command's
close-out (closing the store, releasing workspace gates, waiting for hooks,
ending the command span and flushing OpenTelemetry through
`telemetry.Shutdown`) and the command's own cleanup (unit-of-work close, temp
file removal). Returning a `HandleError*` value lets cobra unwind through the
defers, and `main()` maps the `*exitError` to exit code 1.

Two things follow. A command that returns these errors **must** set
`SilenceUsage: true` and `SilenceErrors: true` (see `cmd/bd/defer.go`), or cobra
adds `Error: exit code 1` and the usage text to the real message. And a single
`defer store.Close()` covers every exit path, with no manual `_ = store.Close()`
before each exit.

`CheckReadonly` still exits with `os.Exit` and so skips the close-out: it runs
after the root `PersistentPreRunE` took the store and the workspace gates, and
the kernel drops them. A few direct `os.Exit(1)` calls remain in handler
bodies; new code returns a `HandleError*` value instead.

## Metadata: configuration versus tracking

- **Configuration** defines how the system behaves and must succeed, so it is
  pattern A: for example `issue_prefix`, which decides every issue ID.
- **Tracking metadata** only improves the system (version-mismatch warnings,
  clone identity for collision detection, import staleness checks), so a
  failure warns and the command continues; the system falls back or degrades.

## Testing each pattern

1. A: assert `RunE` returns a non-nil error (an `*exitError`). `HandleError`
   returns, so no subprocess and no `os.Exit` mock is needed.
2. B: capture stderr and check the warning text.
3. C: check the operation was attempted and no error propagates.

## Review checklist

- Fatal errors return through `RunE` with a descriptive message and, where one
  exists, a hint.
- Optional operations warn with the `Warning:` prefix.
- Cleanup is silent.
- Similar operations use the same pattern.
