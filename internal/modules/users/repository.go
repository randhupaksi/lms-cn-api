package users

import (
	"context"
	"errors"
	"lms-cn-api/internal/modules/audit"
	"strings"
	"time"

	"lms-cn-api/pkg/pagination"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrNotFound = errors.New("user not found")
var ErrAcademicRecords = errors.New("user has academic records")
var ErrClassGroupNotFound = errors.New("class group not found")

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Create(ctx context.Context, user *User) error {
	return r.db.WithContext(ctx).Create(user).Error
}

func (r *Repository) CreateAudited(ctx context.Context, user *User, event audit.Record) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if user.ClassGroupID != nil {
			if err := ensureClassGroupExists(tx, *user.ClassGroupID); err != nil {
				return err
			}
		}
		if err := tx.Create(user).Error; err != nil {
			return err
		}
		return audit.NewService(tx).Record(ctx, event)
	})
}

func (r *Repository) ClassGroupExists(ctx context.Context, id string) (bool, error) {
	err := ensureClassGroupExists(r.db.WithContext(ctx), id)
	if errors.Is(err, ErrClassGroupNotFound) {
		return false, nil
	}
	return err == nil, err
}

func ensureClassGroupExists(db *gorm.DB, id string) error {
	var classGroup struct {
		ID string
	}
	err := db.Clauses(clause.Locking{Strength: "UPDATE"}).
		Table("class_groups cg").Select("cg.id").
		Joins("JOIN academic_years ay ON ay.id = cg.academic_year_id").
		Where("cg.id = ? AND ay.status = 'active'", id).Take(&classGroup).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrClassGroupNotFound
	}
	return err
}

func (r *Repository) CreateImported(ctx context.Context, actorID string, records []userImportRecord) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		auditService := audit.NewService(tx)
		for _, record := range records {
			if err := tx.Create(&record.user).Error; err != nil {
				return &userImportCreateError{row: record.row, cause: err}
			}
			if err := auditService.Record(ctx, audit.Record{
				ActorID: actorID, Action: "user.created", EntityType: "user", EntityID: record.user.ID,
				Metadata: map[string]any{"role": record.user.Role, "source": "xlsx_import"},
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *Repository) FindByID(ctx context.Context, id string) (User, error) {
	var user User
	err := r.db.WithContext(ctx).First(&user, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return User{}, ErrNotFound
	}
	return user, err
}

func (r *Repository) FindByIdentifier(ctx context.Context, identifier string) (User, error) {
	var user User
	err := r.db.WithContext(ctx).Where("identifier = ?", normalizeIdentifier(identifier)).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return User{}, ErrNotFound
	}
	return user, err
}

func (r *Repository) List(ctx context.Context, page pagination.Request, search, role string, actorRole Role, scope, classGroupID string) ([]User, int64, error) {
	query := r.db.WithContext(ctx).Model(&User{})
	switch actorRole {
	case RoleSuperadmin:
		if scope == string(UserWorkbookManaged) {
			query = query.Where("role IN ?", []Role{RoleTeacher, RoleStudent})
		}
	case RolePrincipal:
		query = query.Where("role IN ?", []Role{RoleCurriculum, RoleAdmin, RoleTeacher, RoleStudent})
	case RoleAdmin:
		query = query.Where("role IN ?", []Role{RolePrincipal, RoleAdmin, RoleCurriculum, RoleTeacher, RoleStudent})
	default:
		query = query.Where("role IN ?", []Role{RoleTeacher, RoleStudent})
	}
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + search + "%"
		query = query.Where("identifier LIKE ? OR full_name LIKE ?", like, like)
	}
	if role == "teaching_staff" {
		query = query.Where("role IN ?", []Role{RoleTeacher, RoleCurriculum})
	} else if role != "" {
		query = query.Where("role = ?", role)
	}
	if classGroupID != "" {
		query = query.Where("users.class_group_id = ?", classGroupID)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var result []User
	err := query.Order("full_name ASC").Offset(page.Offset()).Limit(page.PerPage).Find(&result).Error
	return result, total, err
}

func (r *Repository) StudentClassGroups(ctx context.Context, studentIDs []string) (map[string][]StudentClassGroup, error) {
	result := make(map[string][]StudentClassGroup, len(studentIDs))
	if len(studentIDs) == 0 {
		return result, nil
	}
	type studentClassGroupRow struct {
		StudentID        string
		ID               string
		Name             string
		GradeLevel       int
		AcademicYearName string
	}
	var rows []studentClassGroupRow
	err := r.db.WithContext(ctx).
		Table("course_students cs").
		Select("DISTINCT cs.student_id, cg.id, cg.name, cg.grade_level, ay.name AS academic_year_name").
		Joins("JOIN courses c ON c.id = cs.course_id").
		Joins("JOIN class_groups cg ON cg.id = c.class_group_id").
		Joins("JOIN academic_years ay ON ay.id = cg.academic_year_id").
		Where("cs.student_id IN ?", studentIDs).
		Order("ay.name DESC, cg.name ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.StudentID] = append(result[row.StudentID], StudentClassGroup{
			ID: row.ID, Name: row.Name, GradeLevel: row.GradeLevel,
			AcademicYearName: row.AcademicYearName,
		})
	}
	return result, nil
}

