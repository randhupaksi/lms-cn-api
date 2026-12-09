package academics

import (
	"context"
	"errors"
	"strings"

	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/pagination"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrNotFound = errors.New("academic resource not found")
var ErrHasDependencies = errors.New("academic resource has dependencies")
var courseDependencyTables = []struct{ table, column string }{
	{"course_teachers", "course_id"}, {"course_students", "course_id"},
	{"questions", "course_id"}, {"exams", "course_id"},
	{"course_materials", "course_id"}, {"assignments", "course_id"},
	{"practice_quizzes", "course_id"}, {"course_announcements", "course_id"},
}

func hasDependencies(counts ...int64) bool {
	for _, count := range counts {
		if count > 0 {
			return true
		}
	}
	return false
}

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) CreateAcademicYear(ctx context.Context, value *AcademicYear) error {
	return r.db.WithContext(ctx).Create(value).Error
}

func (r *Repository) UpdateAcademicYear(ctx context.Context, id string, value AcademicYear) (AcademicYear, error) {
	var current AcademicYear
	err := r.db.WithContext(ctx).First(&current, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AcademicYear{}, ErrNotFound
	}
	if err != nil {
		return AcademicYear{}, err
	}
	err = r.db.WithContext(ctx).Model(&current).Updates(map[string]any{
		"name": value.Name, "starts_on": value.StartsOn, "ends_on": value.EndsOn, "status": value.Status,
	}).Error
	if err != nil {
		return AcademicYear{}, err
	}
	return valueWithID(r.db.WithContext(ctx), id, &current)
}

func (r *Repository) DeleteAcademicYear(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current AcademicYear
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		var classes, courses int64
		if err := tx.Model(&ClassGroup{}).Where("academic_year_id = ?", id).Count(&classes).Error; err != nil {
			return err
		}
		if err := tx.Model(&Course{}).Where("academic_year_id = ?", id).Count(&courses).Error; err != nil {
			return err
		}
		if hasDependencies(classes, courses) {
			return ErrHasDependencies
		}
		return tx.Delete(&current).Error
	})
}

func (r *Repository) ListAcademicYears(ctx context.Context) ([]AcademicYear, error) {
	var result []AcademicYear
	return result, r.db.WithContext(ctx).Order("starts_on DESC").Find(&result).Error
}

func (r *Repository) CreateClassGroup(ctx context.Context, value *ClassGroup) error {
	return r.db.WithContext(ctx).Create(value).Error
}

func (r *Repository) UpdateClassGroup(ctx context.Context, id string, value ClassGroup) (ClassGroup, error) {
	var current ClassGroup
	err := r.db.WithContext(ctx).First(&current, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ClassGroup{}, ErrNotFound
	}
	if err != nil {
		return ClassGroup{}, err
	}
	err = r.db.WithContext(ctx).Model(&current).Updates(map[string]any{"name": value.Name, "grade_level": value.GradeLevel}).Error
	if err != nil {
		return ClassGroup{}, err
	}
	current.Name, current.GradeLevel = value.Name, value.GradeLevel
	return current, nil
}

func (r *Repository) DeleteClassGroup(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current ClassGroup
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		var courses int64
		if err := tx.Model(&Course{}).Where("class_group_id = ?", id).Count(&courses).Error; err != nil {
			return err
		}
		if hasDependencies(courses) {
			return ErrHasDependencies
		}
		return tx.Delete(&current).Error
	})
}

func (r *Repository) ListClassGroups(ctx context.Context, academicYearID string) ([]ClassGroup, error) {
	query := r.db.WithContext(ctx).Model(&ClassGroup{})
	if academicYearID != "" {
		query = query.Where("academic_year_id = ?", academicYearID)
	}
	var result []ClassGroup
	return result, query.Order("grade_level ASC, name ASC").Find(&result).Error
}

func (r *Repository) CreateSubject(ctx context.Context, value *Subject) error {
	return r.db.WithContext(ctx).Create(value).Error
}

func (r *Repository) UpdateSubject(ctx context.Context, id string, value Subject) (Subject, error) {
	var current Subject
	err := r.db.WithContext(ctx).First(&current, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Subject{}, ErrNotFound
	}
	if err != nil {
		return Subject{}, err
	}
	err = r.db.WithContext(ctx).Model(&current).Updates(map[string]any{"code": value.Code, "name": value.Name}).Error
	if err != nil {
		return Subject{}, err
	}
	current.Code, current.Name = value.Code, value.Name
	return current, nil
}

func (r *Repository) DeleteSubject(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current Subject
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		var courses int64
		if err := tx.Model(&Course{}).Where("subject_id = ?", id).Count(&courses).Error; err != nil {
			return err
		}
		if hasDependencies(courses) {
			return ErrHasDependencies
		}
		return tx.Delete(&current).Error
	})
}

func (r *Repository) ListSubjects(ctx context.Context) ([]Subject, error) {
	var result []Subject
	return result, r.db.WithContext(ctx).Order("name ASC").Find(&result).Error
}

func (r *Repository) CreateCourse(ctx context.Context, value *Course) error {
	return r.db.WithContext(ctx).Create(value).Error
}

