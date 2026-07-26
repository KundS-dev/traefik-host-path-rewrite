package traefik_host_path_rewrite

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewValidation(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})

	t.Run("missing domain placeholder", func(t *testing.T) {
		_, err := New(context.Background(), next, &Config{Template: "/landing/x"}, "test")
		if err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("bad subdomain mode", func(t *testing.T) {
		_, err := New(context.Background(), next, &Config{SubdomainMode: "nope"}, "test")
		if err == nil {
			t.Fatal("expected error")
		}
	})
}

func TestServeHTTP(t *testing.T) {
	tests := []struct {
		name           string
		config         *Config
		host           string
		path           string
		wantPath       string
		wantDomain     string
		wantOriginal   string
	}{
		{
			name:         "apex with trailing slash path",
			config:       CreateConfig(),
			host:         "example.com",
			path:         "/",
			wantPath:     "/landing/example/",
			wantDomain:   "example",
			wantOriginal: "example.com",
		},
		{
			name:         "apex with remainder",
			config:       CreateConfig(),
			host:         "example.com",
			path:         "/ueber-uns",
			wantPath:     "/landing/example/ueber-uns",
			wantDomain:   "example",
			wantOriginal: "example.com",
		},
		{
			name:         "port stripping",
			config:       CreateConfig(),
			host:         "example.com:8080",
			path:         "/",
			wantPath:     "/landing/example/",
			wantDomain:   "example",
			wantOriginal: "example.com:8080",
		},
		{
			name:         "uppercase host normalized",
			config:       CreateConfig(),
			host:         "Example.COM",
			path:         "/",
			wantPath:     "/landing/example/",
			wantDomain:   "example",
			wantOriginal: "Example.COM",
		},
		{
			name: "ignore subdomain default",
			config: &Config{
				Template:      "/landing/{domain}",
				SubdomainMode: modeIgnoreSubdomain,
			},
			host:         "stage.example.com",
			path:         "/",
			wantPath:     "/landing/example/",
			wantDomain:   "example",
			wantOriginal: "stage.example.com",
		},
		{
			name: "include subdomain",
			config: &Config{
				Template:      "/landing/{domain}",
				SubdomainMode: modeIncludeSubdomain,
			},
			host:         "stage.example.com",
			path:         "/",
			wantPath:     "/landing/stage-example/",
			wantDomain:   "stage-example",
			wantOriginal: "stage.example.com",
		},
		{
			name: "subdomain as path",
			config: &Config{
				Template:      "/landing/{domain}",
				SubdomainMode: modeSubdomainAsPath,
			},
			host:         "stage.example.com",
			path:         "/ueber-uns",
			wantPath:     "/landing/example/stage/ueber-uns",
			wantDomain:   "example",
			wantOriginal: "stage.example.com",
		},
		{
			name: "www ignored as subdomain",
			config: &Config{
				Template:      "/landing/{domain}",
				SubdomainMode: modeIncludeSubdomain,
			},
			host:         "www.example.com",
			path:         "/",
			wantPath:     "/landing/example/",
			wantDomain:   "example",
			wantOriginal: "www.example.com",
		},
		{
			name: "multi-level TLD co.uk",
			config: CreateConfig(),
			host:  "shop.example.co.uk",
			path:  "/",
			wantPath:     "/landing/example/",
			wantDomain:   "example",
			wantOriginal: "shop.example.co.uk",
		},
		{
			name: "fallback for IP",
			config: &Config{
				Template:       "/landing/{domain}",
				FallbackDomain: "default",
			},
			host:         "192.168.1.10",
			path:         "/",
			wantPath:     "/landing/default/",
			wantDomain:   "default",
			wantOriginal: "192.168.1.10",
		},
		{
			name: "fallback for invalid host",
			config: &Config{
				Template:       "/landing/{domain}",
				FallbackDomain: "default",
			},
			host:         "localhost",
			path:         "/",
			wantPath:     "/landing/default/",
			wantDomain:   "default",
			wantOriginal: "localhost",
		},
		{
			name: "custom template",
			config: &Config{
				Template: "/sites/{domain}/home",
			},
			host:         "acme.com",
			path:         "/about",
			wantPath:     "/sites/acme/home/about",
			wantDomain:   "acme",
			wantOriginal: "acme.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotPath, gotDomain, gotOriginal, gotRewritten string
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				gotDomain = r.Header.Get(headerExtractedDomain)
				gotOriginal = r.Header.Get(headerOriginalHost)
				gotRewritten = r.Header.Get(headerRewrittenPath)
				w.WriteHeader(http.StatusNoContent)
			})

			handler, err := New(context.Background(), next, tt.config, "test")
			if err != nil {
				t.Fatalf("New: %v", err)
			}

			req := httptest.NewRequest(http.MethodGet, "http://example.invalid"+tt.path, nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if gotPath != tt.wantPath {
				t.Errorf("path = %q, want %q", gotPath, tt.wantPath)
			}
			if gotDomain != tt.wantDomain {
				t.Errorf("X-Extracted-Domain = %q, want %q", gotDomain, tt.wantDomain)
			}
			if gotOriginal != tt.wantOriginal {
				t.Errorf("X-Original-Host = %q, want %q", gotOriginal, tt.wantOriginal)
			}
			if gotRewritten != tt.wantPath {
				t.Errorf("X-Rewritten-Path = %q, want %q", gotRewritten, tt.wantPath)
			}
			if rec.Code != http.StatusNoContent {
				body, _ := io.ReadAll(rec.Body)
				t.Errorf("status = %d body = %s", rec.Code, body)
			}
		})
	}
}

func TestNormalizeToken(t *testing.T) {
	if got := normalizeToken("Foo_Bar.Baz!!"); got != "foo-bar-baz" {
		t.Fatalf("got %q", got)
	}
}

func TestEffectiveTLDPlusOne(t *testing.T) {
	tests := []struct {
		host    string
		want    string
		wantErr bool
	}{
		{host: "example.com", want: "example.com"},
		{host: "shop.example.co.uk", want: "example.co.uk"},
		{host: "a.b.example.com", want: "example.com"},
		{host: "localhost", wantErr: true},
	}
	for _, tt := range tests {
		got, err := effectiveTLDPlusOne(tt.host)
		if tt.wantErr {
			if err == nil {
				t.Fatalf("%s: expected error", tt.host)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", tt.host, err)
		}
		if got != tt.want {
			t.Fatalf("%s: got %q want %q", tt.host, got, tt.want)
		}
	}
}
