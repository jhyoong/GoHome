# Plan: follow-up items 66, 69, 70, 71 and 72 (Agent and subagents)

Branch `fix/followup-agent-items`, from `main` at e2a475b. One commit per step.

## Decisions (2026-12-19, with the user)

- **69:** the cancelled reply is recorded. When a run is cancelled and the history ends with a user or tool message, an assistant message is added: the text streamed so far, then `[Cancelled by the user]`. It is saved to the session file, like `markRunFailed` does for errors. Partial thinking and partial tool calls are dropped.
- **71:** (a) `Run` and `CompactNow` mark the agent idle before they send `RunDone`; (b) a swap applied at once also clears an older queued swap. A short design note goes in `docs/reviews`, and a line in ADR-024.
- **66:** do L1 (iterators) and C1 (method split) of both stream translators. D3 is replaced by L1.

## Steps

1. **70:** read a steer only while the run is live (`agent/run.go`), with a unit test (in `cancel_test.go`, next to the other cancel tests).
2. **72:** add a line to `listIntro` (`skills/text.go`) saying a skill whose text is already in the conversation is followed without loading it again. Update `TestListText_Intro` and section 9 of `2026-12-19-skill-loading-design.md`.
3. **69:** record a cancelled reply in the history and the session file. Tests, an ADR entry, and the flowchart node.
4. **71:** design note; mark idle before `RunDone` in `Run` and `CompactNow`; `Swap` applied at once clears the pending swap. Unit test for the R2 sequence. ADR-024 line.
5. **66:** L1, then C1, as separate commits. Mark D3 as replaced by L1.
6. **Docs:** remove the done items from `FOLLOWUP_TASKS.md`, and mark the review findings as resolved. `CHANGELOG.md` is left to the release prep, which writes it from the diffs (as for #100).
7. **Checks:** `go vet` (native, `GOOS=windows`, `-tags e2e`), `golangci-lint run ./gohome/...`, `go test -race ./gohome/...`, the generated docs check, `go mod tidy -diff`.
8. **Live test:** the binary against the local endpoints with the `gohome-full-test` skill. Report in `docs/reviews`.
