# Web Search and Web Fetch Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add `web_search` (SearXNG) and `web_fetch` tools to gohome so local models can search the web and read pages.

**Architecture:** Two new tools in `internal/tools`, built like the existing read/shell tools. `web_search` calls a `SearchBackend` interface; the only backend is SearXNG's JSON API. `web_fetch` uses its own `http.Client` whose dialer refuses private and loopback IPs, turns HTML into plain text, and cuts output at a byte limit. Both are registered in `main.go` only when a `webSearch` block is configured.

**Tech Stack:** Go 1.26.9, `net/http`, `golang.org/x/net/html` (only new dependency).

**Spec:** `docs/reviews/2026-11-29-web-search-tool-design.md`

## Global Constraints

- Go 1.26.9. Only one new module dependency: `golang.org/x/net` (for `html`). No headless browser, no readability library.
- Release binaries must stay under the 25 MB CI size limit.
- Tools follow the existing pattern: runtime failures return `Result{IsError: true, Content: "<tool>: ..."}` with a nil Go error.
- Approval is per tool only. The whitelist stays as is (`tools` list); whitelisting by domain is out of scope (added to FOLLOWUP_TASKS in Task 6).
- If `webSearch` is not configured, neither tool is registered.
- Only `http` and `https` URLs are accepted by `web_fetch`, including on redirects.
- E2E and live tests use a local SearXNG at a local IP, never a public search API.
- Defaults: `maxResults` 5, `fetchMaxBytes` 50000, request timeout 30 s.

Two changes from the spec, both simplifications:
- `apiKeyEnv` is dropped. SearXNG needs no key; the field comes back when a keyed backend is added.
- The "SearXNG host exception" to private-IP blocking is not needed. `web_search` uses a separate, unrestricted client pointed at the configured host; only `web_fetch` blocks private IPs.

## Review Focus

1. A URL whose host resolves to a private, loopback, link-local or unspecified address (`localhost`, `127.0.0.1`, `[::1]`, `0.0.0.0`, `169.254.169.254`, `10.x`, `192.168.x`), directly or after a redirect, must be refused. Pinned by `TestBlockedIP` and `TestWebFetch_BlocksLoopback` (Task 5). The check is at dial time so every redirect hop is covered.
2. A very large or endless response body must not use unbounded memory, and the output must stop at `fetchMaxBytes` with a marker. Pinned by `TestWebFetch_LargeBodyCut` (Task 5).
3. Page text or search snippets carrying ANSI escapes, C0/C1 controls or bidi characters must reach the model with those removed. Pinned by `TestCleanText` (Task 2) and `TestWebFetch_StripsControls` (Task 5).
4. A SearXNG instance with the JSON format turned off returns 403; the user must get an error that says how to fix it. Pinned by `TestSearXNG_JSONDisabled` (Task 2).
5. The user cancelling a turn while a fetch is hanging must return quickly. Pinned by `TestWebFetch_ContextCancel` (Task 5).

---

### Task 1: `webSearch` config block

**Files:**
- Modify: `gohome/internal/config/config.go` (add field to `Settings`, merge in `Load`, source in `LoadAnnotated`)
- Modify: `gohome/internal/config/defaults.go` (defaults)
- Test: `gohome/internal/config/config_test.go`

**Interfaces:**
- Produces:
  ```go
  type WebSearchConfig struct {
      Backend       string `json:"backend"`
      BaseURL       string `json:"baseURL"`
      MaxResults    int    `json:"maxResults,omitempty"`
      FetchMaxBytes int    `json:"fetchMaxBytes,omitempty"`
  }
  // in Settings:
  WebSearch *WebSearchConfig `json:"webSearch,omitempty"`

  const (
      DefaultWebMaxResults    = 5
      DefaultWebFetchMaxBytes = 50_000
      DefaultWebTimeout       = 30 * time.Second
  )
  func (w WebSearchConfig) Effective() WebSearchConfig // zero MaxResults/FetchMaxBytes -> defaults
  func (w WebSearchConfig) Validate() error            // backend must be "searxng"; baseURL must parse with http/https scheme and a host
  ```

