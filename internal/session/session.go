// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

// Package session is autopen's stateless identity carrier (PLAN.md C3): it
// seals session and OAuth state data into AES-256-GCM encrypted cookies and
// checks CSRF tokens in constant time (REQ-2, REQ-36, REQ-37, A-21, A-42).
// The sealing key is passed as an argument on every call — this package never
// reads config. A sealed cookie is never trusted alone (REQ-7): C8 re-verifies
// identity via C4 on every request.
package session

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Envelope errors, shared by the session and state cookies. Unexported: the
// PLAN.md C3 contract pins no error surface — callers only need err != nil.
// Text never contains the cookie value or any token (REQ-17).
var (
	errInvalidEnvelope = errors.New("session: invalid envelope")
	errDecrypt         = errors.New("session: decryption failed (tampered or wrong key)")
	errExpired         = errors.New("session: expired")
)

// keyLen pins AES-256 (REQ-36); shorter keys would silently select
// AES-128/192 GCM, so lengths other than 32 are rejected.
const keyLen = 32

// SessionCookieName is the session cookie name (A-42).
const SessionCookieName = "autopen_session"

// sessionTTL is the session lifetime (REQ-36).
const sessionTTL = 8 * time.Hour

// Session is the verified user's identity plus a per-session CSRF token,
// sealed into the autopen_session cookie. Fields come from the verified
// GET /user (C4) except CSRF, generated here (REQ-2, REQ-37).
type Session struct {
	Login     string
	UserID    int64
	Token     string // user OAuth token — identity-only use (REQ-2)
	CSRF      string // 32 hex, crypto/rand
	IssuedAt  time.Time
	ExpiresAt time.Time // = IssuedAt + 8 h (REQ-36)

	raw string // sealed envelope; retained so Set needs no key
}

// sessionPayload is the sealed JSON body. iat/exp are RFC 3339 (time.Time's
// default JSON form), pinned by the data model.
type sessionPayload struct {
	Login  string    `json:"login"`
	UserID int64     `json:"userId"`
	Token  string    `json:"token"`
	CSRF   string    `json:"csrf"`
	Iat    time.Time `json:"iat"`
	Exp    time.Time `json:"exp"`
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	if len(key) != keyLen {
		return nil, fmt.Errorf("session: key must be %d bytes, got %d", keyLen, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("session: aes: %w", err)
	}
	return cipher.NewGCM(block)
}

// seal encrypts plaintext with a fresh nonce and returns
// base64(nonce || ciphertext+tag) (REQ-36 envelope).
func seal(key, plaintext []byte) (string, error) {
	aead, err := newAEAD(key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("session: nonce: %w", err)
	}
	return base64.StdEncoding.EncodeToString(append(nonce, aead.Seal(nil, nonce, plaintext, nil)...)), nil
}

// open reverses seal, authenticating while decrypting (tamper detection).
func open(key []byte, raw string) ([]byte, error) {
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(data) < aead.NonceSize() {
		return nil, fmt.Errorf("%w: %v", errInvalidEnvelope, err)
	}
	plain, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], nil)
	if err != nil {
		return nil, errDecrypt
	}
	return plain, nil
}

// randomHex returns n random bytes as 2n hex chars.
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// GenerateCSRF returns a fresh 32-hex CSRF token (crypto/rand; REQ-37).
// The contract fixes the signature without an error, so an unreadable
// crypto/rand panics rather than issuing a zero token.
func GenerateCSRF() string {
	tok, err := randomHex(16)
	if err != nil {
		panic(fmt.Sprintf("session: GenerateCSRF: %v", err))
	}
	return tok
}

// CheckCSRF compares the session token with the form token in constant time
// (REQ-37). An empty side is a mismatch: a session always carries a fresh
// 32-hex token, so empty input never occurs in the C8 flow.
func CheckCSRF(sessionTok, formTok string) bool {
	if sessionTok == "" || formTok == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(sessionTok), []byte(formTok)) == 1
}

// New builds and seals a session (REQ-2, REQ-36). key is the 32-byte
// SESSION_KEY, passed in by the caller.
func New(login string, userID int64, token string, key []byte) (*Session, error) {
	now := time.Now()
	s := &Session{
		Login:     login,
		UserID:    userID,
		Token:     token,
		CSRF:      GenerateCSRF(),
		IssuedAt:  now,
		ExpiresAt: now.Add(sessionTTL),
	}
	raw, err := s.seal(key)
	if err != nil {
		return nil, err
	}
	s.raw = raw
	return s, nil
}

func (s *Session) seal(key []byte) (string, error) {
	pt, err := json.Marshal(sessionPayload{
		Login: s.Login, UserID: s.UserID, Token: s.Token, CSRF: s.CSRF,
		Iat: s.IssuedAt, Exp: s.ExpiresAt,
	})
	if err != nil {
		return "", fmt.Errorf("session: marshal: %w", err)
	}
	return seal(key, pt)
}

// Deserialize opens a sealed session cookie value, rejecting tampered or
// expired envelopes (REQ-36).
func Deserialize(raw string, key []byte) (*Session, error) {
	pt, err := open(key, raw)
	if err != nil {
		return nil, err
	}
	var p sessionPayload
	if err := json.Unmarshal(pt, &p); err != nil {
		return nil, fmt.Errorf("%w: %v", errInvalidEnvelope, err)
	}
	if time.Now().After(p.Exp) {
		return nil, fmt.Errorf("%w: exp=%s", errExpired, p.Exp.UTC().Format(time.RFC3339))
	}
	return &Session{
		Login: p.Login, UserID: p.UserID, Token: p.Token, CSRF: p.CSRF,
		IssuedAt: p.Iat, ExpiresAt: p.Exp, raw: raw,
	}, nil
}

// Set writes the session cookie with the pinned attributes (A-42):
// Path=/, HttpOnly, Secure, SameSite=Lax, 8 h.
func (s *Session) Set(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    s.raw,
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL / time.Second), // 28800 (REQ-36)
		Expires:  s.ExpiresAt,
	})
}

// Clear expires the session cookie (REQ-38: revoked token, /logout).
func (s *Session) Clear(w http.ResponseWriter) {
	http.SetCookie(w, expireCookie(SessionCookieName))
}

// expireCookie builds a deletion cookie carrying the A-42 flags. Go omits
// Max-Age for 0, so -1 is used to render "Max-Age=0" on the wire.
func expireCookie(name string) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	}
}

// Load reads and opens the session cookie (REQ-36). The returned session is
// identity data only — C8 re-verifies with C4 before acting on it (REQ-7).
func Load(r *http.Request, key []byte) (*Session, error) {
	c, err := r.Cookie(SessionCookieName)
	if err != nil {
		return nil, err
	}
	return Deserialize(c.Value, key)
}
