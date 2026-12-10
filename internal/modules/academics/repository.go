package academics

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/pagination"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrNotFound = errors.New("academic resource not found")
var ErrHasDependencies = errors.New("academic resource has dependencies")
var ErrCourseNotFound = errors.New("course not found")
var ErrRosterConflict = errors.New("course roster changed")
var ErrLastTeacher = errors.New("course must have at least one teacher")
var ErrStudentHistory = errors.New("student has course history")
var ErrActiveExamParticipant = errors.New("student is assigned to an active exam")
var ErrInvalidMemberChange = errors.New("invalid course member change")
var ErrCourseStudentNotEnrolled = errors.New("student is not enrolled in course")
var ErrInvalidHomeroomTeacher = errors.New("homeroom teacher must be an active teacher")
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
		var assignedStudents int64
		if err := tx.Model(&users.User{}).Where("class_group_id = ?", id).Count(&assignedStudents).Error; err != nil {
			return err
		}
		var homeroomAssignment int64
		if current.HomeroomTeacherID != nil {
			homeroomAssignment = 1
		}
		if hasDependencies(courses, assignedStudents, homeroomAssignment) {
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
	return result, query.Preload("AcademicYear").Order("grade_level ASC, name ASC").Find(&result).Error
}

type classGroupOverviewData struct {
	ClassGroup      ClassGroup
	HomeroomTeacher *users.User
	Students        []users.User
	Courses         []Course
	CourseTeachers  map[string][]users.User
	CourseStudents  map[string][]users.User
}

type courseMemberRow struct {
	CourseID   string
	ID         string
	Identifier string
	FullName   string
	Role       users.Role
	Status     users.Status
}

func (r *Repository) FindClassGroupOverview(ctx context.Context, classGroupID string) (classGroupOverviewData, error) {
	var result classGroupOverviewData
	query := r.db.WithContext(ctx)
	if err := query.Preload("AcademicYear").First(&result.ClassGroup, "id = ?", classGroupID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return classGroupOverviewData{}, ErrNotFound
	} else if err != nil {
		return classGroupOverviewData{}, err
	}

	if result.ClassGroup.HomeroomTeacherID != nil {
		var teacher users.User
		if err := query.Select("id, identifier, full_name, role, status").First(&teacher, "id = ?", *result.ClassGroup.HomeroomTeacherID).Error; err != nil {
			return classGroupOverviewData{}, err
		}
		result.HomeroomTeacher = &teacher
	}

	if err := query.Where("class_group_id = ? AND role = ?", classGroupID, users.RoleStudent).
		Order("full_name ASC, id ASC").Find(&result.Students).Error; err != nil {
		return classGroupOverviewData{}, err
	}
	if err := query.Preload("AcademicYear").Preload("ClassGroup").Preload("Subject").
		Where("class_group_id = ?", classGroupID).Order("name ASC, id ASC").Find(&result.Courses).Error; err != nil {
		return classGroupOverviewData{}, err
	}

	result.CourseTeachers = make(map[string][]users.User, len(result.Courses))
	result.CourseStudents = make(map[string][]users.User, len(result.Courses))
	courseIDs := make([]string, 0, len(result.Courses))
	for _, course := range result.Courses {
		courseIDs = append(courseIDs, course.ID)
		result.CourseTeachers[course.ID] = []users.User{}
		result.CourseStudents[course.ID] = []users.User{}
	}
	if len(courseIDs) == 0 {
		return result, nil
	}

	teachers, err := loadCourseMembers(query, "course_teachers", "teacher_id", courseIDs)
	if err != nil {
		return classGroupOverviewData{}, err
	}
	students, err := loadCourseMembers(query, "course_students", "student_id", courseIDs)
	if err != nil {
		return classGroupOverviewData{}, err
	}
	for _, member := range teachers {
		result.CourseTeachers[member.CourseID] = append(result.CourseTeachers[member.CourseID], member.User)
	}
	for _, member := range students {
		result.CourseStudents[member.CourseID] = append(result.CourseStudents[member.CourseID], member.User)
	}
	return result, nil
}

