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

	"github.com/jhyoong/GoHome/gohome/internal/config"
	"golang.org/x/net/html/charset"
)

const (
	fetchReadLimitMiB = 5
	fetchReadLimit    = fetchReadLimitMiB << 20
	fetchMaxRedirects = 5
)

type WebFetchTool struct {
	MaxBytes     int
	UserAgent    string
	Timeout      time.Duration
	allowPrivate bool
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
		return config.DefaultWebFetchMaxBytes
	}
	return w.MaxBytes
}

var extraBlocked = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("::/96"),
	netip.MustParsePrefix("2001::/32"),
}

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
		timeout = config.DefaultWebTimeout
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
	// ADR-021: no proxy. It would dial the target itself, past the address check.
	tr := &http.Transport{
		Proxy:               nil,
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: timeout,
		DisableKeepAlives:   true,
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

func (w WebFetchTool) Execute(ctx context.Context, in json.RawMessage) (Result, error) {
	var inp webFetchInput
	if err := json.Unmarshal(in, &inp); err != nil {
		return failf("web_fetch: invalid input: %v", err)
	}
	raw := strings.TrimSpace(inp.URL)
	if raw == "" {
		return failf("web_fetch: url is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return failf("web_fetch: invalid url: %v", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return failf("web_fetch: only http and https URLs are supported")
	}
	if u.Host == "" {
		return failf("web_fetch: invalid url: missing host")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return failf("web_fetch: invalid url: %v", err)
	}
	if w.UserAgent != "" {
		req.Header.Set("User-Agent", w.UserAgent)
	}
	req.Header.Set("Accept", "text/html,text/plain,application/json,application/xml;q=0.9,*/*;q=0.1")

	resp, err := w.client().Do(req)
	if err != nil {
		return failf("web_fetch: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return failf("web_fetch: HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, fetchReadLimit+1))
	if err != nil {
		return failf("web_fetch: reading body: %v", err)
	}
	pageCut := len(body) > fetchReadLimit
	if pageCut {
		body = body[:fetchReadLimit]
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
			return failf("web_fetch: parsing html: %v", err)
		}
	case strings.HasPrefix(mt, "text/"):
		text = string(decodeCharset(body, ctype))
	case mt == "application/json" || mt == "application/xml":
		text = string(body)
	default:
		return failf("web_fetch: unsupported content type %q", mt)
	}
	title = cleanText(title)
	text = cleanText(text)

	limit := w.maxBytes()
	note := ""
	switch {
	case len(text) > limit:
		text = CutHead(text, limit)
		note = fmt.Sprintf("\n\n[truncated: page text is longer than %d bytes]", limit)
	case pageCut:
		note = fmt.Sprintf("\n\n[truncated: only the first %d MiB of the page were read]", fetchReadLimitMiB)
	}

	var sb strings.Builder
	sb.WriteString("URL: " + resp.Request.URL.String() + "\n")
	if title != "" {
		sb.WriteString("Title: " + title + "\n")
	}
	sb.WriteString("\n")
	sb.WriteString(text)
	sb.WriteString(note)
	return Result{Content: sb.String()}, nil
}