- [ ] **Step 1: Write the failing tests**

  - `TestLoad_WebSearchProjectReplacesGlobal`: global sets `{"backend":"searxng","baseURL":"http://10.0.0.1:8080","maxResults":3}`, project sets `{"backend":"searxng","baseURL":"http://10.0.0.2:8080"}`. Assert merged `WebSearch.BaseURL == "http://10.0.0.2:8080"` and `MaxResults == 0` (whole block replaced, no field merge).
  - `TestLoad_WebSearchAbsentIsNil`: no `webSearch` in either file. Assert `WebSearch == nil`.
  - `TestWebSearchConfig_Effective`: `WebSearchConfig{}.Effective()` gives `MaxResults 5`, `FetchMaxBytes 50000`; set values are kept.
  - `TestWebSearchConfig_Validate`: table. OK: `{searxng, http://192.168.1.5:8080}`, `{searxng, https://s.example/sub}`. Error: backend `""`, backend `"brave"`, baseURL `""`, `"ftp://x"`, `"192.168.1.5:8080"` (no scheme), `"http://"` (no host).
  - `TestLoadAnnotated_WebSearchSource`: project sets `webSearch`; assert `Sources["webSearch"] == SourceProject`.

- [ ] **Step 2: Run tests to verify they fail**

  Run: `go test ./gohome/internal/config/ -run 'WebSearch'`
  Expected: FAIL (undefined: WebSearchConfig).

- [ ] **Step 3: Implement**

  Add the type, field, constants and the two methods. In `Load`, set `merged.WebSearch = global.WebSearch`, then replace with `project.WebSearch` when non-nil. In `LoadAnnotated`, add `"webSearch"` to `sources` and set it like the other fields.

- [ ] **Step 4: Run tests to verify they pass**

  Run: `go test ./gohome/internal/config/`
  Expected: PASS.

- [ ] **Step 5: Commit**

  ```bash
  git add gohome/internal/config
  git commit -m "feat(config): add webSearch settings block"
  ```

---

### Task 2: Text cleaning and SearXNG backend

**Files:**
- Create: `gohome/internal/tools/clean_text.go`
- Create: `gohome/internal/tools/searxng.go`
- Test: `gohome/internal/tools/clean_text_test.go`, `gohome/internal/tools/searxng_test.go`

**Interfaces:**
- Produces:
  ```go
  // cleanText removes ANSI/ESC sequences, C0 controls except \n and \t,
  // '\r', DEL, C1 controls (U+0080-U+009F), bidi controls and invalid UTF-8.
  func cleanText(s string) string

  type SearchHit struct{ Title, URL, Snippet string }
  type SearchBackend interface {
      Search(ctx context.Context, query string, n int) ([]SearchHit, error)
  }
  type SearXNG struct {
      BaseURL   string
      Client    *http.Client // set by NewSearXNG with the given timeout
      UserAgent string
  }
  func NewSearXNG(baseURL, userAgent string, timeout time.Duration) *SearXNG
  func (s *SearXNG) Search(ctx context.Context, query string, n int) ([]SearchHit, error)
  ```
  `tools` must not import `config` or `tui`; the timeout is passed in.

- [ ] **Step 1: Write the failing tests**

  - `TestCleanText`: table. `"a\x1b[31mred\x1b[0m"` -> `"ared"`; `"x\x1b]52;c;aGk=\x07y"` -> `"xy"`; `"a\r\nb"` -> `"a\nb"`; `"tab\tok\n"` unchanged; `"\u202eevil"` -> `"evil"`; `"\u200fx\u2066y"` -> `"xy"`; `"bad\xffbyte"` -> `"badbyte"`; `"\u0085c1"` -> `"c1"`; `"café 日本"` unchanged.
    The bidi set matches `isBidi` in `gohome/internal/tui/sanitize.go` (U+061C, U+200E, U+200F, U+202A-U+202E, U+2066-U+2069). Copy the set; do not import `tui`.
  - `TestSearXNG_Search`: `httptest` server asserts path `/search`, `q=go generics`, `format=json`, and `User-Agent == "gohome/test"`; returns `{"results":[{"title":"T1","url":"https://a","content":"S1"},{"title":"T2","url":"https://b","content":"S2"},{"title":"T3","url":"https://c","content":"S3"}]}`. Call `Search(ctx, "go generics", 2)`. Assert 2 hits equal to `{T1,https://a,S1},{T2,https://b,S2}`.
  - `TestSearXNG_BaseURLWithPath`: base `srv.URL + "/searx/"`; server asserts path `/searx/search`.
  - `TestSearXNG_CleansFields`: result title `"A\x1b[2Jb"`, content `"\u202ex"`. Assert hit title `"Ab"`, snippet `"x"`.
  - `TestSearXNG_JSONDisabled`: server returns 403. Assert error message contains `"403"` and `"search.formats"`.
  - `TestSearXNG_BadStatus`: server returns 500. Assert error contains `"500"`.
  - `TestSearXNG_BadJSON`: server returns `"<html>"` with 200. Assert error contains `"decode"`.