func (r *Repository) UpdateCourse(ctx context.Context, id string, value Course) (Course, error) {
	var current Course
	err := r.db.WithContext(ctx).First(&current, "courses.id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Course{}, ErrNotFound
	}
	if err != nil {
		return Course{}, err
	}
	if err := r.db.WithContext(ctx).Model(&current).Updates(map[string]any{"name": value.Name, "status": value.Status}).Error; err != nil {
		return Course{}, err
	}
	return r.FindCourse(ctx, id)
}

func (r *Repository) DeleteCourse(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current Course
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		for _, dependency := range courseDependencyTables {
			var count int64
			if err := tx.Table(dependency.table).Where(dependency.column+" = ?", id).Count(&count).Error; err != nil {
				return err
			}
			if hasDependencies(count) {
				return ErrHasDependencies
			}
		}
		return tx.Delete(&current).Error
	})
}

func valueWithID[T any](db *gorm.DB, id string, value *T) (T, error) {
	if err := db.First(value, "id = ?", id).Error; err != nil {
		return *value, err
	}
	return *value, nil
}

func (r *Repository) FindCourse(ctx context.Context, id string) (Course, error) {
	var value Course
	err := r.db.WithContext(ctx).Preload("AcademicYear").Preload("ClassGroup").Preload("Subject").First(&value, "courses.id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Course{}, ErrNotFound
	}
	return value, err
}

func (r *Repository) ListCourses(ctx context.Context, principalRole, userID string, page pagination.Request, searches ...string) ([]Course, int64, error) {
	query := r.db.WithContext(ctx).Model(&Course{})
	switch principalRole {
	case string(users.RoleTeacher), string(users.RoleCurriculum):
		query = query.Joins("JOIN course_teachers ct ON ct.course_id = courses.id AND ct.teacher_id = ?", userID)
	case string(users.RoleStudent):
		query = query.Joins("JOIN course_students cs ON cs.course_id = courses.id AND cs.student_id = ?", userID)
	}
	if len(searches) > 0 && strings.TrimSpace(searches[0]) != "" {
		pattern := "%" + strings.TrimSpace(searches[0]) + "%"
		query = query.Joins("JOIN subjects s ON s.id = courses.subject_id").
			Where("courses.name LIKE ? OR s.name LIKE ? OR s.code LIKE ?", pattern, pattern, pattern)
	}
	var total int64
	if err := query.Session(&gorm.Session{}).
		Select("COUNT(DISTINCT courses.id)").
		Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var result []Course
	err := query.Distinct("courses.*").Preload("AcademicYear").Preload("ClassGroup").Preload("Subject").
		Order("courses.name ASC").Offset(page.Offset()).Limit(page.PerPage).Find(&result).Error
	return result, total, err
}

func (r *Repository) ReplaceTeachers(ctx context.Context, courseID string, userIDs []string) error {
	return r.replaceMembers(ctx, "course_teachers", "teacher_id", courseID, userIDs, []users.Role{users.RoleTeacher, users.RoleCurriculum})
}

func (r *Repository) ReplaceStudents(ctx context.Context, courseID string, userIDs []string) error {
	return r.replaceMembers(ctx, "course_students", "student_id", courseID, userIDs, []users.Role{users.RoleStudent})
}

func (r *Repository) CourseMembers(ctx context.Context, courseID string) ([]users.User, []users.User, error) {
	var teachers []users.User
	if err := r.db.WithContext(ctx).Table("users u").Select("u.*").Joins("JOIN course_teachers ct ON ct.teacher_id = u.id").Where("ct.course_id = ?", courseID).Order("u.full_name ASC").Scan(&teachers).Error; err != nil {
		return nil, nil, err
	}
	var students []users.User
	if err := r.db.WithContext(ctx).Table("users u").Select("u.*").Joins("JOIN course_students cs ON cs.student_id = u.id").Where("cs.course_id = ?", courseID).Order("u.full_name ASC").Scan(&students).Error; err != nil {
		return nil, nil, err
	}
	return teachers, students, nil
}

func (r *Repository) replaceMembers(ctx context.Context, table, userColumn, courseID string, userIDs []string, acceptedRoles []users.Role) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&users.User{}).Where("id IN ? AND role IN ? AND status = ?", userIDs, acceptedRoles, users.StatusActive).Count(&count).Error; err != nil {
			return err
		}
		if count != int64(len(userIDs)) {
			return ErrNotFound
		}
		var membership any
		switch table {
		case "course_teachers":
			membership = &CourseTeacher{}
		case "course_students":
			membership = &CourseStudent{}
		default:
			return errors.New("unsupported course membership table")
		}
		if err := tx.Where("course_id = ?", courseID).Delete(membership).Error; err != nil {
			return err
		}
		rows := make([]map[string]any, len(userIDs))
		for index, userID := range userIDs {
			rows[index] = map[string]any{"course_id": courseID, userColumn: userID}
		}
		return tx.Table(table).Create(&rows).Error
	})
}

func (r *Repository) IsTeacherAssigned(ctx context.Context, courseID, teacherID string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Table("course_teachers").Where("course_id = ? AND teacher_id = ?", courseID, teacherID).Count(&count).Error
	return count > 0, err
}

func (r *Repository) IsStudentEnrolled(ctx context.Context, courseID, studentID string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Table("course_students").Where("course_id = ? AND student_id = ?", courseID, studentID).Count(&count).Error
	return count > 0, err
}
