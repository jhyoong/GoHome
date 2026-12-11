package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html/charset"
)

const (
	defaultFetchMaxBytes = 50000
	defaultFetchTimeout  = 30 * time.Second
	fetchReadLimit       = 5 << 20
	fetchMaxRedirects    = 5
)

// WebFetchTool implements the "web_fetch" tool.
type WebFetchTool struct {
	MaxBytes     int
	UserAgent    string
	Timeout      time.Duration
	allowPrivate bool // tests only: httptest servers listen on 127.0.0.1
}

func (WebFetchTool) Name() string { return "web_fetch" }

func (w WebFetchTool) Description() string {
	return fmt.Sprintf("Fetch a web page (http or https) and return its text. HTML is converted to plain text. Output is cut at %d bytes. Private and local network addresses are refused.", w.maxBytes())
}

var webFetchSchema = json.RawMessage(`{
  "type": "object",
  "properties": {
    "url": {"type": "string", "description": "http or https URL to fetch"}
  },
  "required": ["url"]
}`)

func (WebFetchTool) InputSchema() json.RawMessage { return webFetchSchema }

type webFetchInput struct {
	URL string `json:"url"`
}

func (w WebFetchTool) maxBytes() int {
	if w.MaxBytes <= 0 {
		return defaultFetchMaxBytes
	}
	return w.MaxBytes
}

// extraBlocked lists non-public ranges not covered by the net.IP Is* helpers.
var extraBlocked = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT, cloud metadata (100.100.100.200)
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("64:ff9b::/96"),   // NAT64
	netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64 local
	netip.MustParsePrefix("2002::/16"),      // 6to4
	netip.MustParsePrefix("::/96"),          // IPv4-compatible
	netip.MustParsePrefix("2001::/32"),      // Teredo
}

// blockedIP reports whether ip is a private, local or otherwise non-public address.
func blockedIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	for _, p := range extraBlocked {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (w WebFetchTool) client() *http.Client {
	timeout := w.Timeout
	if timeout <= 0 {
		timeout = defaultFetchTimeout
	}
	dialer := &net.Dialer{
		Timeout: timeout,
		Control: func(network, address string, _ syscall.RawConn) error {
			if w.allowPrivate {
				return nil
			}
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || blockedIP(ip) {
				return fmt.Errorf("address %s is blocked (private or local network)", host)
			}
			return nil
		},
	}
	// Proxy is nil on purpose: a proxy would receive the dial, not the target,
	// and the address check above would be bypassed.
	tr := &http.Transport{
		Proxy:               nil,
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: timeout,
		// One-shot client: do not keep idle connections (and their goroutines).
		DisableKeepAlives: true,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("redirect to non-http(s) URL refused")
			}
			if len(via) > fetchMaxRedirects {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

// decodeCharset converts body to UTF-8. The charset comes from the
// Content-Type header, then a BOM or an HTML meta tag, then a guess. On
// error the body is returned unchanged.
func decodeCharset(body []byte, ctype string) []byte {
	r, err := charset.NewReader(bytes.NewReader(body), ctype)
	if err != nil {
		return body
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return body
	}
	return out
}

func fetchFail(format string, a ...any) (Result, error) {
	return Result{IsError: true, Content: "web_fetch: " + fmt.Sprintf(format, a...)}, nil
}

func (w WebFetchTool) Execute(ctx context.Context, in json.RawMessage) (Result, error) {
	var inp webFetchInput
	if err := json.Unmarshal(in, &inp); err != nil {
		return fetchFail("invalid input: %v", err)
	}
	raw := strings.TrimSpace(inp.URL)
	if raw == "" {
		return fetchFail("url is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fetchFail("invalid url: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fetchFail("only http and https URLs are supported")
	}
	if u.Host == "" {
		return fetchFail("invalid url: missing host")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fetchFail("invalid url: %v", err)
	}
	if w.UserAgent != "" {
		req.Header.Set("User-Agent", w.UserAgent)
	}
	req.Header.Set("Accept", "text/html,text/plain,application/json,application/xml;q=0.9,*/*;q=0.1")

	resp, err := w.client().Do(req)
	if err != nil {
		return fetchFail("%v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fetchFail("HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, fetchReadLimit))
	if err != nil {
		return fetchFail("reading body: %v", err)
	}

	ctype := resp.Header.Get("Content-Type")
	if ctype == "" {
		ctype = http.DetectContentType(body)
	}
	mt, _, err := mime.ParseMediaType(ctype)
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(strings.SplitN(ctype, ";", 2)[0]))
	}

	var title, text string
	switch {
	case mt == "text/html" || mt == "application/xhtml+xml":
		title, text, err = htmlToText(bytes.NewReader(decodeCharset(body, ctype)))
		if err != nil {
			return fetchFail("parsing html: %v", err)
		}
	case strings.HasPrefix(mt, "text/"):
		text = string(decodeCharset(body, ctype))
	case mt == "application/json" || mt == "application/xml":
		text = string(body)
	default:
		return fetchFail("unsupported content type %q", mt)
	}
	title = cleanText(title)
	text = cleanText(text)

	limit := w.maxBytes()
	truncated := false
	if len(text) > limit {
		n := limit
		for n > 0 && !utf8.RuneStart(text[n]) {
			n--
		}
		text = text[:n]
		truncated = true
	}

	var sb strings.Builder
	sb.WriteString("URL: " + resp.Request.URL.String() + "\n")
	if title != "" {
		sb.WriteString("Title: " + title + "\n")
	}
	sb.WriteString("\n")
	sb.WriteString(text)
	if truncated {
		fmt.Fprintf(&sb, "\n\n[truncated: page text is longer than %d bytes]", limit)
	}
	return Result{Content: sb.String()}, nil
}