- [ ] **Step 2: Run tests to verify they fail**

  Run: `go test ./gohome/internal/tools/ -run 'CleanText|SearXNG'`
  Expected: FAIL (undefined).

- [ ] **Step 3: Implement**

  `cleanText`: single pass over runes; on ESC, skip the sequence (CSI to final byte 0x40-0x7E; OSC/DCS/SOS/PM/APC to BEL or ST; otherwise ESC plus one byte). Drop `utf8.RuneError` with width 1.
  `Search`: build URL with `url.JoinPath(BaseURL, "search")` plus query `q` and `format=json`; `http.NewRequestWithContext`; read body through `io.LimitReader(body, 2<<20)`; on 403 return `fmt.Errorf("searxng returned 403: enable the json format in SearXNG settings.yml (search.formats)")`; on other non-2xx return the status; decode `{"results":[{"title","url","content"}]}`; keep the first `n`; run `cleanText` on every field.

- [ ] **Step 4: Run tests to verify they pass**

  Run: `go test ./gohome/internal/tools/ -run 'CleanText|SearXNG'`
  Expected: PASS.

- [ ] **Step 5: Commit**

  ```bash
  git add gohome/internal/tools/clean_text*.go gohome/internal/tools/searxng*.go
  git commit -m "feat(tools): add SearXNG backend and text cleaning"
  ```

---

### Task 3: `web_search` tool and registration

**Files:**
- Create: `gohome/internal/tools/web_search.go`
- Modify: `gohome/cmd/gohome/main.go` (after the `ShellTool` registration, around line 400)
- Test: `gohome/internal/tools/web_search_test.go`

**Interfaces:**
- Consumes: `SearchBackend`, `SearchHit`, `NewSearXNG` (Task 2); `WebSearchConfig.Effective`, `Validate`, `DefaultWebTimeout` (Task 1).
- Produces:
  ```go
  type WebSearchTool struct {
      Backend    SearchBackend
      MaxResults int // default number of results
  }
  // Name() "web_search"; schema: query (string, required), max_results (integer, optional)
  ```

- [ ] **Step 1: Write the failing tests**

  Tests use a small `fakeBackend` struct in the test file that records the query and n and returns fixed hits.
  - `TestWebSearch_Format`: hits `{T1,https://a,S1},{T2,https://b,""}`. Assert content is exactly
    `"1. T1\n   https://a\n   S1\n\n2. T2\n   https://b\n"`.
  - `TestWebSearch_DefaultAndCapMaxResults`: `MaxResults 5`. No `max_results` -> backend gets 5. `max_results 50` -> backend gets 20. `max_results 0` or negative -> 5.
  - `TestWebSearch_EmptyQuery`: `{"query":"  "}` -> `IsError`, content contains `"query is required"`.
  - `TestWebSearch_NoResults`: backend returns none -> not an error, content `No results for "x".`
  - `TestWebSearch_BackendError`: backend returns `errors.New("boom")` -> `IsError`, content `"web_search: boom"`.
  - `TestWebSearch_ToolMeta`: name `web_search`, schema is valid JSON with `query` required.

- [ ] **Step 2: Run tests to verify they fail**

  Run: `go test ./gohome/internal/tools/ -run WebSearch`
  Expected: FAIL.

- [ ] **Step 3: Implement `WebSearchTool`**

  Description: `"Search the web. Returns a numbered list of title, URL and snippet. Use web_fetch to read a result."` Max cap constant `maxWebSearchResults = 20`.

- [ ] **Step 4: Register in `main.go`**

  ```go
  if ws := settings.WebSearch; ws != nil {
      if err := ws.Validate(); err != nil {
          fmt.Fprintf(os.Stderr, "gohome: webSearch config error: %v\n", err)
          os.Exit(1)
      }
      eff := ws.Effective()
      ua := "gohome/" + version
      registry.Register(tools.WebSearchTool{
          Backend:    tools.NewSearXNG(eff.BaseURL, ua, config.DefaultWebTimeout),
          MaxResults: eff.MaxResults,
      })
      // Task 5 adds WebFetchTool here.
  }
  ```

