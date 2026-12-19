# Simplify and binary size review (2026-12-15)

This is a review only: nothing in the code was changed. Six subagents reviewed all of `gohome/` at `main` commit `eb7e7ae`, three at a time:

- **Part A:** binary size and dependencies, for the whole program.
- **Parts B to E:** one group of production packages each.
- **Part F:** the test code.

A `deadcode` run on darwin was also used. Items that were already proposed or turned down in `docs/old/2026-12-09-simplify-review.md`, `docs/old/2026-12-11-simplify-review.md` and `docs/reviews/2026-12-12-code-quality-review.md` are not repeated.

Each part keeps its own IDs. Outside a part, an ID carries its part letter: A-S1 is S1 in part A, and B-T1 is T1 in part B. Two IDs are used twice: P1 appears in both part B and part E, and part C's size note S1 is the same item as A-B2.

## How it was checked

- **Size numbers:** every number comes from a build an agent ran, with `-ldflags "-X main.version=dev"`. The host was darwin/arm64, with cross-builds for windows/amd64, darwin/amd64 and linux/amd64. Experiments ran in exported copies of HEAD in a scratch folder.
- **Trial changes:** parts A (S1 to S4), B (T1 to T7), D (L1 to L4) and E (M1 to M4) applied their main findings in a scratch copy. There, all of the following passed:
  - `go vet`, also with `GOOS=windows`;
  - `go test`;
  - `golangci-lint`;
  - regenerating the golden files and `docs/design`, with no diff.

  Part F ran its changed tests with `go test -overlay`.
- **The repo:** `git status` was checked after each batch, and the working tree was unchanged.

## Summary

### Binary size

| Build (at `eb7e7ae`) | Bytes |
|---|---|
| darwin/arm64 unstripped | 20,481,714 |
| darwin/arm64 stripped (`-s -w`) | 15,463,330 |
| windows/amd64 unstripped | 21,676,544 |
| darwin/amd64 unstripped | 21,591,248 |
| linux/amd64 unstripped | 21,218,478 |

- **The tightest target is windows/amd64.** It is at 21,168 KB of the 22,528 KB guard, which leaves 1,360 KB. It stays unstripped by the AGENTS.md rule, so its 4.2 MB of debug info stays too.
- **Where the size goes:**
  - DWARF and the symbol table: 5.0 MB of the darwin/arm64 unstripped build.
  - chroma: 4.58 MB. Its `lexers` package alone is 2.85 MB.
  - `net/http` and crypto: about 1.3 MB.
  - `golang.org/x/text` charset encodings, for `web_fetch`: 0.92 MB.
  - gohome's own code: about 0.6 MB.
- **Code clean-up will not fix the size.** All the code simplifications in parts B to E together change the binary by a few KB (part D: -10 KB on Windows; part E: -2.5 KB on Windows). The size is in the dependencies.
- **No behaviour change:** A-S1 to A-S4 save 650 KB (659 KB on Windows). That raises Windows headroom to about 2,000 KB.
  - A-S1: copy chroma's 256-colour formatter (322 KB).
  - A-S2: copy the monokai style (187 KB).
  - A-S3: build with `-trimpath` (83 KB).
  - A-S4: build the goldmark parser without the HTML renderer (42 KB).

  A-S5, chroma lexers stored gzip-compressed, saves about 1.5 MB more. The cost is a chroma fork and about 6 to 8 ms more at startup.
- **These would lose features (for information only):**
  - A-B1, fewer highlighted languages: 2.2 to 2.7 MB.
  - A-B2 (the same as C-S1), dropping or narrowing charset decoding in `web_fetch`: 0.8 to 0.9 MB.
- **Checked and clean:**
  - No test-only module is in the binary.
  - Nothing turns off the linker's dead-code removal.
  - gohome has no `go:embed`.
  - The Unicode width libraries and `atotto/clipboard` come in through the charm packages anyway.
  - cgo makes no size difference.
  - DWARF is already compressed.
  - The clipboard files for other OSes add 0 bytes (D-L6).

### Code simplifications (no behaviour change)

| Part | Scope | Findings | Production lines removed (approx) |
|---|---|---|---|
| B | `internal/tui` | T1 to T10. T3 is a speed fix: 3.38 ms to 0.10 ms per frame for a tall selected entry. | 85 |
| C | `agent`, `guard`, `autoclass`, `tools` | G1 to G7 | 45 |
| D | `llm`, `vision`, `image`, `clipboard` | L1 to L5 (L5 is optional) | 100 |
| E | `cmd/gohome`, `config`, `session`, `headless`, `sysprompt` | M1 to M5 | 35 |
| F | test code | X1 to X11 | about 460 test lines, and about 4.9 s of test time |

The code is already lean after the earlier passes: about 265 production lines out of about 25,000, mostly small items. The most useful items:

