// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// Package config is autopen's sole env reader (PLAN.md C2): it owns the
// complete 14-var contract, so no other package reads os.Getenv. Load
// validates every row at startup and fails fast; error messages name the
// var, never its value (REQ-17, REQ-41). Config is startup-only (OOS-23).
package config

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Affiliation is the GraphQL collaborator affiliation filter (REQ-28).
type Affiliation string

// Level is the startup log level (REQ-18).
type Level string

// Config is the validated configuration. The derived A-16 endpoints and the
// secret fields are never logged (REQ-41).
type Config struct {
	GitHubAppID           int64
	GitHubAppPrivateKey   []byte // PEM source (REQ-41: never logged)
	GitHubClientID        string // A-1
	GitHubClientSecret    string // A-1 (never logged, never in URLs)
	GitHubAPIBase         string // default https://api.github.com
	GitHubWebHost         string // derived (A-16): api.github.com → github.com; https://<h>/api/v3 → https://<h>
	GitHubGraphQLURL      string // derived (A-16): <apiBase minus /api/v3> + /graphql
	PublicBaseURL         string // HTTPS origin for the OAuth callback
	SessionKey            []byte // exactly 32 bytes
	RequireAuthor         bool
	PermissionAffiliation Affiliation
	AllowDrafts           bool
	RateUserPerHour       int
	RateRepoPerHour       int
	Addr                  string
	LogLevel              Level
}

// Error messages name the var, never its value (REQ-17, REQ-41).
const (
	errGitHubAppID           = "GITHUB_APP_ID: must be an integer"
	errGitHubAppPrivateKey   = "GITHUB_APP_PRIVATE_KEY: must be a PEM-encoded RSA or ECDSA private key"
	errGitHubAPIBase         = "GITHUB_API_BASE: must be an https URL with a host"
	errGitHubAPIBasePath     = "GITHUB_API_BASE: path must be / or /api/v3"
	errGitHubClientID        = "GITHUB_CLIENT_ID: must be non-empty"
	errGitHubClientSecret    = "GITHUB_CLIENT_SECRET: must be non-empty"
	errPublicBaseURL         = "PUBLIC_BASE_URL: must be an https origin without credentials, path, query, or fragment"
	errSessionKey            = "SESSION_KEY: must be base64 of exactly 32 bytes"
	errSessionKeyBytes       = "SESSION_KEY: must be exactly 32 bytes"
	errRequireAuthor         = "REQUIRE_AUTHOR: must be a boolean"
	errPermissionAffiliation = "PERMISSION_AFFILIATION: must be direct or all"
	errAllowDrafts           = "ALLOW_DRAFTS: must be a boolean"
	errRateUserPerHour       = "RATE_USER_PER_HOUR: must be an integer >= 1"
	errRateRepoPerHour       = "RATE_REPO_PER_HOUR: must be an integer >= 1"
	errAddr                  = "ADDR: must be a valid host:port"
	errLogLevel              = "LOG_LEVEL: must be one of debug, info, warn, error"
	errGitHubEndpoints       = "GITHUB_API_BASE: web host or GraphQL URL inconsistent with base"
)

const (
	affiliationDirect Affiliation = "direct"
	affiliationAll    Affiliation = "all"
)

const (
	defaultGitHubAPIBase   = "https://api.github.com"
	defaultRateUserPerHour = 5
	defaultRateRepoPerHour = 20
	defaultAddr            = ":8080"
)

// spec is one row of the C2 env contract (PLAN.md §Components C2).
type spec struct {
	name     string
	required bool
	def      string
	apply    func(c *Config, raw string) error
}

