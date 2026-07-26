// Package traefik_host_path_rewrite is a Traefik Yaegi middleware that rewrites
// the request path from the Host header using a configurable template.
//
// Dependencies are intentionally limited to the Go standard library: Yaegi
// (Traefik Plugin Catalog) cannot load packages that use //go:embed (e.g.
// golang.org/x/net/publicsuffix).
package traefik_host_path_rewrite

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

const (
	headerOriginalHost    = "X-Original-Host"
	headerExtractedDomain = "X-Extracted-Domain"
	headerRewrittenPath   = "X-Rewritten-Path"

	modeIgnoreSubdomain  = "ignore_subdomain"
	modeIncludeSubdomain = "include_subdomain"
	modeSubdomainAsPath  = "subdomain_as_path"

	defaultTemplate       = "/landing/{domain}"
	defaultSubdomainMode  = modeIgnoreSubdomain
	defaultFallbackDomain = "default"
)

// Config holds the plugin configuration.
type Config struct {
	Template       string `json:"template,omitempty"`
	SubdomainMode  string `json:"subdomainMode,omitempty"`
	FallbackDomain string `json:"fallbackDomain,omitempty"`
}

// CreateConfig creates the default plugin configuration.
func CreateConfig() *Config {
	return &Config{
		Template:       defaultTemplate,
		SubdomainMode:  defaultSubdomainMode,
		FallbackDomain: defaultFallbackDomain,
	}
}

// HostPathRewrite is the middleware handler.
type HostPathRewrite struct {
	next           http.Handler
	name           string
	template       string
	subdomainMode  string
	fallbackDomain string
}

// New creates a new HostPathRewrite middleware.
func New(_ context.Context, next http.Handler, config *Config, name string) (http.Handler, error) {
	if config == nil {
		config = CreateConfig()
	}

	template := strings.TrimSpace(config.Template)
	if template == "" {
		template = defaultTemplate
	}
	if !strings.Contains(template, "{domain}") {
		return nil, fmt.Errorf("template must contain {domain} placeholder")
	}

	mode := strings.TrimSpace(config.SubdomainMode)
	if mode == "" {
		mode = defaultSubdomainMode
	}
	switch mode {
	case modeIgnoreSubdomain, modeIncludeSubdomain, modeSubdomainAsPath:
	default:
		return nil, fmt.Errorf("unsupported subdomainMode %q", mode)
	}

	fallback := strings.TrimSpace(config.FallbackDomain)
	if fallback == "" {
		fallback = defaultFallbackDomain
	}
	fallback = normalizeToken(fallback)
	if fallback == "" {
		return nil, fmt.Errorf("fallbackDomain normalizes to empty")
	}

	return &HostPathRewrite{
		next:           next,
		name:           name,
		template:       template,
		subdomainMode:  mode,
		fallbackDomain: fallback,
	}, nil
}

func (d *HostPathRewrite) ServeHTTP(rw http.ResponseWriter, req *http.Request) {
	originalHost := req.Host
	domain, subdomainPath := d.resolveDomain(originalHost)

	basePath := strings.ReplaceAll(d.template, "{domain}", domain)
	if subdomainPath != "" {
		basePath = joinURLPath(basePath, subdomainPath)
	}

	remainder := strings.TrimPrefix(req.URL.Path, "/")
	rewritten := joinURLPath(basePath, remainder)

	req.Header.Set(headerOriginalHost, originalHost)
	req.Header.Set(headerExtractedDomain, domain)
	req.Header.Set(headerRewrittenPath, rewritten)

	req.URL.Path = rewritten
	req.URL.RawPath = ""

	d.next.ServeHTTP(rw, req)
}

