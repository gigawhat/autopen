// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"os"
	"strings"
	"sync"
	"testing"
)

var testECDSAPEM = sync.OnceValue(func() string {
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(ec)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
})

var testRSAPEM = sync.OnceValue(func() string {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)}))
})

var testECSEC1PEM = sync.OnceValue(func() string {
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	der, err := x509.MarshalECPrivateKey(ec)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}))
})

var testCertPEM = sync.OnceValue(func() string {
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, ec.Public(), ec)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
})

func randomKey32() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

// allVars is the 14-var contract, for env cleanup.
var allVars = []string{
	"GITHUB_APP_ID", "GITHUB_APP_PRIVATE_KEY", "GITHUB_API_BASE",
	"GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "PUBLIC_BASE_URL", "SESSION_KEY",
	"REQUIRE_AUTHOR", "PERMISSION_AFFILIATION", "ALLOW_DRAFTS",
	"RATE_USER_PER_HOUR", "RATE_REPO_PER_HOUR", "ADDR", "LOG_LEVEL",
}

// cleanEnv blanks the whole contract so ambient values (ADDR, LOG_LEVEL are
// generic names) cannot leak into a case; each original is restored on
// cleanup.
func cleanEnv(t *testing.T) {
	t.Helper()
	for _, k := range allVars {
		v, ok := os.LookupEnv(k)
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(k, v)
			} else {
				_ = os.Unsetenv(k)
			}
		})
		if err := os.Unsetenv(k); err != nil {
			t.Fatalf("cleaning %s: %v", k, err)
		}
	}
}

// validEnv is a fully valid 14-var environment.
func validEnv() map[string]string {
	return map[string]string{
		"GITHUB_APP_ID":          "12345",
		"GITHUB_APP_PRIVATE_KEY": testECDSAPEM(),
		"GITHUB_API_BASE":        "https://api.github.com",
		"GITHUB_CLIENT_ID":       "iv1.abc123",
		"GITHUB_CLIENT_SECRET":   "ghs_secretvalue",
		"PUBLIC_BASE_URL":        "https://autopen.example.com",
		"SESSION_KEY":            base64.StdEncoding.EncodeToString(randomKey32()),
		"REQUIRE_AUTHOR":         "false",
		"PERMISSION_AFFILIATION": "direct",
		"ALLOW_DRAFTS":           "true",
		"RATE_USER_PER_HOUR":     "5",
		"RATE_REPO_PER_HOUR":     "20",
		"ADDR":                   ":8080",
		"LOG_LEVEL":              "info",
	}
}

