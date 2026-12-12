// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// StateCookieName is the OAuth state cookie name (A-42).
const StateCookieName = "autopen_oauth_state"

// stateTTL is the OAuth state lifetime (A-21).
const stateTTL = 10 * time.Minute

// statePayload seals into the autopen_oauth_state cookie: a 32-hex random
// nonce with the same AES-256-GCM envelope and key as the session (A-21).
type statePayload struct {
	Nonce string    `json:"nonce"`
	Iat   time.Time `json:"iat"`
	Exp   time.Time `json:"exp"` // = Iat + 10 min (A-21)
}

// NewState seals a fresh OAuth state nonce (A-21) and returns the cookie
// value: base64(nonce || ciphertext+tag), same envelope as the session.
func NewState(key []byte) (string, error) {
	nonce, err := randomHex(16)
	if err != nil {
		return "", fmt.Errorf("session: state nonce: %w", err)
	}
	now := time.Now()
	pt, err := json.Marshal(statePayload{Nonce: nonce, Iat: now, Exp: now.Add(stateTTL)})
	if err != nil {
		return "", fmt.Errorf("session: marshal state: %w", err)
	}
	return seal(key, pt)
}

// ValidateState opens a sealed state value, rejecting tampered or expired
// envelopes (A-21). It does not compare against the ?state query parameter —
// C8 does that mismatch check (mismatch → 400, no session; REQ-37).
func ValidateState(raw string, key []byte) error {
	pt, err := open(key, raw)
	if err != nil {
		return err
	}
	var p statePayload
	if err := json.Unmarshal(pt, &p); err != nil {
		return fmt.Errorf("%w: %v", errInvalidEnvelope, err)
	}
	if time.Now().After(p.Exp) {
		return fmt.Errorf("%w: exp=%s", errExpired, p.Exp.UTC().Format(time.RFC3339))
	}
	return nil
}

// ClearState expires the OAuth state cookie, cleared on callback (A-21).
func ClearState(w http.ResponseWriter) {
	http.SetCookie(w, expireCookie(StateCookieName))
}
