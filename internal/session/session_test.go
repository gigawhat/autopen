// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

var hex32 = regexp.MustCompile(`^[0-9a-f]{32}$`)

func testKey(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, keyLen)
	if _, err := rand.Read(k); err != nil {
		t.Fatalf("test key: %v", err)
	}
	return k
}

func TestCookieNames(t *testing.T) {
	if SessionCookieName != "autopen_session" { // A-42
		t.Errorf("SessionCookieName = %q, want autopen_session", SessionCookieName)
	}
	if StateCookieName != "autopen_oauth_state" { // A-42
		t.Errorf("StateCookieName = %q, want autopen_oauth_state", StateCookieName)
	}
}

func TestNewSealsFields(t *testing.T) {
	s, err := New("octocat", 583231, "gho_token", testKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if s.Login != "octocat" || s.UserID != 583231 || s.Token != "gho_token" {
		t.Errorf("identity mismatch: %+v", s)
	}
	if !hex32.MatchString(s.CSRF) {
		t.Errorf("CSRF = %q, want 32 hex", s.CSRF)
	}
	if got := s.ExpiresAt.Sub(s.IssuedAt); got != sessionTTL {
		t.Errorf("ExpiresAt-IssuedAt = %v, want %v", got, sessionTTL)
	}
	if s.raw == "" {
		t.Error("raw envelope empty")
	}
}

func TestNewRejectsShortKey(t *testing.T) {
	for _, n := range []int{0, 16, 24, 31, 33} {
		k := make([]byte, n)
		if _, err := New("u", 1, "t", k); err == nil {
			t.Errorf("key len %d: got nil error, want key error", n)
		}
	}
	if _, err := New("u", 1, "t", make([]byte, 32)); err != nil {
		t.Errorf("32-byte key: %v", err)
	}
}

// freshNonces is the GCM round-trip invariant: same plaintext inputs must
// yield distinct envelopes (fresh nonce) that both decrypt back.
func TestRoundTripFreshNonces(t *testing.T) {
	key := testKey(t)
	s1, err := New("octocat", 1, "tok", key)
	if err != nil {
		t.Fatalf("New 1: %v", err)
	}
	s2, err := New("octocat", 1, "tok", key)
	if err != nil {
		t.Fatalf("New 2: %v", err)
	}
	if s1.raw == s2.raw {
		t.Error("two sessions sealed identically: nonce not fresh")
	}
	got, err := Deserialize(s2.raw, key)
	if err != nil {
		t.Fatalf("Deserialize: %v", err)
	}
	if got.Login != s2.Login || got.UserID != s2.UserID || got.Token != s2.Token || got.CSRF != s2.CSRF {
		t.Errorf("round trip mismatch: %v vs %v", got, s2)
	}
	if !got.IssuedAt.Equal(s2.IssuedAt) || !got.ExpiresAt.Equal(s2.ExpiresAt) {
		t.Errorf("timestamps not preserved: %v vs %v", got, s2)
	}
}

func TestEnvelopeShape(t *testing.T) {
	key := testKey(t)
	s, err := New("u", 1, "tok", key)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	data, err := base64.StdEncoding.DecodeString(s.raw)
	if err != nil {
		t.Fatalf("envelope is not base64: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	// envelope = nonce || ciphertext || tag (16-byte GCM tag)
	if len(data) != aead.NonceSize()+len(plain)+16 {
		t.Errorf("envelope len %d = nonce %d + plain %d + tag 16", len(data), aead.NonceSize(), len(plain))
	}
	var p sessionPayload
	if err := json.Unmarshal(plain, &p); err != nil {
		t.Fatalf("payload is not JSON: %v", err)
	}
}

func TestDeserializeTamper(t *testing.T) {
	key := testKey(t)
	s, err := New("octocat", 583231, "gho_token", key)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	data, err := base64.StdEncoding.DecodeString(s.raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	corrupt := func() string {
		d := append([]byte(nil), data...)
		d[len(d)-1] ^= 0x01 // flip a byte in the ciphertext/tag region
		return base64.StdEncoding.EncodeToString(d)
	}
	if _, err := Deserialize(corrupt(), key); !errors.Is(err, errDecrypt) {
		t.Errorf("flipped byte: err = %v, want errDecrypt", err)
	}
	// A tampered nonce also fails authentication — GCM binds it.
	nonceOnly := append([]byte(nil), data[:12]...)
	nonceOnly[5] ^= 0x01
	if _, err := Deserialize(base64.StdEncoding.EncodeToString(append(nonceOnly, data[12:]...)), key); !errors.Is(err, errDecrypt) {
		t.Errorf("tampered nonce: err = %v, want errDecrypt", err)
	}
}

func TestDeserializeWrongKey(t *testing.T) {
	s, err := New("u", 1, "tok", testKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := Deserialize(s.raw, testKey(t)); !errors.Is(err, errDecrypt) {
		t.Errorf("wrong key: err = %v, want errDecrypt", err)
	}
	if _, err := Deserialize("@@@not-base64@@@", testKey(t)); !errors.Is(err, errInvalidEnvelope) {
		t.Errorf("bad base64: err = %v, want errInvalidEnvelope", err)
	}
	if _, err := Deserialize(base64.StdEncoding.EncodeToString([]byte("short")), testKey(t)); !errors.Is(err, errInvalidEnvelope) {
		t.Errorf("short envelope: err = %v, want errInvalidEnvelope", err)
	}
	if _, err := Deserialize(s.raw, make([]byte, 16)); err == nil {
		t.Error("16-byte key: got nil, want key error")
	}
}

// sealedSession seals an arbitrary payload with the real envelope, so the
// expiry path is testable without a fake clock.
func sealedSession(t *testing.T, key []byte, p sessionPayload) string {
	t.Helper()
	pt, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	raw, err := seal(key, pt)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	return raw
}

func TestExpiry(t *testing.T) {
	key := testKey(t)
	now := time.Now()

	if _, err := Deserialize(sealedSession(t, key, sessionPayload{
		Login: "u", UserID: 1, Token: "t", CSRF: "abc",
		Iat: now.Add(-9 * time.Hour), Exp: now.Add(-time.Second),
	}), key); !errors.Is(err, errExpired) {
		t.Errorf("past exp: err = %v, want errExpired", err)
	}
	if _, err := Deserialize(sealedSession(t, key, sessionPayload{
		Login: "u", UserID: 1, Token: "t", CSRF: "abc",
		Iat: now, Exp: now.Add(time.Hour),
	}), key); err != nil {
		t.Errorf("future exp: err = %v, want nil", err)
	}
}

func TestSetCookieFlags(t *testing.T) {
	s, err := New("octocat", 583231, "gho_token", testKey(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := httptest.NewRecorder()
	s.Set(rec)
	got := cookieByName(t, rec.Result(), SessionCookieName)
	if got.Value != s.raw {
		t.Error("cookie value is not the sealed envelope")
	}
	if got.Path != "/" || !got.HttpOnly || !got.Secure || got.SameSite != http.SameSiteLaxMode {
		t.Errorf("flags = Path=%q HttpOnly=%v Secure=%v SameSite=%v, want A-42 set", got.Path, got.HttpOnly, got.Secure, got.SameSite)
	}
	if got.MaxAge != int(sessionTTL/time.Second) { // 28800
		t.Errorf("MaxAge = %d, want %d", got.MaxAge, int(sessionTTL/time.Second))
	}
	// The cookie date round-trips through RFC 1123 (second precision), so
	// compare within 1 s rather than by instant.
	if got.Expires.IsZero() {
		t.Error("Expires is zero")
	}
	if d := got.Expires.Sub(s.ExpiresAt); d > time.Second || d < -time.Second {
		t.Errorf("Expires = %v deviates from ExpiresAt %v by %v", got.Expires, s.ExpiresAt, d)
	}
}

func TestClearCookie(t *testing.T) {
	rec := httptest.NewRecorder()
	(&Session{}).Clear(rec)
	got := cookieByName(t, rec.Result(), SessionCookieName)
	if got.Value != "" {
		t.Errorf("value = %q, want empty", got.Value)
	}
	if got.Path != "/" || !got.HttpOnly || !got.Secure || got.SameSite != http.SameSiteLaxMode {
		t.Errorf("deletion cookie lost A-42 flags: %+v", got)
	}
	if got.MaxAge > 0 || got.Expires.After(time.Now()) {
		t.Errorf("deletion cookie not expired: MaxAge=%d Expires=%v", got.MaxAge, got.Expires)
	}
	// Go renders MaxAge=-1 as "Max-Age=0" on the wire (REQ-38 clear).
	raw := rec.Header().Get("Set-Cookie")
	if !strings.Contains(raw, "Max-Age=0") || !strings.Contains(raw, "HttpOnly") || !strings.Contains(raw, "Secure") || !strings.Contains(raw, "SameSite=Lax") {
		t.Errorf("Set-Cookie = %q, want Max-Age=0 + A-42 flags", raw)
	}
}

func TestCheckCSRF(t *testing.T) {
	tok := GenerateCSRF()
	if !CheckCSRF(tok, tok) {
		t.Error("matching tokens rejected")
	}
	// Tamper by flipping the last hex char to a digit guaranteed to differ
	// from the current one. A fixed "0" replacement was the old flake: it is
	// byte-identical whenever the token already ends in '0' (1/16 of runs),
	// which the constant-time compare then correctly accepts.
	last := tok[31]
	replaced := '1'
	if last == '1' {
		replaced = '0'
	}
	tampered := tok[:31] + string(replaced)
	if tampered == tok {
		t.Fatal("tampered token must differ from the original")
	}
	if CheckCSRF(tok, tampered) {
		t.Error("flipped token accepted")
	}
	if CheckCSRF(tok, tok[:16]) {
		t.Error("different-length token accepted")
	}
	if CheckCSRF("", "x") || CheckCSRF("x", "") {
		t.Error("empty side accepted")
	}
	a, b := GenerateCSRF(), GenerateCSRF()
	if a == b {
		t.Error("two generated CSRF tokens identical")
	}
}

func TestLoad(t *testing.T) {
	key := testKey(t)
	s, err := New("octocat", 583231, "gho_token", key)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: s.raw})
	got, err := Load(req, key)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Login != s.Login || got.UserID != s.UserID {
		t.Errorf("Load identity mismatch: %+v", got)
	}

	missing := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, err := Load(missing, key); !errors.Is(err, http.ErrNoCookie) {
		t.Errorf("absent cookie: err = %v, want http.ErrNoCookie", err)
	}

	bad := httptest.NewRequest(http.MethodGet, "/", nil)
	bad.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "garbage"})
	if _, err := Load(bad, key); err == nil {
		t.Error("garbage cookie value: want error")
	}
}

func cookieByName(t *testing.T, res *http.Response, name string) *http.Cookie {
	t.Helper()
	for _, c := range res.Cookies() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("response has no %q cookie", name)
	return nil
}