- **B-T1:** the spinner's cancel callback is always the same, so it can go.
- **B-T2:** the `/config` choice passes through three Model fields.
- **B-T3:** the selection style is applied to cut-off lines on every frame.
- **C-G1:** one helper replaces 8 "write to the session file if there is one" blocks.
- **C-G2:** three results or methods that only tests read.
- **D-L1:** the stream translators can run as iterators, which saves one goroutine and one channel per request. RESOLVED in v1.0.0-dev5 (#101).
- **D-L2:** `Request.Retry` can become a retry limit.
- **E-M1:** one loader for `--resume` and `--session`.
- **F-X1 to F-X3:** these cut test time.

### Problems found that change behaviour (not clean-ups)

- **B-P1:** some scroll positions lag one line (`chat.go:299`). In a test timeline, 8 of 121 scroll positions repeat the previous frame. RESOLVED in v1.0.0-dev4 (#97).
- **B-P2:** Up on a tall entry jumps to its top while the view follows the bottom (`model_keys.go:178-181`). RESOLVED in v1.0.0-dev4 (#97).
- **E-P1:** the Windows manifest has never been embedded. `versioninfo.json:38` uses the key `ManifestFilename`, but goversioninfo reads `ManifestPath`. The committed `.syso` holds only the version info, and `docs/old/windows-defender.md:22` says otherwise. RESOLVED in v1.0.0-dev4 (#97).
- **D-L3:** flowchart node `t_stream` is anchored to `common.DoWithRetry`, which only tests call. RESOLVED in v1.0.0-dev4 (#97).
- **F-X5:** `TestRun_CancelMidTurn` and the "cancelled" case of `TestSpawnEndReasons` sleep 20 ms and then cancel. A cancel that lands before `Run` reaches `Turn` makes them fail. This is a test flake, not a product bug. RESOLVED in v1.0.0-dev4 (#97).

## Decisions needed

1. **Charset decoding in `web_fetch` (A-B2, C-S1).** Keep it as it is (nothing lost), or narrow or drop it to save 0.8 to 0.9 MB. Narrowing undoes the #84 fix for some pages. If it is done, record it in an ADR next to ADR-021.
2. **Syntax highlighting (A-S5, A-B1, follow-up 54).** Three options:
   - keep it as it is;
   - store the lexers compressed: all languages stay, but there is a fork to maintain and startup is slower;
   - cut the language set: up to 2.7 MB saved, but other languages show as plain text.
3. **Windows manifest (E-P1).** Remove the unused manifest file and key and correct the doc (no behaviour change). Or embed the manifest as intended, which needs a Windows test and a Defender scan.
4. **`-trimpath` (A-S3).** Panic traces in the debug log would show module paths. Its effect on Windows Defender heuristics was not measured.
5. **Guard mode as one value (C-G4).** Medium risk, because it is safety code.
6. **Stream translators as iterators (D-L1).** This changes the design of 12-12 D3 and C1, so decide them together.
7. **B-P1 and B-P2.** Small scroll fixes that change behaviour. Suggested as follow-up items.

No finding contradicts an ADR. A-B2 would need a new ADR if it is chosen. C-G4 does not touch the denylist, and D-L2 keeps ADR-010.

## Decisions (2026-12-15)

1. **Charset decoding:** kept as it is. A-B2 and C-S1 are not done.
2. **Syntax highlighting:** keep every language, and store the lexers compressed (A-S5). The 6 to 8 ms more at startup is accepted. A-B1 is not done.
3. **Windows manifest (E-P1):** option (a). `gohome.manifest` and the `ManifestFilename` key are removed, and `docs/old/windows-defender.md` is corrected. The exe does not change. Follow-up 67 checks whether Windows Defender still flags gohome.
4. **`-trimpath` (A-S3):** skipped for now.
5. **C-G4 and D-L1:** left as decisions for later (follow-ups 65 and 66). D-L1 was done in #101 (v1.0.0-dev5).
6. **Problems found:** to be fixed: B-P1, B-P2, D-L3 (the `t_stream` anchor) and F-X5. The B-T3 speed fix is to be done too. All of them were done in #97 (v1.0.0-dev4).
7. **Other size items:** A-S1, A-S2 and A-S4 (the copied chroma formatter and style, and the goldmark parser change; about 550 KB together) are not done.
8. **Low-risk clean-ups:** added to `docs/TODO`:
   - B-T1, T2, T4 to T8 and T10;
   - C-G1 to G3, and G5 to G7;
   - D-L2, L4 and L5;
   - E-M1 to M5 (M5 option (a));
   - F-X1 to X4, and X6 to X11.

   B-T9 is medium risk and is not added.

## Suggested order

1. **Size with no behaviour change:** A-S1, A-S2 and A-S3, then A-S4 if wanted. Add a permanent equivalence test for each copy (test files can import the full chroma and goldmark packages without growing the binary).
2. ~~**Low-risk clean-ups, one commit per package group:**~~ Done in #97 (v1.0.0-dev4).
   - ~~B-T1 to B-T7 (already tried in a scratch copy);~~
   - ~~C-G1 (before or with 12-12 C5 to C8), C-G2, C-G3, and C-G5 to C-G7;~~
   - ~~D-L2 to D-L4 (move the `t_stream` anchor and regenerate `docs/design` in the same commit);~~
   - ~~E-M1 to E-M4.~~
3. ~~**Tests:** F-X1 to F-X3 (speed), then F-X5 (the race), then the rest.~~ Done in #97 (v1.0.0-dev4).
4. **Medium risk, after a decision:** C-G4, ~~D-L1 (with 12-12 D3 and C1)~~ (done in #101, v1.0.0-dev5), and B-T9.
5. **After each step:**
   - `go vet ./gohome/...`, also with `GOOS=windows`;
   - `golangci-lint run ./gohome/...`;
   - `go test -race ./gohome/...`;
   - the golden files and `docs/design` regenerate with no diff;
   - the size guard;
   - the `gohome-full-test` skill for agent and TUI changes.

The parts below mention copied code, equivalence tests and trial commits in the session scratch folder (`/private/tmp/claude-501/...`). That folder is temporary and may already be gone. Each finding describes its change in enough detail to redo it.

## Part A: Binary size and dependencies (whole program)

Review only. Nothing in the repository was changed. All numbers come from builds of commit `eb7e7ae` (Go 1.26.12) made on a darwin/arm64 host, in an exported copy of the tree. Cross-builds were used for windows/amd64 and darwin/amd64. Byte deltas are "variant minus baseline"; KB in the headroom table uses the guard's own formula (bytes / 1024, rounded down).

### Summary

Baseline (`-ldflags "-X main.version=dev"`):

| Build | Bytes |
|---|---|
| darwin/arm64 unstripped | 20,481,714 |
| darwin/arm64 stripped (`-s -w`) | 15,463,330 |
| windows/amd64 unstripped | 21,676,544 |
| darwin/amd64 unstripped | 21,591,248 |
| linux/amd64 unstripped | 21,218,478 |

Size guard (22528 KB) headroom. CI (`gohome-ci.yml`) measures all four targets unstripped. The release (`release.yml`) strips linux and darwin and leaves Windows unstripped.

| Target, as the guard sees it | KB | Headroom |
|---|---|---|
| CI windows/amd64 (unstripped) | 21168 | **1360 KB** (smallest) |
| CI darwin/amd64 (unstripped) | 21085 | 1443 KB |
| CI linux/amd64 (unstripped) | 20721 | 1807 KB |
| CI darwin/arm64 (unstripped) | 20001 | 2527 KB |
| Release windows/amd64 (unstripped) | 21168 | 1360 KB |
| Release darwin/amd64 (stripped) | 15956 | 6572 KB |
| Release linux/amd64 (stripped) | 15680 | 6848 KB |
| Release darwin/arm64 (stripped) | 15100 | 7428 KB |

The CI paths differ from the local ones, so CI numbers may differ by a few KB. My windows/amd64 number from the repo path (21,673,984 bytes) is close to follow-up 34's 21172 KB.

Top savings, darwin/arm64 unstripped:

- **Group A (no behaviour change), four low-risk items together (S1 to S4): 650,368 bytes** (599,984 stripped, 658,944 Windows). After them, Windows headroom goes from 1360 KB to 2003 KB.
- **Group A with a forked, compressed chroma lexer store added (S5): 2,151,056 bytes** (2,102,304 stripped, 2,149,888 Windows). This keeps every language, but startup is slower and the fork has to be maintained.
- **Group B (would lose features, for information only):** fewer chroma languages saves 2.2 to 2.7 MB more. Dropping legacy charset decoding in `web_fetch` saves about 0.93 MB.

About a quarter of the unstripped binary is DWARF and the symbol table: 5,018,384 bytes on darwin/arm64 (unstripped minus stripped). AGENTS.md forbids strip flags on Windows, so that part stays in the tightest target.

### Biggest contributors

"Measured" means I built a variant without the item. "nm" means a `go tool nm -size` sum by package. On Mach-O, nm sizes come from address gaps, so they are rough.

| Package or module | Approx bytes | How | Why it is linked in | gohome code that pulls it in |
|---|---|---|---|---|
| DWARF and symbol table | 5,018,384 | measured (unstripped minus stripped) | debug info in unstripped builds | build flags |
| `runtime` (includes pclntab, 3.3 MB) | ~6.6 MB | nm | always | - |
| chroma `lexers` (279 embedded XML files, 1,975,839 bytes raw, plus 23 Go-coded lexers) | 2,853,792 | measured (fallback lexer only) | importing the package registers all 297 lexers at init | `internal/tui/markdown.go:11, 450, 453` |
| `golang.org/x/text/encoding/*` + `htmlindex` + `language` | 922,544 | measured (charset removed) | `charset.NewReader` looks labels up in `htmlindex`, which links every WHATWG encoding, CJK encode tables included | `internal/tools/web_fetch.go:20, 148` |
| `crypto/*`, `net`, `net/http` | ~1.3 MB | nm | LLM clients, web_search, web_fetch, TLS | `internal/llm/*`, `internal/tools/web_*.go` |
| chroma `formatters` + `formatters/html` + `formatters/svg` (with a 238 KB embedded Liberation Mono font) | 322,512 | measured | the `formatters` package registers html and svg at init; gohome only uses `terminal256` | `internal/tui/markdown.go:10, 413` |
| charm stack (bubbletea, lipgloss, ultraviolet, x/ansi, bubbles) | ~336 KB | nm | TUI | `internal/tui/*` |
| `clipperhouse/uax29` graphemes (197 KB table) | ~220 KB | nm | x/ansi, displaywidth, go-runewidth | through bubbletea and lipgloss |
| `dlclark/regexp2` | ~211 KB | nm | chroma lexer rules | through chroma |
| goldmark (parser, ast, util, extension) | ~205 KB | nm | markdown parsing | `internal/tui/markdown.go:13-17, 29` |
| chroma `styles` (77 embedded XML styles, 159,537 bytes raw) | 187,024 | measured | the package parses all 77 styles at init; gohome only uses `monokai` | `internal/tui/markdown.go:12, 412` |
| `image/*` + `golang.org/x/image` (webp, vp8, vp8l, draw) | ~212 KB | nm | ADR-022 image input | `internal/image/image.go` |
| gohome's own packages and `main` | ~616 KB | nm | - | - |
| goldmark root + `renderer/html` + extension renderers | 41,712 | measured | `goldmark.New` and `var defaultMarkdown = New()` build an HTML renderer that is never used | `internal/tui/markdown.go:13, 15, 29` |

Checked and clean:
- Test-only modules (`charmbracelet/x/exp/golden`, `teatest`, `go-udiff`) are not in the binary (`go version -m`).
- Nothing turns off the linker's dead-code removal. `text/template` and `html/template` are not in the import graph, and `reflect.Value.Method`, `MethodByName` and `(*rtype).Method` are absent from the symbol table.
- gohome has no `go:embed`. Its largest function is `agent.(*Agent).Turn` (8 KB), and its largest data is `tui.tlTheme` (16 KB, BSS, so no file bytes). Its 30 generic instances total 7.4 KB.

### Findings, ranked by saving

Columns: darwin/arm64 unstripped / darwin/arm64 stripped / windows/amd64 unstripped (and darwin/amd64 unstripped, because that is the second-tightest CI target).

#### Group A: no behaviour change

##### S5. Store chroma's lexer XML gzip-compressed (forked `lexers` package) -- RESOLVED in v1.0.0-dev4 (#97)

- **What pulls it in:** `internal/tui/markdown.go:11` (`lexers` import), `:450` (`lexers.Get`). chroma embeds 1.98 MB of raw XML (`lexers/lexers.go:10`, `//go:embed embedded`).
- **Change:** keep a copy of chroma's `lexers` package (23 Go files, about 176 KB of source) with each XML file stored as `.xml.gz`. A small `fs.FS` wrapper decompresses a file while it is read, with a pooled `gzip.Reader`. chroma's lazy rule loader already accepts `.xml.gz` (`serialise.go:196-215`), but its config reader at registration (`fastUnmarshalConfig`, `serialise.go:89`) does not, so the wrapper is needed. An upstream chroma change could make the fork smaller.
- **Measured saving (on top of S1 to S4):** 1,500,688 / 1,502,320 / 1,490,944 (darwin/amd64 1,489,024).
- **Behaviour kept:** all 297 lexers register, the same as upstream. chroma's test samples tokenise without error for all 153 lexers that have one. All tui tests pass.
- **Cost, measured with `GODEBUG=inittrace=1 gohome --version`:** lexer init goes from 2.2 to 2.9 ms up to 8.5 to 11 ms, and its allocations from 2.7 MB to 4.1 MB. This runs at every start, headless included, and goal 5 asks for low CPU and RAM. A simpler wrapper that decompresses whole files cost 10 ms and 19.4 MB.
- **Risk:** medium. The fork must be updated on every chroma upgrade.
- **Verify:** check the lexer count against upstream (297) in a test. Tokenise chroma's `lexers/testdata` for every lexer. Run the golden tests, `BenchmarkStreamingRender`, and the inittrace check.

##### S1. Local copy of the 256-colour formatter (drop `chroma/v2/formatters`)

- **What pulls it in:** `internal/tui/markdown.go:10, 413`, `formatters.Get("terminal256")`. Importing `formatters` also registers the HTML formatter and the SVG formatter, which embeds a Liberation Mono WOFF font as a string (`formatters/svg/font_liberation_mono.go`, 238 KB of source).
- **Change:** copy `ttyTables[256]`, `entryToEscapeSequence`, `findClosest`, `styleToEscapeSequence`, `clearBackground`, `indexedTTYFormatter.Format` (chroma `formatters/tty_indexed.go`) and `writeToken` (`tty_truecolour.go`) into `internal/tui`. That is about 250 lines, mostly the colour table. Keep chroma's MIT notice. Set `highlightFormatter = &indexedTTYFormatter{tty256Table}`. Three `errcheck` findings in the copied `writeToken` need a small fix (write with `io.WriteString` and ignore the result; the output is the same).
- **Measured saving:** 322,512 / 299,584 / 346,112 (darwin/amd64 348,688). Also 0.06 ms and 34 KB less at init.
- **Behaviour kept:** byte-identical output. A throwaway test compared chroma's `formatters.TTY256` with `styles.Get("monokai")` against the local copies, on 10 languages, 20 runs each: no difference. All tui tests and golden files pass. `docs/design/*.html` regenerate byte-identical.
- **Risk:** low. A chroma upgrade will not update the copy, but this code rarely changes.
- **Verify:** `go test ./gohome/internal/tui/`. Keep a permanent test that compares the copy with `formatters.TTY256`; test files can import the full chroma packages without growing the binary. Regenerate `docs/design` (expect no diff). Check that `go list -deps ./gohome/cmd/gohome | grep chroma` no longer lists `formatters`. Manually, compare code-block colours with the old binary.

##### S2. Local copy of the monokai style (drop `chroma/v2/styles`)

- **What pulls it in:** `internal/tui/markdown.go:12, 412`, `chromastyles.Get("monokai")`. The `styles` package embeds and parses all 77 XML styles at init (`styles/api.go:12-39`).
- **Change:** put `monokai.xml` (1,306 bytes) in a Go string constant and build the style with `chroma.MustNewXMLStyle(strings.NewReader(...))`.
- **Measured saving (S1 + S2 minus S1):** 187,024 / 182,528 / 174,592 (darwin/amd64 177,408). Startup also drops by 2.7 ms and 1.9 MB (39,890 allocations) of init work.
- **Behaviour kept:** the same entry for all 88 standard token types (test). Combined output with S1 is byte-identical (see S1).
- **Risk:** low.
- **Verify:** the same tests as S1, plus a test that compares `Get(t)` for every `chroma.StandardTypes` entry with `styles.Get("monokai")`.

##### S3. Build with `-trimpath`

- **What pulls it in:** absolute source and module-cache paths in the file tables and DWARF.
- **Change:** add `-trimpath` to `.github/workflows/gohome-ci.yml:71` and `:95`, and `.github/workflows/release.yml:69`. Optionally add it to `AGENTS.md:9` and `README.md:53`.
- **Measured saving (built from the repo path):** 82,592 / 82,560 / 87,040. From the longer scratch path: 82,592 / 82,560 / 90,624 (darwin/amd64 94,256).
- **Behaviour kept:** `--version` is unchanged, because `vcs.revision` and `vcs.modified` are still recorded (checked with `go version -m`). What changes: panic stack traces in the debug log (`internal/agent/run.go:375`) show `github.com/jhyoong/GoHome/gohome/...` instead of absolute build paths, and builds become reproducible across machines. Effect on Windows Defender heuristics: not measured. Symbols are kept, so this is not stripping.
- **Risk:** low.
- **Verify:** the size guard step. Check that `go version -m dist/gohome-*` shows `-trimpath=true` and a `vcs.revision`, and that `./bin/gohome --version` shows the commit.

##### S4. Build the goldmark parser without the HTML renderer

- **What pulls it in:** `internal/tui/markdown.go:29`, `goldmark.New(goldmark.WithExtensions(extension.Table)).Parser()`. The goldmark root package also has `var defaultMarkdown = New()` (`markdown.go:27` in goldmark), and `extension` imports the root. So the HTML renderer and the table HTML renderer stay linked while either package is imported.
- **Change:** build `mdParser` with `parser.NewParser` and the default block, inline and paragraph parsers. Add a local copy of the table paragraph and AST transformers (goldmark `extension/table.go` lines 18-25 and 124-342, about 230 lines, MIT). Drop the `goldmark` and `goldmark/extension` imports. `extension/ast` stays.
- **Measured saving:** 41,712 / 35,280 / 49,152 (darwin/amd64 49,584).
- **Behaviour kept:** identical AST dumps (kinds, line segments, text, table alignments) on 866 samples: the CommonMark spec examples, goldmark's own extension tests (table included), and about 200 repo docs. All tui tests pass. One staticcheck hint (De Morgan) in the copy needs a small fix.
- **Risk:** low to medium. The copied parser code has to follow goldmark upgrades. Low value.
- **Verify:** keep an AST comparison test against `goldmark.New(...).Parser()` in a test file. Run the golden files. Manually check a reply with a table.

**All of group A together.** Measured: S1 to S4 save 650,368 / 599,984 / 658,944 (darwin/amd64 665,840). Adding S5 brings it to 2,151,056 / 2,102,304 / 2,149,888 (darwin/amd64 2,154,864). In the S1 to S4 state, `go vet ./gohome/...`, `GOOS=windows go vet ./gohome/...`, `go test ./gohome/...` and the design page regeneration all passed with no diff. `golangci-lint` reported only the 4 issues in the copied code noted above. Dependency effect: S1, S2 and S4 drop the packages `chroma/v2/formatters`, `formatters/html`, `formatters/svg`, `chroma/v2/styles`, `goldmark`, `goldmark/extension`, `goldmark/renderer` and `renderer/html` from the binary. go.mod does not change.

#### Group B: would change behaviour (for information only; the user has said no functionality may be lost)

##### B1. Fewer chroma languages. Loses syntax colours for the dropped languages

- **What pulls it in:** `internal/tui/markdown.go:11, 450`. Importing chroma's `lexers` package registers all of its lexers, so a smaller set means gohome builds its own `chroma.LexerRegistry` from copies of the chosen XML files and Go lexers (`go.go`, `html.go`, `markdown.go`, ...). That is the same kind of copy as S5.
- **Languages the project needs:** code fences in the repo's own files are `go` (1135), `bash` (435), `json` (29), `sh` (14), `markdown` (12), `powershell` (5), `yaml` (4), and `xml`, `python`, `jsonl`, `jsonc` (1 each). Windows uses PowerShell (ADR-016). But gohome is a general coding agent, and the model answers in whatever language the user works in, so there is no fixed list.
- **Measured saving (on top of S1 to S4):**
  - Small set, 17 lexers: Go, Go templates, HTML, CSS, JavaScript, Bash, Bash session, JSON, YAML, PowerShell, XML, Python, Diff, Markdown, plaintext, plus the Go-coded Go, HTML and Markdown lexers. Saves 2,732,432 / 2,618,160 / 2,743,296 (darwin/amd64 2,772,720). The aliases `sh`, `zsh`, `shell`, `console`, `ps1`, `pwsh`, `yml`, `md`, `py`, `patch`, `jsonl` and `jsonc` still resolve. `ts`, `tsx`, `rust`, `c`, `cpp`, `java`, `sql`, `toml`, `dockerfile` and `makefile` do not.
  - Medium set, 75 lexers: the small set plus C, C++, C#, Java, TypeScript, React (JSX/TSX), Rust, Ruby, PHP, SQL, MySQL, PostgreSQL, TOML, INI, Docker, Makefile, CMake, Kotlin, Swift, Scala, Lua, Perl, R, Dart, Elixir, Erlang, Haskell, Zig, Nix, Terraform, HCL, Protobuf, GraphQL, Vue, Objective-C, Batch, Fish, Nginx, properties, Groovy, OCaml, Clojure, Julia, MATLAB, systemd, GAS, NASM, Awk, VimL, TeX, CSV, SCSS, Sass, F#, VB.NET, Python 2 and tcsh. Saves 2,218,576 / 2,122,112 / 2,264,064 (darwin/amd64 2,291,504).
  - Fallback lexer only, no colours at all (on top of S1 and S2): 2,853,792 / 2,735,440 / 2,893,824.
  - Startup: lexer init drops from 2.4 to 2.9 ms and 2.7 MB to 0.70 ms and 725 KB (medium set), or 0.23 ms and 183 KB (small set).
- **What the user loses:** a code block in a dropped language shows as plain, uncoloured text. It does not crash: `lexers.Get` returns nil and gohome uses `lexers.Fallback` (`markdown.go:450-453`), and fences nested in markdown blocks also fall back (chroma `emitters.go:157-171`).
- **Risk:** medium. A kept lexer that delegates to a dropped one (`<using lexer="...">`) panics when it tokenises (chroma `emitters.go:194-201`), and `highlightUncached` has no `recover`. The set must include those dependencies: html needs css and javascript, docker needs bash and json, makefile and bash_session need bash, markdown needs yaml, and go needs go_template and html. Both sets passed a tokenise test over chroma's samples (12 lexers in the small set and 44 in the medium set have samples).
- **Verify:** a test that tokenises chroma's `lexers/testdata` for every kept lexer, and an alias test. Manually, send fences for kept and dropped languages in the TUI. Follow-up 54 already asks whether to keep highlighting.

##### B2. Drop legacy charset decoding in `web_fetch`. Loses non-UTF-8 page decoding

- **What pulls it in:** `internal/tools/web_fetch.go:20` (import), `:147-157` (`decodeCharset`), called at `:218` and `:223`. `go mod why -m golang.org/x/text` gives `internal/tools`, then `x/net/html/charset`, then `x/text/encoding`.
- **Measured saving:**
  - No decoding at all: 922,544 / 833,456 / 932,352 (darwin/amd64 940,000). On top of S1 to S4: 939,104 / 833,488 / 931,840. `golang.org/x/text` leaves the binary, and an offline `go mod tidy` in the copy also removed it from go.mod.
  - Keep the single-byte charmaps and UTF-16, drop Japanese, Chinese and Korean: 796,160 / 715,376 / 790,528 (darwin/amd64 798,176). This was measured with a simpler decoder that reads the charset only from Content-Type. A real version also needs the meta-tag prescan (`x/net/html` is already linked) and the WHATWG label table, so its saving would be a little smaller (not measured).
- **What the user loses:** pages and `text/*` responses in ISO-8859-x, Windows-125x, Shift_JIS, EUC-JP, ISO-2022-JP, GBK/GB18030, Big5, EUC-KR or UTF-16 would no longer be converted. `cleanText` drops invalid UTF-8 bytes, so their non-ASCII characters would disappear, or show as wrong characters where the bytes happen to form valid UTF-8. With the partial option, only the CJK encodings are lost. This would undo the #84 fix (`CHANGELOG.md:121`). The CJK encode tables (about 0.5 MB in nm) are linked even though only decoding is used, because each x/text encoding package builds its value with both halves at init; they cannot be dropped without forking x/text.
- **Risk:** low technically, but it is a feature loss.
- **Verify:** `TestWebFetch_Charset` (`internal/tools/web_fetch_test.go:224`): 3 of its 4 cases would fail with no decoding, and the Shift_JIS meta case would fail with the partial option.

**Group B combined, for scale (on top of S1 to S4):** small lexer set plus no charset gives 4,305,376 / 4,051,632 / 4,334,592 (Windows 17,341,952 bytes). Medium set plus no charset gives 3,808,000 / 3,555,584 / 3,853,312.

### Looked at and left alone

- **Overlapping Unicode width libraries** (go-runewidth, rivo/uniseg, clipperhouse/displaywidth, clipperhouse/uax29): charm packages import all four (x/ansi, lipgloss, ultraviolet, bubbles textinput), so dropping gohome's own `uniseg` use saves nothing. The 2.2 MB `go-runewidth.strictWidthLUT` is BSS and built lazily, so it adds no file bytes.
- **atotto/clipboard:** bubbles `textinput` imports it too, so removing gohome's `ctrl+y` use (`internal/tui/model_keys.go:164`) saves nothing.
- **bubbles textinput** (about 27 KB in nm, `internal/tui/approval.go:7`): used for three fields, one with password echo. Replacing it would risk behaviour for little gain.
- **dlclark/regexp2 and encoding/xml:** chroma's core needs them while highlighting stays.
- **net/http, crypto/tls, x509, fips (about 1.3 MB in nm):** needed by the LLM clients and the web tools. No HTTP server code is linked. HTTP/2 cannot be removed with a build flag.
- **x/image and image/*:** required by ADR-022 (PNG, JPEG, GIF and WebP decode, and the CatmullRom resize at `internal/image/image.go:160`).
- **slices sort instances (91 KB in nm):** they come from encoding/json, regexp2, net/http, net and os, not from gohome.
- **cgo:** a `CGO_ENABLED=0` darwin/arm64 build has exactly the same size.
- **DWARF compression:** already on for all three formats (compressed debug sections present).
- **Windows resource** (`resource_windows.syso`, 884 bytes): negligible.
- **`-ldflags=-w` on Windows:** saves 4,197,888 bytes (21,676,544 to 17,478,656), but AGENTS.md and release.yml say no strip flags on Windows, because of antivirus heuristics. Not proposed.
- **`-gcflags=all=-l` (no inlining):** saves 2,025,104 unstripped and 1,200,304 stripped, but slows every hot path, which goes against goal 5.
- **Direct `colorprofile` and `x/ansi` lines in go.mod:** only test helpers import them, and they are in the binary through charm anyway. No size effect.

### Experiment files

The copied code and the throwaway equivalence tests used for S1, S2, S4 and B1 are kept outside the repo in `/private/tmp/claude-501/s/410349493993/scratchpad/variants/`:
- `chroma_tty256.go`, `chroma_monokai.go`, `goldmark_table.go`
- `zz_sizeexp_fmt_test.go`, `zz_sizeexp_style_test.go`, `zz_sizeexp_gm_test.go`, `zz_sizeexp_lex_test.go`

The measurement scripts are in `/private/tmp/claude-501/s/410349493993/scratchpad/scripts/`. The exported experiment copy and the build outputs were deleted.

## Part B: TUI (internal/tui, tui/style, tui/tuitest)

Repo `main` at `eb7e7ae`. Review only; nothing in the repo was changed. Line numbers refer to `eb7e7ae`.

### Summary

- The TUI is already lean after the two simplify passes. `golangci-lint` with `unused` (strict field and parameter settings), `unparam`, `dupl` (threshold 40) and `revive` found only small items. Every claim below was also checked by grep over the whole repo.
- Seven findings (T1 to T7) were tried out in a scratch copy of the repo, not in the repo itself. In that copy, `go vet ./gohome/...`, `go test ./gohome/...`, `GOOS=windows go vet ./gohome/internal/tui/...` and `golangci-lint run ./gohome/internal/tui/...` (0 issues) all pass. Regenerating the TUI golden files and `docs/design/*.html` there gives no diff. For T3 and T6, 11,088 chat frames (3 widths, every cursor position, 3 heights, many scroll positions) were compared byte for byte with the original code, and they are identical. T8 to T10 were not tried out.
- The best wins:
  - T1: the spinner's cancel callback is always `m.cancelRun`, so the callback can go.
  - T2: the `/config` actions pass their choice back to `Update` through three `Model` fields.
  - T3 (speed, not fewer lines): a selected entry gets the selection style on every one of its lines on every frame, also lines that are cut off. For a 1000-line expanded tool result that costs 3.38 ms per frame; with the fix it is 0.10 ms.
- Binary size: syntax highlighting with chroma is 4.58 MB of the 20.48 MB unstripped binary (4.10 MB of the 15.46 MB stripped one). Its `lexers` package alone is 2.89 MB (2.75 MB stripped). Making it smaller means losing highlighting for some languages, so this is a product decision (follow-up 54), not a cleanup. Numbers are in the "Binary size" section.
- Two small bugs were found on the way: P1, a scroll position that lags one line, and P2, Up on a tall entry that jumps to the top. Fixing them changes behaviour, so they are listed apart, as follow-ups.
- The gallery and flowchart generators are in `_test.go` files only (`gallery_test.go`, `flowchart_html_test.go`, `ansihtml_test.go`). No production package imports `tui/tuitest`. `colorprofile` is in the binary through lipgloss, not through `tuitest`.

### Findings, ranked by value

#### T1. The spinner's cancel callback is always `m.cancelRun` -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `spinner.go:22, 35-48, 67-70`. Callers: `model_agent.go:353`, `model_approval.go:300`, `model_submit.go:149`, `model_slash.go:112`, `model_keys.go:77`.
- **Now:**
  - `SpinnerComponent` has an `onCancel` field, plus `SetOnCancel`, `ClearOnCancel` and `HandleInput`.
  - Each of the four `spinner.Start(...)` calls is followed by `SetOnCancel(m.cancelRun)`, and `Stop` clears it.
  - On Esc Esc, `handleNormalKey` calls `m.spinner.HandleInput(msg)`. That checks for "esc" again (the caller already did) and calls `onCancel`.
  - `Render` shows "(Esc Esc to cancel)" only when `onCancel` is set.
- **Simpler:**
  - Remove the field and the three methods.
  - `model_keys.go:77` calls `m.cancelRun()`.
  - Remove the four `SetOnCancel` lines.
  - Build the hint once, as a package `var` next to `spinnerStyle`. This also stops `Render` from building a new lip gloss style on every frame.
- **Why behaviour stays the same:** in production the spinner is never active without `onCancel == m.cancelRun`. Every `Start` is paired with `SetOnCancel(m.cancelRun)`, and `Stop` clears both together. So "active" already means "hint shown, and Esc Esc runs `cancelRun`".
- **Lines:** about -16 (25 removed, 9 added).
- **Size:** none of note.
- **Risk:** low.
- **Verify:**
  - Tests to change: in `spinner_test.go`, drop `TestSpinnerHandleInput` and the no-callback case of `TestSpinnerRenderCancelHint`; in `input_test.go:76`, drop `SetOnCancel`.
  - These tests still pass: `TestDoubleEscCancelsRun`, `TestSlowEscPressesDoNotCancel` and `TestSpinnerHintMentionsDoubleEsc` in `input_test.go`, `activity_test.go:167`, and the goldens.
  - In the trial, regenerating `docs/design` gave no diff; `flowchart.html` shows the hint 12 times, all unchanged.
- **Anchors:** `handleNormalKey` and `resolveApproval` keep their names. No anchor moves.

#### T2. The `/config` actions hand their choice to `Update` through three Model fields -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `model.go:199-202` and `645-670`, `config_overlay.go:17-53` and `176-202`, `config_editor.go:11-30`.
- **Now:**
  - `openConfigOverlayWith` copies the two paths into `m.configGlobalPath` and `m.configProjectPath`.
  - The overlay's callback sets `m.configEditScope`.
  - After every key press, `Update` checks `configEditScope` and runs a 24-line switch. "global" and "project" open the editor; "wizard" builds the wizard.
- **Dead code on the way:**
  - `ConfigOverlay.onClose` is written but never read (lint `unused`).
  - `ConfigOverlay.onEdit` is stored only so the closure can call it.
  - `ConfigEditMsg.Scope`, and the `scope` argument of `openConfigEditor`, are never read anywhere, including tests.
- **Simpler:**
  - `NewConfigOverlay(ann, onClose, onEdit func(scope string) tea.Cmd)`. The action list's `onSelect` stores the returned command in `co.cmd`, and `ConfigOverlay.HandleInput` returns it and clears it.
  - `openConfigOverlayWith` does the switch in its closure, using the `ann` it already has: `openConfigEditor(ann.GlobalPath)`, `openConfigEditor(ann.ProjectPath)`, or the wizard.
  - `Update` becomes `case tea.KeyPressMsg: return m.handleKeyMsg(msg)`.
  - Remove the three Model fields, `ConfigEditMsg.Scope`, the `scope` argument, and `ConfigOverlay.onClose` and `onEdit`.
- **Why behaviour stays the same:**
  - The same paths are used.
  - `EnsureConfigFile` and `config.ReadObject` still run in the same `Update` call.
  - The same command is returned. The select list's own command was always nil and was dropped before.
  - The wizard is built at the same moment, inside the same key press.
- **Lines:** about -17 (55 removed, 38 added); `Model` loses three fields.
- **Size:** none of note.
- **Risk:** low.
- **Verify:**
  - `config_overlay_test.go:133` and `:165` return `nil` from `onEdit`; the other tests pass as they are.
  - Today no test covers the `Update` half (the editor or the wizard opening after the choice). Add one: `/config`, then pick each action, and check the returned command, or that `activeModal` is a `*ConfigWizard`.
  - Manual: `/config`, then "Edit global config" opens `$EDITOR`, and "Run setup wizard" opens the wizard.
- **Anchors:** `(*Model).openConfigOverlayWith` (`ui_config`) keeps its name.

#### T3. A selected entry is styled on every line on every frame, also lines that are cut off -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `chat.go:314-319` (`Render`) and `band.go:24-39` (`selectLines`).
- **Now:** for the entry under the cursor, `Render` calls `selectLines` on all of its cached lines. That copies the lines and runs `fillBackground` on each one: `bg.Render("x")`, a regex strip, a width count, a new `strings.Replacer` and the padding. Afterwards `Render` keeps only `maxHeight` lines. This happens on every frame: spinner ticks every 80 ms, wheel flushes every 16 ms, and every streamed delta.
- **Simpler:**
  - `Render` notes where the cursor entry's lines start and end in `all` (`selFrom`, `selTo`) and appends them unstyled.
  - After the trim, it calls `selectLines(kind, all, selFrom-skip, selTo-skip, width)`.
  - `selectLines` now works in place on that range. `all` is a fresh slice, so the cache is not touched. It puts the marker on the entry's first line when that line is shown, and the band on the shown lines.
  - Note: this must work on the slice that is kept. Styling the lines in `[viewStart, viewEnd)` instead is not the same, because of P1.
- **Why behaviour stays the same:** the styling works line by line, and the trim only slices. Styling after the trim therefore gives the same bytes. The dim fade on the edge lines still comes last.
- **Lines:** about 0 (a speed fix, not a cut).
- **Measured** (Apple M4; 1000-line expanded tool entry under the cursor, width 120, height 30):

  | | Before | After |
  |---|---|---|
  | Time per frame | 3.38 ms | 0.10 ms |
  | Memory per frame | 1.74 MB | 65 KB |
  | Allocations per frame | 31,172 | 842 |

  `BenchmarkWheelStep` time is within noise (59-62 µs against 60-67 µs). It shows 8 allocations against 7 (+32 B), source not found. `BenchmarkStreamingRender/incremental` is 10.3 ms both times.
- **Size:** none.
- **Risk:** low to medium (render path).
- **Verify:**
  - `chat_selection_test.go`, all goldens and `docs/design` regeneration.
  - A byte-for-byte frame comparison like the one used in the trial: every cursor and scroll position at a few widths and heights, before against after.
  - Add a benchmark for a selected tall entry next to `BenchmarkWheelStep`.
- **Anchors:** none.

#### T4. `style.Theme` holds two fixed styles in a second "theme" -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `style/style.go:5-10` and `27-36`, `model.go:144`, `298` and `820`, `statusbar.go:133`.
- **Now:** `style.Theme{StatusBar, Notification}` is built once by `style.Default()` into `Model.theme` and never changed. The timeline styles live apart, in the package variable `tlTheme` (`style.Timeline`), which `SetTheme` replaces. So "theme" means two things, and `SetTheme` does not touch `m.theme`.
- **Simpler:** add `StatusBar` and `Notification` to `style.Timeline`, set in `DefaultTimeline()` with the same colours (`fg("8").Background(lipgloss.Color("0"))` and `fg("11")`). Use `tlTheme.StatusBar` and `tlTheme.Notification`. Remove `style.Theme`, `style.Default` and `Model.theme`.
- **Why behaviour stays the same:** the style values are the same, and nothing ever changed `m.theme`.
- **Lines:** about -18.
- **Size:** none.
- **Risk:** low.
- **Verify:** goldens and `docs/design` regeneration. The gallery keeps colours, and it had no diff in the trial. `go test ./gohome/internal/tui/style/`.
- **Anchors:** none.

#### T5. The wizard keeps its output path twice, plus a home fallback that only tests reach -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `config_wizard.go:58`, `83` and `119-134`; uses at `config_wizard.go:502, 587` and `config_wizard_save.go:109, 118, 122`.
- **Now:**
  - `ConfigWizard.outputPath` copies `opts.Path`.
  - When it is empty, a second `os.UserHomeDir()` builds `~/.gohome/settings.json`, which repeats `config.DefaultGlobalPath`.
  - Production never passes an empty path: `runTUI` passes `a.globalPath` (`config.DefaultGlobalPath`), and `/config` passes `ann.GlobalPath`.
  - Only tests reach the fallback, and 13 of them then overwrite `w.outputPath` by hand. `TestStartupWizard_ShowsDenylistOfferAfterSave` sets `HOME` so that it can use the fallback.
- **Simpler:** remove `outputPath`, the fallback and the `os` import, and use `w.opts.Path`. The doc line "Empty means ~/.gohome/settings.json" goes. The 12-11 pass (step 3.7) removed the same kind of second `os.UserHomeDir` from `config.DefaultGlobalPath`; this one was missed.
- **Why behaviour stays the same:** both production callers pass a non-empty path. A test that forgets the path now fails to write `""`, instead of writing to the real home folder.
- **Lines:** about -8.
- **Size:** none.
- **Risk:** low.
- **Verify:**
  - Tests to change: `w.outputPath` becomes `w.opts.Path` (13 sites), and `TestStartupWizard_ShowsDenylistOfferAfterSave` passes `Path: filepath.Join(home, ".gohome", "settings.json")`.
  - In the trial, all wizard tests passed with these changes.
- **Anchors:** `ShowStartupWizard` (`st_wizard`) is not changed.

#### T6. Width checks strip ANSI codes twice -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `band.go:20`, `chat.go:515`, `chat.go:759`, `markdown.go:223`.
- **Now:** `VisualWidth(StripAnsi(x))`. `VisualWidth` already calls `StripAnsi`, so each call runs the regex twice. For one 100-column styled line this pair costs 3.2 µs and 7 allocations.
- **Simpler:** `VisualWidth(x)`.
- **Why behaviour stays the same:** a second strip can only find something when the first one leaves a stray ESC byte. Timeline text is sanitized before it is stored, and the app's own codes are complete sequences. The trial frame comparison (11,088 frames) was identical. In a made-up stray-ESC case, the single strip is the one closer to what the terminal shows.
- **Lines:** 0 (four calls get shorter).
- **Size:** none.
- **Risk:** low.
- **Verify:** goldens, `chat_tool_test.go`, `markdown_test.go`, and `docs/design` regeneration.
- **Anchors:** none.

#### T7. Up and Down in the editor repeat `HistoryPrev` and `HistoryNext` -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `editor.go:377-382` and `393-395`, against `editor.go:503-515`.
- **Now:** the Up case writes out "start browsing if needed, then `SetValue(history.Prev())`", and the Down case writes out "if browsing, `SetValue(history.Next())`". Those are exactly the bodies of `HistoryPrev` and `HistoryNext`, which Ctrl+P and Ctrl+N use.
- **Simpler:** `if e.history.Browsing() || e.Value() == "" { e.HistoryPrev() }` and `e.HistoryNext()`.
- **Why behaviour stays the same:** it is the same code, called through the method.
- **Lines:** about -5.
- **Size:** none.
- **Risk:** low.
- **Verify:** `history_test.go`, `input_test.go` (history tests), `editor_test.go`.
- **Anchors:** none.

#### T8. Host callbacks are spread over three setters, and one argument is never read (not tried out) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `model.go:213-219` and `344-364` (`onYoloChange`, `onAutoChange`, `SetYoloCallback`, `SetAutoCallback`); `slash.go:15`; `model.go:484-486`; `cmd/gohome/tui.go:41, 62, 136`.
- **Now:**
  - The yolo and auto callbacks have their own fields and setters next to `SlashCallbacks`, which already holds non-slash callbacks such as `CancelSession`, used by Ctrl+C and Esc Esc.
  - `CancelSession func(id string)` is always called with `m.mainID`, and the only production function ignores it: `func(string) { loop.cancelRun() }`.
- **Simpler:**
  - Add `Yolo func(bool)` and `Auto func(bool)` to `SlashCallbacks`. `slashYolo` and `toggleAuto` pass `m.slashCB.Yolo` and `m.slashCB.Auto` to `toggleMode`, which already handles nil.
  - `CancelSession` becomes `func()`.
  - Remove the two setters and the two fields.
- **Why behaviour stays the same:** the same functions are called at the same moments.
- **Lines:** about -14.
- **Size:** none.
- **Risk:** low.
- **Verify:**
  - Tests to change: `slash_test.go:23` and `auto_mode_test.go:47, 80` use `SetSlashCallbacks`; `routing_test.go:165-175` checks the call, not the ID. Then `go test ./gohome/...`.
  - Manual: `/yolo`, `/auto` and Shift+Tab change the guard (an approval prompt appears or not).
- **Anchors:** `slashYolo` (`ui_yolo`) keeps its name.

#### T9. `AgentEventMsg.SessionID` repeats `Ev.SessionID` (not tried out; many test edits)

- **Where:** `frontend.go:24-27`, `94-95` and `145`; reads at `model_agent.go:20, 73, 99, 372, 381, 386`.
- **Now:** since 12-11 step 3.9, `Emit` sets `ev.SessionID` and then also puts the same value in `AgentEventMsg.SessionID`. Handlers read both: `msg.SessionID` in most places, and `ev.SessionID` for session start and session swap.
- **Simpler:** drop the field and read `msg.Ev.SessionID`, or send `agent.Event` itself as the message.
- **Why behaviour stays the same:** in production the two values are always equal.
- **Lines:** about -3 in production.
- **Size:** none.
- **Risk:**
  - Low for production, medium for tests: there are about 94 `AgentEventMsg{...}` literals in tests.
  - Most tests go through `sendEv` or `sendEvent`, which already set both. Direct literals must move the ID into `Ev`.
  - `tokens_internal_test.go:39` sends a shape production never sends: message "main", event "c1".
- **Verify:** all TUI tests, goldens, and `docs/design` regeneration.
- **Anchors:** `handleAgentEvent` keeps its name.

#### T10. Small items (low value) -- RESOLVED in v1.0.0-dev4 (#97)

- `SetOnCancel` is written twice, at `session_browser.go:69-71` and `model_selector.go:46-48`, while the wizard and the config overlay set `sl.onCancel` directly. One `SetOnCancel` on `SelectListComponent` is promoted to both embedding types. About -3 lines. Verify with `session_browser_test.go` and `model_selector_test.go`.
- `model_keys.go:147-148` builds a slice only to call `tea.Batch(cmds...)`. Use `return tea.Batch(m.editor.HandleInput(msg), m.updateFileSearch())`. The arguments are evaluated in the same order. -1 line.

### Binary size (in scope: syntax highlighting in `markdown.go`)

Builds on darwin/arm64 with this machine's Go and `-ldflags "-X main.version=dev"`. The stripped builds use `-s -w`. Each variant was built in a scratch copy with `markdown.go` edited.

| Build | Unstripped | Stripped |
|---|---|---|
| As is | 20,481,714 B | 15,463,330 B |
| Without chroma (code blocks shown plain) | 15,901,282 B | 11,365,234 B |
| chroma without its `lexers` package (one plain-text lexer) | 17,591,714 B | 12,710,866 B |

- chroma in total: 4.58 MB unstripped (22% of the binary) and 4.10 MB stripped (26%).
- The `lexers` package alone: 2.89 MB unstripped and 2.75 MB stripped. It embeds 279 XML lexer files (2.4 MB on disk) plus about 27 Go lexers.
- The rest of chroma: 1.69 MB unstripped and 1.35 MB stripped. That is the core, `regexp2`, `formatters` (which also registers the html and svg formatters) and `styles` (all embedded styles).
- `formatters.Get("terminal256")` and `styles.Get("monokai")` cannot be narrowed: the TTY formatter lives in the `formatters` package, and the styles are one embedded set.
- The only big saving that keeps some highlighting is to drop the `lexers` package. In its place, `chroma.NewXMLLexer` would load a few XML lexer files vendored into the repo (MIT licence). That saves about 2.75 MB stripped, but every other language loses highlighting. This changes behaviour, so it is for follow-up 54 ("Revisit later whether to keep it"), not for a cleanup.
- Other TUI imports are small: goldmark about 207 KB of symbols (needed), `atotto/clipboard` (Ctrl+Y) about 0.5 KB, bubbles about 32 KB. `go-runewidth`, through `bubbles/textinput`, reserves a 2.2 MB zeroed table. That memory is not in the file; it is filled lazily, so most of it is never touched.
- T1 to T7 together: symbol-level code changes are under 1 KB either way. The trial build moved `__TEXT` by exactly one 16 KB Mach-O page, which is page rounding, not new code. Each finding's size effect: not measured on its own, expected near zero.

### Problems found that change behaviour (not part of a cleanup)

- **P1. Some scroll positions lag one line.** RESOLVED in v1.0.0-dev4 (#97).
  - Where: `chat.go:299`. `ChatComponent.Render` skips an entry when `startLine >= viewEnd`, but `startLine` is the line after the entry's separator.
  - When the window's last line is that separator, the entry is skipped and `all` comes out one line short. Its length then equals `maxHeight`, so the trim at `chat.go:325` does not run, and the frame shows one line above `scrollTop`.
  - Measured: in a 40-entry bench timeline (width 120, height 5), 8 of 121 scroll positions show the same frame as the position before. At those points one wheel step or a one-line scroll does nothing, and the status bar `Ln` count is one line ahead.
  - Fix: test the separator line too, with `top := startLine; if lay.sepBefore[i] { top-- }`, and skip when `top >= viewEnd`.
  - Frames at those positions change, so check the goldens. Suggest a follow-up item.
- **P2. Up on a tall entry jumps to its top while the view follows the bottom.** RESOLVED in v1.0.0-dev4 (#97).
  - Where: `model_keys.go:178-181`. Up calls `m.chat.ScrollUp(1)` directly, while Down calls `m.scrollBy(1)`, which first turns off auto-scroll from the real bottom position.
  - With auto-scroll on, `ScrollUp` starts from a stale `scrollTop`. Checked: one 119-line reply at 80x24, empty editor; the first Up press moves from the bottom to `scrollTop` 0, not one line up.
  - Fix: `m.scrollBy(-1)`. Suggest a follow-up item.

### Looked at and left alone

- `chatLayout.from` (`chat_layout.go:15-17`) is read only by tests: it is a 3-line test hook, and removing it weakens the incremental-layout test.
- The `"/x: not configured"` branches for nil `SlashCallbacks`, `New`'s default "main" ID and nil-frontend channel, and the `f.prog == nil` guards in `Frontend` exist for tests. They are cheap; without them a missing callback would panic.
- `/resume`'s `ResumeSession == nil` and `loaded != nil` branches (`model_slash.go:160-185`), and folding `SetSessionUsage` into `LoadResumedSession`: about 8 lines, for about 24 test call sites to change.
- `fillBackground` still renders `bg.Render("x")` and builds a `strings.Replacer` for each line. After T3 it runs only for shown lines, and caching the result would add state.
- `Frontend.send` and `flush` share 6 lines, but treat `flushArmed` differently on purpose. This is concurrency code, and the 12-12 review checked it.
- yolo and auto are stored in both the TUI and the guard. A single source would need a fake guard in about 30 TUI tests; T8 is the smaller step.
- `formatDuration` and `formatElapsed` produce different text, so merging them would change output.
- `sanitize.go` is a security filter with exact rules, and it reads well.
- The "subagent entry" check (`Kind == KindTool && ToolName == "subagent"`, about 11 sites): a helper saves no lines.
- The wizard's `keepFor` parses `opts.Current` again on each call. It is a rare path, and the 12-12 review left it as a flat switch.
- `HelpOverlay` is sized at render time, `ConfigOverlay` at resize and open. They could be unified, but the value is low.
- The `atotto/clipboard` copy for Ctrl+Y: OSC 52 instead would change behaviour, and the package is about 0.5 KB.
- Items already proposed or turned down earlier and not proposed again here:
  - the ANSI-skip iterator, and rewriting `TruncateText` on top of `takeWidth`;
  - splitting `renderEntry` and `sessionStrip` (C10, C11);
  - `keepInt` (D6);
  - one shared "first line" helper;
  - moving `tlTheme` into `Model`;
  - the context window guard in `SetContextWindow`, which is still needed while the startup wizard is pending, because the model config then has a context window of 0.

### Trial copy

The trial edits for T1 to T7 are commits in a scratch git repo at `/private/tmp/claude-501/s/410349493993/scratchpad/review/copy`. Run `git log` there to see them. The scratchpad can be cleared at any time.

## Part C: agent, guard, autoclass, tools

Scope: production code in `gohome/internal/agent`, `guard`, `autoclass`, `tools` and `tools/toolstest`, at `main` `eb7e7ae`. Review only; the repository was not changed.

### Summary

- These packages are already lean after the two simplify passes. `golangci-lint` with `unused` and `unparam` (darwin, linux and windows builds) finds only two things, and both are fine: `renameWithRetry` is the Windows rename path, and `fetchFail` always returns a nil error by design.
- Seven small findings that keep behaviour, together about 45 production lines. The most useful ones are a helper for the 8 "write to the session file if there is one" blocks in `agent` (G1), and three results or methods that only tests read (G2).
- Size: the largest size cost in scope is `golang.org/x/net/html/charset` in `web_fetch`. It costs about **0.9 MB** of the binary (measured: 922 KB unstripped, 833 KB stripped, darwin/arm64). Most of that is CJK encoding tables. Removing or narrowing it changes behaviour, so it is a decision for you, not a cleanup (S1). The HTML tokenizer (`x/net/html`) costs only about 52 KB. `web_search` uses only `net/http` and `encoding/json`.
- Items from the 12-09, 12-11 and 12-12 reviews are not repeated. These include D1 (`shellCommand`), D2 (`RuneCut`), D4 (`CollectText`), R1, and the C2 and C4 to C9 splits. G1 touches the same functions as C5 to C8, so do G1 before or together with those splits.

How it was checked:
- `golangci-lint` with `unused`, `unparam`, `gocritic`, `nilnil`, `dupl` (threshold 30), `gocognit`, `funlen` and `nestif`, on production code only, for `GOOS` darwin, linux and windows.
- Every "only tests use it" and "never reached" claim was checked by a scan of all `.go` files in the repo for call sites, with comments removed.
- `go test -count=1` passes for the four packages at HEAD.
- Size: the source was copied to the scratchpad. Variants were built there with `-ldflags "-X main.version=dev"`, with and without `-s -w`, and compared to the baseline (20,481,714 bytes unstripped, 15,463,330 stripped). Symbol sizes come from `go tool nm -size`.

### Findings

#### G1. One helper for "write to the session file if there is one" (agent) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `agent/run.go:160`, `run.go:252`, `run.go:304`, `run.go:390`, `turn.go:227`, `compact.go:297`, `spawn.go:168`, `spawn.go:208`.
- **Now:** 8 copies of
  ```go
  if w := a.State.Writer(); w != nil {
      w.Emit(session.X{...})
  }
  ```
  `dupl` flags `turn.go:227-233` and `spawn.go:168-174` as copies.
- **Simpler:** one method next to `emit` and `notice` in `events.go`:
  ```go
  // save writes ev to the current session file, if there is one.
  func (a *Agent) save(ev any) {
      if w := a.State.Writer(); w != nil {
          w.Emit(ev)
      }
  }
  ```
  Each site becomes `a.save(session.X{...})`. `Writer.Emit` takes `any` (`session/writer.go:53`).
- **Why behaviour stays the same:** the writer is still read at the moment of each call, and a nil writer is still skipped. The same events go to the same writer in the same order. In `runChild`, `a` is the parent agent, so both lines still go to the parent's writer, as today.
- **Lines removed:** about 9 net (2 per site, minus the helper).
- **Binary size:** not measured (expected negligible).
- **Risk:** low.
- **Verify:** `go test -race ./gohome/internal/agent/... ./gohome/internal/headless/... ./gohome/cmd/gohome/`. The spawn, compact, resume and session-file tests read these lines back from disk. Also run `golangci-lint run ./gohome/...`.
- **Flowchart:** no anchor moves. `markRunFailed`, `recordToolResult`, `dispatchTool`, `compact` and `runChild` keep their names.

#### G2. Results and a method that only tests read (agent) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `agent/turn.go:33-36` (doc and signature) and its returns; `agent/run.go:44`; `agent/run.go:188-197`; `agent/state.go:207-212`.
- **Now:**
  - `Turn` returns `(stopReason string, *common.Usage, error)`. The only production caller (`run.go:44`) drops the stop reason. Three tests read it (`turn_test.go:77, 161, 247`).
  - `AddUserMessage` returns `[]common.ImageRef`. Both production callers drop it (`cmd/gohome/loop.go:86`, `cmd/gohome/headless.go:201`). Three tests read it (`agent/images_test.go:72, 131, 388`).
  - `SessionState.Client()` has no production caller. Its only use is `cmd/gohome/main_test.go:492`.
- **Simpler:**
  - `Turn(ctx, sess) (*common.Usage, error)`.
  - `AddUserMessage(sess, in)` with no result:
    ```go
    if refs := a.addUserMessage(sess, in); len(refs) > 0 {
        a.emit(sess.ID, Event{Kind: EventUserImages, Images: refs})
    }
    ```
  - Delete `Client()`. The test uses `c, _ := state.ClientAndModel()`.
- **Why behaviour stays the same:** production never reads these values.
  - The three `Turn` tests that check the stop reason all produce a non-empty assistant message, so they can read `sess.History[len-1].StopReason`.
  - The image tests already check the image blocks in the history (`checkImageBlocks`). They can read the refs from there.
- **Lines removed:** about 10 in production. 24 `Turn` call sites in tests change: 21 only drop one `_` (one of them is `cmd/gohome/main_test.go:442`), and 3 read the stop reason from the history instead.
- **Binary size:** not measured.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/agent/ ./gohome/cmd/gohome/ ./gohome/internal/headless/`, `go vet -tags e2e ./gohome/test/e2e/` (e2e uses neither result), `go vet ./gohome/...`.
- **Flowchart:** `(*Agent).Turn` and `(*Agent).AddUserMessage` keep their names. The anchors are by name, so only the signatures change.

#### G3. Spawn's placeholder parent session is never reached (agent) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `agent/spawn.go:29-39`.
- **Now:**
  ```go
  if parent != nil && parent.Depth >= 1 { ... }
  // Fallback: create a minimal parent placeholder (should not occur in normal use).
  if parent == nil { parent = session.NewSession("", ".", "", "") }
  ```
- **Simpler:** drop the fallback. The depth check becomes `if parent.Depth >= 1`.
- **Why behaviour stays the same:** `a.State.Session()` is never nil when `Spawn` runs.
  - The app state is built from `a.sess`, which `openSession` always sets (`cmd/gohome/app.go:216-219, 253-254`).
  - Swaps always carry a session.
  - The child state is built from `child`.
  - The only nil-session state in the repo is `cmd/gohome/auto_test.go:58`, which never spawns.

  Today the fallback would also write child files for a session with an empty ID under the folder ".". Removing it removes that odd path. If it is ever reached, `safeExecute` turns the panic into a "tool panicked" result. If you prefer a clear message, return `errors.New("subagent: no active session")` instead; that is the same size.
- **Lines removed:** 4.
- **Binary size:** not measured.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/agent/ -run 'Spawn|Resume|Subagent|Child'`, then the full agent tests. Live: a subagent spawn and a resume, with the `gohome-full-test` skill.
- **Flowchart:** `(*Agent).Spawn` keeps its name. `session.NewSession` (`st_new`) still has callers in `session.Create` and `session.Load`.

#### G4. Yolo and auto as one mode value, not two flags kept apart by hand (guard)

- **Where:** `guard/check.go:25-26, 93, 104, 112-118`; `guard/auto.go:39-63`.
- **Now:** two `atomic.Bool` fields. `SetYolo(true)` clears auto, and `SetAuto(true)` clears yolo. `SetYolo` depends on a store order ("Store yolo first, so a classifier answer between the two stores sees yolo on"). `check` re-reads both flags after the classifier. The rule "never both on" exists only in these setters.
- **Simpler:** one `mode atomic.Int32` with `modeAsk`, `modeYolo` and `modeAuto`:
  ```go
  func (g *Guard) SetYolo(v bool) { g.setMode(modeYolo, v) }
  func (g *Guard) SetAuto(v bool) { g.setMode(modeAuto, v) }
  // setMode turns m on (replacing the other mode), or off if m is the current mode.
  func (g *Guard) setMode(m int32, on bool) {
      if on { g.mode.Store(m); return }
      g.mode.CompareAndSwap(m, modeAsk)
  }
  func (g *Guard) Auto() bool { return g.mode.Load() == modeAuto }
  ```
  In `check`:
  - Step 3 becomes `g.mode.Load() == modeYolo`.
  - Step 5 becomes `g.Auto()`. Keep the separate load, so a toggle between steps 3 and 5 acts as today.
  - The recheck after the classifier becomes `switch g.mode.Load() { case modeYolo: allow "yolo"; case modeAsk: log, out = autoOutcome{} }`.
- **Why behaviour stays the same:** every setter sequence gives the same mode as today. For example, `SetYolo(false)` while auto is on leaves auto on, and `SetAuto(false)` while yolo is on leaves yolo on.

  The only difference is the instant between the two stores inside today's `SetYolo(true)`. In that instant both flags are true, so a classifier verdict can still be used. After the change there is no such instant, and the call is allowed as yolo. That is what the existing comment intends. The denylist, the config-write prompt, the whitelist and the sudo password step are not touched.
- **Lines removed:** about 3 to 5. The gain is that the "never both" rule becomes structural, and the store-order comment goes.
- **Binary size:** not measured.
- **Risk:** medium, because this is the guard's mode logic.
- **Verify:**
  - `go test -race ./gohome/internal/guard/`. Update `auto_test.go:219-235`, which reads `g.yolo.Load()`.
  - `go test ./gohome/internal/tui/ ./gohome/internal/headless/ ./gohome/cmd/gohome/`.
  - Live: toggle `/yolo` and `/auto` in the TUI, and run headless with `--approve=auto` and `--approve=yolo`.

  The TUI keeps its own copy of the two flags (`m.SetYolo`, `m.SetAuto`). That copy is outside this scope and is unchanged.
- **Flowchart:** `(*Guard).Auto` (`g_auto`) and `(*Guard).check` keep their names. The Reason literals stay at their call sites.

#### G5. web_fetch and web_search keep their own copies of config defaults (tools) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `tools/web_fetch.go:23-26, 58-63, 99-102`; `tools/web_search.go:10-13, 53-62`.
- **Now:** these local constants have the same values as config constants:

  | Local constant | Value | Same as |
  |---|---|---|
  | `defaultFetchMaxBytes` | 50000 | `config.DefaultWebFetchMaxBytes` |
  | `defaultFetchTimeout` | 30 s | `config.DefaultWebTimeout` |
  | `fallbackWebSearchResult` | 5 | `config.DefaultWebMaxResults` |

  `ShellTool.timeouts` already uses the config constants (`shell.go:37-47`), and `tools` already imports `config`. `web_search.go:60-62` clamps by hand.
- **Simpler:** use the three config constants and delete the local ones. Write `n = min(n, maxWebSearchResults)`.
- **Why behaviour stays the same:** the values are identical. The fallbacks stay, so zero-value tool structs in tests still work, and negative config values still get the default. `WithDefaults` replaces only 0 for the web settings (`config/defaults.go:92-97`), so the tool-side fallback is still needed. The tool descriptions do not change.
- **Lines removed:** about 5. The two copies can no longer drift apart.
- **Binary size:** none expected.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/tools/ -run 'WebFetch|WebSearch|ToolMeta'`.
- **Flowchart:** none.

#### G6. Three small guard items -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `guard/check.go:89, 134, 138-140`; `check.go:147-158`; `check.go:27`; `auto.go:22-23, 34-37, 78-81`.
- **Now and simpler:**
  1. `promptFrontend(ctx, sessionID, req)`: `sessionID` always equals `req.SessionID`, which is set at `check.go:74`. `askSudoPassword` already logs `req.SessionID`. Drop the parameter.
  2. The `AllowOnce` and `AllowAlways` cases build the same `user_once` decision three times. Merge them:
     ```go
     case AllowOnce, AllowAlways:
         // A config write is allowed once at most; a rule that cannot be saved is allowed once.
         if dec.Outcome == AllowAlways && !req.ConfigWrite {
             err := g.whitelist.AddProject(tool, dec.SavedPattern)
             if err == nil {
                 return Decision{Allow: true, Reason: "user_always", SavedPattern: dec.SavedPattern, SudoPassword: dec.SudoPassword}, nil
             }
             slog.Warn("whitelist persist failed", "err", err)
         }
         return Decision{Allow: true, Reason: "user_once", SudoPassword: dec.SudoPassword}, nil
     ```
  3. `classifierBox` exists only to put an interface in an `atomic.Pointer`. Use `atomic.Pointer[Classifier]` instead:
     - `SetClassifier` becomes `g.classifier.Store(&c)`.
     - `classify` becomes `if p := g.classifier.Load(); p != nil { c = *p }`.
- **Why behaviour stays the same:**
  - Item 1: same log text and value.
  - Item 2: same decisions for every outcome. A config write gets `user_once`. A save failure logs, then gets `user_once`. The set of Reason literals that the flowchart parser reads does not change.
  - Item 3: a nil classifier still gives "no classifier configured".
- **Lines removed:** about 6.
- **Binary size:** not measured.
- **Risk:** low.
- **Verify:** `go test -race ./gohome/internal/guard/` and `go test ./gohome/internal/tui/ -run 'TestFlowchart'` (no flags, check only). `go vet ./gohome/...`.
- **Flowchart:** `promptFrontend` keeps its name; only its parameters change. The Reason literals stay inside composite literals.

#### G7. Small agent and tools items -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `agent/run.go:299, 337-340`; `tools/edit.go:39, 85`; `tools/registry.go:31-38`.
- **Now and simpler:**
  1. `dispatchTool` builds `tools.WithToolUseID(ctx, block.ToolUseID)` twice: once for `Guard.Check` and once for the exec context. Set `ctx = tools.WithToolUseID(ctx, block.ToolUseID)` once at the top, and add the sudo password to it when present.
  2. `editInput.ReplaceAll` is `*bool` only to be read as `inp.ReplaceAll != nil && *inp.ReplaceAll`. Use `bool`.
  3. `Registry.Names()` is exported, but only `Schemas` and `registry_test.go:75` call it. Inline `slices.Sorted(maps.Keys(r.m))` into `Schemas`. The test reads the names from `Schemas()`.
- **Why behaviour stays the same:**
  - Item 1: the guard and the tool see the same context values as today.
  - Item 2: a missing key, `null` and `false` all give false, and a wrong type is still a decode error.
  - Item 3: the order stays sorted.
- **Lines removed:** about 6.
- **Binary size:** not measured.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/agent/ ./gohome/internal/tools/`. The edit tests cover `replace_all` true and false. Add one case with `"replace_all": null` if you want it pinned.
- **Flowchart:** `dispatchTool`, `(EditTool).Execute` and `(*Registry).Get` keep their names.

### Size note (not a cleanup: needs your decision)

#### S1. `web_fetch` charset decoding costs about 0.9 MB

- **Where:** `tools/web_fetch.go:20, 144-157`.
- **What it pulls in:** `decodeCharset` uses `golang.org/x/net/html/charset`, which pulls in `x/text/encoding/htmlindex`, all `x/text/encoding/*` packages and `x/text/language`. `internal/tools` is the only importer of these packages (checked with `go list -deps`).
- **Largest symbols (`go tool nm`):**

  | Package | Size |
  |---|---|
  | `traditionalchinese` | 413 KB |
  | `japanese` | 189 KB |
  | `simplifiedchinese` | 126 KB |
  | `korean` | 117 KB |
  | `charmap` | 101 KB |
  | `internal/language` | 70 KB |

- **Measured on darwin/arm64:**

  | Build | Unstripped | Stripped |
  |---|---|---|
  | Current | 20,481,714 | 15,463,330 |
  | No charset decoding (UTF-8 only) | 19,559,170 (-922 KB) | 14,629,874 (-833 KB) |
  | Prototype: UTF-16 and two Latin charmaps only | 19,685,634 (-796 KB) | 14,747,954 (-715 KB) |
  | No `x/net/html` and no charset | 19,505,810 | 14,596,002 |

  The last row shows that `x/net/html` itself costs only 53 KB unstripped (34 KB stripped).

  The prototype used only two charmaps. With every Latin charmap the saving would be roughly 0.7 MB.
- **Trade-off:** any narrowing loses functionality.
  - Pages in Shift_JIS, EUC-JP, ISO-2022-JP, GBK/GB18030, Big5 or EUC-KR would come out as invalid UTF-8. `cleanText` then drops it, so the text would be mostly empty.
  - With the UTF-8-only option, Latin-1 and Windows-1252 pages would also lose their accented letters.

  Under the "no functionality lost" rule, keep it as is unless you accept this. A narrower decoder would also need its own label lookup and meta prescan, which `charset.DetermineEncoding` does today. If you accept the change, record it (for example, in a new ADR next to ADR-021).
- **Verify (if done):** `go test ./gohome/internal/tools/ -run 'WebFetch|Charset'`, `.github/scripts/size-guard.sh`, and a live fetch of a UTF-8 page and a Latin-1 page.

### Looked at and left alone

- `Guard.Auto()` is used only by tests, but the 12-09 review kept it as the `g_auto` anchor.
- The always-nil errors of `Compile`, `CompileDenylist`, `LoadWhitelist` and `LoadDenylist` were kept by 12-09 decision 2.
- The 4096 fallback in `ModelSettings.requestMaxTokens` was left by the 12-11 review.
- `EventThinkingDone` has no in-process consumer, but headless JSONL verbose mode writes every event. Removing it changes the wire output.
- `Agent.emit` sets `ev.SessionID` even though both frontends set it too. The agent test fakes read it from the event, so dropping it moves churn into tests for one line.
- The agent package never calls the `RequestApproval` and `AwaitUserInput` methods of `agent.Frontend`; the guard and `cmd/gohome` call them. Narrowing the interface would go against the boundary that AGENTS.md describes, for little gain.
- `tools.SessionState`, `SubagentSpawner`, `SearchBackend` and `guard.Classifier` each have one production implementation. They break import cycles or carry test fakes.
- The tool-side defaults in `ShellTool.timeouts`, `WebFetchTool.maxBytes` and its timeout keep zero-value structs usable in more than 50 test literals (43 `ShellTool{...}`). Also, `WithDefaults` treats only 0 as unset for the web values, so a negative value still relies on these fallbacks.
- The `autoclass.New` defaults (`autoclass.go:52-58`) repeat what the config getters already return. Still, a zero `Timeout` would make every classifier call fail at once, so the guard is worth its 6 lines.
- `renameWithRetry` is flagged as unused on Unix. It is the Windows rename path, and it sits in a shared file so its test runs on every OS.
- `fetchFail` always returns a nil error (`unparam`). It is a helper so each failure can be written as `return fetchFail(...)`.
- `WebFetchTool.allowPrivate` is a test-only hook for httptest servers on 127.0.0.1. Removing it needs another hook.
- `ValidatePattern` runs about 3,200 probe matches per rule. Measured on an Apple M4: 0.19 to 0.34 ms per rule, and 6.6 ms to compile 50 shell rules. `Suggest` runs it once per prompt. That is too small a cost to change security code for.
- `(WebFetchTool).Execute` (cyclomatic 26) is a list of steps that reads top to bottom. Its only repeat, the UTF-8 cut, is D2 in the 12-12 review.
- `(*Whitelist).Allows`, `ValidatePattern` and `unsafeAt` are security checks that read in order. C4 in the 12-12 review covers `literalWords.check`.
- `guard.within` and `tools.withinDir` follow different rules: `within` folds case on macOS and Windows.
- `AddProject` and `persistToFile` both branch three ways on the rule kind. One works on compiled regexes and the other on file strings, so a shared helper would not be simpler.
- `SessionState.pending` and `pendingTag` are always set together. R2 in the 12-12 review suggests a redesign of this area, so leave it until then.
- `SetModelSettings` has one production use, on a fresh child state, but 26 test call sites use it.
- `newCappedBuffer(headMax, tailMax)` always gets equal values. It is an anchor, the change is trivial, and tests pass small sizes.
- `toolstest.Session` is test-only, and every method is used.
- The six regexes compiled at init in `guard` (`sudoRe`, `spaceRun`, `numberOrDuration`, `assignmentWord`, `shellName`, `hostnameRe`) are small. The in-scope packages total about 50 KB each in the symbol table (agent, tools, guard) and 6 KB for autoclass.

## Part D: llm, vision, image, clipboard

Scope: production Go in `gohome/internal/llm` (factory, common, anthropic, openai, llmtest), `internal/vision`, `internal/image` (with imagetest) and `internal/clipboard`. Line numbers refer to `main` at `eb7e7ae`. Review only: the repository was not changed. Experiments ran in a scratch copy, which has been deleted.

### Summary

- This code is already lean after the 12-09 and 12-11 passes. I found six things worth reporting. Two of them remove an abstraction that is more general than its one use.
- The biggest item (L1) runs both stream translators as plain iterators inside the goroutine `StreamRequest` already has. Each LLM request then has one goroutine and one 16-slot channel fewer, and about 48 production lines go. I built it in the scratch copy: all tests pass with `-race`. It changes the design of 12-12 item D3, so decide it together with D3 and C1.
- `DoWithRetry` (L3) is only called by tests, as the darwin deadcode run said. The flowchart node `t_stream` can move to `internal/llm/common.StreamRequest`.
- Clipboard OS files: `dib.go` and `parse.go` are compiled on every OS, but the linker leaves them out of the binaries that do not use them (0 bytes, checked with `go tool nm`). No build tags are needed (L6).
- Binary size: nothing in scope adds size for nothing. The WebP decoder costs 142 KB (darwin) and 166 KB (windows/amd64), and GIF costs 20 KB and 43 KB, measured by full builds without each import. ADR-022 requires both, so I do not propose removing them. All the code changes below together save about 1 KB on darwin and 10 KB on windows.

### How it was checked

- Read every production file in scope, plus AGENTS.md, ADR-010, ADR-022, ADR-023, ADR-024 and the three earlier reviews.
- `golangci-lint` with `unused`, `unparam` (exported too), `dupl` (threshold 40), `gocritic`, `nilnil`, `prealloc`, `wastedassign` and `unconvert`, with tests excluded, for `GOOS=darwin`, `linux` and `windows`. No `dupl` or `unparam` hits. `unused` only flagged the OS-split clipboard files (see L6) and unnamed parameters in function types (noise).
- A script listed every exported name in scope that has no production use outside its package. The only test-only function is `DoWithRetry`. The rest are JSON struct fields or names used inside their own package.
- Coverage for `image`, `llm/...`, `clipboard` and `vision` to find branches no test runs. Each one was then checked by hand to see whether production can reach it.
- Built darwin/arm64, linux/amd64 and windows/amd64 binaries in the scratchpad. Summed symbol sizes per package with `go tool nm -size`. Did full builds without the WebP and without the GIF import to get the real file-size cost.
- Built L1 to L4 in a scratch copy (`git archive HEAD`): `go vet`, `go test -race ./gohome/...`, `golangci-lint run ./gohome/...` for all three OSes, `GOOS=windows go vet`, and `TestFlowchartAnchors`. All pass, apart from one unused test helper that L1 leaves behind (noted there). I did not run `-update`, `-gallery`, `-flowchart` or the e2e tests.

### Findings, ranked by value

#### L1. Run the stream translators as iterators, not as a second goroutine (changes the design of 12-12 D3) -- RESOLVED in v1.0.0-dev5 (#101, follow-up 66)

- **Where:** `llm/common/stream.go:144-161, 168, 175, 214, 255-292`; `llm/anthropic/translate.go:66-100, 247-255`; `llm/openai/translate.go:96-142, 181-184, 304-318`; `pumpEvents` in `anthropic/client.go:90-93` and `openai/client.go:90-93`.
- **Now:** `StreamRequest` starts a goroutine (`streamer.run`) that forwards events from the pump's channel to `out`. Each pump (`translateEvents`) starts a second goroutine with its own 16-slot channel, its own `send` closure that selects on `ctx.Done()`, a `ctx.Err()` check per frame, and a `ctx.Err()` check before its final error. `forward` selects on `ctx.Done()` and the pump channel. So every request (turn, compaction, classifier) uses two goroutines and two channels.
- **Simpler:** The pump returns an iterator, `func(body io.Reader) iter.Seq[StreamEvent]`, and `forward` ranges over it in the `run` goroutine. Each translator becomes `return func(send func(common.StreamEvent) bool) { ...same body... }`: it uses the yield function in place of the channel send. The channel, the goroutine, the `send` closure and the `ctx` checks go. `ctx` is no longer a translator parameter. `forward` keeps its rules (a first-event error is returned for retry; no events means `ErrStreamEndedEarly`; an early end after events is sent as an error) and its idle pause/resume around the send to `out`. 12-12 D3 proposed a shared `common.Translate` that keeps one goroutine per translator. With this change most of that shared code is not needed. The C1 split into methods can still follow, with `send` meaning yield.
- **Why behaviour stays the same:**
  - Events, their order, the error values and the retry decisions do not change. `forward` sees the same sequence it sees today.
  - Cancel still works. The request context is a child of the caller's context (`stream.go:187`), so a cancel ends a blocked body read. `send` checks `ctx.Err()` first, so nothing reaches `out` after a cancel, including the anthropic "ended early" error that loses its own `ctx` guard.
  - The idle watchdog behaves as before. The timer is paused while `forward` waits on `out` and restarted after, and reads happen between those points.
  - The only difference: the translator no longer parses up to 16 events ahead while the consumer is slow. `out` still buffers 16 events, and unread bytes wait in the socket.
  - No goroutine can be left behind on a retry any more. 12-12 listed that case as safe only because of the 16-slot buffer.
- **Lines removed:** production 1,077 to 1,029 (-48) in the five files, measured on the prototype. Tests lose about 90 lines: two `CtxCancellationNoLeak` tests, the channel-based test pumps, and openai's `chanFrames`. That helper is unused after the change and must be deleted, or `unused` fails.
- **Binary size:** measured on top of L2 to L4: darwin -672 bytes, windows -6 KB. Negligible. Runtime: one goroutine and one channel hop fewer per request (GOAL 5).
- **Risk:** medium. Every LLM request goes through this path.
- **Verify:**
  - `go test -race -count=3 ./gohome/internal/llm/...` and `go test -race ./gohome/...`. Both passed on the prototype.
  - Rewrite `TestStreamRequest_ContextCancel` so the server holds the body open until the request ends. The prototype did this, and it still passes.
  - Keep `TestStreamRequest_SlowConsumerNotIdle`, `IdleTimerResetByData`, `NoGoroutineLeak` and the `ReturnsAtMessageStop` test (which now collects in a goroutine with a timeout).
  - An e2e run on both wires, and the `gohome-full-test` skill.
- **Flowchart:** no anchor is on `translateEvents`, `pumpEvents`, `forward` or `open`. Node labels are unchanged. ADR-010 is not touched.

#### L2. Replace `Request.Retry` with a retry limit, and drop `RetryPolicyOf` and the `RetryPolicy()` methods -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `llm/common/types.go:133-135`; `llm/common/retry.go:141-148`; `anthropic/client.go:46-47, 57-60`; `openai/client.go:47-48, 58-61`; `llmtest/llmtest.go:19-20, 26-27`; `autoclass/autoclass.go:95-96, 117`.
- **Now:**
  - `Request.Retry *RetryPolicy` replaces the whole policy. Its only production user is the classifier, which calls `common.RetryPolicyOf(client)` and changes `MaxRetries`.
  - `RetryPolicyOf` type-asserts an unnamed interface `{ RetryPolicy() RetryPolicy }`, and quietly returns a zero policy for a client without it.
  - Both clients and `llmtest.Client` carry a `RetryPolicy()` method only for that call. `autoclass.Options.MaxRetries` is documented as "replaces the client's retry limit".
- **Simpler:**
  - Add `Request.MaxRetries *int`: "when not nil, replaces the retry limit of the client's policy for this request".
  - Each client changes `if req.Retry != nil { retry = *req.Retry }` to `if req.MaxRetries != nil { retry.MaxRetries = *req.MaxRetries }`.
  - The classifier sets `MaxRetries: &maxRetries` (a local copy of `c.opts.MaxRetries`).
  - Remove `RetryPolicyOf`, both `RetryPolicy()` methods, and `llmtest.Client.Retry` with its method.
- **Why behaviour stays the same:** Both production clients answer `RetryPolicy()` with their own policy. The classifier's request therefore uses the client's mode, base and max delay with its own limit today, and it does the same after the change. Only a client without the method behaves differently: today it would get a zero policy (immediate retries). No production client lacks the method. Timeouts are still never retried (ADR-010).
- **Lines removed:** about 15 production lines.
- **Test changes:**
  - `TestNew_ClientReportsPolicy` goes; the wire tests already cover that the factory passes the policy.
  - `TestClassifyReplacesRetryLimit` checks `*req.MaxRetries == 2`.
  - `TestWire_RequestRetryReplacesClientPolicy` uses an int limit. Its "allows more" case needs `BaseMs: 1` on the client config, so it does not sleep.
  - `agent/stream_retry_test.go:44` drops the `Retry` field.
- **Binary size:** included in the L1 to L4 total below. Not measured on its own.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/autoclass/ ./gohome/internal/llm/... ./gohome/internal/agent/`. These passed on the prototype. A live check: with auto mode on and `autoMode.maxRetries` set, a classifier request against a 503 endpoint still retries that many times, with the model's base delay.
- **Flowchart:** none affected (`internal/autoclass.(*Classifier).Classify` stays).

#### L3. Remove `DoWithRetry`; only tests call it (known from the deadcode run) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `llm/common/retry.go:150-165`; the comment at `llm/common/stream.go:51`; the anchor at `tui/flowchart_nodes_agent_test.go:35`.
- **Now:** The exported `DoWithRetry` only calls `doWithRetry(..., 0, ...)` and drops the retry count. Its 13 callers are all in `retry_test.go` and `timeout_test.go` (package `common`). Production uses only `doWithRetry`, from `(*streamer).open`.
- **Simpler:**
  - Delete `DoWithRetry`, and move its doc into `doWithRetry`, adding one sentence on the `retries` argument and result.
  - Put a 4-line `doRetry` helper in `retry_test.go` for the 13 test calls.
  - Change `stream.go:51` to "(see doWithRetry)".
- **Why behaviour stays the same:** No production code calls it. The tests run the same retry loop with the same arguments.
- **Lines removed:** about 10 production lines.
- **Binary size:** none. The linker already drops it, because production never calls it.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/llm/common/` and `go test ./gohome/internal/tui/ -run TestFlowchartAnchors`. Both passed on the prototype with the anchor below.
- **Flowchart:** node `t_stream` ("Open the stream (HTTP with retries)") changes from `internal/llm/common.DoWithRetry` to `internal/llm/common.StreamRequest`. That is the production entry that opens the stream, and no other node uses it. `internal/llm/common.(*streamer).open` also resolves, if a narrower anchor is wanted. The anchor text appears in `docs/design/flowchart.html`, and CI regenerates the page and runs `git diff --exit-code docs/design/`. So regenerate it in the same commit with `go test ./gohome/internal/tui/ -run 'TestGallery|TestFlowchart' -gallery -flowchart`.

#### L4. `pixelReader`: the NRGBA fast path can never run; and `image/draw` is imported only for `draw.Src` -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `image/orientation.go:150-175` (NRGBA case at 160-170); `image/image.go:12, 160`.
- **Now:**
  - `applyOrientation` is only called with an orientation above 1 when the source is a JPEG (`image.go:136-142`).
  - `image/jpeg` decodes to `*image.Gray`, `*image.YCbCr`, `*image.CMYK` or `*image.RGBA` (Go source, `image/jpeg/reader.go`), and a resize produces `*image.RGBA`. So the `*image.NRGBA` case never runs: coverage shows 0 hits, and production cannot reach it.
  - Separately, `image.go` imports the standard `image/draw` only for `draw.Src`, which `golang.org/x/image/draw` also exports as `xdraw.Src`.
- **Simpler:** `pixelReader` keeps the RGBA fast path as one `if m, ok := img.(*stdimage.RGBA)` and the generic fallback, and its comment says the fast path is for a resized image. Use `xdraw.Src` and drop the `image/draw` import.
- **Why behaviour stays the same:** No production input is NRGBA at that point. `xdraw.Src` is the same constant (`x/image/draw/draw.go:63`: `Src Op = draw.Src`). The orientation tests (`TestProcess_AppliesExifOrientation`, `ExifOrientationBeforeResize`) still pass.
- **Lines removed:** about 12.
- **Binary size:** none. `x/image/draw` links `image/draw` anyway, and the NRGBA closure is tiny.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/image/`. This passed on the prototype.
- **Flowchart:** none.

#### L5. Optional: one decode helper for `checkPath` and `Process` (not built) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `image/image.go:56-73` and `119-142`.
- **Now:** Both functions open the file, run `checkFile`, seek, decode, and wrap the error as "cannot decode image: %w". `Process` then seeks again for the JPEG orientation.
- **Simpler:** `decode(src) (img, format string, orientation int, err error)` does all of that and closes the file. `CheckPaths` calls it and ignores the image, and `checkPath` goes. `Process` starts with one call.
- **Why behaviour stays the same:** Same checks, the same order, the same error text. The only extra work: for a JPEG, `CheckPaths` also reads the EXIF segments, which is a short header read.
- **Lines removed:** about 14.
- **Binary size:** not measured (expected none).
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/image/ ./gohome/internal/headless/ ./gohome/cmd/gohome/`.
- **Flowchart:** none.
- Low value: a four-result helper is only a little clearer than the two short copies. Do it only if `image.go` is being changed anyway.

#### L6. Clipboard OS files: no build tags needed (answer to the known deadcode item)

- **Where:** `clipboard/dib.go` (`dibToPNG`, `extract`; used only by `read_windows.go`) and `clipboard/parse.go` (`offeredTypes`, `parseURIList`, `isEmptyClipboardErr`; used only by `read_unix.go`, which is `!darwin && !windows`).
- **Finding:** Both files have no build tag, so they are compiled on every OS. `golangci-lint unused` with tests excluded confirms the split: it flags `dib.go` on darwin and linux, and `parse.go` on darwin and windows. They are **not linked** into the binaries that do not use them. `go tool nm` shows no `dibToPNG` in the darwin or linux binary, and no `parseURIList`, `offeredTypes` or `isEmptyClipboardErr` in the darwin or windows binary. `parse.go` imports `net/url` and `dib.go` imports `image/png`, and both packages are linked anyway.
- **Proposal:** Leave the files untagged. Today `dib_test.go` and `parse_test.go` run on macOS, Linux and Windows CI and on the developer's Mac. With tags, the DIB tests would run only on Windows CI and the URI-list tests only on Linux CI. At most, add one comment line at the top of each file: "Used by read_windows.go (read_unix.go); not build-tagged so its tests run on every OS."
- **Lines:** 0, or +2 comment lines.
- **Binary size:** 0 bytes (checked with the symbol listing).
- **Risk:** none.
- **Flowchart:** none.

#### Combined prototype

L1 to L4 together, built in the scratch copy: darwin/arm64 20,481,714 to 20,480,610 bytes (-1,104), windows/amd64 21,676,544 to 21,666,304 bytes (-10,240). `go test -race ./gohome/...`, `golangci-lint run ./gohome/...` (darwin, linux, windows), `GOOS=windows go vet ./gohome/...` and `TestFlowchartAnchors` all pass, apart from the unused openai `chanFrames` test helper that L1 must delete. The generated `docs/design/flowchart.html` was not regenerated (L3).

### Binary size notes for this scope

Symbol sizes come from `go tool nm -size` and leave out DWARF and pclntab, so they are lower bounds. File-size deltas come from full builds.

| Item | darwin/arm64 | windows/amd64 | Needed? |
|---|---|---|---|
| WebP decoder (`x/image/webp`, `vp8`, `vp8l`, `riff`), full build without the import | -142 KB | -166 KB | Yes, ADR-022 lists WebP |
| GIF decoder (`image/gif`, `compress/lzw`), full build without the import | -20 KB | -43 KB | Yes, ADR-022 lists GIF |
| `image/jpeg` (decode and encode), symbols | 29 KB | 31 KB | Yes |
| `image/png` (decode and encode), symbols | 28 KB | 35 KB | Yes |
| `x/image/draw`, symbols | 18.5 KB | 24 KB | Yes. Only the CatmullRom kernel scaler is linked (32 symbols); the linker already drops NearestNeighbor and ApproxBiLinear. |
| Scope's own packages, symbols (openai, anthropic, common, image, clipboard, vision) | about 68 KB | about 94 KB | Yes |

- No generics in scope. No large tables apart from the VP8 tables that come with WebP and the 1 KB macOS JXA script string.
- No heavy import for a small job adds size. `vision` imports `anthropic` only for `APIVersion`, `IsImage` uses `net/http.DetectContentType`, and `newToolCallID` uses `crypto/rand` and `encoding/hex`, but all of these are linked anyway.
- windows/amd64 is 21,168 KB of the 22,528 KB guard (1,360 KB of headroom).

### Looked at and left alone

- **Shared client struct and `Stream` preamble** (default model, retry override, `StreamConfig`). Turned down by 12-09 (decision 5) and left optional by 12-12 (D5). L2 removes the `RetryPolicy()` methods without a shared struct.
- **`pumpEvents` wrappers.** Two lines each. Kept, because the stream tests pass raw-body pumps to `StreamRequest`.
- **`markLastBlock` with three identical type-switch cases** (`anthropic/request.go:268-280`). Go needs a case per value type; an interface method would be more code.
- **`InputJSON == ""` becomes `{}` in both wires.** Live code: the agent keeps empty input as empty (`agent/turn.go:175-178`). The two wires build different types (`json.RawMessage` and string).
- **openai `userParts` final `return nil`.** It cannot run, but it is one defensive line.
- **openai `imagePart` with `strings.Builder` and a base64 encoder.** It makes one allocation. `AppendEncode` plus `string()` would copy the image text once more.
- **`isOpaque` fallback `return false`.** Every standard image type has `Opaque()`, but the function takes an interface. 3 lines.
- **`vision.candidates` de-duplication.** Needed when the base URL has no path (base and root are then equal).
- **`CheckPaths` decodes fully, then `Process` decodes again** (headless `--image` and JSONL). This is the documented rule ("a file with a valid header and a corrupt body fails here"), so a bad path exits before the run.
- **`clipboard.Save` calling `filepath.Abs`.** The gohome home folder may be given as a relative path.
- **Exported names used only inside their package** (`ErrTransient`, `MaxErrorBody`, `MaxRetryAfter`, `StatusError`, `llm.RetryPolicy`). Unexporting saves no code. `ErrHeaderTimeout` is the anchor of `t_header_timeout`.
- **`if req.Model == "" { req.Model = c.model }`.** All three production callers set `Model`, but the default is two lines and a safe fallback.
- **Turning images upright with `x/image/draw` `Transform`.** It would link more of `x/image/draw` (size) to save about 30 lines.
- **Build tags on `dib.go` and `parse.go`.** No size gain (L6), and it would cost test coverage on two of the three OSes.
- **Anthropic `streamError` `fmt.Errorf("%s", data)` in place of `errors.New(data)`.** Cosmetic only.

## Part E: cmd/gohome, config, session, headless, sysprompt

Line numbers refer to `main` at `eb7e7ae`. Review only: the repository was not changed (`git status` shows only the three untracked files that were already there).

### Summary

- This code is already lean. `golangci-lint` with `unused`, `unparam`, `dupl` (threshold 40), `gocritic`, `nilnil`, `wastedassign`, `unconvert` and `prealloc`, run for GOOS darwin, linux and windows, with and without tests, finds nothing new. It only reports the `nilnil` in `readLayer`, which was kept on purpose in an earlier pass, and an `unparam` false positive on `config.ResolveModel` (the result is used in `cmd/gohome`).
- No unexported function is used only by tests. Every exported name in `config`, `session`, `headless` and `sysprompt` has a production user.
- Four small, safe simplifications (M1 to M4) and one low-value one (M5). Together they remove about 35 production lines.
- One problem found that needs a decision (P1). The Windows manifest has never been embedded in the binary, but the docs say it is.
- **Binary size.** Nothing in this scope is worth changing for size. In the darwin/arm64 build, the five packages make up about 113 KB of symbols out of 20.5 MB: `main` 48 KB, `session` 31 KB, `config` 20 KB, `headless` 12 KB, `sysprompt` 2 KB. Imports used only by this scope are small: `encoding/base32` 1.9 KB and `flag` 10 KB. `crypto/sha1` is shared with TLS. There are no large tables, and the only large strings are the short sysprompt defaults. JSON handling uses `encoding/json`, which the rest of the binary links anyway.
  - I built and measured M1 to M4 together: darwin/arm64 is 48 bytes smaller and windows/amd64 is 2,560 bytes smaller.
  - `resource_windows.syso` is 884 bytes and the `.rsrc` section of the exe is 792 bytes. Nothing there is larger than needed. See P1 for what is missing.

### Findings

#### M1. One loader for `--resume` and `--session`; a flatter `openSession` -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `cmd/gohome/sessions.go:13-32` (`pickResume`), `cmd/gohome/app.go:234-248` (`loadSessionByID`) and `app.go:193-232` (`openSession`).
- **Now:** Two functions each call `session.List(home, cwd)` and then `session.Load` on one listing. `pickResume` takes `listings[0]`; `loadSessionByID` takes the listing whose ID or file name matches. `openSession` declares `loaded` and `err` up front so it can pick one of the two in an if/else.
- **Simpler:** One function, and `openSession` calls it once:
  ```go
  // loadSaved loads a top-level session of cwd: the newest one when id is "",
  // else the one with this ID or file name without ".jsonl" (YYYY-MM-DD-<id>).
  // With id "" and no sessions it returns a nil session.
  func loadSaved(home, cwd, id string) (*session.Session, string, error) {
  	listings, err := session.List(home, cwd) // newest first
  	if err != nil {
  		return nil, "", err
  	}
  	for _, l := range listings {
  		if id == "" || l.ID == id || strings.TrimSuffix(filepath.Base(l.Path), ".jsonl") == id {
  			sess, err := session.Load(l.Path)
  			return sess, l.Path, err
  		}
  	}
  	if id == "" {
  		return nil, "", nil
  	}
  	return nil, "", fmt.Errorf("no session %q for this folder (use the session ID or the file name in the sessions folder)", id)
  }
  ```
  `openSession` then does `loaded, p, err := loadSaved(a.home, a.cwd, o.id)` inside its `if o.resume || o.id != ""` block. `pickResume` is deleted. `main_test.go:329` calls `loadSaved(home, cwd, "")`.
- **Why behaviour stays the same:**
  - `List` returns sessions newest first, so `id == ""` picks `listings[0]`, as `pickResume` did.
  - The ID and file-name match is unchanged, and so is "no sessions means start fresh".
  - `checkFlags` rejects `--resume` with `--session`. If both were ever set, `id` still wins, as before.
  - **One visible change: error text.** A failed `--resume` no longer has the internal `pickResume: list:` or `pickResume: load <path>:` prefix. The load prefix also repeated the path that `session.Load` already gives. Example: `gohome: cannot resume: pickResume: load /x.jsonl: session: no session_start found in /x.jsonl` becomes `gohome: cannot resume: session: no session_start found in /x.jsonl`. No test checks this text.
- **Lines:** about 24 production lines removed (sessions.go -21, app.go -3 net).
- **Binary size:** measured together with M2 to M4 (see Summary).
- **Risk:** low.
- **Verify:**
  - Tried in a scratch copy: `go vet`, then `go test ./gohome/cmd/...` passes. That covers `TestOpenSession_ByID`, `_ByFileName`, `_UnknownIDIsAnError`, `_ResumeLoadErrorIsAnError` and `_ResumeLineHiddenUnderSilent`, plus `TestPickResume_SkipsChildAndLoadsChildren`, which can be renamed.
  - By hand: `gohome --resume` and `gohome --session <id>` in a folder with sessions, and `--resume` in an empty folder.
- **Flowchart:** `st_resume` is anchored on `cmd/gohome.(*app).openSession`, which keeps its name. `pickResume` and `loadSessionByID` are not anchored.

#### M2. Drop the `verbose` parameter of `headless.NewInteractiveFrontend` -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `internal/headless/frontend.go:53-57`. Callers: `cmd/gohome/headless.go:155`, `cmd/gohome/app_test.go:148`, eight calls in the headless tests (`frontend_test.go`, `policy_test.go:131`, `integration_test.go:72`) and `test/e2e/smoke_test.go:280, 888`.
- **Now:** `NewInteractiveFrontend(input, verbose, output, opts)`. Every caller passes `true`, production and tests alike. JSONL mode cannot run without `--verbose`: `checkFlags` (`cmd/gohome/main.go:202-203`) exits 2 for `--prompt -` without it. A non-verbose interactive frontend is a state nothing creates.
- **Simpler:** `NewInteractiveFrontend(input io.Reader, output io.Writer, opts Options)`, which calls `NewFrontend(true, output, opts)`. Add a doc comment saying JSONL mode always writes every event.
- **Why behaviour stays the same:** Every caller already passes `true`. The `--verbose` requirement for `--prompt -` stays in `checkFlags`, so the usage error and exit code 2 do not change.
- **Lines:** about 0 net in production. It removes one parameter that can only be `true`, at 12 call sites.
- **Binary size:** measured together (see Summary).
- **Risk:** low.
- **Verify:** Tried in the scratch copy: `go vet ./gohome/...`, `go vet -tags e2e ./gohome/test/e2e/` and `GOOS=windows go vet ./gohome/...` pass, and `go test ./gohome/internal/headless/... ./gohome/cmd/...` passes.
- **Flowchart:** `hl_jsonl` is anchored on `internal/headless.NewInteractiveFrontend`. The name stays, so no change.

#### M3. Remove `app.logFile`; always log "gohome exiting" -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `cmd/gohome/app.go:67, 76, 88`, `main.go:110` and `tui.go:226-228`.
- **Now:** `main` passes the log file into `appOptions` and then into `app`. Its only use is `if a.logFile != nil { slog.Info("gohome exiting") }` in `runTUI`. `main` closes the file itself (`main.go:134-136`).
- **Simpler:** Remove the field from both structs and the option. In `runTUI`, call `slog.Info("gohome exiting")` with no condition.
- **Why behaviour stays the same:** When logging setup fails, `initLogging` sets `slog.DiscardHandler` (`main.go:175`) and returns nil. The unguarded `slog.Info` then writes nothing, which is what the guard does today. When logging works, the file is not nil and the line is written as before. The only test that calls `runTUI` (`TestRunTUI_ClassifierFailureEndsSession`) returns before this line.
- **Lines:** about 5.
- **Binary size:** measured together (see Summary).
- **Risk:** low.
- **Verify:**
  - Tried in the scratch copy: `go test ./gohome/cmd/...` passes.
  - By hand: quit the TUI and check that the day's log in `~/.gohome/logs/` ends with "gohome exiting". Use a throwaway `HOME`, not the real `~/.gohome`.
- **Flowchart:** none.

#### M4. One `merge` function in config -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `internal/config/config.go:385-411`. Callers: `config.go:381`, `repair.go:82` and `startup.go:62`.
- **Now:** `merge(global, gName, project, pName)` only forwards to `mergeLayers(..., true)`. `globalBroken` calls `mergeLayers(..., false)` directly. There are two names and two doc comments for one function.
- **Simpler:** Keep one function, `merge(global, globalName, project, projectName, checkAutoModel bool)`, with the `checkAutoModel` note in its comment. `load` and `LoadGlobalObject` pass `true`; `globalBroken` passes `false`. Update the `validate` comment, which points at `mergeLayers`.
- **Why behaviour stays the same:** Each call site passes the same value it gets today.
- **Lines:** about 4.
- **Binary size:** none (the compiler already inlines the wrapper).
- **Risk:** low.
- **Verify:** Tried in the scratch copy: `go test ./gohome/internal/config/...` passes.
- **Flowchart:** none. `merge` and `mergeLayers` are not anchored.

#### M5. Low value: `annotatedKeys` lists 7 keys whose source nothing reads -- RESOLVED in v1.0.0-dev4 (#97, option (a))

- **Where:** `internal/config/config.go:523-530`. The only reader is `internal/tui/config_overlay.go:106-122`.
- **Now:** `LoadAnnotated` works out a source for 17 keys. The `/config` overlay reads 10 of them. Nothing in production reads the sources of `autoCompact`, `autoCompactMode`, `autoCompactPct`, `autoCompactLeftover`, `autoCompactPrompt`, `cacheSudoPassword` and `webSearch`. Only `TestLoadAnnotated` (`config_test.go:375-381`) checks three of them.
- **Simpler:** Choose one:
  - **(a)** Drop the 7 keys from the list. Point the three test cases at listed keys; the `shellAllowCdOutsideProject` case already covers a project `false` overriding a global `true`.
  - **(b)** This is a feature change, not a cleanup: show those settings in `/config`. The overlay shows no compaction, sudo-cache or web-search setting today, which may be an oversight.
- **Why behaviour stays the same (a):** The overlay reads only the 10 keys that stay. Its `cmp.Or(..., SourceDefault)` fallback is never reached for them.
- **Lines:** about 2 in production and 6 in tests.
- **Binary size:** none worth noting.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/config/ ./gohome/internal/tui/`. The `/config` golden files must not change.
- **Flowchart:** none.

### Problem found (needs a decision; not a pure cleanup)

#### P1. The Windows application manifest was never embedded -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/cmd/gohome/versioninfo.json:38` (`"ManifestFilename": "gohome.manifest"`), `gohome/cmd/gohome/gohome.manifest` and `main.go:3` (`//go:generate goversioninfo -o resource_windows.syso`).
- **Evidence:**
  - goversioninfo v1.7.0, the version in the local module cache, reads the JSON key `ManifestPath` (`goversioninfo.go:40`). `ManifestFilename` is ignored.
  - `resource_windows.syso` has held only one resource type, `RT_VERSION` (16), since it was added in #39. It is 884 bytes in every commit.
  - I cross-built windows/amd64 and read its `.rsrc` section with `debug/pe`: 792 bytes, one type (`RT_VERSION`), no `RT_MANIFEST` (24). The version-info data entry points inside `.rsrc`, so the version info works.
  - `docs/old/windows-defender.md:22` says "Mitigated -- binary now embeds manifest and version info". Only the version info is embedded.
- **Options:**
  - **(a) No behaviour change:** delete `gohome.manifest` and the `ManifestFilename` key, and correct the doc line.
  - **(b) Do what was intended:** rename the key to `ManifestPath`, update the stale `version="0.5.0.0"` in the manifest, and run `go generate`. The exe grows by about 1.1 KB. Windows would then apply `asInvoker`, the Windows 10/11 compatibility ID, the UTF-8 ANSI code page and PerMonitorV2 DPI awareness. That is a real behaviour change. Go calls the W APIs, so the code page change should not matter, but test it on Windows, including the Defender scan.
- **Side note:** The committed syso has COFF machine type ARM64 (`0xAA64`), because `go generate` ran on an arm64 Mac and goversioninfo picks the type from GOARCH. This does no harm for windows/amd64: the Go linker writes the `.rsrc` relocations itself (`cmd/link/internal/ld/pe.go`, `addpersrc`), whatever the type, as the check above shows. Adding `-64 -arm=false` to the `go:generate` line would make the output the same on every machine. That is optional.

### Looked at and left alone

- **`signal.NotifyContext` in `runHeadless`** (`headless.go:178-188, 218-220`). It would remove the goroutine, the `atomic.Bool` and the `close(sigCh)`, about 8 lines, with the same exit 130. But I measured a cost: windows/amd64 +7.7 KB and darwin +34 KB of file size (+2.4 KB of code, crossing a 16 KB segment boundary), from `signalCtx` and `WithCancelCause`. Not worth it with the size guard this close.
- **A `fail(code, format, args...)` helper for the repeated print-and-exit blocks in `main`.** Net -1 line in a trial. Not worth it.
- **`session.Warning`**, which is only used to format headless stdout warnings (`headless/frontend.go:247`) and never goes into a session file. Moving it to `headless` saves no lines, and the output bytes must stay the same.
- **`approval` and `subagent_done` events**, written but never read by `Load`. They are the audit record in the file, and `Load` says it ignores them.
- **The mutex on `createdFiles`.** Today every caller runs on the main goroutine (startup, `/new` from `Update`, and exit after `p.Run`). Removing it would depend on an unwritten Bubble Tea rule.
- **Defaults applied twice.** Shell timeouts are defaulted in `WithDefaults` and in `tools.ShellTool.timeouts`; classifier limits in the `Settings` methods and in `autoclass.New`. The second copy serves zero-value structs in tests, and it is outside this scope.
- **`parseLayer` decoding each file twice.** It is needed so that a wrong type names the file (ADR-004).
- **`systemPrompt` building both the prompt and its view, and dropping one.** `EnvBlock` is a string join, so the cost is nothing.
- **The `logger` parameter of `validateHistory`.** `validate_test.go` passes a capture logger.
- **The `SetMainSession` fallback in `headless.Frontend.Emit`.** Many tests rely on "the first session to emit is the main one".
- **The `isBlank` and `parseListing` wrappers.** They keep `blankReader` and `listingReader` testable with an `io.Reader`.
- **`ParentToolUseID` and `ParentToolUseIDs`.** Not the same state: after a resume, the first holds the current call and the second holds the spawn ID plus each resume.
- **Wiring shared between the TUI and headless paths.** They already share `newApp`, `newGuard`, `newAgent`, `finish` and `inputLoop`. The rest differs for real reasons: the TUI always sets up the classifier for `/auto`, and its signal handler also calls `p.Quit`.
- **The duplicated version fields in `versioninfo.json`.** The format needs both `FixedFileInfo` and `StringFileInfo`.
- **`Settings.validate`, `openSession` nesting and `session.Load`.** Covered by the 12-12 review. M1 flattens `openSession` only as a side effect.

### How this was checked

- Read `AGENTS.md`, `docs/GOAL.md`, the relevant ADRs (004, 005, 006, 007, 008, 014, 017, 019, 020, 022, 023, 024) and the three earlier reviews. Nothing above repeats an item they proposed or turned down.
- Every "only used here" claim was checked with grep over the whole repo, tests and e2e included.
- M1 to M4 were applied in an exported copy of HEAD. `go vet ./gohome/...`, `go vet -tags e2e ./gohome/test/e2e/` and `GOOS=windows go vet ./gohome/...` pass. `go test` passes for `cmd/...`, `config`, `session`, `headless` and `sysprompt`, and for the TUI flowchart and gallery tests (run without `-update`, `-gallery` or `-flowchart`).
- Sizes come from clean `go build -ldflags "-X main.version=dev"` builds of the exported HEAD and of the changed copy, for darwin/arm64 and windows/amd64.

## Part F: Test code

Review only. Nothing in the repo was changed. Repo `main` at `eb7e7ae`. Findings already proposed or turned down in `docs/old/2026-12-09-simplify-review.md`, `docs/old/2026-12-11-simplify-review.md` and `docs/reviews/2026-12-12-code-quality-review.md` are left out.

### Summary

- **Run time.** `go test ./gohome/... -count=1` takes 10.7 s wall time with a warm build cache (15.6 s for the first `-json` run). 2,257 tests, all pass.
- **The suite waits on the slowest package:** `internal/tools` 8.9 s, `internal/tui` 6.1 s, `internal/session` 3.1 s. Every other package takes 2 s or less. Most of that is fixed process and link overhead.
- **The slowest tests:**
  - `TestBash_FinishedBeforeDeadlineIsNotTimedOut` and `TestBash_BackgroundJobHoldingPipeKeepsOutput` take 2.0 s each. Both wait for the production `shellWaitDelay` of 2 s.
  - `TestMdStreamMatchesFullRender` takes 1.65 s.
  - `TestListSameStartTimeKeepsOrder` takes 1.52 s. It writes 200 session files with 2 fsyncs each.
  - `TestPasteIntoApprovalPattern`, `TestPasteIntoApprovalSteer` and `TestPasteIntoSudoPassword` take 0.53 s each. Each one runs a cursor blink command that sleeps.
- **X1 to X3 together save about 4.9 s of test time at almost no cost in lines.** The tools package drops to about 6.9 s and the TUI package to about 4.5 s, so the wall time drops by about 2 s.
- **Orphan golden files: none.** There are 39 `TestSnapshots` subtests and 39 golden files. Every other testdata file is read by a test.
- **Test-only packages in production: none.** `go list -deps ./gohome/cmd/gohome` has no `imagetest`, `llmtest`, `sessiontest`, `toolstest`, `tuitest` or `testing`.
- **Size.** About 460 test lines can go, out of about 37,000.
- **What was checked:**
  - `golangci-lint` with `dupl` (threshold 60) and `unparam` on the test files, using a config in the scratchpad.
  - A grep for `time.Sleep`, `time.After`, fakes and helpers.
  - X1, X2 and X3 were run as changed copies through `go test -overlay`, with the files kept in the scratchpad. All three pass.
  - For X3, the overlay also swapped the production stable sort for an unstable one. The test with 30 sessions still fails as it should.

### Findings, ranked by value

#### X1. The `paste` helper sleeps 530 ms on every approval field (TUI) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/internal/tui/paste_test.go:20-27` (helper), `:83-141` (three tests), and `gohome/internal/tui/sudo_prompt_test.go:105-116`.
- **What is there now:**
  - `paste` calls `m.Update(tea.PasteMsg{...})`, then runs the returned command. For an approval text field, that command is the bubbles cursor `Blink` command. It blocks for `defaultBlinkSpeed` (530 ms, `bubbles/v2/cursor/cursor.go:14`).
  - Its result is thrown away, so running it does nothing except wait. For the other 8 callers the command is nil.
  - `TestPasteIntoApprovalPattern`, `TestPasteIntoApprovalSteer` and `TestPasteIntoSudoPassword` are three copies of the same 19-line test.
  - `TestSudo_PasswordStagePaste` repeats the password case.
- **Simpler version:**
  - `paste` becomes the one line `m.Update(tea.PasteMsg{Content: text})`.
  - The three approval tests become one table: request, key that opens the field, field getter and expected value.
  - Fold `TestSudo_PasswordStagePaste` into the password row: press Enter at the end and check `dec.SudoPassword`.
- **Coverage stays the same:**
  - The command was never fed back into `Update`, so the model state is identical.
  - `TestPasteStartsFileSearch`, the one test that needs the command, calls `m.Update` directly and only checks `cmd != nil`.
  - The table keeps every assertion (field value, empty editor, `requireNoReply`, `requireNothingSent`). The Enter step keeps the `SudoPassword` check from the sudo test.
- **Verified:** with the one-line helper, all 11 `TestPaste*` tests pass in 0.00 s each.
- **Saves:** about 40 lines and 1.6 s.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/tui/ -run 'TestPaste|TestSudo' -count=1 -v`, plus the TUI coverage profile before and after (look at `handlePaste`).

#### X2. Two 2-second shell tests wait on the same code path (tools, the slowest package) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/internal/tools/shell_test.go:104-125` (`TestBash_FinishedBeforeDeadlineIsNotTimedOut`) and `gohome/internal/tools/shell_unix_test.go:105-120` (`TestBash_BackgroundJobHoldingPipeKeepsOutput`).
- **What is there now:** both start a background job that holds the output pipe after the shell exits. Both then wait the full `shellWaitDelay` (2 s, `shell.go:22`) and take the `exec.ErrWaitDelay` branch with `killed == false`.
  - The first checks: not timed out, exit 0, and the `cd` is kept, with a deadline (300 ms) that passes during the wait.
  - The second checks: exit 0, the output is kept, and Execute returns in under 4 s.
- **Simpler version:** one test in `shell_unix_test.go`.
  - It runs `(sleep 3 &); echo bg; cd sub` with `timeout_ms: 300`, using `dirFixture`.
  - It checks: not `IsError` and no "timed out", `[exit code 0]`, `bg` in the output, `sess.Dir() == sub`, and a duration under 4 s.
  - It can also check the line "a background process still holds the output open". No test checks that line today.
- **Coverage stays the same:** both old tests run the same branch. The merged test makes all the assertions of both. It also covers the background note.
- **Verified** with an overlay: passes in 2.02 s, and the output has the note.
- **Saves:** about 20 lines and 2.0 s in the package that sets the wall time.
- **Option outside test code:** make `shellWaitDelay` a package `var` that the test lowers to about 200 ms. This saves another 2 s, but it changes production code.
- **Risk:** low. The same platforms run it: `skipOnWindows` and the `!windows` build tag both mean Unix.
- **Verify:** `go test ./gohome/internal/tools/ -run 'TestBash|TestShellDir' -count=1 -v`, plus the tools coverage profile (`ShellTool.Execute`).

#### X3. `TestListSameStartTimeKeepsOrder` writes 200 sessions where 30 are enough (session) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/internal/session/list_test.go:245-272`.
- **What is there now:**
  - The test writes 200 sessions through the real writer. Each one does 2 fsyncs, and Go uses `F_FULLFSYNC` on macOS. That makes 1.52 s.
  - The size is only there so that an unstable sort shows up. Go's sort switches from insertion sort (which is stable) to pdqsort above 12 elements.
- **Simpler version:** `range 30` and `want 30`, with a one-line comment: "more than 12, so an unstable sort would not fall back to insertion sort".
- **Coverage stays the same:** verified with overlays.
  - With 30 sessions the test passes in 0.26 s.
  - When `list.go:48` is changed from `sort.SliceStable` to `sort.Slice`, it fails all 3 runs (`listing 0 is "s011", want "s002"`).
- **Saves:** 0 lines and about 1.25 s.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/session/ -run TestListSameStartTimeKeepsOrder -count=1 -v`.

#### X4. Shell timeout tests: one is redundant, three can be one table (tools) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/internal/tools/shell_test.go:43-56` (`TestBash_Timeout`) and `gohome/internal/tools/shell_unix_test.go:48-85` (`TimeoutKeepsPartialOutput`, `TimeoutKillsChildProcess`, `TimeoutWithBackgroundJob`; `dupl` flags the last two).
- **What is there now:** `TestBash_Timeout` checks only `IsError` and "timed out". `TestBash_TimeoutKillsChildProcess` makes the same checks, plus a duration check, on the same platforms.
- **Simpler version:**
  - Delete `TestBash_Timeout`.
  - Make the three Unix tests one table: `{command, timeout_ms, maxDur, wantOut}`.
  - Use 300 ms for the partial-output row; 500 ms is not needed.
- **Coverage stays the same:** the kill-on-timeout path keeps its checks in the "kills child" row. Every row keeps all its old assertions.
- **Side note:** `execBashGuarded` calls `runTool`, which can call `t.Fatalf`, from a goroutine. It never fires today, because `Execute` never returns an error. Keep that in mind if the helper changes.
- **Saves:** about 27 lines and about 0.3 s.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/tools/ -run 'TestBash_.*Timeout' -count=1 -v`.

#### X5. Two copies of `blockingClient`, and two sleep-before-cancel races (agent, cmd/gohome) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/cmd/gohome/main_test.go:37-50`, `gohome/internal/agent/cancel_test.go:20-36` and `:50-74`, and `gohome/internal/agent/spawn_test.go:690-706`.
- **What is there now:**
  - There are two identical fakes: one delta, then the stream stays open until a background context ends. Five tests use them, and the agent copy's `firstDelta` is always "partial".
  - `TestRun_CancelMidTurn` and the "cancelled" case of `TestSpawnEndReasons` cancel after `time.Sleep(20 * time.Millisecond)`, assuming the stream is open by then.
  - If the cancel comes before `Run` reaches `Turn`, `Run` returns at `run.go:37` without the `EventTurnDone{StopReason: "cancelled"}` that the test needs. This is rare, but it can happen on a loaded runner with `-race`.
- **Simpler version:**
  - One helper in `llmtest`, for example `llmtest.Blocking(t) (client, started <-chan struct{})`. It sends "partial", closes `started` on the first `Stream` call, and closes the stream on `t.Context()` done.
  - The agent tests cancel after `<-started` instead of sleeping.
  - Drop the `bgCtx` and `bgCancel` setup at each call site.
- **Coverage stays the same:** the same events reach `Turn`. The cancel still lands while the stream is open, now for certain. The cmd/gohome tests already wait for the first event, so they keep their behaviour.
- **Saves:** about 40 lines, and both timing-based waits go.
- **Risk:** low.
- **Verify:** `go test -race -count=20 ./gohome/internal/agent/ -run 'TestRun_CancelMidTurn|TestSpawnEndReasons'` and `go test ./gohome/cmd/gohome/`.

#### X6. `edit_test.go`: nine near-identical tests can be one table (tools) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/internal/tools/edit_test.go:23-93` and `:107-229`. The tests are `UniqueReplacement`, `ReplaceAll`, `ErrorOnNonUniqueWithoutReplaceAll`, `ErrorOnNoMatch`, `EmptyOldStringRejected` (already a table), `CRLFMultiLine`, `CRLFRetryRespectsUniqueness`, `CRLFRetryNewStringWithCRLF` and `LFFileUnaffected`. `dupl` flags two pairs.
- **What is there now:** each test writes a temp file, runs `runTool` with old, new and `replace_all`, then checks `IsError`, an error substring, and the file text.
- **Simpler version:**
  - One table, `{name, content, old, new, replaceAll, wantErr, wantFile}`.
  - Every error row also checks that the file is unchanged.
  - `CRLFRetryRespectsUniqueness` becomes two rows on the same content: the plain call errors, and the `replace_all` call gives the expected file. The plain call left the file unchanged, so the second row starts from the same state.
  - `ReplaceAll` compares the whole file in place of "no aaa left, 3 zzz".
- **Coverage stays the same:** every input and expected result is kept. The error rows check more than before.
- **Stay as they are:** `MissingFile`, the read-before-edit tests, and the mode and symlink tests.
- **Saves:** about 95 lines.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/tools/ -run TestEdit -count=1 -v`, plus the coverage of `edit.go` before and after.

#### X7. Guard setup in `agent/run_test.go`: a wrapper that does nothing, and inline copies -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/internal/agent/run_test.go:43-73`, `:297-302`, `:383-391` and `:482-494`.
- **What is there now:**
  - `guardFE` wraps `*fakeRecorder` to make a `guard.Frontend`. But `fakeRecorder` already has `RequestApproval` with the exact signature (`events_test.go:57`), and the guard does no type checks on its frontend (`check.go:141,196`).
  - `TestRun_MixedBatch` and `TestDispatchTool_SudoPasswordInContext` build `Compile` + `guardFE` + `NewGuard` inline. That is exactly `compileDenyGuard(t, fe)`.
  - `compileDenyGuard`'s comment says "always denies". In fact it returns whatever `fe` returns.
- **Simpler version:**
  - Delete `guardFE` and pass `fe` to `guard.NewGuard`.
  - Rename `compileDenyGuard` to `askGuard` and fix its comment.
  - Use it at the two inline sites.
- **Optional:** the same "empty whitelist, yolo on" guard is also built by hand in `cmd/gohome/main_test.go:127`, `tui/sanitize_test.go:317` and four times in `test/e2e/smoke_test.go`. A `guardtest.Yolo(t, fe)` helper would cover all of them, but it is a new package for about 40 lines.
- **Coverage stays the same:** the guards are built from the same parts.
- **Saves:** about 20 lines (about 60 with the option).
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/agent/`, plus `go vet -tags e2e ./gohome/test/e2e/` if the option is taken.

#### X8. Tests already covered by another test (agent, guard) -- RESOLVED in v1.0.0-dev4 (#97)

- **`TestTurn_ThinkingWithoutSignature`** (`gohome/internal/agent/turn_test.go:291-321`):
  - It runs the same event shape as `TestTurn_ThinkingThenText` (`:235-289`): a thinking delta, a thinking done with no signature, text, then turn done.
  - The only extra check is `Signature == ""`.
  - Replace `ThinkingThenText`'s block checks with one `reflect.DeepEqual` against `[]common.Block{{Kind: BlockThinking, Text: "reasoning..."}, {Kind: BlockText, Text: "The answer"}}`. That includes the empty signature. Then delete the second test.
- **`TestDecision_DenyInfo_Field`** (`gohome/internal/guard/guard_test.go:279-288`):
  - It builds a `Decision` literal and checks that the field it just set is not empty. It tests no code.
  - `TestCheck_Denylist_BlocksBeforeYolo` (`:290-313`) checks that `Check` sets `DenyInfo`.
  - This is a leftover of the 12-09 "struct literal tests" rule.
- **`TestCheck_SudoCommand_SetsNeedsSudoPassword` and `TestCheck_SudoPassword_ThreadedToDecision`** (`guard_test.go:238-249` and `:263-277`):
  - They have the same setup: an empty whitelist, `withGOOS(linux)`, and "sudo apt install vim".
  - One checks `fe.lastReq.NeedsSudoPassword`, the other `dec.SudoPassword`. Make them one test with both checks.
- **Saves:** about 40 lines.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/agent/ ./gohome/internal/guard/`, plus the coverage profiles.

#### X9. Tests of test-only helpers (imagetest, tuitest) -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/internal/image/imagetest/imagetest_test.go` (37 lines) and `gohome/internal/tui/tuitest/tuitest_test.go` (46 lines).
- **What is there now:** these test helpers that exist only for tests.
- **Every case is already covered by the tests that use the helpers:**
  - **`PNG` and `WritePNG`:** `TestRead_ImageReturnsImage` (`tools/read_test.go:224`) checks the exact size "(1568x500, resized from 3136x1000)".
  - **`HugePNG`:** `TestProcess_RejectsHugePixelCount` (`image/image_test.go:181`) and `TestRead_ImageTooLarge` expect a "megapixels" error. That error appears only if the header decodes to the right size.
  - **`NoColor`:** the golden files hold 40 bold and 25 reverse-video codes and no colour codes. `TestSnapshots` fails if `NoColor` drops attributes or keeps colours.
  - **`Text`:** every typing test uses it. `config_wizard_test.go:479` ("café") and `model_keys_test.go:85` ("ab") cover the multi-rune case.
- **Simpler version:** delete both files. The packages then report `[no test files]`, like `llmtest`.
- **Saves:** 83 lines.
- **Risk:** low. The only loss is a more direct failure message when a helper breaks.
- **Verify:** `go test ./gohome/...`.

#### X10. `common/stream_test.go` builds `StreamRequest` by hand 9 times -- RESOLVED in v1.0.0-dev4 (#97)

- **Where:** `gohome/internal/llm/common/stream_test.go`. The hand-built calls are at lines 33, 64, 97, 145, 193, 220, 266, 337 and 382. `dupl` flags 145, 193 and 337.
- **What is there now:** each site repeats the same 8 lines: `StreamConfig{HTTPClient: &http.Client{}, Retry: RetryPolicy{MaxRetries: 1}, Prefix: "test", [IdleTimeout]}`, the `NewRequest(POST, srv.URL)` func, and the pump. The file already has a `streamAll` helper (line 451) that does this, but only the later tests use it.
- **Simpler version:** give `streamAll` a `StreamConfig` argument (or an idle-timeout argument). Use it in `HappyPath` (with `scriptedPump(okTurn)`), `4xxError`, `IdleTimerResetByData`, `ErrorBodyCapped` and `RejectedStatus`.
  - `ContextCancel`, `IdleTimeout` (it needs its own 5 s guard), `NoGoroutineLeak` (its own client) and `SlowConsumerNotIdle` (it sleeps before reading) keep their own calls.
- **Coverage stays the same:** the config, server and pump are the same.
- **Saves:** about 35 lines.
- **Risk:** low.
- **Verify:** `go test ./gohome/internal/llm/common/ -count=1`.

#### X11. Small groups that read better as tables -- RESOLVED in v1.0.0-dev4 (#97)

- **`gohome/internal/llm/factory_test.go:14-32`:** `TestNew_Anthropic` and `TestNew_OpenAI` become two rows, `{wire, check type}`.
- **`gohome/cmd/gohome/headless_test.go:197-235`:** the four `checkImageFlags` error tests (`RequiresPrompt`, `NotWithJSONL`, `BadImageExitsBeforeSend`, `CorruptBodyExitsBeforeSend`) become one table, `{file name, file bytes, args, prompt, want error or prefix}`.
- **`gohome/internal/tui/config_wizard_test.go:178-212`:** the three "Esc goes back" tests become `{from step, want step}` rows. `dupl` flags them.
- **`gohome/internal/agent/spawn_test.go:908-964`:** `TestSpawnResumeModelChange` and `TestSpawnResumeSameModelNoModelChange` become one table, `{switch model, want model_change lines 1 or 0}`.

Each table keeps every input and assertion. Together they save about 60 lines. Risk: low. Verify with the package tests.

### Looked at and left alone

- **`TestMdStreamMatchesFullRender`** (1.65 s): it checks every prefix. `TestMdStreamRandomChunks` grows by 1 to 64 bytes, which is a different path. After X1 the TUI package is not the slowest.
- **Idle-timeout tests in `llm/common`** (0.1 to 0.4 s): they need real time to test the idle timer, and the margins are fine.
- **`TestNoTUIImport`** (8 runs of 0.08 s): it runs `go list` to guard the layer rule.
- **The `vision_test.go` 100 ms "no event" windows:** a slow machine makes them pass, never fail.
- **The four teatest tests in `tui_test.go`:** the 12-09 pass already proposed moving teatest polling to direct `Update` calls. `approval_test.go` keeps one real-program test on purpose.
- **Shared recording frontend, session-file writer** (`cmd/gohome/main_test.go:309` and `session/list_test.go:20`) **and settings writers** (`writeCfg`, `writeRaw`, `writeSettings`): already proposed in 12-09 step 6.
- **`guard_test.go` `TestCheck_Denylist_*` (5 tests):** 12-09 step 5 already listed tables for the guard outcomes and the denylist.
- **The three spawn-parent constructors** (`buildSpawnParent`, `spawnAgentWith`, `spawnParentWithWriter`): they use different session IDs ("parent" and "parent-sess"), and about 30 assertions name the child IDs. Merging them is a lot of churn for little gain.
- **`interp_test.go`'s 5 "Compile, then loop `Allows`" blocks:** these are security tests whose tables read clearly. A helper would save about 20 lines.
- **`writeImage` in the anthropic and openai tests:** kept by a 12-09 decision.
- **`fakeStateClient`:** its `name` field is used to check the client/model pairing.
- **`recordingClient`:** it wraps a real wire client, which `llmtest.Client` cannot do.
- **`writeDenylistFile` and `writeWhitelistFile`** (`dupl` hit): 10 lines each, in two files. A shared helper is too small to be worth it.
- **`TestEventKindConstants`:** kept by 12-09; it pins the headless JSONL values.
- **The flowchart node and coverage tests:** none of the findings touch them or any anchored production function.