// TestLoad is the REQ-52 validation table: the valid row plus every invalid
// cell of the C2 contract table (PLAN.md §Components C2).
func TestLoad(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]string
		unset     []string
		wantErr   string // required error substring; "" expects success
		check     func(t *testing.T, c Config)
	}{
		{name: "valid", check: func(t *testing.T, c Config) {
			if c.GitHubAppID != 12345 {
				t.Errorf("GitHubAppID = %d, want 12345", c.GitHubAppID)
			}
			if len(c.GitHubAppPrivateKey) == 0 {
				t.Error("GitHubAppPrivateKey is empty")
			}
			if c.GitHubClientID != "iv1.abc123" {
				t.Errorf("GitHubClientID = %q", c.GitHubClientID)
			}
			if c.GitHubClientSecret != "ghs_secretvalue" {
				t.Errorf("GitHubClientSecret = %q", c.GitHubClientSecret)
			}
			if c.GitHubAPIBase != "https://api.github.com" {
				t.Errorf("GitHubAPIBase = %q", c.GitHubAPIBase)
			}
			if c.PublicBaseURL != "https://autopen.example.com" {
				t.Errorf("PublicBaseURL = %q", c.PublicBaseURL)
			}
			if len(c.SessionKey) != 32 {
				t.Errorf("SessionKey len = %d, want 32", len(c.SessionKey))
			}
			if c.RequireAuthor || !c.AllowDrafts {
				t.Errorf("RequireAuthor/AllowDrafts = %v/%v, want false/true", c.RequireAuthor, c.AllowDrafts)
			}
			if c.PermissionAffiliation != "direct" {
				t.Errorf("PermissionAffiliation = %q", c.PermissionAffiliation)
			}
			if c.RateUserPerHour != 5 || c.RateRepoPerHour != 20 {
				t.Errorf("rates = %d/%d, want 5/20", c.RateUserPerHour, c.RateRepoPerHour)
			}
			if c.Addr != ":8080" || c.LogLevel != "info" {
				t.Errorf("Addr/LogLevel = %q/%q", c.Addr, c.LogLevel)
			}
			if c.GitHubWebHost != "https://github.com" || c.GitHubGraphQLURL != "https://api.github.com/graphql" {
				t.Errorf("derived = %q / %q", c.GitHubWebHost, c.GitHubGraphQLURL)
			}
		}},

		// GITHUB_APP_ID — integer
		{name: "app id missing", unset: []string{"GITHUB_APP_ID"}, wantErr: "GITHUB_APP_ID"},
		{name: "app id empty", overrides: map[string]string{"GITHUB_APP_ID": ""}, wantErr: "GITHUB_APP_ID"},
		{name: "app id not integer", overrides: map[string]string{"GITHUB_APP_ID": "12abc"}, wantErr: "GITHUB_APP_ID"},

		// GITHUB_APP_PRIVATE_KEY — PEM, RSA or ECDSA
		{name: "app key missing", unset: []string{"GITHUB_APP_PRIVATE_KEY"}, wantErr: "GITHUB_APP_PRIVATE_KEY"},
		{name: "app key empty", overrides: map[string]string{"GITHUB_APP_PRIVATE_KEY": ""}, wantErr: "GITHUB_APP_PRIVATE_KEY"},
		{name: "app key not pem", overrides: map[string]string{"GITHUB_APP_PRIVATE_KEY": "not a pem block"}, wantErr: "GITHUB_APP_PRIVATE_KEY"},
		{name: "app key pem but cert", overrides: map[string]string{"GITHUB_APP_PRIVATE_KEY": testCertPEM()}, wantErr: "GITHUB_APP_PRIVATE_KEY"},
		{name: "app key pem but garbage", overrides: map[string]string{
			"GITHUB_APP_PRIVATE_KEY": "-----BEGIN PRIVATE KEY-----\n" +
				base64.StdEncoding.EncodeToString(make([]byte, 64)) +
				"\n-----END PRIVATE KEY-----",
		}, wantErr: "GITHUB_APP_PRIVATE_KEY"},
		{name: "app key rsa pkcs1 valid", overrides: map[string]string{"GITHUB_APP_PRIVATE_KEY": testRSAPEM()}},
		{name: "app key ec sec1 valid", overrides: map[string]string{"GITHUB_APP_PRIVATE_KEY": testECSEC1PEM()}},

		// GITHUB_API_BASE — https URL with host, path / or /api/v3
		{name: "api base no host", overrides: map[string]string{"GITHUB_API_BASE": "api.github.com"}, wantErr: "GITHUB_API_BASE"},
		{name: "api base no scheme", overrides: map[string]string{"GITHUB_API_BASE": "//api.github.com"}, wantErr: "GITHUB_API_BASE"},
		{name: "api base not https", overrides: map[string]string{"GITHUB_API_BASE": "http://api.github.com"}, wantErr: "GITHUB_API_BASE"},
		{name: "api base bad path", overrides: map[string]string{"GITHUB_API_BASE": "https://api.github.com/api/v4"}, wantErr: "GITHUB_API_BASE"},

		// GITHUB_CLIENT_ID / GITHUB_CLIENT_SECRET — required, non-empty
		{name: "client id missing", unset: []string{"GITHUB_CLIENT_ID"}, wantErr: "GITHUB_CLIENT_ID"},
		{name: "client id empty", overrides: map[string]string{"GITHUB_CLIENT_ID": ""}, wantErr: "GITHUB_CLIENT_ID"},
		{name: "client secret missing", unset: []string{"GITHUB_CLIENT_SECRET"}, wantErr: "GITHUB_CLIENT_SECRET"},
		{name: "client secret empty", overrides: map[string]string{"GITHUB_CLIENT_SECRET": ""}, wantErr: "GITHUB_CLIENT_SECRET"},

		// PUBLIC_BASE_URL — required HTTPS origin
		{name: "public base missing", unset: []string{"PUBLIC_BASE_URL"}, wantErr: "PUBLIC_BASE_URL"},
		{name: "public base empty", overrides: map[string]string{"PUBLIC_BASE_URL": ""}, wantErr: "PUBLIC_BASE_URL"},
		{name: "public base HTTP", overrides: map[string]string{"PUBLIC_BASE_URL": "http://autopen.example.com"}, wantErr: "PUBLIC_BASE_URL"},
		{name: "public base no host", overrides: map[string]string{"PUBLIC_BASE_URL": "https://:443"}, wantErr: "PUBLIC_BASE_URL"},
		{name: "public base path", overrides: map[string]string{"PUBLIC_BASE_URL": "https://autopen.example.com/path"}, wantErr: "PUBLIC_BASE_URL"},
		{name: "public base query", overrides: map[string]string{"PUBLIC_BASE_URL": "https://autopen.example.com?x=y"}, wantErr: "PUBLIC_BASE_URL"},
		{name: "public base fragment", overrides: map[string]string{"PUBLIC_BASE_URL": "https://autopen.example.com#x"}, wantErr: "PUBLIC_BASE_URL"},
		{name: "public base credentials", overrides: map[string]string{"PUBLIC_BASE_URL": "https://user:password@autopen.example.com"}, wantErr: "PUBLIC_BASE_URL"},
		{name: "public base port and trailing slash", overrides: map[string]string{"PUBLIC_BASE_URL": "https://autopen.example.com:8443/"}},

		// SESSION_KEY — base64 of exactly 32 bytes
		{name: "session key missing", unset: []string{"SESSION_KEY"}, wantErr: "SESSION_KEY"},
		{name: "session key bad base64", overrides: map[string]string{"SESSION_KEY": "!!!!"}, wantErr: "SESSION_KEY"},
		{name: "session key 31 bytes", overrides: map[string]string{"SESSION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 31))}, wantErr: "SESSION_KEY"},
		{name: "session key 33 bytes", overrides: map[string]string{"SESSION_KEY": base64.StdEncoding.EncodeToString(make([]byte, 33))}, wantErr: "SESSION_KEY"},
		{name: "session key trailing newline", overrides: map[string]string{"SESSION_KEY": base64.StdEncoding.EncodeToString(randomKey32()) + "\n"},
			check: func(t *testing.T, c Config) {
				if len(c.SessionKey) != 32 {
					t.Errorf("SessionKey len = %d, want 32", len(c.SessionKey))
				}
			}},

		// REQUIRE_AUTHOR / ALLOW_DRAFTS — bool
		{name: "require author not bool", overrides: map[string]string{"REQUIRE_AUTHOR": "yes"}, wantErr: "REQUIRE_AUTHOR"},
		{name: "allow drafts not bool", overrides: map[string]string{"ALLOW_DRAFTS": "on"}, wantErr: "ALLOW_DRAFTS"},
		{name: "require author 1", overrides: map[string]string{"REQUIRE_AUTHOR": "1"},
			check: func(t *testing.T, c Config) {
				if !c.RequireAuthor {
					t.Error("RequireAuthor = false, want true for input 1")
				}
			}},

		// PERMISSION_AFFILIATION — direct|all, case-insensitive
		{name: "affiliation invalid", overrides: map[string]string{"PERMISSION_AFFILIATION": "everyone"}, wantErr: "PERMISSION_AFFILIATION"},
		{name: "affiliation all caps", overrides: map[string]string{"PERMISSION_AFFILIATION": "ALL"},
			check: func(t *testing.T, c Config) {
				if c.PermissionAffiliation != "all" {
					t.Errorf("PermissionAffiliation = %q, want all", c.PermissionAffiliation)
				}
			}},

		// Rate limits — integer >= 1
		{name: "rate user 0", overrides: map[string]string{"RATE_USER_PER_HOUR": "0"}, wantErr: "RATE_USER_PER_HOUR"},
		{name: "rate user negative", overrides: map[string]string{"RATE_USER_PER_HOUR": "-1"}, wantErr: "RATE_USER_PER_HOUR"},
		{name: "rate user not int", overrides: map[string]string{"RATE_USER_PER_HOUR": "abc"}, wantErr: "RATE_USER_PER_HOUR"},
		{name: "rate repo 0", overrides: map[string]string{"RATE_REPO_PER_HOUR": "0"}, wantErr: "RATE_REPO_PER_HOUR"},
		{name: "rate repo not int", overrides: map[string]string{"RATE_REPO_PER_HOUR": "abc"}, wantErr: "RATE_REPO_PER_HOUR"},
		{name: "rate user 1", overrides: map[string]string{"RATE_USER_PER_HOUR": "1", "RATE_REPO_PER_HOUR": "1"},
			check: func(t *testing.T, c Config) {
				if c.RateUserPerHour != 1 || c.RateRepoPerHour != 1 {
					t.Errorf("rates = %d/%d, want 1/1", c.RateUserPerHour, c.RateRepoPerHour)
				}
			}},

		// ADDR — host:port
		{name: "addr no port", overrides: map[string]string{"ADDR": "8080"}, wantErr: "ADDR"},
		{name: "addr non-numeric port", overrides: map[string]string{"ADDR": "host:port"}, wantErr: "ADDR"},
		{name: "addr port 0", overrides: map[string]string{"ADDR": "host:0"}, wantErr: "ADDR"},
		{name: "addr port overflow", overrides: map[string]string{"ADDR": "host:65536"}, wantErr: "ADDR"},
		{name: "addr with host", overrides: map[string]string{"ADDR": "127.0.0.1:9090"},
			check: func(t *testing.T, c Config) {
				if c.Addr != "127.0.0.1:9090" {
					t.Errorf("Addr = %q", c.Addr)
				}
			}},

		// LOG_LEVEL — enum
		{name: "log level invalid", overrides: map[string]string{"LOG_LEVEL": "trace"}, wantErr: "LOG_LEVEL"},
		{name: "log level case-sensitive", overrides: map[string]string{"LOG_LEVEL": "INFO"}, wantErr: "LOG_LEVEL"},
		{name: "log level debug", overrides: map[string]string{"LOG_LEVEL": "debug"},
			check: func(t *testing.T, c Config) {
				if c.LogLevel != "debug" {
					t.Errorf("LogLevel = %q", c.LogLevel)
				}
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			env := validEnv()
			for k, v := range tc.overrides {
				env[k] = v
			}
			for _, k := range tc.unset {
				delete(env, k)
			}
			for k, v := range env {
				t.Setenv(k, v)
			}

			c, err := Load()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Load() error = %v, want nil", err)
				}
				if tc.check != nil {
					tc.check(t, c)
				}
				if err := c.Valid(); err != nil {
					t.Fatalf("Valid() on loaded config = %v, want nil", err)
				}
			} else {
				if err == nil {
					t.Fatalf("Load() error = nil, want an error naming %s", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Load() error = %v, does not name %s", err, tc.wantErr)
				}
			}
		})
	}
}