- [ ] **Step 5: Run all tests and build**

  Run: `go test ./gohome/internal/tools/ ./gohome/internal/config/ && go build -o bin/gohome ./gohome/cmd/gohome`
  Expected: PASS, build succeeds.

- [ ] **Step 6: Commit**

  ```bash
  git add gohome/internal/tools/web_search*.go gohome/cmd/gohome/main.go
  git commit -m "feat(tools): add web_search tool"
  ```

---

### Task 4: HTML to text

**Files:**
- Create: `gohome/internal/tools/html_text.go`
- Modify: `go.mod`, `go.sum` (`go get golang.org/x/net`)
- Test: `gohome/internal/tools/html_text_test.go`

**Interfaces:**
- Produces:
  ```go
  // htmlToText returns the page title and the visible text of an HTML document.
  func htmlToText(r io.Reader) (title, text string, err error)
  ```

- [ ] **Step 1: Write the failing tests**

  - `TestHTMLToText_Basic`: `<html><head><title>My Page</title><style>p{}</style></head><body><h1>Head</h1><p>One <b>two</b></p><p>Three</p></body></html>` -> title `"My Page"`, text `"Head\n\nOne two\n\nThree"`.
  - `TestHTMLToText_DropsHiddenElements`: content inside `script`, `style`, `noscript`, `svg`, `template`, `iframe`, `nav`, `footer` does not appear.
  - `TestHTMLToText_Whitespace`: `<p>a\n   b\t c</p>` -> `"a b c"`; four `<br>` in a row produce at most one blank line.
  - `TestHTMLToText_Pre`: `<pre>  x\n    y</pre>` keeps `"  x\n    y"`.
  - `TestHTMLToText_ListItems`: `<ul><li>a</li><li>b</li></ul>` -> `"- a\n- b"`.
  - `TestHTMLToText_Entities`: `<p>a &amp; b &lt;c&gt;</p>` -> `"a & b <c>"`.

- [ ] **Step 2: Run tests to verify they fail**

  Run: `go test ./gohome/internal/tools/ -run HTMLToText`
  Expected: FAIL.

- [ ] **Step 3: Implement**

  Use `html.NewTokenizer` (streaming, low memory), not `html.Parse`. Keep a skip depth for the hidden elements. Block elements (`p div br li h1-h6 tr section article header main blockquote table ul ol pre hr`) emit a line break; `li` emits `"- "`. Collapse whitespace except inside `pre`. At the end collapse 3+ newlines to 2 and trim.

- [ ] **Step 4: Run tests to verify they pass**

  Run: `go test ./gohome/internal/tools/ -run HTMLToText`
  Expected: PASS.

- [ ] **Step 5: Commit**

  ```bash
  git add go.mod go.sum gohome/internal/tools/html_text*.go
  git commit -m "feat(tools): add HTML to text conversion"
  ```

---

### Task 5: `web_fetch` tool

**Files:**
- Create: `gohome/internal/tools/web_fetch.go` (tool and safe client)
- Modify: `gohome/cmd/gohome/main.go` (register next to `web_search`)
- Test: `gohome/internal/tools/web_fetch_test.go`

**Interfaces:**
- Consumes: `htmlToText` (Task 4), `cleanText` (Task 2), `WebSearchConfig.Effective` (Task 1).
- Produces:
  ```go
  type WebFetchTool struct {
      MaxBytes     int
      UserAgent    string
      Timeout      time.Duration
      allowPrivate bool // tests only: httptest servers listen on 127.0.0.1
  }
  // Name() "web_fetch"; schema: url (string, required)
  func blockedIP(ip net.IP) bool
  ```

