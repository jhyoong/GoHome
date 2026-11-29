# Design: web search and web fetch tools

GOAL.md item 6 (web search) is still pending. This review covers how to add it.

## Findings from the code

- gohome targets local LLM endpoints (GOAL.md items 4 and 6). Provider-side search tools (Anthropic and OpenAI hosted web search) only work on their own APIs, so search must run inside gohome as a normal tool.
- A tool implements four methods (`internal/tools/tool.go`). Tools are registered in `cmd/gohome/main.go` (around line 397). Subagents get the tool automatically through `Registry.Without("subagent")`.
- `summaryFor` in `internal/guard/check.go` only gives a detailed summary for `shell`. Other tools show only their name in the approval prompt, and whitelist rules cannot match on their input.
- Dependencies are kept small: there is a 25 MB binary size check in CI, and GOAL.md item 5 asks for low CPU and RAM use.

## Decisions

- Backend: self-hosted SearXNG first. It has a JSON API (`/search?q=...&format=json`), needs no API key and fits the local-first goal. Other backends (Brave, Tavily) can be added later behind the same interface.
- Two tools: `web_search` and `web_fetch`, both in the first version.
- Do not scrape DuckDuckGo or Google HTML. It breaks often and goes against their terms.

## Design

### Tools
- `web_search`: input `query` (required) and `max_results` (optional). Returns a list of title, URL and snippet.
- `web_fetch`: input `url` (required). Returns the page as plain text, cut at a size limit.

Keeping them separate lets the model search first and then read only the pages it needs. This saves context, which matters with local models.

### Backend interface
```go
type SearchBackend interface {
    Search(ctx context.Context, query string, n int) ([]Hit, error)
}
```
The first implementation is SearXNG.

### Config
Add a `webSearch` block to `Settings`:
```json
"webSearch": {
  "backend": "searxng",
  "baseURL": "http://192.168.x.x:8080",
  "apiKeyEnv": "",
  "maxResults": 5,
  "fetchMaxBytes": 50000
}
```
If no backend is set, do not register the tools, so the model never sees a tool that cannot work.

### Dependencies
- The standard `net/http` library for requests.
- `golang.org/x/net/html` for HTML to text. Drop `script`, `style`, `nav` and similar content.
- No headless browser and no readability library.

### Safety
- Extend `summaryFor` so the approval prompt shows the query (`web_search`) or the URL (`web_fetch`). Whitelist rules can then match on domains, for example `web_fetch` for `docs.python.org/*`.
- Fetched content is untrusted. Run it through the existing bidi and control-character cleaning before it reaches the model or the TUI.
- Respect context cancellation, set a request timeout, cap the response size, and allow only `http` and `https`.
- For `web_fetch`, block private and loopback IPs by default. The configured SearXNG host is the only exception.

### Testing
- Unit tests with `httptest` servers for parsing, size limits and errors.
- One E2E test against a real local SearXNG instance (local IP only, never a public endpoint).

## Steps
1. Config field and `SearchBackend` interface with the SearXNG backend.
2. `web_search` tool and tests.
3. `web_fetch` tool: HTML to text, size limits, URL rules, and tests.
4. Approval summary change in `summaryFor`, and whitelist examples in README.md.
5. Live test against local SearXNG.