type courseMember struct {
	CourseID string
	User     users.User
}

func loadCourseMembers(db *gorm.DB, membershipTable, userColumn string, courseIDs []string) ([]courseMember, error) {
	switch membershipTable {
	case "course_teachers":
		if userColumn != "teacher_id" {
			return nil, errors.New("unsupported course membership column")
		}
	case "course_students":
		if userColumn != "student_id" {
			return nil, errors.New("unsupported course membership column")
		}
	default:
		return nil, errors.New("unsupported course membership table")
	}
	var rows []courseMemberRow
	selectSQL := "membership.course_id AS course_id, u.id AS id, u.identifier AS identifier, u.full_name AS full_name, u.role AS role, u.status AS status"
	if err := db.Table("users u").Select(selectSQL).
		Joins("JOIN "+membershipTable+" membership ON membership."+userColumn+" = u.id").
		Where("membership.course_id IN ?", courseIDs).Order("u.full_name ASC, u.id ASC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]courseMember, 0, len(rows))
	for _, row := range rows {
		result = append(result, courseMember{
			CourseID: row.CourseID,
			User: users.User{
				ID: row.ID, Identifier: row.Identifier, FullName: row.FullName,
				Role: row.Role, Status: row.Status,
			},
		})
	}
	return result, nil
}

type teacherHomeroomData struct {
	Classes  []ClassGroup
	Students map[string][]users.User
}

func (r *Repository) FindTeacherHomeroom(ctx context.Context, teacherID string) (teacherHomeroomData, error) {
	var activeTeacherCount int64
	if err := r.db.WithContext(ctx).Model(&users.User{}).
		Where("id = ? AND role = ? AND status = ?", teacherID, users.RoleTeacher, users.StatusActive).
		Count(&activeTeacherCount).Error; err != nil {
		return teacherHomeroomData{}, err
	}
	if activeTeacherCount != 1 {
		return teacherHomeroomData{}, ErrInvalidHomeroomTeacher
	}

	result := teacherHomeroomData{Students: map[string][]users.User{}}
	if err := r.db.WithContext(ctx).Model(&ClassGroup{}).
		Joins("JOIN users assigned_teacher ON assigned_teacher.id = class_groups.homeroom_teacher_id").
		Where("class_groups.homeroom_teacher_id = ? AND assigned_teacher.role = ? AND assigned_teacher.status = ?", teacherID, users.RoleTeacher, users.StatusActive).
		Preload("AcademicYear").
		Order("grade_level ASC, name ASC, id ASC").Find(&result.Classes).Error; err != nil {
		return teacherHomeroomData{}, err
	}
	classGroupIDs := make([]string, 0, len(result.Classes))
	for _, classGroup := range result.Classes {
		result.Students[classGroup.ID] = []users.User{}
		classGroupIDs = append(classGroupIDs, classGroup.ID)
	}
	if len(classGroupIDs) == 0 {
		return result, nil
	}
	var students []users.User
	if err := r.db.WithContext(ctx).Where("class_group_id IN ? AND role = ?", classGroupIDs, users.RoleStudent).
		Order("full_name ASC, id ASC").Find(&students).Error; err != nil {
		return teacherHomeroomData{}, err
	}
	for _, student := range students {
		if student.ClassGroupID != nil {
			result.Students[*student.ClassGroupID] = append(result.Students[*student.ClassGroupID], student)
		}
	}
	return result, nil
}

func (r *Repository) SetHomeroomTeacher(ctx context.Context, classGroupID, teacherID string) (users.User, bool, error) {
	var teacher users.User
	changed := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var classGroup ClassGroup
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&classGroup, "id = ?", classGroupID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id, identifier, full_name, role, status").
			Where("id = ? AND role = ? AND status = ?", teacherID, users.RoleTeacher, users.StatusActive).
			First(&teacher).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrInvalidHomeroomTeacher
		} else if err != nil {
			return err
		}
		if classGroup.HomeroomTeacherID != nil && *classGroup.HomeroomTeacherID == teacherID {
			return nil
		}
		if err := tx.Model(&classGroup).Update("homeroom_teacher_id", teacherID).Error; err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return users.User{}, false, err
	}
	return teacher, changed, nil
}

