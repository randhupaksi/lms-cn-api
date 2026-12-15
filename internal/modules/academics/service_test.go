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

func TestStudentCourseRosterCanNoLongerBeEditedManually(t *testing.T) {
	service := NewService(nil, nil)
	for _, role := range []string{"admin", "superadmin", "principal"} {
		t.Run(role, func(t *testing.T) {
			actor := authz.Principal{UserID: "synthetic-actor", Role: role}
			for name, err := range map[string]error{
				"replace": service.AssignStudents(context.Background(), actor, "synthetic-course", []string{"synthetic-student"}),
				"delta":   service.UpdateStudents(context.Background(), actor, "synthetic-course", UpdateMembersRequest{}),
			} {
				appErr, ok := apperror.As(err)
				if !ok || appErr.Status != 409 || appErr.Code != "COURSE_STUDENT_ROSTER_DERIVED" {
					t.Errorf("%s should explain that the roster follows class placement, got %#v", name, err)
				}
			}
		})
	}
	for _, role := range []string{"teacher", "student", "curriculum"} {
		actor := authz.Principal{UserID: "synthetic-actor", Role: role}
		if err := service.AssignStudents(context.Background(), actor, "synthetic-course", nil); err == nil {
			t.Errorf("role %q unexpectedly gained access to the legacy student roster endpoint", role)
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
	expected := []string{"course_teachers", "course_students", "questions", "exams", "course_materials", "assignments", "practice_quizzes", "course_announcements", "course_schedule_plans"}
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

func TestCourseTitleUsesRelatedSubjectAndClass(t *testing.T) {
	course := Course{
		Name:       "legacy manual title",
		Subject:    Subject{Name: "Matematika"},
		ClassGroup: ClassGroup{Name: "XI PPLG 1"},
	}
	response := toCourseResponse(course)
	if want := "Matematika · XI PPLG 1"; response.Name != want {
		t.Fatalf("Course response name = %q, want %q", response.Name, want)
	}
	if got := canonicalCourseTitle(" Matematika ", " XI PPLG 1 "); got != "Matematika · XI PPLG 1" {
		t.Fatalf("canonical title = %q", got)
	}
}

func TestClassGroupLabelComesFromStructuredAttributes(t *testing.T) {
	for _, test := range []struct {
		grade  int
		code   string
		number int
		want   string
	}{
		{10, "DKV", 1, "X DKV 1"},
		{12, "PPLG", 2, "XII PPLG 2"},
		{1, "MPLB", 4, "I MPLB 4"},
	} {
		got, err := FormatClassGroupName(test.grade, test.code, test.number)
		if err != nil || got != test.want {
			t.Errorf("FormatClassGroupName(%d, %q, %d) = %q, %v; want %q", test.grade, test.code, test.number, got, err, test.want)
		}
	}
	for _, test := range []struct {
		grade  int
		code   string
		number int
	}{{0, "DKV", 1}, {13, "DKV", 1}, {10, "", 1}, {10, "DKV", 0}} {
		if _, err := FormatClassGroupName(test.grade, test.code, test.number); err == nil {
			t.Errorf("FormatClassGroupName(%d, %q, %d) should reject invalid attributes", test.grade, test.code, test.number)
		}
	}
}

func TestClassGroupResponseUsesCanonicalLabelWhenStructureExists(t *testing.T) {
	majorID, classNumber := "synthetic-major", 2
	response := toClassGroupResponse(ClassGroup{
		ID: "stable-class-id", Name: "free form old name", GradeLevel: 12,
		MajorID: &majorID, Major: ClassMajor{ID: majorID, Code: "PPLG", Name: "Program"}, ClassNumber: &classNumber,
	})
	if response.ID != "stable-class-id" || response.Name != "XII PPLG 2" || response.MajorCode != "PPLG" {
		t.Fatalf("structured response = %#v", response)
	}
}
