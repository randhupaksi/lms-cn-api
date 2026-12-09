package academics

import (
	"context"
	"slices"
	"strings"
	"testing"

	"lms-cn-api/internal/authz"
	"lms-cn-api/pkg/apperror"
)

func TestAcademicMutationsRejectTeacherAndStudent(t *testing.T) {
	service := NewService(nil, nil)
	mutations := []struct {
		name string
		call func(authz.Principal) error
	}{
		{"update year", func(actor authz.Principal) error {
			_, err := service.UpdateAcademicYear(context.Background(), actor, "synthetic", UpdateAcademicYearRequest{})
			return err
		}},
		{"delete year", func(actor authz.Principal) error {
			return service.DeleteAcademicYear(context.Background(), actor, "synthetic")
		}},
		{"update class", func(actor authz.Principal) error {
			_, err := service.UpdateClassGroup(context.Background(), actor, "synthetic", UpdateClassGroupRequest{})
			return err
		}},
		{"delete class", func(actor authz.Principal) error {
			return service.DeleteClassGroup(context.Background(), actor, "synthetic")
		}},
		{"update subject", func(actor authz.Principal) error {
			_, err := service.UpdateSubject(context.Background(), actor, "synthetic", UpdateSubjectRequest{})
			return err
		}},
		{"delete subject", func(actor authz.Principal) error {
			return service.DeleteSubject(context.Background(), actor, "synthetic")
		}},
		{"update course", func(actor authz.Principal) error {
			_, err := service.UpdateCourse(context.Background(), actor, "synthetic", UpdateCourseRequest{})
			return err
		}},
		{"delete course", func(actor authz.Principal) error {
			return service.DeleteCourse(context.Background(), actor, "synthetic")
		}},
	}
	for _, role := range []string{"teacher", "student"} {
		for _, mutation := range mutations {
			t.Run(role+"/"+mutation.name, func(t *testing.T) {
				if err := mutation.call(authz.Principal{Role: role}); err == nil {
					t.Fatal("expected forbidden mutation")
				}
			})
		}
	}
}

func TestAcademicManagerRolesRemainUnchanged(t *testing.T) {
	for _, role := range []string{"superadmin", "principal", "curriculum", "admin"} {
		if err := requireAcademicManager(authz.Principal{Role: role}); err != nil {
			t.Fatalf("role %q should retain academic management access: %v", role, err)
		}
	}
}

func TestSyntheticDependencyCountsBlockUnsafeDeletes(t *testing.T) {
	for _, test := range []struct {
		name    string
		counts  []int64
		blocked bool
	}{
		{"no relations", []int64{0, 0}, false},
		{"year has classes", []int64{1, 0}, true},
		{"year has courses", []int64{0, 1}, true},
		{"course has learning data", []int64{0, 2, 0}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := hasDependencies(test.counts...); got != test.blocked {
				t.Fatalf("hasDependencies(%v) = %t, want %t", test.counts, got, test.blocked)
			}
		})
	}
}

func TestCourseDeleteGuardCoversAcademicDependents(t *testing.T) {
	expected := []string{"course_teachers", "course_students", "questions", "exams", "course_materials", "assignments", "practice_quizzes", "course_announcements"}
	actual := make([]string, 0, len(courseDependencyTables))
	for _, dependency := range courseDependencyTables {
		actual = append(actual, dependency.table)
	}
	for _, table := range expected {
		if !slices.Contains(actual, table) {
			t.Errorf("course delete guard is missing dependent table %q", table)
		}
	}
}

func TestCourseDeleteBlockHasActionableMessage(t *testing.T) {
	appErr, ok := apperror.As(mapDeleteError(ErrHasDependencies, "course"))
	if !ok || appErr.Status != 409 || appErr.Code != "ACADEMIC_DELETE_BLOCKED" {
		t.Fatalf("expected safe conflict error, got %#v", appErr)
	}
	if !strings.Contains(appErr.Message, "Arsipkan") || !strings.Contains(appErr.Message, "riwayat") {
		t.Fatalf("expected an actionable message that protects history, got %q", appErr.Message)
	}
}
