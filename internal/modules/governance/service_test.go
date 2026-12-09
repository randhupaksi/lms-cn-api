package governance

import (
	"lms-cn-api/pkg/csvexport"

	"context"
	"github.com/gin-gonic/gin"
	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/middleware"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthorizationBeforeRepository(t *testing.T) {
	s := NewService(nil)
	ctx := context.Background()
	if err := owner(authz.Principal{Role: "principal"}); err != nil {
		t.Fatal("principal should share school governance access")
	}
	if err := academicCoordinator(authz.Principal{Role: "curriculum"}); err != nil {
		t.Fatal("curriculum should have academic coordination access")
	}
	if err := owner(authz.Principal{Role: "curriculum"}); err == nil {
		t.Fatal("curriculum should not receive school-owner governance access")
	}
	for _, role := range []string{"student", "teacher", "admin", "unknown"} {
		if _, err := s.Overview(ctx, authz.Principal{Role: role}); err == nil {
			t.Fatalf("overview admitted %s", role)
		}
		if _, err := s.Settings(ctx, authz.Principal{Role: role}); err == nil {
			t.Fatalf("settings admitted %s", role)
		}
	}
}

type fakeSession struct{ role string }

func (f fakeSession) VerifyAccessToken(string) (authz.Principal, error) {
	return authz.Principal{Role: f.role, UserID: "synthetic", SessionID: "session"}, nil
}
func (f fakeSession) ValidateSession(context.Context, authz.Principal) error { return nil }
func TestGovernanceHTTPRoleBoundary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, test := range []struct{ role, path string }{{"teacher", "overview"}, {"admin", "settings"}, {"admin", "reports/export"}, {"teacher", "quality"}} {
		r := gin.New()
		g := r.Group("/governance")
		g.Use(middleware.Authenticate(fakeSession{role: test.role}))
		NewHandler(NewService(nil)).RegisterRoutes(g)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/governance/"+test.path, nil)
		req.Header.Set("Authorization", "Bearer synthetic")
		r.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatalf("%s %s status %d", test.role, test.path, w.Code)
		}
	}
}
func TestScheduleRequestRoutesRemoved(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	g := r.Group("/governance")
	g.Use(middleware.Authenticate(fakeSession{role: "teacher"}))
	NewHandler(NewService(nil)).RegisterRoutes(g)
	for _, test := range []struct{ method, path string }{
		{http.MethodGet, "/governance/requests"},
		{http.MethodPost, "/governance/requests"},
		{http.MethodPost, "/governance/requests/fixture/decision"},
		{http.MethodPost, "/governance/requests/fixture/cancel"},
		{http.MethodGet, "/governance/request-exams"},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(test.method, test.path, nil)
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s %s status %d, want 404", test.method, test.path, w.Code)
		}
	}
}
func TestCSVFormulaEscaping(t *testing.T) {
	for _, value := range []string{"=1+1", " +SUM(A1)", "\t@formula", "-2", "+3"} {
		if !strings.HasPrefix(csvexport.Text(value), "'") {
			t.Fatal("unsafe CSV cell")
		}
	}
	if csvexport.Text("Kelas XII") != "Kelas XII" {
		t.Fatal("plain label modified")
	}
}
