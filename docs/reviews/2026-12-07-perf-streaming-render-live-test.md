# Live test: perf/streaming-render

Branch `perf/streaming-render` (starts from the Bubble Tea v2 branch, head 904901a). Binary built with `compare-binaries.sh` against `main`. Endpoint: local (192.168.50.210:4000), models `local-openai` (Studio-General) and `local-direct-anthropic`. Machine: darwin/arm64, Apple M4.

## What changed in the binary

- Task 9: streamed text is built with `strings.Builder` (`agent/turn.go`, `TimelineEntry.stream`).
- Task 10: `mdStream` renders assistant markdown one top-level block at a time. A reply containing `]:`, `\r` or ESC falls back to a full render. In practice only `]:` triggers the fallback, because `sanitizeStream` strips `\r` and ESC from assistant text before it reaches `mdStream`.
- Task 11: deltas for an unfocused session reuse the last frame. The focused throttle tick has its own armed flag.
- Task 12: `Frontend` merges token and thinking deltas and sends them every 16 ms. Other events flush pending deltas first.

## Benchmarks

Command: `go test -bench 'AppendStreamText|StreamingRender' -run '^$' ./gohome/internal/tui/`

AppendStreamText: one 20-byte delta onto a 1 MB entry (`-benchtime 2000x`, from the Task 9 report).

| | ns/op | B/op | allocs/op |
|---|---|---|---|
| Before | 51194 | 1072801 | 2 |
| After | 417.1 | 1210 | 1 |

```
Before: BenchmarkAppendStreamText-10    2000    51194 ns/op    1072801 B/op    2 allocs/op
After:  BenchmarkAppendStreamText-10    2000    417.1 ns/op    1210 B/op       1 allocs/op
```

StreamingRender: 30 KB fixture, last 2 KB in 20-byte steps (103 renders), from the Task 10 report (Apple M4).

```
BenchmarkStreamingRender/full-10         	       2	 647890166 ns/op
BenchmarkStreamingRender/incremental-10  	     100	  10425502 ns/op
```

Incremental is about 62 times faster than a full render. `BenchmarkStreamingRender/incremental` creates a new `mdStream` per iteration, so each iteration includes one full parse of the first 28 KB. The number understates the gain per delta.

Re-run on HEAD (default benchtime, goos darwin, goarch arm64, cpu Apple M4):

```
BenchmarkStreamingRender/full-10         	       2	 652197062 ns/op
BenchmarkStreamingRender/incremental-10  	     100	  10595693 ns/op
BenchmarkAppendStreamText-10             	12487257	        93.93 ns/op	     137 B/op	       1 allocs/op
```

Like-for-like with Task 9 (`-benchtime 2000x`, HEAD): 458.1 ns/op, 1210 B/op, 1 allocs/op, against 417.1 ns/op for the Task 9 run and 51194 ns/op before. The default-benchtime AppendStreamText line above is a different workload: the benchmark never resets the entry, so at 12.5 million iterations it grows by about 250 MB. Do not compare it with the 2000x lines.

```
BenchmarkAppendStreamText-10    	    2000	       458.1 ns/op	    1210 B/op	       1 allocs/op
```

## Static checks

| Check | Result |
|---|---|
| `go vet ./gohome/...` | Pass |
| `go test -count=1 ./gohome/...` | Pass |
| golangci-lint (CI-pinned version) | 0 issues |
| govulncheck, base and branch | No vulnerabilities |

## E2E suite

| Run | Result |
|---|---|
| First run, in parallel with headless runs | Timed out at 600 s (panic is the test timeout dump in the SSE reader). Not repeated on the base. Cause inferred, not measured: it passed when re-run alone. |
| Second run, nothing else running | Pass, 305 s. All tests pass; `TestE2EWebSearchSearXNG` skipped (no SearXNG configured). |

The first run shared the single local endpoint with the headless script. The same run passed alone, so the likely cause is load on the endpoint (inferred, not measured).

## Headless

| Model | T1 tools | T2 subagent | T3 JSONL multi-turn |
|---|---|---|---|
| local-openai | Pass (on re-run) | Pass | Pass |
| local-direct-anthropic | Pass | Pass | Pass |

The first local-openai run failed T1 with exit 124 (timeout) while the E2E suite was running on the same endpoint. The re-run alone passed all three.

## Compaction

| Model | Result |
|---|---|
| local-openai | Pass. 7 summaries, each describes the earlier turns, files and pending work. Files notes1..4 only. |
| local-direct-anthropic | Pass. 10 summaries, same. Files notes1..4 only. Summary 2 and 3 repeat a write of notes2/notes1 (model behaviour, not a compaction error). |

## TUI streaming (tmux, 120x45, local-openai)

Main view. Prompt asked for a guide of at least 25000 characters with Go code blocks, lists and tables, no tools.

- Captured the pane every 2 s while streaming: 96 captures over 211 s.
- Reply in the session JSONL: 59474 characters, 29 code fences, 16 table separator rows. The model stopped at the output token limit (16384 tokens, stop reason `length`), and the TUI showed the notice "Response cut off".
- Flicker or blank frames: every capture had the status bar and a filled body; none was blank or partial.
- Stuck frame: with the spinner line removed, all 95 consecutive captures were different. No frame repeated while the model was generating.
- Final screen against the JSONL: the last visible text of the screen matches the end of the reply (`## 24. Pattern Reference`, table row `| Pattern | Shape | Terminates via | Failure`).
- Fresh redraw: `--resume` in the same dir shows the same tail. The only differences are the live TPS footer line, the cursor marker on the last entry, and the top line differs by one (the screen scroll position was not controlled).

Subagent view. Prompt asked the model to call the subagent tool once for a long answer (approved with `1`, then Ctrl+Right to focus the subagent).

- 150 captures at 0.2 s intervals while the subagent streamed, then captures at 1 s until it finished (295 in total): every one had the status bar and every non-spinner frame was different. No blank, partial or stuck frame.
- Subagent reply in `...-sgm6ujdj-sub-1.jsonl`: 54622 characters, 49 code fences. It was also cut off at the token limit. The screen tail matches the JSONL tail (`... so \`stderrors.Is\` cannot`).
- Back in the main view the tool result shows `returned` with `+1523 earlier lines (enter to expand)`, and the main session continued.
- `/quit` ended both sessions; `tmux has-session` fails and no gohome process remains.

Not a full-scrollback comparison: tmux only captures the visible screen, so I compared the visible tail and the resume redraw, not every line of the reply. Flicker at frame level cannot be seen through `capture-pane`; it shows only as blank or partial captures, and there were none.

## Item 98 comment fix

The `Frontend.Emit` doc comment fix named in item 98 was done in Task 12 (`gohome/internal/tui/frontend.go`).

## Bugs found

None in this branch. Not tested here: the approval, model switch and mouse selection checks from the skill (not changed by this branch), the Windows Terminal and iTerm2 checks, a base-binary comparison of the streaming run (not needed, nothing failed).
