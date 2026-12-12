// Copyright 2026 The autopen Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewStateValidate(t *testing.T) {
	key := testKey(t)
	raw, err := NewState(key)
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}
	if err := ValidateState(raw, key); err != nil {
		t.Fatalf("ValidateState: %v", err)
	}

	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		t.Fatalf("state value is not base64: %v", err)
	}
	block, err := newAEAD(key)
	if err != nil {
		t.Fatalf("newAEAD: %v", err)
	}
	plain, err := block.Open(nil, data[:block.NonceSize()], data[block.NonceSize():], nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	var p statePayload
	if err := json.Unmarshal(plain, &p); err != nil {
		t.Fatalf("payload is not JSON: %v", err)
	}
	if !hex32.MatchString(p.Nonce) {
		t.Errorf("nonce = %q, want 32 hex", p.Nonce)
	}
	if got := p.Exp.Sub(p.Iat); got != stateTTL { // 10 min (A-21)
		t.Errorf("exp-iat = %v, want %v", got, stateTTL)
	}

	// Same envelope/key as the session (A-21): a session envelope must open
	// under ValidateState (the JSON bodies differ only in field names).
	s, err := New("u", 1, "tok", key)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := ValidateState(s.raw, key); err != nil {
		t.Errorf("session envelope under shared key: %v", err)
	}
}

func TestNewStateFreshNonces(t *testing.T) {
	key := testKey(t)
	a, err := NewState(key)
	if err != nil {
		t.Fatalf("NewState 1: %v", err)
	}
	b, err := NewState(key)
	if err != nil {
		t.Fatalf("NewState 2: %v", err)
	}
	if a == b {
		t.Error("two state values identical: nonce not fresh")
	}
}

func TestValidateStateTamper(t *testing.T) {
	key := testKey(t)
	raw, err := NewState(key)
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	data[len(data)-1] ^= 0x01
	if err := ValidateState(base64.StdEncoding.EncodeToString(data), key); !errors.Is(err, errDecrypt) {
		t.Errorf("flipped byte: err = %v, want errDecrypt", err)
	}
	if err := ValidateState(raw, testKey(t)); !errors.Is(err, errDecrypt) {
		t.Errorf("wrong key: err = %v, want errDecrypt", err)
	}
	if err := ValidateState("!!!", key); !errors.Is(err, errInvalidEnvelope) {
		t.Errorf("bad base64: err = %v, want errInvalidEnvelope", err)
	}
	if _, err := NewState(make([]byte, 16)); err == nil {
		t.Error("16-byte key: want key error")
	}
}

func TestValidateStateExpiry(t *testing.T) {
	key := testKey(t)
	now := time.Now()

	pt, err := json.Marshal(statePayload{Nonce: strings.Repeat("a", 32), Iat: now.Add(-11 * time.Minute), Exp: now.Add(-time.Second)})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	raw, err := seal(key, pt)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if err := ValidateState(raw, key); !errors.Is(err, errExpired) {
		t.Errorf("past exp: err = %v, want errExpired", err)
	}

	pt, err = json.Marshal(statePayload{Nonce: strings.Repeat("a", 32), Iat: now, Exp: now.Add(stateTTL)})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	raw, err = seal(key, pt)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if err := ValidateState(raw, key); err != nil {
		t.Errorf("future exp: err = %v, want nil", err)
	}
}

func TestClearState(t *testing.T) {
	rec := httptest.NewRecorder()
	ClearState(rec)
	got := cookieByName(t, rec.Result(), StateCookieName)
	if got.Value != "" {
		t.Errorf("value = %q, want empty", got.Value)
	}
	if got.Path != "/" || !got.HttpOnly || !got.Secure || got.SameSite != http.SameSiteLaxMode {
		t.Errorf("deletion cookie lost A-42 flags: %+v", got)
	}
	if got.MaxAge > 0 || got.Expires.After(time.Now()) {
		t.Errorf("deletion cookie not expired: MaxAge=%d Expires=%v", got.MaxAge, got.Expires)
	}
	raw := rec.Header().Get("Set-Cookie")
	if !strings.Contains(raw, "Max-Age=0") || !strings.Contains(raw, "HttpOnly") || !strings.Contains(raw, "Secure") || !strings.Contains(raw, "SameSite=Lax") {
		t.Errorf("Set-Cookie = %q, want Max-Age=0 + A-42 flags", raw)
	}
}
