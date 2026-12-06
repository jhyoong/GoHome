package guard

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

// hostnameRe matches a DNS name: dot-separated labels of letters, digits and
// inner hyphens. Input is lowercased first.
var hostnameRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*$`)

// NormalizeHost returns a web_fetch host rule in its stored form: trimmed,
// lowercased, with no trailing dot. A rule is a host name, an IP address, or
// "*." and a name with at least two labels ("*.github.com"), which matches
// every subdomain but not the name itself.
func NormalizeHost(rule string) (string, error) {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rule)), ".")
	name, wildcard := strings.CutPrefix(h, "*.")
	switch {
	case name == "":
		return "", errors.New("host is empty")
	case !wildcard && isIPHost(name):
		return h, nil
	case !hostnameRe.MatchString(name):
		return "", fmt.Errorf("%q is not a host name (use docs.example.com or *.example.com)", strings.TrimSpace(rule))
	case wildcard && (!strings.Contains(name, ".") || isIPHost(name)):
		return "", fmt.Errorf("%q is too broad: name a domain such as *.example.com", strings.TrimSpace(rule))
	}
	return h, nil
}

// isIPHost reports whether h is an IPv4 or IPv6 address.
func isIPHost(h string) bool {
	_, err := netip.ParseAddr(h)
	return err == nil
}

// hostMatches reports whether host matches the normalized rule.
func hostMatches(rule, host string) bool {
	if name, ok := strings.CutPrefix(rule, "*."); ok {
		return strings.HasSuffix(host, "."+name)
	}
	return host == rule
}

// webFetchHost returns the host a web_fetch call would connect to, in the
// stored form, or "" when the input has no valid http(s) URL. It parses the
// URL the same way the web_fetch tool does.
func webFetchHost(inputJSON []byte) string {
	var args struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(inputJSON, &args); err != nil {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(args.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	host, err := NormalizeHost(u.Hostname())
	if err != nil || strings.HasPrefix(host, "*.") {
		return ""
	}
	return host
}