func (r *Repository) ListForWorkbook(ctx context.Context, actorRole string, scope UserWorkbookScope, search, role string, limit int) ([]UserWorkbookExportRow, error) {
	query := r.db.WithContext(ctx).Table("users").
		Select("users.id, users.identifier, users.full_name, users.role, users.status, users.created_at, users.updated_at, COALESCE(class_groups.name, '') AS class_group_name, COALESCE(academic_years.name, '') AS academic_year_name").
		Joins("LEFT JOIN class_groups ON class_groups.id = users.class_group_id").
		Joins("LEFT JOIN academic_years ON academic_years.id = class_groups.academic_year_id")
	if scope == UserWorkbookManaged {
		roles := []Role{RoleTeacher, RoleStudent}
		if actorRole == string(RoleAdmin) {
			roles = append(roles, RoleAdmin, RoleCurriculum)
		}
		query = query.Where("users.role IN ?", roles)
	}
	if search = strings.TrimSpace(search); search != "" {
		like := "%" + search + "%"
		query = query.Where("users.identifier LIKE ? OR users.full_name LIKE ?", like, like)
	}
	if role != "" {
		query = query.Where("users.role = ?", role)
	}
	var result []UserWorkbookExportRow
	err := query.Order("full_name ASC").Limit(limit).Find(&result).Error
	return result, err
}

func (r *Repository) ExistingIdentifiers(ctx context.Context, identifiers []string) (map[string]struct{}, error) {
	existing := make(map[string]struct{}, len(identifiers))
	if len(identifiers) == 0 {
		return existing, nil
	}
	var rows []User
	err := r.db.WithContext(ctx).Model(&User{}).Select("identifier").Where("LOWER(identifier) IN ?", identifiers).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, user := range rows {
		existing[normalizeIdentifier(user.Identifier)] = struct{}{}
	}
	return existing, nil
}

// Mutate serializes privileged-account changes and revokes sessions atomically.
func (r *Repository) Mutate(ctx context.Context, id string, revoke bool, apply func(*Repository, *User) error, event audit.Record) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var elevated []User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("role = ?", RoleSuperadmin).Order("id").Find(&elevated).Error; err != nil {
			return err
		}
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		local := NewRepository(tx)
		if err := apply(local, &user); err != nil {
			return err
		}
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		if revoke {
			if err := local.RevokeSessions(ctx, id); err != nil {
				return err
			}
		}
		return audit.NewService(tx).Record(ctx, event)
	})
}

