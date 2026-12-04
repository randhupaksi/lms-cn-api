package auth

import (
	"errors"
	"net/http"
	"testing"

	"lms-cn-api/pkg/apperror"
)

func TestMapRefreshErrorKeepsTemporaryFailuresRetryable(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{name: "invalid session", err: ErrSessionNotFound, wantStatus: http.StatusUnauthorized},
		{name: "database outage", err: errors.New("database unavailable"), wantStatus: http.StatusInternalServerError},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			appErr, ok := apperror.As(mapRefreshError(test.err))
			if !ok || appErr.Status != test.wantStatus {
				t.Fatalf("mapRefreshError() = %#v, want HTTP %d", appErr, test.wantStatus)
			}
		})
	}
}

func TestShouldClearRefreshCookieOnlyForUnauthorizedSession(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "invalid session", err: apperror.New(http.StatusUnauthorized, "INVALID_SESSION", "invalid"), want: true},
		{name: "temporary failure", err: apperror.New(http.StatusInternalServerError, "SESSION_REFRESH_FAILED", "failed")},
		{name: "unknown failure", err: errors.New("unexpected failure")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := shouldClearRefreshCookie(test.err); got != test.want {
				t.Fatalf("shouldClearRefreshCookie() = %v, want %v", got, test.want)
			}
		})
	}
}