- [ ] **Step 1: Write the failing tests**

  All tests except the blocking ones set `allowPrivate: true`.
  - `TestBlockedIP`: true for `127.0.0.1`, `::1`, `0.0.0.0`, `::`, `10.1.2.3`, `172.16.0.1`, `192.168.1.1`, `169.254.169.254`, `fe80::1`, `fc00::1`, `224.0.0.1`. False for `8.8.8.8`, `2606:4700::1111`.
  - `TestWebFetch_BlocksLoopback`: `allowPrivate: false`, URL is an `httptest` server. Assert `IsError` and content contains `"blocked"`.
  - `TestWebFetch_HTML`: fetch `srv.URL + "/page"`; server returns `text/html; charset=utf-8` with title `T` and body `<p>hello</p>`. Content is `"URL: <srv.URL>/page\nTitle: T\n\nhello"`.
  - `TestWebFetch_PlainText`: `text/plain` body `"a\nb"` -> content `"URL: <url>\n\na\nb"` (no Title line).
  - `TestWebFetch_FinalURLAfterRedirect`: `/a` redirects to `/b`; content starts with `"URL: <srv.URL>/b"`.
  - `TestWebFetch_RejectsScheme`: `file:///etc/passwd` and `ftp://x` -> `IsError`, contains `"only http and https"`. A redirect to `file:///etc/passwd` -> `IsError`.
  - `TestWebFetch_UnsupportedType`: `application/pdf` -> `IsError`, contains `"unsupported content type"`.
  - `TestWebFetch_HTTPError`: 404 -> `IsError`, contains `"404"`.
  - `TestWebFetch_LargeBodyCut`: `MaxBytes 1000`, server streams 10 MiB of `text/plain` `"x"`. Content length <= 1000 + len(header) + len(marker); ends with `"[truncated: page text is longer than 1000 bytes]"`.
  - `TestWebFetch_StripsControls`: HTML body `<p>a\x1b[31mb\u202ec</p>` -> text `"abc"`.
  - `TestWebFetch_ContextCancel`: server handler blocks until the test ends. Cancel ctx after 100 ms; `Execute` returns within 2 s with `IsError`.
  - `TestWebFetch_SetsUserAgent`: server asserts `User-Agent == "gohome/test"`.
  - `TestWebFetch_ToolMeta`.

- [ ] **Step 2: Run tests to verify they fail**

  Run: `go test ./gohome/internal/tools/ -run 'WebFetch|BlockedIP'`
  Expected: FAIL.

- [ ] **Step 3: Implement**

  - Client: `net.Dialer{Timeout: ...}` with a `Control` func that parses the dialed `host:port` and returns an error containing `"blocked"` when `blockedIP` is true and `!allowPrivate`. Checking at dial time covers redirects and DNS answers. `CheckRedirect` refuses non-http/https targets and more than 5 redirects. `http.Client.Timeout = Timeout`.
  - `blockedIP`: `IsLoopback || IsPrivate || IsLinkLocalUnicast || IsLinkLocalMulticast || IsMulticast || IsUnspecified`.
  - Read the body through `io.LimitReader(body, 5<<20)`.
  - Content type from the header, or `http.DetectContentType` when empty. `text/html` and `application/xhtml+xml` go through `htmlToText`; other `text/*`, `application/json` and `application/xml` are used as is; anything else is an error.
  - Run `cleanText` on title and text. Cut the text at `MaxBytes` on a rune boundary and add `"\n\n[truncated: page text is longer than N bytes]"`.
  - Output: `"URL: <final URL>\n"`, then `"Title: <title>\n"` if set, then `"\n"` and the text.
  - Description: `"Fetch a web page (http or https) and return its text. HTML is converted to plain text. Output is cut at N bytes. Private and local network addresses are refused."` with N filled from `MaxBytes`.

- [ ] **Step 4: Register in `main.go`**

  Inside the `settings.WebSearch` block from Task 3: `registry.Register(tools.WebFetchTool{MaxBytes: eff.FetchMaxBytes, UserAgent: ua, Timeout: config.DefaultWebTimeout})`.

- [ ] **Step 5: Run tests and build**

  Run: `go test ./gohome/internal/tools/ && go build -o bin/gohome ./gohome/cmd/gohome`
  Expected: PASS, build succeeds.

- [ ] **Step 6: Commit**

  ```bash
  git add gohome/internal/tools/web_fetch*.go gohome/cmd/gohome/main.go
  git commit -m "feat(tools): add web_fetch tool"
  ```

---

### Task 6: Approval display, docs

**Files:**
- Modify: `gohome/internal/guard/check.go:139` (`summaryFor`)
- Modify: `gohome/internal/tui/chat.go:786` (`rawToolArg`)
- Modify: `README.md` (settings schema, whitelist example, SearXNG setup note)
- Modify: `docs/FOLLOWUP_TASKS.md` (domain whitelist item), `docs/TODO` (tick steps 1-4)
- Test: `gohome/internal/guard/guard_test.go`, `gohome/internal/tui/chat_test.go`

