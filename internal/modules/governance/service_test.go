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
	"time"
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

type syntheticGovernanceRepository struct {
	readCalls    int
	examRole     string
	examUserID   string
	qualityScope []string
	reportScope  []string
	reportYear   string
	reportClass  string
}

func (r *syntheticGovernanceRepository) Exams(_ context.Context, _, _ int, _, role, userID string) ([]ExamReadiness, int64, error) {
	r.readCalls++
	r.examRole, r.examUserID = role, userID
	return []ExamReadiness{{ID: "synthetic-exam"}}, 1, nil
}
func (*syntheticGovernanceRepository) UpcomingExams(context.Context, time.Time) ([]ExamReadiness, error) {
	return []ExamReadiness{}, nil
}
func (*syntheticGovernanceRepository) Overview(context.Context, time.Time) (Overview, []StateCount, error) {
	return Overview{}, []StateCount{}, nil
}
func (r *syntheticGovernanceRepository) Quality(_ context.Context, scope ...string) ([]QualityGroup, error) {
	r.readCalls++
	r.qualityScope = append([]string(nil), scope...)
	return []QualityGroup{}, nil
}
func (*syntheticGovernanceRepository) ExamAgenda(context.Context, time.Time, time.Time) ([]AgendaItem, error) {
	return []AgendaItem{}, nil
}
func (*syntheticGovernanceRepository) Settings(context.Context) (Settings, error) {
	return Settings{}, nil
}
func (*syntheticGovernanceRepository) History(context.Context) ([]ChangeRow, error) {
	return []ChangeRow{}, nil
}
func (r *syntheticGovernanceRepository) Reports(_ context.Context, year, classID string, _, _ int, scope ...string) ([]CourseReport, int64, error) {
	r.readCalls++
	r.reportYear, r.reportClass = year, classID
	r.reportScope = append([]string(nil), scope...)
	return []CourseReport{{ID: "synthetic-course"}}, 1, nil
}
func (*syntheticGovernanceRepository) SaveSettings(context.Context, Settings, string, string) error {
	return nil
}

func TestCurriculumGovernanceReadsAreScopedAndExportRemainsRestricted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, path := range []string{"exams?page=1&per_page=15", "quality", "reports?page=1&per_page=15&year_id=synthetic-year&class_id=synthetic-class"} {
		repository := &syntheticGovernanceRepository{}
		router := gin.New()
		group := router.Group("/governance")
		group.Use(middleware.Authenticate(fakeSession{role: "curriculum"}))
		NewHandler(NewService(repository)).RegisterRoutes(group)
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/governance/"+path, nil)
		request.Header.Set("Authorization", "Bearer synthetic")
		router.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("curriculum GET %s status %d, want 200: %s", path, response.Code, response.Body.String())
		}
		if repository.readCalls != 1 {
			t.Fatalf("curriculum GET %s called repository %d times, want once", path, repository.readCalls)
		}
		switch {
		case strings.HasPrefix(path, "exams"):
			if repository.examRole != "curriculum" || repository.examUserID != "synthetic" {
				t.Fatalf("readiness scope not forwarded: role=%q user=%q", repository.examRole, repository.examUserID)
			}
		case path == "quality":
			if strings.Join(repository.qualityScope, "|") != "curriculum|synthetic" {
				t.Fatalf("quality scope not forwarded: %#v", repository.qualityScope)
			}
		default:
			if strings.Join(repository.reportScope, "|") != "curriculum|synthetic" || repository.reportYear != "synthetic-year" || repository.reportClass != "synthetic-class" {
				t.Fatalf("report scope or filters not forwarded: scope=%#v year=%q class=%q", repository.reportScope, repository.reportYear, repository.reportClass)
			}
		}
	}

	for _, role := range []string{"admin", "teacher", "student"} {
		for _, path := range []string{"exams", "quality", "reports"} {
			repository := &syntheticGovernanceRepository{}
			router := gin.New()
			group := router.Group("/governance")
			group.Use(middleware.Authenticate(fakeSession{role: role}))
			NewHandler(NewService(repository)).RegisterRoutes(group)
			response := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/governance/"+path, nil)
			request.Header.Set("Authorization", "Bearer synthetic")
			router.ServeHTTP(response, request)
			if response.Code != http.StatusForbidden || repository.readCalls != 0 {
				t.Fatalf("%s GET %s status=%d repository_calls=%d; want forbidden before data read", role, path, response.Code, repository.readCalls)
			}
		}
	}

	for _, path := range []string{"reports/export", "overview"} {
		repository := &syntheticGovernanceRepository{}
		router := gin.New()
		group := router.Group("/governance")
		group.Use(middleware.Authenticate(fakeSession{role: "curriculum"}))
		NewHandler(NewService(repository)).RegisterRoutes(group)
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/governance/"+path, nil)
		request.Header.Set("Authorization", "Bearer synthetic")
		router.ServeHTTP(response, request)
		if response.Code != http.StatusForbidden || repository.readCalls != 0 {
			t.Fatalf("curriculum GET %s status=%d repository_calls=%d; want restricted before data read", path, response.Code, repository.readCalls)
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