// TestLoadDefaults asserts the Default column of the C2 table: only the six
// required vars set, everything else falls back.
func TestLoadDefaults(t *testing.T) {
	cleanEnv(t)
	env := validEnv()
	for _, k := range []string{"GITHUB_API_BASE", "REQUIRE_AUTHOR", "PERMISSION_AFFILIATION",
		"ALLOW_DRAFTS", "RATE_USER_PER_HOUR", "RATE_REPO_PER_HOUR", "ADDR", "LOG_LEVEL"} {
		delete(env, k)
	}
	for k, v := range env {
		t.Setenv(k, v)
	}

	c, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	wants := map[string]string{
		"GitHubAPIBase":         "https://api.github.com",
		"GitHubWebHost":         "https://github.com",
		"GitHubGraphQLURL":      "https://api.github.com/graphql",
		"PermissionAffiliation": "direct",
		"Addr":                  ":8080",
		"LogLevel":              "info",
	}
	for field, want := range wants {
		got := map[string]string{
			"GitHubAPIBase":         c.GitHubAPIBase,
			"GitHubWebHost":         c.GitHubWebHost,
			"GitHubGraphQLURL":      c.GitHubGraphQLURL,
			"PermissionAffiliation": string(c.PermissionAffiliation),
			"Addr":                  c.Addr,
			"LogLevel":              string(c.LogLevel),
		}[field]
		if got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	if c.RequireAuthor || !c.AllowDrafts {
		t.Errorf("RequireAuthor/AllowDrafts = %v/%v, want false/true", c.RequireAuthor, c.AllowDrafts)
	}
	if c.RateUserPerHour != 5 || c.RateRepoPerHour != 20 {
		t.Errorf("rates = %d/%d, want 5/20", c.RateUserPerHour, c.RateRepoPerHour)
	}
}

// TestDerivation asserts the A-16 derivation through the public surface:
// the pinned github.com and GHES /api/v3 shapes, plus port preservation.
func TestDerivation(t *testing.T) {
	cases := []struct {
		base      string
		wantWeb   string
		wantGraph string
	}{
		{"https://api.github.com", "https://github.com", "https://api.github.com/graphql"},
		{"https://ghe.example.com/api/v3", "https://ghe.example.com", "https://ghe.example.com/api/graphql"},
		{"https://ghe.example.com:8443/api/v3", "https://ghe.example.com:8443", "https://ghe.example.com:8443/api/graphql"},
		{"https://ghe.example.com", "https://ghe.example.com", "https://ghe.example.com/graphql"},
	}
	for _, tc := range cases {
		t.Run(tc.base, func(t *testing.T) {
			cleanEnv(t)
			for k, v := range validEnv() {
				if k == "GITHUB_API_BASE" {
					v = tc.base
				}
				t.Setenv(k, v)
			}
			c, err := Load()
			if err != nil {
				t.Fatalf("Load() error = %v, want nil", err)
			}
			if c.GitHubWebHost != tc.wantWeb {
				t.Errorf("GitHubWebHost = %q, want %q", c.GitHubWebHost, tc.wantWeb)
			}
			if c.GitHubGraphQLURL != tc.wantGraph {
				t.Errorf("GitHubGraphQLURL = %q, want %q", c.GitHubGraphQLURL, tc.wantGraph)
			}
		})
	}
}

// TestValid exercises the /readyz re-check: a loaded config passes; every
// tamper class fails naming the offending var.
func TestValid(t *testing.T) {
	cleanEnv(t)
	for k, v := range validEnv() {
		t.Setenv(k, v)
	}
	base, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}

	cases := []struct {
		name    string
		mutate  func(c *Config)
		wantErr string
	}{
		{"untouched", nil, ""},
		{"zero user rate", func(c *Config) { c.RateUserPerHour = 0 }, "RATE_USER_PER_HOUR"},
		{"zero repo rate", func(c *Config) { c.RateRepoPerHour = 0 }, "RATE_REPO_PER_HOUR"},
		{"bad affiliation", func(c *Config) { c.PermissionAffiliation = "everyone" }, "PERMISSION_AFFILIATION"},
		{"bad addr", func(c *Config) { c.Addr = "8080" }, "ADDR"},
		{"bad level", func(c *Config) { c.LogLevel = "trace" }, "LOG_LEVEL"},
		{"empty client id", func(c *Config) { c.GitHubClientID = "" }, "GITHUB_CLIENT_ID"},
		{"empty client secret", func(c *Config) { c.GitHubClientSecret = "" }, "GITHUB_CLIENT_SECRET"},
		{"invalid public base", func(c *Config) { c.PublicBaseURL = "not a URL" }, "PUBLIC_BASE_URL"},
		{"short session key", func(c *Config) { c.SessionKey = c.SessionKey[:31] }, "SESSION_KEY"},
		{"unparseable app key", func(c *Config) { c.GitHubAppPrivateKey = []byte("junk") }, "GITHUB_APP_PRIVATE_KEY"},
		{"stale web host", func(c *Config) { c.GitHubWebHost = "https://evil.example" }, "GITHUB_API_BASE"},
		{"stale graphql url", func(c *Config) { c.GitHubGraphQLURL = "https://evil.example/graphql" }, "GITHUB_API_BASE"},
		{"two tampers", func(c *Config) {
			c.RateUserPerHour = 0
			c.GitHubClientID = ""
		}, "RATE_USER_PER_HOUR"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			if tc.mutate != nil {
				tc.mutate(&c)
			}
			err := c.Valid()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Valid() error = %v, want nil", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("Valid() error = nil, want an error naming %s", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Valid() error = %v, does not name %s", err, tc.wantErr)
			}
		})
	}
}

