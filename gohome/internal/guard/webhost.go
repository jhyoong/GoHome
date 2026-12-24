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

var hostnameRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*$`)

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

func isIPHost(h string) bool {
	_, err := netip.ParseAddr(h)
	return err == nil
}

func hostMatches(rule, host string) bool {
	if name, ok := strings.CutPrefix(rule, "*."); ok {
		return strings.HasSuffix(host, "."+name)
	}
	return host == rule
}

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