// specs is the complete 14-var contract, one row per var.
var specs = []spec{
	{"GITHUB_APP_ID", true, "", func(c *Config, v string) error {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return errors.New(errGitHubAppID)
		}
		c.GitHubAppID = id
		return nil
	}},
	{"GITHUB_APP_PRIVATE_KEY", true, "", func(c *Config, v string) error {
		if err := checkPEMKey(v); err != nil {
			return err
		}
		c.GitHubAppPrivateKey = []byte(v)
		return nil
	}},
	{"GITHUB_API_BASE", false, defaultGitHubAPIBase, func(c *Config, v string) error {
		if err := checkAPIBase(v); err != nil {
			return err
		}
		c.GitHubAPIBase = v
		return nil
	}},
	{"GITHUB_CLIENT_ID", true, "", func(c *Config, v string) error {
		if v == "" {
			return errors.New(errGitHubClientID)
		}
		c.GitHubClientID = v
		return nil
	}},
	{"GITHUB_CLIENT_SECRET", true, "", func(c *Config, v string) error {
		if v == "" {
			return errors.New(errGitHubClientSecret)
		}
		c.GitHubClientSecret = v
		return nil
	}},
	{"PUBLIC_BASE_URL", true, "", func(c *Config, v string) error {
		if err := checkPublicBaseURL(v); err != nil {
			return err
		}
		c.PublicBaseURL = v
		return nil
	}},
	{"SESSION_KEY", true, "", func(c *Config, v string) error {
		// Trim: openssl-style key files carry a trailing newline.
		dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
		if err != nil || len(dec) != 32 {
			return errors.New(errSessionKey)
		}
		c.SessionKey = dec
		return nil
	}},
	{"REQUIRE_AUTHOR", false, "false", func(c *Config, v string) error {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return errors.New(errRequireAuthor)
		}
		c.RequireAuthor = b
		return nil
	}},
	{"PERMISSION_AFFILIATION", false, string(affiliationDirect), func(c *Config, v string) error {
		// Pinned case-insensitive (unlike LOG_LEVEL).
		switch strings.ToLower(v) {
		case "direct":
			c.PermissionAffiliation = affiliationDirect
		case "all":
			c.PermissionAffiliation = affiliationAll
		default:
			return errors.New(errPermissionAffiliation)
		}
		return nil
	}},
	{"ALLOW_DRAFTS", false, "true", func(c *Config, v string) error {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return errors.New(errAllowDrafts)
		}
		c.AllowDrafts = b
		return nil
	}},
	{"RATE_USER_PER_HOUR", false, strconv.Itoa(defaultRateUserPerHour), func(c *Config, v string) error {
		if err := checkRate(v, &c.RateUserPerHour, errRateUserPerHour); err != nil {
			return err
		}
		return nil
	}},
	{"RATE_REPO_PER_HOUR", false, strconv.Itoa(defaultRateRepoPerHour), func(c *Config, v string) error {
		if err := checkRate(v, &c.RateRepoPerHour, errRateRepoPerHour); err != nil {
			return err
		}
		return nil
	}},
	{"ADDR", false, defaultAddr, func(c *Config, v string) error {
		if err := checkAddr(v); err != nil {
			return err
		}
		c.Addr = v
		return nil
	}},
	{"LOG_LEVEL", false, "info", func(c *Config, v string) error {
		lvl := Level(v)
		if err := checkLevel(lvl); err != nil {
			return err
		}
		c.LogLevel = lvl
		return nil
	}},
}