// DeleteUnlinked removes only accounts that have no academic or workflow history.
// The user row is locked before checking references so foreign-key inserts cannot
// race past the check. Audit events are committed with the delete and retain the
// target ID; the audit actor is the administrator, never the deleted account.
func (r *Repository) DeleteUnlinked(ctx context.Context, id string, authorize func(User) error, event audit.Record) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}

		if authorize != nil {
			if err := authorize(user); err != nil {
				return err
			}
		}

		local := NewRepository(tx)
		linked, err := local.HasAcademicRecords(ctx, user)
		if err != nil {
			return err
		}
		if linked {
			return ErrAcademicRecords
		}
		if err := audit.NewService(tx).Record(ctx, event); err != nil {
			return err
		}
		return tx.Delete(&user).Error
	})
}

func (r *Repository) HasAcademicRecords(ctx context.Context, user User) (bool, error) {
	var count int64
	args := make([]any, 21)
	for index := range args {
		args[index] = user.ID
	}
	err := r.db.WithContext(ctx).Raw(`SELECT
		(SELECT COUNT(*) FROM course_teachers WHERE teacher_id = ?) +
		(SELECT COUNT(*) FROM class_groups WHERE homeroom_teacher_id = ?) +
		(SELECT COUNT(*) FROM course_students WHERE student_id = ?) +
		(SELECT COUNT(*) FROM questions WHERE author_id = ?) +
		(SELECT COUNT(*) FROM exams WHERE author_id = ?) +
		(SELECT COUNT(*) FROM exam_participants WHERE student_id = ?) +
		(SELECT COUNT(*) FROM attempts WHERE student_id = ?) +
		(SELECT COUNT(*) FROM attempt_events WHERE actor_id = ?) +
		(SELECT COUNT(*) FROM results WHERE student_id = ?) +
		(SELECT COUNT(*) FROM course_materials WHERE author_id = ?) +
		(SELECT COUNT(*) FROM material_progress WHERE student_id = ?) +
		(SELECT COUNT(*) FROM assignments WHERE author_id = ?) +
		(SELECT COUNT(*) FROM assignment_submissions WHERE student_id = ?) +
		(SELECT COUNT(*) FROM assignment_submissions WHERE graded_by = ?) +
		(SELECT COUNT(*) FROM practice_quizzes WHERE author_id = ?) +
		(SELECT COUNT(*) FROM practice_quiz_attempts WHERE student_id = ?) +
		(SELECT COUNT(*) FROM course_announcements WHERE author_id = ?) +
		(SELECT COUNT(*) FROM governance_requests WHERE requester_id = ?) +
		(SELECT COUNT(*) FROM governance_requests WHERE reviewer_id = ?) +
		(SELECT COUNT(*) FROM course_schedule_plans WHERE teacher_id = ?) +
		(SELECT COUNT(*) FROM course_schedule_overrides WHERE substitute_teacher_id = ?) AS total`, args...).Scan(&count).Error
	return count > 0, err
}

func (r *Repository) Sessions(ctx context.Context, id string) ([]SessionResponse, error) {
	rows := []SessionResponse{}
	err := r.db.WithContext(ctx).Table("auth_sessions").Select("id, created_at, last_used_at, expires_at").Where("user_id = ? AND revoked_at IS NULL AND expires_at > ?", id, time.Now().UTC()).Order("last_used_at DESC").Limit(100).Scan(&rows).Error
	return rows, err
}

func (r *Repository) OtherActiveSuperadmins(ctx context.Context, id string) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&User{}).Where("role=? AND status=? AND id<>?", RoleSuperadmin, StatusActive, id).Count(&count).Error
	return count, err
}

func (r *Repository) RevokeSessions(ctx context.Context, userID string) error {
	return r.db.WithContext(ctx).Table("auth_sessions").Where("user_id = ? AND revoked_at IS NULL", userID).
		Update("revoked_at", gorm.Expr("CURRENT_TIMESTAMP(6)")).Error
}

func normalizeIdentifier(value string) string { return strings.ToLower(strings.TrimSpace(value)) }
