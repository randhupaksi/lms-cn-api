package academics

import (
	"strings"
	"testing"
)

func TestCurrentStudentCourseAccessUsesActiveClassPlacement(t *testing.T) {
	predicate := CurrentStudentCourseAccessSQL("a.course_id")
	for _, part := range []string{
		"a.course_id", "access_course.status = 'active'", "access_year.status = 'active'",
		"access_student.class_group_id = access_class.id", "access_student.role = 'student'",
		"access_student.status = 'active'", "access_student.id = ?",
	} {
		if !strings.Contains(predicate, part) {
			t.Errorf("access predicate is missing %q", part)
		}
	}
	if strings.Contains(predicate, "course_students") {
		t.Fatal("legacy Course membership must not grant current access")
	}
}