// Load reads and validates the full env contract. Every row is validated;
// on any error the returned Config is the zero value.
func Load() (Config, error) {
	var c Config
	var errs []error
	for _, s := range specs {
		raw, ok := os.LookupEnv(s.name)
		if !ok || raw == "" {
			if s.required {
				if !ok {
					errs = append(errs, fmt.Errorf("%s: must be set", s.name))
				} else {
					errs = append(errs, fmt.Errorf("%s: must be non-empty", s.name))
				}
				continue
			}
			raw = s.def
		}
		if err := s.apply(&c, raw); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	c.GitHubWebHost, c.GitHubGraphQLURL = deriveGitHubEndpoints(c.GitHubAPIBase)
	if err := c.Valid(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// Valid re-checks every contract rule against c; used by /readyz (OOS-24).
// The booleans and GitHubAppID need no field-level check: their rules hold
// by type once Load's parsing has passed.
func (c Config) Valid() error {
	var errs []error
	add := func(e error) {
		if e != nil {
			errs = append(errs, e)
		}
	}
	add(func() error {
		if c.GitHubClientID == "" {
			return errors.New(errGitHubClientID)
		}
		return nil
	}())
	add(func() error {
		if c.GitHubClientSecret == "" {
			return errors.New(errGitHubClientSecret)
		}
		return nil
	}())
	add(checkPEMKey(string(c.GitHubAppPrivateKey)))
	add(checkPublicBaseURL(c.PublicBaseURL))
	add(func() error {
		if len(c.SessionKey) != 32 {
			return errors.New(errSessionKeyBytes)
		}
		return nil
	}())
	add(func() error {
		if c.RateUserPerHour < 1 {
			return errors.New(errRateUserPerHour)
		}
		return nil
	}())
	add(func() error {
		if c.RateRepoPerHour < 1 {
			return errors.New(errRateRepoPerHour)
		}
		return nil
	}())
	add(checkAddr(c.Addr))
	add(checkLevel(c.LogLevel))
	add(func() error {
		if c.PermissionAffiliation != affiliationDirect && c.PermissionAffiliation != affiliationAll {
			return errors.New(errPermissionAffiliation)
		}
		return nil
	}())
	add(func() error {
		if err := checkAPIBase(c.GitHubAPIBase); err != nil {
			return err
		}
		web, gql := deriveGitHubEndpoints(c.GitHubAPIBase)
		if web != c.GitHubWebHost || gql != c.GitHubGraphQLURL {
			return errors.New(errGitHubEndpoints)
		}
		return nil
	}())
	return errors.Join(errs...)
}

// checkPEMKey reports whether s is a PEM block parseable as an RSA or ECDSA
// private key (REQ-41). The value never reaches an error message.
func checkPEMKey(s string) error {
	block, _ := pem.Decode([]byte(s))
	if block == nil {
		return errors.New(errGitHubAppPrivateKey)
	}
	if _, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		return nil
	}
	if _, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return nil
	}
	if _, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return nil
	}
	return errors.New(errGitHubAppPrivateKey)
}

// checkAPIBase pins the GITHUB_API_BASE rule: https with a host (the A-16
// derivation and Secure OAuth cookies require TLS), path / or /api/v3.
func checkAPIBase(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return errors.New(errGitHubAPIBase)
	}
	// url.Parse leaves the path empty for a host-only URL.
	if path := u.Path; path != "" && path != "/" && path != "/api/v3" {
		return errors.New(errGitHubAPIBasePath)
	}
	return nil
}

func checkPublicBaseURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || u.ForceQuery || u.RawQuery != "" || strings.Contains(s, "#") {
		return errors.New(errPublicBaseURL)
	}
	return nil
}

func checkRate(v string, dst *int, msg string) error {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 1 {
		return errors.New(msg)
	}
	*dst = int(n)
	return nil
}

// checkAddr accepts host:port forms like :8080 or 127.0.0.1:8080 (an empty
// host listens on all interfaces).
func checkAddr(v string) error {
	_, port, err := net.SplitHostPort(v)
	if err != nil {
		return errors.New(errAddr)
	}
	if p, err := strconv.ParseUint(port, 10, 16); err != nil || p < 1 {
		return errors.New(errAddr)
	}
	return nil
}

func checkLevel(l Level) error {
	switch l {
	case "debug", "info", "warn", "error":
		return nil
	}
	return errors.New(errLogLevel)
}

// deriveGitHubEndpoints implements A-16: web host and GraphQL endpoint from
// GITHUB_API_BASE with no new var. api.github.com is the only host special
// case; any other base is a GHES instance (OOS-15). Both returns are ""
// when the input fails the base rule.
func deriveGitHubEndpoints(apiBase string) (webHost, graphqlURL string) {
	u, err := url.Parse(apiBase)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", ""
	}
	origin := u.Scheme + "://" + u.Host
	if strings.EqualFold(u.Hostname(), "api.github.com") {
		webHost = "https://github.com"
	} else {
		webHost = origin
	}
	switch u.Path {
	case "/api/v3":
		graphqlURL = origin + "/api/graphql"
	default:
		graphqlURL = origin + "/graphql"
	}
	return webHost, graphqlURL
}
