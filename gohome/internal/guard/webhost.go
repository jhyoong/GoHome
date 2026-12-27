package guard

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

var hostnameRe = regexp.MustCompile(`^[a-z0-9_](?:[a-z0-9_-]*[a-z0-9_])?(?:\.[a-z0-9_](?:[a-z0-9_-]*[a-z0-9_])?)*$`)

func NormalizeHost(rule string) (string, error) {
	rule = strings.Trim(rule, " \t\r\n")
	name, wildcard := strings.CutPrefix(rule, "*.")
	notHost := fmt.Errorf("%q is not a host name (use docs.example.com or *.example.com)", rule)
	if hasNonASCII(name) {
		ascii, err := idna.Lookup.ToASCII(name)
		if err != nil {
			return "", notHost
		}
		name = ascii
	}
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	switch {
	case name == "":
		return "", errors.New("host is empty")
	case !wildcard && isIPHost(name):
		return name, nil
	case !hostnameRe.MatchString(name):
		return "", notHost
	case wildcard && (!strings.Contains(name, ".") || isIPHost(name)):
		return "", fmt.Errorf("%q is too broad: name a domain such as *.example.com", rule)
	}
	if wildcard {
		name = "*." + name
	}
	return name, nil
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
	_, ascii := webFetchHosts(inputJSON)
	return ascii
}

func ConvertedHost(inputJSON []byte) string {
	given, ascii := webFetchHosts(inputJSON)
	if !hasNonASCII(given) {
		return ""
	}
	return ascii
}

func hasNonASCII(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII })
}

func webFetchHosts(inputJSON []byte) (given, ascii string) {
	var args struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(inputJSON, &args); err != nil {
		return "", ""
	}
	u, err := url.Parse(strings.TrimSpace(args.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", ""
	}
	host, err := NormalizeHost(u.Hostname())
	if err != nil || strings.HasPrefix(host, "*.") {
		return "", ""
	}
	return u.Hostname(), host
}
