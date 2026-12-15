package academics

import (
	"context"
	"errors"
	"sort"
	"strings"

	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/recordid"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrNotFound = errors.New("academic resource not found")
var ErrHasDependencies = errors.New("academic resource has dependencies")
var ErrClassMajorInactive = errors.New("class major is inactive")
var ErrCourseNotFound = errors.New("course not found")
var ErrAcademicYearInactive = errors.New("academic year is not active")
var ErrCourseClassYearMismatch = errors.New("course class does not belong to the academic year")
var ErrSubjectInactive = errors.New("course subject is inactive")
var ErrRosterConflict = errors.New("course roster changed")
var ErrLastTeacher = errors.New("course must have at least one teacher")
var ErrInvalidMemberChange = errors.New("invalid course member change")
var ErrCourseStudentNotEnrolled = errors.New("student is not enrolled in course")
var ErrStudentRosterDerived = errors.New("course student roster is derived from class placement")
var ErrInvalidHomeroomTeacher = errors.New("homeroom teacher must be an active teacher")
var courseDependencyTables = []struct{ table, column string }{
	{"course_teachers", "course_id"}, {"course_students", "course_id"},
	{"questions", "course_id"}, {"exams", "course_id"},
	{"course_materials", "course_id"}, {"assignments", "course_id"},
	{"practice_quizzes", "course_id"}, {"course_announcements", "course_id"},
	{"course_schedule_plans", "course_id"},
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

func (r *Repository) FindAcademicYear(ctx context.Context, id string) (AcademicYear, error) {
	var result AcademicYear
	err := r.db.WithContext(ctx).First(&result, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AcademicYear{}, ErrNotFound
	}
	return result, err
}

func (r *Repository) FindClassMajor(ctx context.Context, id string) (ClassMajor, error) {
	var result ClassMajor
	ids, err := recordid.LookupValues(id)
	if err != nil {
		return ClassMajor{}, ErrNotFound
	}
	err = r.db.WithContext(ctx).Where("id IN ? AND is_active = ?", ids, true).First(&result).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ClassMajor{}, ErrNotFound
	}
	return result, err
}

func (r *Repository) FindClassMajorRecord(ctx context.Context, id string) (ClassMajor, error) {
	var result ClassMajor
	ids, err := recordid.LookupValues(id)
	if err != nil {
		return ClassMajor{}, ErrNotFound
	}
	err = r.db.WithContext(ctx).First(&result, "id IN ?", ids).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ClassMajor{}, ErrNotFound
	}
	return result, err
}

func (r *Repository) ListClassMajors(ctx context.Context) ([]ClassMajor, error) {
	var result []ClassMajor
	return result, r.db.WithContext(ctx).Order("is_active DESC, code ASC").Find(&result).Error
}

func (r *Repository) CreateClassMajor(ctx context.Context, value *ClassMajor) error {
	return r.db.WithContext(ctx).Create(value).Error
}