func (r *Repository) UnassignHomeroomTeacher(ctx context.Context, classGroupID string) (string, bool, error) {
	previousTeacherID := ""
	changed := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var classGroup ClassGroup
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&classGroup, "id = ?", classGroupID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if classGroup.HomeroomTeacherID == nil {
			return nil
		}
		previousTeacherID = *classGroup.HomeroomTeacherID
		if err := tx.Model(&classGroup).Update("homeroom_teacher_id", nil).Error; err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return "", false, err
	}
	return previousTeacherID, changed, nil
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

func (r *Repository) UpdateTeachers(ctx context.Context, courseID string, expected, add, remove []string) error {
	return r.updateMembers(ctx, "course_teachers", "teacher_id", courseID, expected, add, remove, []users.Role{users.RoleTeacher, users.RoleCurriculum})
}

func (r *Repository) UpdateStudents(ctx context.Context, courseID string, expected, add, remove []string) error {
	return r.updateMembers(ctx, "course_students", "student_id", courseID, expected, add, remove, []users.Role{users.RoleStudent})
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
	return r.changeMembers(ctx, table, userColumn, courseID, userIDs, nil, nil, false, acceptedRoles)
}

func (r *Repository) updateMembers(ctx context.Context, table, userColumn, courseID string, expected, add, remove []string, acceptedRoles []users.Role) error {
	return r.changeMembers(ctx, table, userColumn, courseID, expected, add, remove, true, acceptedRoles)
}

func (r *Repository) changeMembers(ctx context.Context, table, userColumn, courseID string, expected, add, remove []string, compareExpected bool, acceptedRoles []users.Role) error {
	if table != "course_teachers" && table != "course_students" {
		return errors.New("unsupported course membership table")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var course Course
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&course, "id = ?", courseID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrCourseNotFound
			}
			return err
		}

		var current []string
		if err := tx.Table(table).Clauses(clause.Locking{Strength: "UPDATE"}).Where("course_id = ?", courseID).Order(userColumn+" ASC").Pluck(userColumn, &current).Error; err != nil {
			return err
		}
		currentSet := memberIDSet(current)
		if compareExpected && !sameMemberIDs(current, expected) {
			return ErrRosterConflict
		}

		addIDs := add
		removeIDs := remove
		if !compareExpected {
			requestedIDs := expected
			if !validMemberIDs(requestedIDs) {
				return ErrInvalidMemberChange
			}
			requestedSet := memberIDSet(requestedIDs)
			addIDs = difference(requestedIDs, currentSet)
			removeIDs = difference(current, requestedSet)
		}
		if !validMemberIDs(addIDs) || !validMemberIDs(removeIDs) || intersects(addIDs, removeIDs) {
			return ErrInvalidMemberChange
		}
		for _, id := range removeIDs {
			if !currentSet[id] {
				return ErrInvalidMemberChange
			}
		}
		for _, id := range addIDs {
			if currentSet[id] {
				return ErrInvalidMemberChange
			}
		}

		validationIDs := addIDs
		if !compareExpected {
			validationIDs = expected
		}
		if len(validationIDs) > 0 {
			var count int64
			if err := tx.Model(&users.User{}).Where("id IN ? AND role IN ? AND status = ?", validationIDs, acceptedRoles, users.StatusActive).Count(&count).Error; err != nil {
				return err
			}
			if count != int64(len(validationIDs)) {
				return ErrNotFound
			}
		}

		remaining := int64(len(current) - len(removeIDs) + len(addIDs))
		if table == "course_teachers" && remaining < 1 {
			return ErrLastTeacher
		}
		if table == "course_students" {
			for _, studentID := range removeIDs {
				hasHistory, activeExam, err := studentCourseHistory(tx, courseID, studentID)
				if err != nil {
					return err
				}
				if activeExam {
					return ErrActiveExamParticipant
				}
				if hasHistory {
					return ErrStudentHistory
				}
			}
		}

		if len(removeIDs) > 0 {
			if err := tx.Exec("DELETE FROM "+table+" WHERE course_id = ? AND "+userColumn+" IN ?", courseID, removeIDs).Error; err != nil {
				return err
			}
		}
		if len(addIDs) == 0 {
			return nil
		}
		rows := make([]map[string]any, len(addIDs))
		for index, userID := range addIDs {
			rows[index] = map[string]any{"course_id": courseID, userColumn: userID}
		}
		return tx.Table(table).Create(&rows).Error
	})
}

