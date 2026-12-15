package academics

import (
	"context"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"lms-cn-api/internal/authz"
	"lms-cn-api/pkg/apperror"
)

func TestClassMajorMutationsAndReadRequireAcademicManager(t *testing.T) {
	service := NewService(nil, nil)
	mutations := []struct {
		name string
		call func(authz.Principal) error
	}{
		{"list", func(actor authz.Principal) error {
			_, err := service.ListClassMajors(context.Background(), actor)
			return err
		}},
		{"create", func(actor authz.Principal) error {
			_, err := service.CreateClassMajor(context.Background(), actor, CreateClassMajorRequest{Code: "DKV", Name: "Desain Komunikasi Visual"})
			return err
		}},
		{"update", func(actor authz.Principal) error {
			_, err := service.UpdateClassMajor(context.Background(), actor, "synthetic", UpdateClassMajorRequest{})
			return err
		}},
		{"delete", func(actor authz.Principal) error {
			return service.DeleteClassMajor(context.Background(), actor, "synthetic")
		}},
	}
	for _, role := range []string{"teacher", "student"} {
		for _, mutation := range mutations {
			t.Run(role+"/"+mutation.name, func(t *testing.T) {
				if err := mutation.call(authz.Principal{Role: role}); err == nil {
					t.Fatal("expected non-manager role to be rejected before repository access")
				}
			})
		}
	}
}

func TestClassMajorFieldsAreNormalizedAndValidated(t *testing.T) {
	code, name, err := normalizeClassMajorFields(" pplg ", "  Pengembangan Perangkat Lunak dan Gim  ")
	if err != nil {
		t.Fatalf("valid class major rejected: %v", err)
	}
	if code != "PPLG" || name != "Pengembangan Perangkat Lunak dan Gim" {
		t.Fatalf("normalized class major = %q / %q", code, name)
	}

	for _, test := range []struct {
		name  string
		code  string
		label string
	}{
		{"short code", "A", "Jurusan"},
		{"long code", strings.Repeat("A", 17), "Jurusan"},
		{"code punctuation", "PPL-G", "Jurusan"},
		{"blank name", "DKV", "  "},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := normalizeClassMajorFields(test.code, test.label); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestClassMajorDeleteProtectsClasses(t *testing.T) {
	appErr, ok := apperror.As(mapDeleteError(ErrHasDependencies, "class_major"))
	if !ok || appErr.Status != 409 || appErr.Code != "ACADEMIC_DELETE_BLOCKED" {
		t.Fatalf("expected a dependency conflict, got %#v", appErr)
	}
	if !strings.Contains(appErr.Message, "Nonaktifkan") || !strings.Contains(appErr.Message, "kelas") {
		t.Fatalf("expected message to preserve linked class history, got %q", appErr.Message)
	}
}

func TestClassMajorRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	NewHandler(nil).RegisterRoutes(engine.Group("/api/v1"))
	want := map[string]bool{
		"GET /api/v1/class-majors":                  false,
		"POST /api/v1/class-majors":                 false,
		"PUT /api/v1/class-majors/:classMajorID":    false,
		"DELETE /api/v1/class-majors/:classMajorID": false,
	}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, exists := want[key]; exists {
			want[key] = true
		}
	}
	for route, registered := range want {
		if !registered {
			t.Errorf("route %s was not registered", route)
		}
	}
}
