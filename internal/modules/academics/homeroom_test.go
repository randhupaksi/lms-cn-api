package academics

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/recordid"

	"github.com/gin-gonic/gin"
)

func TestHomeroomTeacherIDValidation(t *testing.T) {
	if _, err := validateHomeroomTeacherID(" "); err == nil {
		t.Fatal("expected blank teacher ID to be rejected")
	}
	if _, err := validateHomeroomTeacherID("not-a-uuid"); err == nil {
		t.Fatal("expected malformed teacher ID to be rejected")
	}
	got, err := validateHomeroomTeacherID("550E8400-E29B-41D4-A716-446655440000")
	if err != nil {
		t.Fatalf("valid UUID was rejected: %v", err)
	}
	want, err := recordid.FromUUID("550e8400-e29b-41d4-a716-446655440000")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("teacher ID was not normalized: %q", got)
	}
}

func TestHomeroomServiceAuthorizationPrecedesRepositoryAccess(t *testing.T) {
	service := NewService(nil, nil)
	for _, role := range []string{string(users.RoleTeacher), string(users.RoleStudent)} {
		t.Run("cannot manage as "+role, func(t *testing.T) {
			actor := authz.Principal{UserID: "synthetic-actor", Role: role}
			_, err := service.SetHomeroomTeacher(context.Background(), actor, "synthetic-class", "bad-id")
			assertForbidden(t, err)
			if err := service.UnassignHomeroomTeacher(context.Background(), actor, "synthetic-class"); err == nil {
				t.Fatal("expected class assignment mutation to be forbidden")
			}
			_, err = service.ClassGroupOverview(context.Background(), actor, "synthetic-class")
			assertForbidden(t, err)
		})
	}

	_, err := service.SetHomeroomTeacher(context.Background(), authz.Principal{Role: string(users.RoleAdmin)}, "synthetic-class", "bad-id")
	appErr, ok := apperror.As(err)
	if !ok || appErr.Status != http.StatusUnprocessableEntity || appErr.Code != "HOMEROOM_TEACHER_INVALID" {
		t.Fatalf("expected malformed teacher ID to fail validation before repository access, got %#v", err)
	}
}

func TestTeacherHomeroomRejectsNonTeacherAndMissingActor(t *testing.T) {
	service := NewService(nil, nil)
	for _, actor := range []authz.Principal{
		{UserID: "synthetic", Role: string(users.RoleStudent)},
		{UserID: "synthetic", Role: string(users.RoleAdmin)},
		{Role: string(users.RoleTeacher)},
	} {
		_, err := service.TeacherHomeroom(context.Background(), actor)
		assertForbidden(t, err)
	}
}

func TestClassGroupOverviewKeepsAdministrativeAndCourseStudentsSeparate(t *testing.T) {
	classGroup := ClassGroup{ID: "class-a", Name: "X IPA 1", GradeLevel: 10}
	adminStudent := users.User{
		ID: "admin-student", Identifier: "S-001", FullName: "Student Admin", Role: users.RoleStudent,
		Status: users.StatusActive, PasswordHash: "must-not-serialize",
	}
	courseStudent := users.User{
		ID: "course-student", Identifier: "S-002", FullName: "Student Course", Role: users.RoleStudent,
		Status: users.StatusInactive, PasswordHash: "must-not-serialize",
	}
	teacher := users.User{
		ID: "teacher", Identifier: "T-001", FullName: "Teacher Course", Role: users.RoleTeacher,
		Status: users.StatusActive, PasswordHash: "must-not-serialize",
	}
	data := classGroupOverviewData{
		ClassGroup: classGroup,
		Students:   []users.User{adminStudent},
		Courses:    []Course{{ID: "course-a", Name: "Biology", Status: "active"}},
		CourseTeachers: map[string][]users.User{
			"course-a": {teacher},
		},
		CourseStudents: map[string][]users.User{
			"course-a": {courseStudent},
		},
	}

	response := toClassGroupOverviewResponse(data)
	if len(response.Students) != 1 || response.Students[0].ID != "admin-student" {
		t.Fatalf("administrative students were not mapped independently: %#v", response.Students)
	}
	if len(response.Courses) != 1 || len(response.Courses[0].Students) != 1 || response.Courses[0].Students[0].ID != "course-student" {
		t.Fatalf("course roster was not kept separate: %#v", response.Courses)
	}
	if len(response.Courses[0].Teachers) != 1 || response.Courses[0].Teachers[0].ID != "teacher" {
		t.Fatalf("course teacher roster was not mapped: %#v", response.Courses[0].Teachers)
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatalf("could not encode response: %v", err)
	}
	if strings.Contains(string(encoded), "must-not-serialize") || strings.Contains(string(encoded), "password_hash") {
		t.Fatal("academic response exposed a password field")
	}
}

func TestTeacherHomeroomWithoutAssignmentsReturnsEmptyClasses(t *testing.T) {
	response := toTeacherHomeroomResponse(teacherHomeroomData{Classes: []ClassGroup{}, Students: map[string][]users.User{}})
	if response.Classes == nil || len(response.Classes) != 0 {
		t.Fatalf("expected an initialized empty class list, got %#v", response.Classes)
	}
}

func TestHomeroomRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	NewHandler(nil).RegisterRoutes(engine.Group("/api/v1"))

	want := map[string]bool{
		"GET /api/v1/class-groups/:classGroupID/overview":    false,
		"PUT /api/v1/class-groups/:classGroupID/homeroom":    false,
		"DELETE /api/v1/class-groups/:classGroupID/homeroom": false,
		"GET /api/v1/teacher/homeroom":                       false,
	}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, exists := want[key]; exists {
			want[key] = true
		}
	}
	for route, found := range want {
		if !found {
			t.Errorf("missing route %s", route)
		}
	}
}

func assertForbidden(t *testing.T, err error) {
	t.Helper()
	appErr, ok := apperror.As(err)
	if !ok || appErr.Status != http.StatusForbidden {
		t.Fatalf("expected forbidden response, got %#v", err)
	}
}