// TestSecretsNotInErrors is the REQ-17/REQ-41 assertion: a failing config
// names the offending var, never a secret's value.
func TestSecretsNotInErrors(t *testing.T) {
	const canary = "s3nt1nEL-canary-do-not-echo"
	cases := []struct {
		name      string
		overrides map[string]string
		unset     []string
		wantNamed string
	}{
		{"app key value-bearing failure", map[string]string{"GITHUB_APP_PRIVATE_KEY": "junk-" + canary}, nil, "GITHUB_APP_PRIVATE_KEY"},
		{"client id failure with live secret", map[string]string{"GITHUB_CLIENT_SECRET": canary, "GITHUB_CLIENT_ID": ""}, nil, "GITHUB_CLIENT_ID"},
		{"app id failure with live secret", map[string]string{"GITHUB_CLIENT_SECRET": canary}, []string{"GITHUB_APP_ID"}, "GITHUB_APP_ID"},
		{"session key value-bearing failure", map[string]string{"SESSION_KEY": canary}, nil, "SESSION_KEY"},
		{"client secret value-bearing failure", map[string]string{"GITHUB_CLIENT_SECRET": canary, "GITHUB_CLIENT_ID": ""}, nil, "GITHUB_CLIENT_ID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cleanEnv(t)
			env := validEnv()
			for k, v := range tc.overrides {
				env[k] = v
			}
			for _, k := range tc.unset {
				delete(env, k)
			}
			for k, v := range env {
				t.Setenv(k, v)
			}
			_, err := Load()
			if err == nil {
				t.Fatal("Load() error = nil, want an error")
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.wantNamed) {
				t.Fatalf("error %q does not name %s", msg, tc.wantNamed)
			}
			if strings.Contains(msg, canary) {
				t.Fatalf("error leaks secret value: %q", msg)
			}
		})
	}

	// A fully valid config carrying canary secrets must not error at all.
	t.Run("valid with canaries", func(t *testing.T) {
		cleanEnv(t)
		env := validEnv()
		env["GITHUB_CLIENT_SECRET"] = canary
		key := make([]byte, 32)
		copy(key, canary) // decoded key embeds the canary; 32 bytes total
		env["SESSION_KEY"] = base64.StdEncoding.EncodeToString(key)
		for k, v := range env {
			t.Setenv(k, v)
		}
		if _, err := Load(); err != nil {
			t.Fatalf("Load() error = %v, want nil", err)
		}
	})
}