func (d *HostPathRewrite) resolveDomain(host string) (domain string, subdomainPath string) {
	host = strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	} else {
		// Strip trailing bare numeric port (IPv6 with brackets handled above).
		if i := strings.LastIndex(host, ":"); i > -1 && !strings.Contains(host[i:], "]") {
			if isAllDigits(host[i+1:]) {
				host = host[:i]
			}
		}
	}

	host = strings.Trim(host, ".")
	if host == "" || isIPAddress(host) || !isPlausibleHostname(host) {
		return d.fallbackDomain, ""
	}

	etld1, err := effectiveTLDPlusOne(host)
	if err != nil || etld1 == "" {
		return d.fallbackDomain, ""
	}

	sld := strings.SplitN(etld1, ".", 2)[0]
	sld = normalizeToken(sld)
	if sld == "" {
		return d.fallbackDomain, ""
	}

	sub := ""
	if len(host) > len(etld1) {
		prefix := strings.TrimSuffix(host[:len(host)-len(etld1)], ".")
		if prefix != "" && prefix != "www" {
			sub = prefix
		}
	}

	switch d.subdomainMode {
	case modeIncludeSubdomain:
		if sub != "" {
			token := normalizeToken(strings.ReplaceAll(sub, ".", "-") + "-" + sld)
			if token != "" {
				return token, ""
			}
		}
		return sld, ""
	case modeSubdomainAsPath:
		if sub != "" {
			return sld, normalizePathSegment(sub)
		}
		return sld, ""
	default: // ignore_subdomain
		return sld, ""
	}
}

func isIPAddress(host string) bool {
	return net.ParseIP(host) != nil
}

func isPlausibleHostname(host string) bool {
	if !strings.Contains(host, ".") {
		return false
	}
	for _, r := range host {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '.' {
			continue
		}
		return false
	}
	return true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// multiPartPublicSuffixes is a curated subset of multi-label public suffixes.
// Full PSL via golang.org/x/net/publicsuffix is not usable under Yaegi (embed).
var multiPartPublicSuffixes = map[string]struct{}{
	"ac.uk": {}, "co.uk": {}, "gov.uk": {}, "ltd.uk": {}, "me.uk": {}, "net.uk": {}, "org.uk": {}, "plc.uk": {},
	"com.au": {}, "net.au": {}, "org.au": {}, "edu.au": {}, "gov.au": {},
	"co.nz": {}, "net.nz": {}, "org.nz": {},
	"co.jp": {}, "ne.jp": {}, "or.jp": {}, "ac.jp": {}, "go.jp": {},
	"com.br": {}, "net.br": {}, "org.br": {},
	"com.mx": {}, "org.mx": {},
	"com.ar": {}, "org.ar": {},
	"co.za": {}, "org.za": {}, "net.za": {},
	"com.sg": {}, "com.hk": {}, "com.tw": {}, "com.cn": {},
	"co.in": {}, "net.in": {}, "org.in": {},
	"com.tr": {}, "org.tr": {},
	"co.kr": {}, "or.kr": {}, "ne.kr": {},
	"com.pl": {}, "net.pl": {}, "org.pl": {},
}

// effectiveTLDPlusOne returns the registrable domain (eTLD+1) without depending
// on packages Yaegi cannot load. Unknown multi-label TLDs fall back to
// last-two-labels (same as a minimal PSL).
func effectiveTLDPlusOne(host string) (string, error) {
	labels := strings.Split(host, ".")
	n := len(labels)
	if n < 2 {
		return "", errors.New("host has fewer than two labels")
	}
	for i := 0; i < n; i++ {
		if labels[i] == "" {
			return "", errors.New("empty DNS label")
		}
	}

	if n >= 3 {
		suffix2 := labels[n-2] + "." + labels[n-1]
		if _, ok := multiPartPublicSuffixes[suffix2]; ok {
			return labels[n-3] + "." + suffix2, nil
		}
	}

	return labels[n-2] + "." + labels[n-1], nil
}

func normalizeToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == '.':
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func normalizePathSegment(sub string) string {
	parts := strings.Split(sub, ".")
	var cleaned []string
	for _, p := range parts {
		t := normalizeToken(p)
		if t != "" {
			cleaned = append(cleaned, t)
		}
	}
	return strings.Join(cleaned, "/")
}

func joinURLPath(base, extra string) string {
	base = strings.TrimSpace(base)
	extra = strings.Trim(extra, "/")
	if base == "" {
		base = "/"
	}
	if !strings.HasPrefix(base, "/") {
		base = "/" + base
	}
	base = strings.TrimRight(base, "/")
	if extra == "" {
		return base + "/"
	}
	joined, err := url.JoinPath(base, extra)
	if err != nil {
		return base + "/" + extra
	}
	return joined
}
