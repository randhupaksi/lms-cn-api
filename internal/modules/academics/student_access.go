package academics

import "gorm.io/gorm"

// CurrentStudentCourseAccessSQL returns the canonical predicate for access to a
// currently active Course. courseColumn must be a repository-owned SQL column
// expression, never request input. The predicate has one placeholder for the
// student ID.
func CurrentStudentCourseAccessSQL(courseColumn string) string {
	return `EXISTS (
		SELECT 1
		FROM courses access_course
		JOIN class_groups access_class
		  ON access_class.id = access_course.class_group_id
		 AND access_class.academic_year_id = access_course.academic_year_id
		JOIN academic_years access_year
		  ON access_year.id = access_class.academic_year_id
		JOIN users access_student
		  ON access_student.class_group_id = access_class.id
		WHERE access_course.id = ` + courseColumn + `
		  AND access_course.status = 'active'
		  AND access_year.status = 'active'
		  AND access_student.id = ?
		  AND access_student.role = 'student'
		  AND access_student.status = 'active'
	)`
}

// CurrentStudentCourseRoster returns the active students whose current class
// placement matches this active Course and its academic year.
func CurrentStudentCourseRoster(db *gorm.DB, courseID string) *gorm.DB {
	return db.Table("users u").
		Select("u.*").
		Joins("JOIN class_groups cg ON cg.id = u.class_group_id").
		Joins("JOIN courses c ON c.class_group_id = cg.id AND c.academic_year_id = cg.academic_year_id").
		Joins("JOIN academic_years ay ON ay.id = cg.academic_year_id").
		Where("c.id = ? AND c.status = 'active' AND ay.status = 'active' AND u.role = 'student' AND u.status = 'active'", courseID)
}