func studentCourseHistory(tx *gorm.DB, courseID, studentID string) (bool, bool, error) {
	var activeParticipants int64
	if err := tx.Table("exam_participants p").Joins("JOIN exams e ON e.id = p.exam_id").Where("e.course_id = ? AND p.student_id = ? AND e.status = ? AND e.ends_at > ?", courseID, studentID, "published", time.Now().UTC()).Count(&activeParticipants).Error; err != nil {
		return false, false, err
	}
	if activeParticipants > 0 {
		return false, true, nil
	}
	queries := []func(*int64) error{
		func(count *int64) error {
			return tx.Table("assignments a").Joins("JOIN assignment_submissions s ON s.assignment_id = a.id").Where("a.course_id = ? AND s.student_id = ?", courseID, studentID).Count(count).Error
		},
		func(count *int64) error {
			return tx.Table("course_materials m").Joins("JOIN material_progress p ON p.material_id = m.id").Where("m.course_id = ? AND p.student_id = ?", courseID, studentID).Count(count).Error
		},
		func(count *int64) error {
			return tx.Table("practice_quiz_attempts").Where("course_id = ? AND student_id = ?", courseID, studentID).Count(count).Error
		},
		func(count *int64) error {
			return tx.Table("attempts a").Joins("JOIN exams e ON e.id = a.exam_id").Where("e.course_id = ? AND a.student_id = ?", courseID, studentID).Count(count).Error
		},
	}
	for _, query := range queries {
		var count int64
		if err := query(&count); err != nil {
			return false, false, err
		}
		if count > 0 {
			return true, false, nil
		}
	}
	return false, false, nil
}

func memberIDSet(ids []string) map[string]bool {
	result := make(map[string]bool, len(ids))
	for _, id := range ids {
		result[id] = true
	}
	return result
}

func validMemberIDs(ids []string) bool {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func sameMemberIDs(left, right []string) bool {
	if !validMemberIDs(left) || !validMemberIDs(right) || len(left) != len(right) {
		return false
	}
	leftCopy, rightCopy := append([]string(nil), left...), append([]string(nil), right...)
	sort.Strings(leftCopy)
	sort.Strings(rightCopy)
	for index := range leftCopy {
		if leftCopy[index] != rightCopy[index] {
			return false
		}
	}
	return true
}

func difference(ids []string, excluded map[string]bool) []string {
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		if !excluded[id] {
			result = append(result, id)
		}
	}
	return result
}

func intersects(left, right []string) bool {
	set := memberIDSet(left)
	for _, id := range right {
		if set[id] {
			return true
		}
	}
	return false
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

// LockCourseStudent coordinates activity writes with roster removal. Activity
// repositories call this inside their write transaction before creating history.
func LockCourseStudent(tx *gorm.DB, courseID, studentID string) error {
	var enrollment CourseStudent
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("course_id = ? AND student_id = ?", courseID, studentID).Take(&enrollment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrCourseStudentNotEnrolled
	}
	return err
}