**Interfaces:**
- Consumes: tool names `web_search` (input key `query`) and `web_fetch` (input key `url`).

- [ ] **Step 1: Write the failing tests**

  - `TestSummaryFor_WebTools` in guard: `summaryFor("web_search", {"query":"go generics"}) == "go generics"`; `summaryFor("web_fetch", {"url":"https://go.dev"}) == "https://go.dev"`; bad JSON falls back to the tool name.
  - Add rows to `TestExtractToolArgSchemaKeys` in tui: `("web_search", {"query":"q"}) -> "q"`, `("web_fetch", {"url":"https://x"}) -> "https://x"`.

- [ ] **Step 2: Run tests to verify they fail**

  Run: `go test ./gohome/internal/guard/ ./gohome/internal/tui/ -run 'SummaryFor_WebTools|ExtractToolArgSchemaKeys'`
  Expected: FAIL.

- [ ] **Step 3: Implement**

  `summaryFor`: switch on tool with the key per tool (`shell` -> `command`, `web_search` -> `query`, `web_fetch` -> `url`). `rawToolArg`: add the two cases. The timeline line then reads `web_search: <query>` through the existing default branch of `renderToolSummary`.

- [ ] **Step 4: Run tests**

  Run: `go test ./gohome/...`
  Expected: PASS. If golden snapshots change, inspect the diff; update with `-update` only if the change is the intended one.

- [ ] **Step 5: Docs**

  - README: add the `webSearch` block (fields, defaults, that both tools appear only when it is set, restart needed after changes), the SearXNG note that `json` must be in `search.formats` in `settings.yml`, and a whitelist example `{"tools": ["web_search"]}`.
  - FOLLOWUP_TASKS: new item "Whitelist `web_fetch` by domain (host patterns in the whitelist file, persist on Always allow, suggested host pattern)".
  - TODO: tick steps 1-4.

- [ ] **Step 6: Lint, vet, commit**

  Run: `go vet ./gohome/... && golangci-lint run ./gohome/...`
  Expected: no issues.

  ```bash
  git add gohome/internal/guard gohome/internal/tui README.md docs/FOLLOWUP_TASKS.md docs/TODO
  git commit -m "feat: show web tool query and URL in approvals, document webSearch"
  ```

---

### Task 7: E2E test and live test

**Files:**
- Create: `gohome/test/e2e/websearch_test.go` (`//go:build e2e`)
- Modify: `gohome/test/e2e/README.md`
- Create: `docs/reviews/2026-11-29-web-search-live-test.md`
- Modify: `docs/TODO` (tick step 5)

- [ ] **Step 1: Write the E2E test**

  `TestE2EWebSearchSearXNG`: reads `GOHOME_E2E_SEARXNG` (skip if empty; must be a local IP). Calls `tools.NewSearXNG(url, "gohome/e2e", 30*time.Second).Search(ctx, "golang", 3)`. Asserts 1 to 3 hits, each with a non-empty title and an `http`/`https` URL. Then runs `WebFetchTool{MaxBytes: 50000, UserAgent: "gohome/e2e", Timeout: 30*time.Second}` on the first hit's URL and asserts no error and content starts with `"URL: "`.
  Note: `WebFetchTool` is used from another package here, so it can only fetch public URLs, which is what this test wants.

- [ ] **Step 2: Run it**

  Run: `GOHOME_E2E_SEARXNG=http://<local-ip>:<port> go test -tags e2e ./gohome/test/e2e/ -run TestE2EWebSearchSearXNG -v`
  Expected: PASS.

- [ ] **Step 3: Live test in the binary**

  Use the `gohome-full-test` skill. Add `webSearch` pointing to the local SearXNG in a test settings file. Check with each local model: the model calls `web_search`, the approval prompt shows the query, `web_fetch` shows the URL, a fetch of `http://127.0.0.1` is refused, a subagent can use both tools, and the binary sizes stay under 25 MB.

- [ ] **Step 4: Record and commit**

  Write results to `docs/reviews/2026-11-29-web-search-live-test.md` in the style of the earlier live test records. Tick step 5 in `docs/TODO`.

  ```bash
  git add gohome/test/e2e docs/reviews/2026-11-29-web-search-live-test.md docs/TODO
  git commit -m "test: e2e and live test for web search"
  ```
