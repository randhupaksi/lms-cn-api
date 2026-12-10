package governance

import (
	"strings"
	"testing"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestAssignedCourseScopeIsParameterized(t *testing.T) {
	db, err := gorm.Open(mysql.New(mysql.Config{SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	query := scopeToAssignedCourse(db.Table("courses c"), "c.id", "synthetic-curriculum-id").Find(&[]struct{ ID string }{})
	if query.Error != nil {
		t.Fatal(query.Error)
	}
	statement := query.Statement.SQL.String()
	if !strings.Contains(statement, "EXISTS (SELECT 1 FROM course_teachers ct WHERE ct.course_id=c.id AND ct.teacher_id=?)") {
		t.Fatalf("course membership scope missing from generated SQL: %s", statement)
	}
	if len(query.Statement.Vars) != 1 || query.Statement.Vars[0] != "synthetic-curriculum-id" {
		t.Fatalf("identity must remain a bound query argument: %#v", query.Statement.Vars)
	}
}

func TestCurriculumQualityOmitsFindingsWithoutCourseScope(t *testing.T) {
	for _, key := range []string{"courses_without_teachers", "courses_without_students", "exams_without_questions", "exams_without_participants"} {
		if !qualityGroupHasCourseScope(key) {
			t.Errorf("course-scoped quality category %q was omitted", key)
		}
	}
	for _, key := range []string{"students_without_courses", "teachers_without_courses"} {
		if qualityGroupHasCourseScope(key) {
			t.Errorf("quality category %q has no safe course scope", key)
		}
	}
}
