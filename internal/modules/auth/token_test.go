package auth

import (
	"testing"
	"time"

	"lms-cn-api/internal/authz"
	"lms-cn-api/pkg/recordid"
)

func TestAccessTokenRoundTrip(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	manager := NewTokenManager("a-secret-that-is-long-enough-for-tests", "citra-negara-lms", 15*time.Minute)
	want := authz.Principal{UserID: "user-1", SessionID: "session-1", Role: "student", MustChangePassword: true}

	raw, err := manager.CreateAccessToken(want, now)
	if err != nil {
		t.Fatalf("CreateAccessToken() error = %v", err)
	}
	got, err := manager.VerifyAccessToken(raw)
	if err != nil {
		t.Fatalf("VerifyAccessToken() error = %v", err)
	}
	if got != want {
		t.Fatalf("VerifyAccessToken() = %#v, want %#v", got, want)
	}
}

func TestLegacyUserSubjectNormalizesWithoutChangingSessionID(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	manager := NewTokenManager("a-secret-that-is-long-enough-for-tests", "citra-negara-lms", 15*time.Minute)
	legacyUserID := "00000000-0000-4000-8000-000000000363"
	sessionID := "00000000-0000-4000-8000-000000000999"
	compactUserID, err := recordid.FromUUID(legacyUserID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := manager.CreateAccessToken(authz.Principal{UserID: legacyUserID, SessionID: sessionID, Role: "student"}, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := manager.VerifyAccessToken(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.UserID != compactUserID || got.SessionID != sessionID {
		t.Fatalf("legacy token normalized to user=%q session=%q", got.UserID, got.SessionID)
	}
}

func TestAccessTokenRejectsDifferentIssuer(t *testing.T) {
	now := time.Now().UTC()
	issuerA := NewTokenManager("a-secret-that-is-long-enough-for-tests", "issuer-a", 15*time.Minute)
	issuerB := NewTokenManager("a-secret-that-is-long-enough-for-tests", "issuer-b", 15*time.Minute)
	raw, err := issuerA.CreateAccessToken(authz.Principal{UserID: "user-1", SessionID: "session-1", Role: "teacher"}, now)
	if err != nil {
		t.Fatalf("CreateAccessToken() error = %v", err)
	}
	if _, err := issuerB.VerifyAccessToken(raw); err == nil {
		t.Fatal("VerifyAccessToken() expected issuer validation error")
	}
}