func (r *Repository) UpdateClassMajor(ctx context.Context, id string, value ClassMajor, updateIsActive bool) (ClassMajor, error) {
	var current ClassMajor
	ids, err := recordid.LookupValues(id)
	if err != nil {
		return ClassMajor{}, ErrNotFound
	}
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id IN ?", ids).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		codeChanged := current.Code != value.Code
		updates := map[string]any{"code": value.Code, "name": value.Name}
		if updateIsActive {
			updates["is_active"] = value.IsActive
		}
		if err := tx.Model(&current).Updates(updates).Error; err != nil {
			return err
		}

		current.Code, current.Name = value.Code, value.Name
		if updateIsActive {
			current.IsActive = value.IsActive
		}
		if codeChanged {
			var classGroups []ClassGroup
			if err := tx.Where("major_id = ? AND class_number IS NOT NULL", current.ID).Find(&classGroups).Error; err != nil {
				return err
			}
			for _, classGroup := range classGroups {
				if classGroup.ClassNumber == nil {
					continue
				}
				name, err := FormatClassGroupName(classGroup.GradeLevel, current.Code, *classGroup.ClassNumber)
				if err != nil {
					return err
				}
				if err := tx.Model(&ClassGroup{}).Where("id = ?", classGroup.ID).Update("name", name).Error; err != nil {
					return err
				}
				if err := tx.Exec(
					"UPDATE courses c JOIN subjects s ON s.id = c.subject_id SET c.name = CONCAT(s.name, ' · ', ?) WHERE c.class_group_id = ?",
					name, classGroup.ID,
				).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	return current, err
}

func (r *Repository) DeleteClassMajor(ctx context.Context, id string) error {
	ids, err := recordid.LookupValues(id)
	if err != nil {
		return ErrNotFound
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current ClassMajor
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id IN ?", ids).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		var classGroups int64
		if err := tx.Model(&ClassGroup{}).Where("major_id = ?", current.ID).Count(&classGroups).Error; err != nil {
			return err
		}
		if classGroups > 0 {
			return ErrHasDependencies
		}
		return tx.Delete(&current).Error
	})
}

func (r *Repository) ClassGroupMajorID(ctx context.Context, classGroupID string) (string, error) {
	var classGroup ClassGroup
	err := r.db.WithContext(ctx).Select("id", "major_id").First(&classGroup, "id = ?", classGroupID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if classGroup.MajorID == nil {
		return "", nil
	}
	return *classGroup.MajorID, nil
}

func (r *Repository) ClassGroupFormOptions(ctx context.Context, academicYearID string) ([]ClassMajor, []int, error) {
	var majors []ClassMajor
	if err := r.db.WithContext(ctx).Where("is_active = ?", true).Order("code ASC").Find(&majors).Error; err != nil {
		return nil, nil, err
	}
	classNumbers := make([]int, 0)
	if academicYearID != "" {
		if err := r.db.WithContext(ctx).Model(&ClassGroup{}).
			Where("academic_year_id = ? AND class_number IS NOT NULL", academicYearID).
			Distinct().Order("class_number ASC").Pluck("class_number", &classNumbers).Error; err != nil {
			return nil, nil, err
		}
	}
	return majors, classNumbers, nil
}

func (r *Repository) CreateClassGroup(ctx context.Context, value *ClassGroup) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var major ClassMajor
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND is_active = ?", value.MajorID, true).First(&major).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrClassMajorInactive
		} else if err != nil {
			return err
		}
		return tx.Create(value).Error
	})
}

