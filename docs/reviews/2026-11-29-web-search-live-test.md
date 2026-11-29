# Live test: web search and web fetch (HEAD ca310f9)

Branch `feat/web-search`. Binary tested: branch build vs a `main` build. Endpoints are local (192.168.x.x). LLM models: `local-openai`, `local-direct-anthropic`. SearXNG: `http://192.168.50.210:8081` (local, JSON format on). TODO step 5.

## Static checks
| Check | Result |
|---|---|
| `go vet ./gohome/...` (plus `-tags e2e` for the e2e package) | Pass |
| `go test -count=1 ./gohome/...` | Pass |
| `golangci-lint` v2.15.0 (CI version) | Pass (0 issues) |
| Golden snapshots | One new file (`web_fetch_approval_prompt.golden`), no existing file changed |

## Build
| Check | Result |
|---|---|
| Branch and base build | Pass |
| Size, unstripped darwin | base 16,825,074 bytes, branch 16,987,506 bytes (+162 KB) |
| Cross-builds with release flags (limit 25 MB) | Pass: linux/amd64 12.9 MB, darwin/arm64 12.4 MB, darwin/amd64 13.1 MB, windows/amd64 17.6 MB |
| Deps vs main | New: `golang.org/x/net` v0.63.0. Bumped: `golang.org/x/sys` 0.49.0 to 0.50.0 (x/net minimum) |
| govulncheck | Same result on branch and base: 2 Go standard library advisories, nothing in imported modules |

## E2E (`go test -tags e2e`, `GOHOME_E2E_SEARXNG` set)
All 12 tests pass, including the new `TestE2EWebSearchSearXNG` (search returns hits, first hit fetched).

## Headless (headless.sh)
| Model | T1 tools | T2 subagent | T3 multi-turn |
|---|---|---|---|
| local-openai | Pass | Pass | Pass |
| local-direct-anthropic | Pass | Pass | Pass |

## Compaction (compact.sh)
| Model | Result |
|---|---|
| local-openai | Pass (3 summaries, all describe earlier turns) |
| local-direct-anthropic | Pass (5 summaries, all describe earlier turns) |

## Web tools, headless (`--yolo`, project settings with only a `webSearch` block)
Tool calls were checked in the session logs, including subagent logs.

| Check | local-openai | local-direct-anthropic |
|---|---|---|
| W1 `web_search` then `web_fetch` | Pass (calls: web_search, web_fetch; reply "A Tour of Go") | Pass (calls: web_search, web_fetch; reply "The Go Programming Language") |
| W2 `web_fetch` on `http://127.0.0.1:1/` is refused | Pass: `address 127.0.0.1 is blocked (private or local network)` | Pass, same error |
| W3 subagent uses both tools | Pass (subagent log: web_search, web_fetch) | Pass (subagent log: web_search, web_fetch) |
| W4 no `webSearch` config: tools absent | Pass (edit, read, shell, subagent, write) | Pass, same list |

## TUI (tmux, 120x45, local-openai, then local-direct-anthropic on resume)
| Check | Result |
|---|---|
| `web_search` approval shows the query | Pass: `web_search: golang generics tutorial` |
| `web_search` option 2 label | Pass: `[2] Allow always  (every web_search call)` |
| `web_fetch` approval shows the URL | Pass: `web_fetch: https://go.dev/` |
| `web_fetch` option 2 label, no `(e edit)` | Pass: `[2] Allow always  (every web_fetch call)` |
| `e` on the `web_fetch` prompt | Pass: does nothing, prompt unchanged |
| `[3] Deny` on `web_fetch` | Pass: timeline shows `web_fetch: https://go.dev/ -> ERROR: Tool call denied by user.` |
| `[1] Allow once` on `web_fetch` | Pass: model replied "The Go Programming Language" |
| Shell prompt unchanged | Pass: `[2] Allow always  ^ls  (e edit)`; Esc denied |
| No whitelist file written | Pass (`.gohome/` holds only `settings.json`) |
| `/model local-direct-anthropic` keeps `~/.gohome/settings.json` unchanged | Pass (hash unchanged) |
| `/quit` ends the session and process | Pass |
| `--resume` reopens the same session | Pass: one JSONL file; model recalled the earlier fetched title |

## Not tested
- `[2] Allow always` (writes to the whitelist), as the test rules say.
- Status bar text after `/model` was not captured on screen (only the settings hash was checked). The branch does not touch this code.
- Markdown and code rendering in the TUI. The branch does not touch rendering.
- Non-UTF-8 pages (known gap, FOLLOWUP_TASKS item 72).

## Bugs
None found.

## Scratch dirs
`/tmp/gh-bin.TFzJ`, `/tmp/gh-work.JhKd`, `/tmp/gh-work.wVNS`, `/tmp/gh-proj.cznm`, `/tmp/gh-proj.JEVs`, `/tmp/gh-web.esIh`, `/tmp/gh-web.luOk`, `/tmp/gh-tui.57Yj`, plus the web test script in `/tmp/gh-webtest-scripts`.