func (r *Repository) UpdateClassGroup(ctx context.Context, id string, value ClassGroup) (ClassGroup, error) {
	var current ClassGroup
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var major ClassMajor
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&major, "id = ?", value.MajorID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrClassMajorInactive
		} else if err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("AcademicYear").First(&current, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if (current.MajorID == nil || value.MajorID == nil || *current.MajorID != *value.MajorID) && !major.IsActive {
			return ErrClassMajorInactive
		}
		if err := tx.Model(&current).Updates(map[string]any{
			"name": value.Name, "grade_level": value.GradeLevel,
			"major_id": value.MajorID, "class_number": value.ClassNumber,
		}).Error; err != nil {
			return err
		}
		current.Name, current.GradeLevel = value.Name, value.GradeLevel
		current.MajorID, current.ClassNumber, current.Major = value.MajorID, value.ClassNumber, major
		return tx.Exec("UPDATE courses c JOIN subjects s ON s.id = c.subject_id SET c.name = CONCAT(s.name, ' · ', ?) WHERE c.class_group_id = ?", current.Name, id).Error
	})
	return current, err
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
	return result, query.Preload("AcademicYear").Preload("Major").Order("grade_level ASC, major_id ASC, class_number ASC, name ASC").Find(&result).Error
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
	if err := query.Preload("AcademicYear").Preload("Major").First(&result.ClassGroup, "id = ?", classGroupID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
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
	students, err := loadCurrentCourseRoster(query, courseIDs)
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

func loadCurrentCourseRoster(db *gorm.DB, courseIDs []string) ([]courseMember, error) {
	var rows []courseMemberRow
	err := db.Table("users u").
		Select("c.id AS course_id, u.id AS id, u.identifier AS identifier, u.full_name AS full_name, u.role AS role, u.status AS status").
		Joins("JOIN class_groups cg ON cg.id = u.class_group_id").
		Joins("JOIN courses c ON c.class_group_id = cg.id AND c.academic_year_id = cg.academic_year_id").
		Joins("JOIN academic_years ay ON ay.id = cg.academic_year_id").
		Where("c.id IN ? AND c.status = 'active' AND ay.status = 'active' AND u.role = ? AND u.status = ?", courseIDs, users.RoleStudent, users.StatusActive).
		Order("u.full_name ASC, u.id ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make([]courseMember, 0, len(rows))
	for _, row := range rows {
		result = append(result, courseMember{CourseID: row.CourseID, User: users.User{
			ID: row.ID, Identifier: row.Identifier, FullName: row.FullName, Role: row.Role, Status: row.Status,
		}})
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
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := tx.Model(&current).Updates(map[string]any{"code": value.Code, "name": value.Name, "is_active": value.IsActive}).Error; err != nil {
			return err
		}
		current.Code, current.Name, current.IsActive = value.Code, value.Name, value.IsActive
		return tx.Exec("UPDATE courses c JOIN class_groups cg ON cg.id = c.class_group_id SET c.name = CONCAT(?, ' · ', cg.name) WHERE c.subject_id = ?", current.Name, id).Error
	})
	return current, err
}

func (r *Repository) FindSubject(ctx context.Context, id string) (Subject, error) {
	var value Subject
	err := r.db.WithContext(ctx).First(&value, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Subject{}, ErrNotFound
	}
	return value, err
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
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var classGroup ClassGroup
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&classGroup, "id = ?", value.ClassGroupID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if value.AcademicYearID != "" && classGroup.AcademicYearID != value.AcademicYearID {
			return ErrCourseClassYearMismatch
		}
		var year AcademicYear
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&year, "id = ?", classGroup.AcademicYearID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if year.Status != "active" {
			return ErrAcademicYearInactive
		}
		var subject Subject
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&subject, "id = ?", value.SubjectID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if !subject.IsActive {
			return ErrSubjectInactive
		}
		value.AcademicYearID = classGroup.AcademicYearID
		value.Name = canonicalCourseTitle(subject.Name, classGroup.Name)
		return tx.Create(value).Error
	})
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
	if err := r.db.WithContext(ctx).Model(&current).Update("status", value.Status).Error; err != nil {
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

func (r *Repository) ListCourses(ctx context.Context, principalRole, userID string, page pagination.Request, filter CourseListFilter) ([]Course, int64, error) {
	query := r.db.WithContext(ctx).Model(&Course{})
	switch principalRole {
	case string(users.RoleTeacher), string(users.RoleCurriculum):
		query = query.Joins("JOIN course_teachers ct ON ct.course_id = courses.id AND ct.teacher_id = ?", userID)
	case string(users.RoleStudent):
		query = query.Where(CurrentStudentCourseAccessSQL("courses.id"), userID)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		pattern := "%" + search + "%"
		query = query.Joins("JOIN subjects s ON s.id = courses.subject_id").
			Where("courses.name LIKE ? OR s.name LIKE ? OR s.code LIKE ?", pattern, pattern, pattern)
	}
	if filter.AcademicYearID != "" {
		query = query.Where("courses.academic_year_id = ?", filter.AcademicYearID)
	}
	if filter.ClassGroupID != "" {
		query = query.Where("courses.class_group_id = ?", filter.ClassGroupID)
	}
	if filter.Status == "active" || filter.Status == "archived" {
		query = query.Where("courses.status = ?", filter.Status)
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
	return ErrStudentRosterDerived
}

func (r *Repository) UpdateTeachers(ctx context.Context, courseID string, expected, add, remove []string) error {
	return r.updateMembers(ctx, "course_teachers", "teacher_id", courseID, expected, add, remove, []users.Role{users.RoleTeacher, users.RoleCurriculum})
}

func (r *Repository) UpdateStudents(ctx context.Context, courseID string, expected, add, remove []string) error {
	return ErrStudentRosterDerived
}

func (r *Repository) CourseMembers(ctx context.Context, courseID string) ([]users.User, []users.User, error) {
	var teachers []users.User
	if err := r.db.WithContext(ctx).Table("users u").Select("u.*").Joins("JOIN course_teachers ct ON ct.teacher_id = u.id").Where("ct.course_id = ?", courseID).Order("u.full_name ASC").Scan(&teachers).Error; err != nil {
		return nil, nil, err
	}
	var students []users.User
	if err := CurrentStudentCourseRoster(r.db.WithContext(ctx), courseID).Order("u.full_name ASC, u.id ASC").Scan(&students).Error; err != nil {
		return nil, nil, err
	}
	return teachers, students, nil
}

type CourseRosterMismatch struct {
	User   users.User
	Reason string
}

func (r *Repository) CourseRosterTransition(ctx context.Context, courseID string) ([]users.User, []CourseRosterMismatch, error) {
	newlyEligible := make([]users.User, 0)
	err := CurrentStudentCourseRoster(r.db.WithContext(ctx), courseID).
		Where("NOT EXISTS (SELECT 1 FROM course_students legacy WHERE legacy.course_id = c.id AND legacy.student_id = u.id)").
		Order("u.full_name ASC, u.id ASC").Find(&newlyEligible).Error
	if err != nil {
		return nil, nil, err
	}
	type legacyRow struct {
		ID           string
		Identifier   string
		FullName     string
		Role         users.Role
		Status       users.Status
		ClassGroupID *string
		Reason       string
	}
	var rows []legacyRow
	err = r.db.WithContext(ctx).Table("course_students legacy").
		Select(`u.id, u.identifier, u.full_name, u.role, u.status, u.class_group_id,
			CASE
				WHEN c.status <> 'active' THEN 'course_inactive'
				WHEN ay.status <> 'active' THEN 'academic_year_inactive'
				WHEN u.status <> 'active' THEN 'account_inactive'
				WHEN u.role <> 'student' THEN 'role_changed'
				WHEN u.class_group_id IS NULL THEN 'no_class_placement'
				WHEN u.class_group_id <> c.class_group_id THEN 'different_class'
				WHEN cg.academic_year_id <> c.academic_year_id THEN 'class_year_mismatch'
				ELSE 'not_currently_eligible'
			END AS reason`).
		Joins("JOIN users u ON u.id = legacy.student_id").
		Joins("JOIN courses c ON c.id = legacy.course_id").
		Joins("JOIN class_groups cg ON cg.id = c.class_group_id").
		Joins("JOIN academic_years ay ON ay.id = c.academic_year_id").
		Where("legacy.course_id = ? AND (c.status <> 'active' OR ay.status <> 'active' OR u.role <> 'student' OR u.status <> 'active' OR u.class_group_id IS NULL OR u.class_group_id <> c.class_group_id OR cg.academic_year_id <> c.academic_year_id)", courseID).
		Order("u.full_name ASC, u.id ASC").Scan(&rows).Error
	if err != nil {
		return nil, nil, err
	}
	legacyOnly := make([]CourseRosterMismatch, 0, len(rows))
	for _, row := range rows {
		legacyOnly = append(legacyOnly, CourseRosterMismatch{
			User:   users.User{ID: row.ID, Identifier: row.Identifier, FullName: row.FullName, Role: row.Role, Status: row.Status, ClassGroupID: row.ClassGroupID},
			Reason: row.Reason,
		})
	}
	return newlyEligible, legacyOnly, nil
}

func (r *Repository) replaceMembers(ctx context.Context, table, userColumn, courseID string, userIDs []string, acceptedRoles []users.Role) error {
	return r.changeMembers(ctx, table, userColumn, courseID, userIDs, nil, nil, false, acceptedRoles)
}

func (r *Repository) updateMembers(ctx context.Context, table, userColumn, courseID string, expected, add, remove []string, acceptedRoles []users.Role) error {
	return r.changeMembers(ctx, table, userColumn, courseID, expected, add, remove, true, acceptedRoles)
}

func (r *Repository) changeMembers(ctx context.Context, table, userColumn, courseID string, expected, add, remove []string, compareExpected bool, acceptedRoles []users.Role) error {
	if table != "course_teachers" {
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
		if len(removeIDs) > 0 {
			if err := tx.Table("course_schedule_plans").Where("course_id = ? AND teacher_id IN ? AND is_active = ?", courseID, removeIDs, true).Update("is_active", false).Error; err != nil {
				return err
			}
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
	err := r.db.WithContext(ctx).Table("courses").Where("id = ? AND "+CurrentStudentCourseAccessSQL("courses.id"), courseID, studentID).Count(&count).Error
	return count > 0, err
}

// LockCourseStudent rechecks derived Course access while locking the matching
// student and academic rows. A concurrent class move or account deactivation
// therefore serializes with an activity write without mutating legacy roster rows.
func LockCourseStudent(tx *gorm.DB, courseID, studentID string) error {
	var student struct{ ID string }
	err := tx.Table("courses c").Select("u.id").
		Joins("JOIN class_groups cg ON cg.id = c.class_group_id AND cg.academic_year_id = c.academic_year_id").
		Joins("JOIN academic_years ay ON ay.id = cg.academic_year_id").
		Joins("JOIN users u ON u.class_group_id = cg.id").
		Where("c.id = ? AND c.status = 'active' AND ay.status = 'active' AND u.id = ? AND u.role = 'student' AND u.status = 'active'", courseID, studentID).
		Clauses(clause.Locking{Strength: "UPDATE"}).Take(&student).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrCourseStudentNotEnrolled
	}
	return err
}
