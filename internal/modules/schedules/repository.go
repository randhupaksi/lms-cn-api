package schedules

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"lms-cn-api/pkg/recordid"
)

var (
	ErrNotFound       = errors.New("schedule record not found")
	ErrInvalidContext = errors.New("schedule context is invalid")
	ErrConflict       = errors.New("schedule time conflicts with another class or teacher")
	ErrDuplicate      = errors.New("schedule record already exists")
	ErrHistoricalEdit = errors.New("historical schedules must be changed with a future effective date")
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

type planRow struct {
	ID                string         `gorm:"column:id"`
	CourseID          string         `gorm:"column:course_id"`
	TeacherID         string         `gorm:"column:teacher_id"`
	EffectiveFrom     string         `gorm:"column:effective_from"`
	EffectiveUntil    sql.NullString `gorm:"column:effective_until"`
	IsActive          bool           `gorm:"column:is_active"`
	CreatedAt         time.Time      `gorm:"column:created_at"`
	UpdatedAt         time.Time      `gorm:"column:updated_at"`
	CourseName        string         `gorm:"column:course_name"`
	CourseStatus      string         `gorm:"column:course_status"`
	AcademicYearID    string         `gorm:"column:academic_year_id"`
	AcademicYear      string         `gorm:"column:academic_year_name"`
	ClassGroupID      string         `gorm:"column:class_group_id"`
	ClassGroup        string         `gorm:"column:class_group_name"`
	SubjectID         string         `gorm:"column:subject_id"`
	SubjectCode       string         `gorm:"column:subject_code"`
	SubjectName       string         `gorm:"column:subject_name"`
	TeacherName       string         `gorm:"column:teacher_name"`
	TeacherIdentifier string         `gorm:"column:teacher_identifier"`
}

type slotRow struct {
	ID       string `gorm:"column:id"`
	PlanID   string `gorm:"column:plan_id"`
	Weekday  int    `gorm:"column:weekday"`
	StartsAt string `gorm:"column:starts_at"`
	EndsAt   string `gorm:"column:ends_at"`
}

func (r *Repository) ListCourseOptions(ctx context.Context) ([]ScheduleCourseOption, error) {
	var rows []struct {
		CourseID        string    `gorm:"column:course_id"`
		CourseName      string    `gorm:"column:course_name"`
		CourseStatus    string    `gorm:"column:course_status"`
		YearID          string    `gorm:"column:year_id"`
		YearName        string    `gorm:"column:year_name"`
		YearStarts      time.Time `gorm:"column:year_starts"`
		YearEnds        time.Time `gorm:"column:year_ends"`
		YearStatus      string    `gorm:"column:year_status"`
		ClassGroupID    string    `gorm:"column:class_group_id"`
		ClassGroupName  string    `gorm:"column:class_group_name"`
		GradeLevel      int       `gorm:"column:grade_level"`
		SubjectID       string    `gorm:"column:subject_id"`
		SubjectCode     string    `gorm:"column:subject_code"`
		SubjectName     string    `gorm:"column:subject_name"`
		SubjectIsActive bool      `gorm:"column:subject_is_active"`
	}
	query := `SELECT c.id AS course_id, c.name AS course_name, c.status AS course_status,
                     ay.id AS year_id, ay.name AS year_name, ay.starts_on AS year_starts, ay.ends_on AS year_ends, ay.status AS year_status,
                     cg.id AS class_group_id, cg.name AS class_group_name, cg.grade_level,
                     s.id AS subject_id, s.code AS subject_code, s.name AS subject_name, s.is_active AS subject_is_active
              FROM courses c JOIN academic_years ay ON ay.id = c.academic_year_id
              JOIN class_groups cg ON cg.id = c.class_group_id AND cg.academic_year_id = c.academic_year_id
              JOIN subjects s ON s.id = c.subject_id
              WHERE c.status = 'active' AND ay.status = 'active' AND s.is_active = 1
              ORDER BY ay.starts_on DESC, cg.name, s.name, c.name`
	if err := r.db.WithContext(ctx).Raw(query).Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]ScheduleCourseOption, 0, len(rows))
	for _, row := range rows {
		result = append(result, ScheduleCourseOption{
			ID: row.CourseID, Name: row.CourseName, Status: row.CourseStatus,
			AcademicYear: ScheduleAcademicYearOption{ID: row.YearID, Name: row.YearName, StartsOn: row.YearStarts, EndsOn: row.YearEnds, Status: row.YearStatus},
			ClassGroup:   ScheduleClassGroupOption{ID: row.ClassGroupID, AcademicYearID: row.YearID, AcademicYearName: row.YearName, Name: row.ClassGroupName, GradeLevel: row.GradeLevel},
			Subject:      ScheduleSubjectOption{ID: row.SubjectID, Code: row.SubjectCode, Name: row.SubjectName, IsActive: row.SubjectIsActive},
		})
	}
	return result, nil
}

const planListQuery = `
SELECT p.id, p.course_id, p.teacher_id, DATE_FORMAT(p.effective_from, '%Y-%m-%d') AS effective_from,
       DATE_FORMAT(p.effective_until, '%Y-%m-%d') AS effective_until, p.is_active, p.created_at, p.updated_at,
       c.name AS course_name, c.status AS course_status, ay.id AS academic_year_id, ay.name AS academic_year_name,
       cg.id AS class_group_id, cg.name AS class_group_name, s.id AS subject_id, s.code AS subject_code,
       s.name AS subject_name, u.full_name AS teacher_name, u.identifier AS teacher_identifier
FROM course_schedule_plans p
JOIN courses c ON c.id = p.course_id
JOIN academic_years ay ON ay.id = c.academic_year_id
JOIN class_groups cg ON cg.id = c.class_group_id
JOIN subjects s ON s.id = c.subject_id
JOIN users u ON u.id = p.teacher_id`

func (r *Repository) ListPlans(ctx context.Context) ([]PlanResponse, error) {
	var rows []planRow
	if err := r.db.WithContext(ctx).Raw(planListQuery + " ORDER BY ay.starts_on DESC, cg.name, s.name, u.full_name, p.effective_from DESC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []PlanResponse{}, nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	var slots []slotRow
	if err := r.db.WithContext(ctx).Raw("SELECT id, plan_id, weekday, TIME_FORMAT(starts_at, '%H:%i') AS starts_at, TIME_FORMAT(ends_at, '%H:%i') AS ends_at FROM course_schedule_slots WHERE plan_id IN ? ORDER BY weekday, starts_at", ids).Scan(&slots).Error; err != nil {
		return nil, err
	}
	byPlan := make(map[string][]SlotResponse, len(rows))
	for _, slot := range slots {
		byPlan[slot.PlanID] = append(byPlan[slot.PlanID], SlotResponse{ID: slot.ID, Weekday: slot.Weekday, StartsAt: slot.StartsAt, EndsAt: slot.EndsAt})
	}
	result := make([]PlanResponse, 0, len(rows))
	for _, row := range rows {
		var end *string
		if row.EffectiveUntil.Valid {
			value := row.EffectiveUntil.String
			end = &value
		}
		result = append(result, PlanResponse{
			ID:            row.ID,
			Course:        ScheduleCourseSummary{ID: row.CourseID, Name: row.CourseName, Status: row.CourseStatus, AcademicYearID: row.AcademicYearID, AcademicYearName: row.AcademicYear, ClassGroupID: row.ClassGroupID, ClassGroupName: row.ClassGroup, SubjectID: row.SubjectID, SubjectCode: row.SubjectCode, SubjectName: row.SubjectName},
			Teacher:       ScheduleTeacherSummary{ID: row.TeacherID, Identifier: row.TeacherIdentifier, FullName: row.TeacherName},
			EffectiveFrom: row.EffectiveFrom, EffectiveUntil: end, IsActive: row.IsActive, Slots: byPlan[row.ID], CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	return result, nil
}

func (r *Repository) ListCourseTeachers(ctx context.Context, courseID string) ([]ScheduleTeacherSummary, error) {
	var valid int64
	if err := r.db.WithContext(ctx).Table("courses c").
		Joins("JOIN academic_years ay ON ay.id = c.academic_year_id").
		Joins("JOIN subjects s ON s.id = c.subject_id").
		Where("c.id = ? AND c.status = 'active' AND ay.status = 'active' AND s.is_active = 1", courseID).
		Count(&valid).Error; err != nil {
		return nil, err
	}
	if valid == 0 {
		return nil, ErrInvalidContext
	}
	var rows []ScheduleTeacherSummary
	err := r.db.WithContext(ctx).Table("course_teachers ct").
		Select("u.id, u.identifier, u.full_name").
		Joins("JOIN users u ON u.id = ct.teacher_id").
		Where("ct.course_id = ? AND u.role = 'teacher' AND u.status = 'active'", courseID).
		Order("u.full_name ASC, u.id ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []ScheduleTeacherSummary{}
	}
	return rows, nil
}

type planDraft struct {
	ID             string
	CourseID       string
	TeacherID      string
	EffectiveFrom  time.Time
	EffectiveUntil *time.Time
	Slots          []SlotInput
	ActorID        string
}

type courseContext struct {
	ID             string
	AcademicYearID string
	ClassGroupID   string
	SubjectID      string
	Status         string
	YearStatus     string
	SubjectActive  bool
	YearStarts     time.Time
	YearEnds       time.Time
}

func (r *Repository) SavePlan(ctx context.Context, draft planDraft, replaceID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if replaceID != "" {
			var current SchedulePlan
			if err := tx.First(&current, "id = ?", replaceID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if current.CourseID != draft.CourseID || current.TeacherID != draft.TeacherID {
				return ErrInvalidContext
			}
			if err := lockSchedulingResources(tx, draft.TeacherID, draft.CourseID); err != nil {
				return err
			}
			var previous SchedulePlan
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&previous, "id = ?", replaceID).Error; errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if previous.CourseID != draft.CourseID || previous.TeacherID != draft.TeacherID {
				return ErrInvalidContext
			}
			var membership int64
			if err := tx.Table("course_teachers").Where("course_id = ? AND teacher_id = ?", draft.CourseID, draft.TeacherID).Count(&membership).Error; err != nil {
				return err
			}
			if membership == 0 {
				return ErrInvalidContext
			}
			if err := r.validatePlanContext(tx, draft); err != nil {
				return err
			}
			if err := r.checkPlanConflicts(tx, draft, replaceID); err != nil {
				return err
			}
			today := dateOnly(time.Now().In(jakartaLocation()))
			if draft.EffectiveFrom.Before(today) {
				return ErrHistoricalEdit
			}
			if !previous.EffectiveFrom.After(today) && !draft.EffectiveFrom.After(today) {
				return ErrHistoricalEdit
			}
			if draft.EffectiveFrom.After(previous.EffectiveFrom) && (previous.EffectiveUntil == nil || !previous.EffectiveUntil.Before(draft.EffectiveFrom)) {
				lastOldDay := draft.EffectiveFrom.AddDate(0, 0, -1)
				if err := tx.Model(&previous).Updates(map[string]any{"effective_until": dateSQLValue(lastOldDay), "is_active": previous.IsActive}).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Model(&previous).Update("is_active", false).Error; err != nil {
					return err
				}
			}
		} else {
			if err := lockSchedulingResources(tx, draft.TeacherID, draft.CourseID); err != nil {
				return err
			}
			var membership int64
			if err := tx.Table("course_teachers").Where("course_id = ? AND teacher_id = ?", draft.CourseID, draft.TeacherID).Count(&membership).Error; err != nil {
				return err
			}
			if membership == 0 {
				return ErrInvalidContext
			}
			if err := r.validatePlanContext(tx, draft); err != nil {
				return err
			}
			if err := r.checkPlanConflicts(tx, draft, ""); err != nil {
				return err
			}
		}
		var effectiveUntil any
		if draft.EffectiveUntil != nil {
			effectiveUntil = dateSQLValue(*draft.EffectiveUntil)
		}
		var createdBy any
		if draft.ActorID != "" {
			createdBy = draft.ActorID
		}
		plan := SchedulePlan{ID: draft.ID}
		if err := tx.Table("course_schedule_plans").Create(map[string]any{
			"id": draft.ID, "course_id": draft.CourseID, "teacher_id": draft.TeacherID,
			"effective_from": dateSQLValue(draft.EffectiveFrom), "effective_until": effectiveUntil,
			"is_active": true, "created_by": createdBy,
		}).Error; err != nil {
			return err
		}
		slots := make([]ScheduleSlot, len(draft.Slots))
		for i, slot := range draft.Slots {
			slots[i] = ScheduleSlot{ID: newID(), PlanID: plan.ID, Weekday: slot.Weekday, StartsAt: slot.StartsAt + ":00", EndsAt: slot.EndsAt + ":00"}
		}
		return tx.Create(&slots).Error
	})
}

func (r *Repository) validatePlanContext(tx *gorm.DB, draft planDraft) error {
	var teacherCount int64
	if err := tx.Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND role = 'teacher' AND status = 'active'", draft.TeacherID).Count(&teacherCount).Error; err != nil {
		return err
	}
	if teacherCount != 1 {
		return ErrInvalidContext
	}
	var value courseContext
	query := `SELECT c.id, c.academic_year_id, c.class_group_id, c.subject_id, c.status,
                     ay.status AS year_status, s.is_active AS subject_active, ay.starts_on AS year_starts, ay.ends_on AS year_ends
              FROM courses c JOIN academic_years ay ON ay.id = c.academic_year_id JOIN class_groups cg ON cg.id = c.class_group_id AND cg.academic_year_id = c.academic_year_id
              JOIN subjects s ON s.id = c.subject_id WHERE c.id = ? FOR UPDATE`
	if err := tx.Raw(query, draft.CourseID).Scan(&value).Error; err != nil {
		return err
	}
	if value.ID == "" || value.Status != "active" || value.YearStatus != "active" || !value.SubjectActive {
		return ErrInvalidContext
	}
	if err := tx.Table("class_groups").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND academic_year_id = ?", value.ClassGroupID, value.AcademicYearID).Count(&teacherCount).Error; err != nil {
		return err
	}
	if teacherCount != 1 {
		return ErrInvalidContext
	}
	from := dateOnly(draft.EffectiveFrom)
	if from.Before(dateOnly(value.YearStarts)) || from.After(dateOnly(value.YearEnds)) {
		return ErrInvalidContext
	}
	if draft.EffectiveUntil != nil && (dateOnly(*draft.EffectiveUntil).Before(from) || dateOnly(*draft.EffectiveUntil).After(dateOnly(value.YearEnds))) {
		return ErrInvalidContext
	}
	return nil
}

func lockSchedulingResources(tx *gorm.DB, teacherID, courseID string) error {
	return lockScheduleResources(tx, []string{teacherID}, courseID)
}

func lockScheduleResources(tx *gorm.DB, teacherIDs []string, courseID string) error {
	var course string
	if err := tx.Raw("SELECT id FROM courses WHERE id = ? FOR UPDATE", courseID).Scan(&course).Error; err != nil {
		return err
	}
	if course == "" {
		return ErrNotFound
	}
	var classID string
	if err := tx.Raw("SELECT class_group_id FROM courses WHERE id = ?", courseID).Scan(&classID).Error; err != nil {
		return err
	}
	var locked string
	if err := tx.Raw("SELECT id FROM class_groups WHERE id = ? FOR UPDATE", classID).Scan(&locked).Error; err != nil {
		return err
	}
	if locked == "" {
		return ErrInvalidContext
	}
	teacherIDs = append([]string(nil), teacherIDs...)
	sort.Strings(teacherIDs)
	for _, teacherID := range teacherIDs {
		var teacher string
		if err := tx.Raw("SELECT id FROM users WHERE id = ? FOR UPDATE", teacherID).Scan(&teacher).Error; err != nil {
			return err
		}
		if teacher == "" {
			return ErrInvalidContext
		}
	}
	return nil
}

type conflictRule struct {
	PlanID       string     `gorm:"column:plan_id"`
	Weekday      int        `gorm:"column:weekday"`
	StartsAt     string     `gorm:"column:starts_at"`
	EndsAt       string     `gorm:"column:ends_at"`
	From         time.Time  `gorm:"column:effective_from"`
	Until        *time.Time `gorm:"column:effective_until"`
	TeacherID    string     `gorm:"column:teacher_id"`
	ClassGroupID string     `gorm:"column:class_group_id"`
}

func (r *Repository) checkPlanConflicts(tx *gorm.DB, draft planDraft, excludePlanID string) error {
	var candidate struct {
		ClassGroupID   string `gorm:"column:class_group_id"`
		AcademicYearID string `gorm:"column:academic_year_id"`
	}
	if err := tx.Raw("SELECT class_group_id, academic_year_id FROM courses WHERE id = ?", draft.CourseID).Scan(&candidate).Error; err != nil {
		return err
	}
	query := `SELECT p.id AS plan_id, s.weekday, TIME_FORMAT(s.starts_at, '%H:%i') AS starts_at,
                     TIME_FORMAT(s.ends_at, '%H:%i') AS ends_at, p.effective_from, p.effective_until,
                     p.teacher_id, c.class_group_id
              FROM course_schedule_plans p JOIN course_schedule_slots s ON s.plan_id = p.id
              JOIN courses c ON c.id = p.course_id JOIN academic_years ay ON ay.id = c.academic_year_id
              JOIN subjects subject ON subject.id = c.subject_id
              JOIN users active_teacher ON active_teacher.id = p.teacher_id AND active_teacher.role = 'teacher' AND active_teacher.status = 'active'
              WHERE p.is_active = 1 AND c.status = 'active' AND ay.status = 'active'
                AND (p.effective_until IS NULL OR p.effective_until >= ?)
                AND p.effective_from <= ? AND (? = '' OR p.id <> ?) AND c.academic_year_id = ?`
	until := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	if draft.EffectiveUntil != nil {
		until = dateOnly(*draft.EffectiveUntil)
	}
	var existing []conflictRule
	if err := tx.Raw(query, dateSQLValue(draft.EffectiveFrom), dateSQLValue(until), excludePlanID, excludePlanID, candidate.AcademicYearID).Scan(&existing).Error; err != nil {
		return err
	}
	for _, slot := range draft.Slots {
		for _, current := range existing {
			if current.Weekday != slot.Weekday || (current.TeacherID != draft.TeacherID && current.ClassGroupID != candidate.ClassGroupID) {
				continue
			}
			if !rangesOverlapOnWeekday(draft.EffectiveFrom, draft.EffectiveUntil, current.From, current.Until, slot.Weekday) {
				continue
			}
			if timesOverlap(slot.StartsAt, slot.EndsAt, current.StartsAt, current.EndsAt) {
				return ErrConflict
			}
		}
	}
	return nil
}

func (r *Repository) SetPlanActive(ctx context.Context, id string, active bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var plan SchedulePlan
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&plan, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if !active {
			return tx.Model(&plan).Update("is_active", false).Error
		}
		today := dateOnly(time.Now().In(jakartaLocation()))
		if dateOnly(plan.EffectiveFrom).Before(today) || (plan.EffectiveUntil != nil && dateOnly(*plan.EffectiveUntil).Before(today)) {
			return ErrHistoricalEdit
		}
		if err := lockSchedulingResources(tx, plan.TeacherID, plan.CourseID); err != nil {
			return err
		}
		var memberCount int64
		if err := tx.Table("course_teachers").Where("course_id = ? AND teacher_id = ?", plan.CourseID, plan.TeacherID).Count(&memberCount).Error; err != nil {
			return err
		}
		if memberCount == 0 {
			return ErrInvalidContext
		}
		var slots []slotRow
		if err := tx.Raw("SELECT id, plan_id, weekday, TIME_FORMAT(starts_at, '%H:%i') starts_at, TIME_FORMAT(ends_at, '%H:%i') ends_at FROM course_schedule_slots WHERE plan_id = ?", plan.ID).Scan(&slots).Error; err != nil {
			return err
		}
		input := make([]SlotInput, len(slots))
		for i, slot := range slots {
			input[i] = SlotInput{Weekday: slot.Weekday, StartsAt: slot.StartsAt, EndsAt: slot.EndsAt}
		}
		draft := planDraft{ID: newID(), CourseID: plan.CourseID, TeacherID: plan.TeacherID, EffectiveFrom: plan.EffectiveFrom, EffectiveUntil: plan.EffectiveUntil, Slots: input}
		if err := r.checkPlanConflicts(tx, draft, plan.ID); err != nil {
			return err
		}
		return tx.Model(&plan).Update("is_active", true).Error
	})
}

func (r *Repository) ListHolidays(ctx context.Context) ([]HolidayResponse, error) {
	var rows []struct {
		ID       string
		Name     string
		StartsOn string
		EndsOn   string
		IsActive bool
	}
	err := r.db.WithContext(ctx).Raw("SELECT id, name, DATE_FORMAT(starts_on, '%Y-%m-%d') starts_on, DATE_FORMAT(ends_on, '%Y-%m-%d') ends_on, is_active FROM school_holidays ORDER BY starts_on DESC, name").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make([]HolidayResponse, 0, len(rows))
	for _, row := range rows {
		result = append(result, HolidayResponse{ID: row.ID, Name: row.Name, StartsOn: row.StartsOn, EndsOn: row.EndsOn, IsActive: row.IsActive})
	}
	return result, nil
}

func (r *Repository) CreateHoliday(ctx context.Context, value SchoolHoliday) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockSchoolCalendar(tx); err != nil {
			return err
		}
		var overlap int64
		if err := tx.Table("school_holidays").Clauses(clause.Locking{Strength: "UPDATE"}).Where("is_active = 1 AND starts_on <= ? AND ends_on >= ?", dateSQLValue(value.EndsOn), dateSQLValue(value.StartsOn)).Count(&overlap).Error; err != nil {
			return err
		}
		if overlap > 0 {
			return ErrDuplicate
		}
		return tx.Table("school_holidays").Create(map[string]any{
			"id": value.ID, "name": value.Name, "starts_on": dateSQLValue(value.StartsOn),
			"ends_on": dateSQLValue(value.EndsOn), "is_active": value.IsActive, "created_by": value.CreatedBy,
		}).Error
	})
}

func (r *Repository) SetHolidayActive(ctx context.Context, id string, active bool) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockSchoolCalendar(tx); err != nil {
			return err
		}
		var holiday SchoolHoliday
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&holiday, "id = ?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if active {
			var overlap int64
			if err := tx.Table("school_holidays").Where("id <> ? AND is_active = 1 AND starts_on <= ? AND ends_on >= ?", id, dateSQLValue(holiday.EndsOn), dateSQLValue(holiday.StartsOn)).Count(&overlap).Error; err != nil {
				return err
			}
			if overlap > 0 {
				return ErrDuplicate
			}
		}
		return tx.Model(&holiday).Update("is_active", active).Error
	})
}

// Locking the academic-year rows gives one-off overrides and holiday changes
// a shared serialization point even when no holiday row exists yet. That
// keeps empty-table checks safe under concurrent requests.
func lockSchoolCalendar(tx *gorm.DB) error {
	var years []struct {
		ID string `gorm:"column:id"`
	}
	return tx.Raw("SELECT id FROM academic_years ORDER BY id FOR UPDATE").Scan(&years).Error
}

func (r *Repository) ListOverrides(ctx context.Context) ([]OverrideResponse, error) {
	rows, err := r.overrideRows(ctx, "", "")
	if err != nil {
		return nil, err
	}
	result := make([]OverrideResponse, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.response())
	}
	return result, nil
}

type overrideRow struct {
	ScheduleOverride
	OriginalStartsAt        string         `gorm:"column:original_starts_at"`
	OriginalEndsAt          string         `gorm:"column:original_ends_at"`
	CourseID                string         `gorm:"column:course_id"`
	CourseName              string         `gorm:"column:course_name"`
	CourseStatus            string         `gorm:"column:course_status"`
	AcademicYearID          string         `gorm:"column:academic_year_id"`
	AcademicYearName        string         `gorm:"column:academic_year_name"`
	ClassGroupID            string         `gorm:"column:class_group_id"`
	ClassGroupName          string         `gorm:"column:class_group_name"`
	SubjectID               string         `gorm:"column:subject_id"`
	SubjectCode             string         `gorm:"column:subject_code"`
	SubjectName             string         `gorm:"column:subject_name"`
	TeacherName             string         `gorm:"column:teacher_name"`
	TeacherIdentifier       string         `gorm:"column:teacher_identifier"`
	SubstituteName          sql.NullString `gorm:"column:substitute_name"`
	SubstituteIdentifier    sql.NullString `gorm:"column:substitute_identifier"`
	TeacherID               string         `gorm:"column:teacher_id"`
	ReplacementDateString   sql.NullString `gorm:"column:replacement_date_string"`
	ReplacementStartsString sql.NullString `gorm:"column:replacement_starts_string"`
	ReplacementEndsString   sql.NullString `gorm:"column:replacement_ends_string"`
	PlanActive              bool           `gorm:"column:plan_active"`
	PlanEffectiveFrom       time.Time      `gorm:"column:plan_effective_from"`
	PlanEffectiveUntil      *time.Time     `gorm:"column:plan_effective_until"`
	YearStarts              time.Time      `gorm:"column:year_starts"`
	YearEnds                time.Time      `gorm:"column:year_ends"`
	YearActive              bool           `gorm:"column:year_active"`
}

func (r *Repository) overrideRows(ctx context.Context, id, teacherID string) ([]overrideRow, error) {
	query := `SELECT o.*, p.teacher_id AS teacher_id, TIME_FORMAT(sl.starts_at, '%H:%i') AS original_starts_at,
          TIME_FORMAT(sl.ends_at, '%H:%i') AS original_ends_at, c.id AS course_id, c.name AS course_name,
          c.status AS course_status, ay.id AS academic_year_id, ay.name AS academic_year_name,
          cg.id AS class_group_id, cg.name AS class_group_name, s.id AS subject_id, s.code AS subject_code,
          s.name AS subject_name, t.full_name AS teacher_name, t.identifier AS teacher_identifier,
          st.full_name AS substitute_name, st.identifier AS substitute_identifier,
          DATE_FORMAT(o.replacement_date, '%Y-%m-%d') AS replacement_date_string,
          TIME_FORMAT(o.replacement_starts_at, '%H:%i') AS replacement_starts_string,
          TIME_FORMAT(o.replacement_ends_at, '%H:%i') AS replacement_ends_string,
          p.is_active AS plan_active, p.effective_from AS plan_effective_from, p.effective_until AS plan_effective_until,
          ay.starts_on AS year_starts, ay.ends_on AS year_ends, (ay.status = 'active') AS year_active
          FROM course_schedule_overrides o JOIN course_schedule_slots sl ON sl.id = o.slot_id
          JOIN course_schedule_plans p ON p.id = sl.plan_id JOIN courses c ON c.id = p.course_id
          JOIN academic_years ay ON ay.id = c.academic_year_id JOIN class_groups cg ON cg.id = c.class_group_id
          JOIN subjects s ON s.id = c.subject_id JOIN users t ON t.id = p.teacher_id
          LEFT JOIN users st ON st.id = o.substitute_teacher_id WHERE (? = '' OR o.id = ?)
          AND (? = '' OR p.teacher_id = ? OR o.substitute_teacher_id = ?)
          ORDER BY o.original_date DESC, o.created_at DESC`
	var rows []overrideRow
	err := r.db.WithContext(ctx).Raw(query, id, id, teacherID, teacherID, teacherID).Scan(&rows).Error
	return rows, err
}

func (row overrideRow) response() OverrideResponse {
	value := row.ScheduleOverride
	date := value.OriginalDate.Format("2006-01-02")
	response := OverrideResponse{ID: value.ID, SlotID: value.SlotID,
		Course:       ScheduleCourseSummary{ID: row.CourseID, Name: row.CourseName, Status: row.CourseStatus, AcademicYearID: row.AcademicYearID, AcademicYearName: row.AcademicYearName, ClassGroupID: row.ClassGroupID, ClassGroupName: row.ClassGroupName, SubjectID: row.SubjectID, SubjectCode: row.SubjectCode, SubjectName: row.SubjectName},
		Teacher:      ScheduleTeacherSummary{ID: row.TeacherID, Identifier: row.TeacherIdentifier, FullName: row.TeacherName},
		OriginalDate: date, OriginalStartsAt: row.OriginalStartsAt, OriginalEndsAt: row.OriginalEndsAt, OverrideType: value.OverrideType, Reason: value.Reason, Status: value.Status, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
	if value.ReplacementDate != nil {
		text := row.ReplacementDateString.String
		if text == "" {
			text = value.ReplacementDate.Format("2006-01-02")
		}
		response.ReplacementDate = &text
	}
	if value.ReplacementStartsAt != nil {
		text := row.ReplacementStartsString.String
		response.ReplacementStartsAt = &text
	}
	if value.ReplacementEndsAt != nil {
		text := row.ReplacementEndsString.String
		response.ReplacementEndsAt = &text
	}
	if value.SubstituteTeacherID != nil && row.SubstituteName.Valid {
		response.SubstituteTeacher = &ScheduleTeacherSummary{ID: *value.SubstituteTeacherID, FullName: row.SubstituteName.String, Identifier: row.SubstituteIdentifier.String}
	}
	return response
}

type scheduleSlotContext struct {
	ID           string     `gorm:"column:id"`
	CourseID     string     `gorm:"column:course_id"`
	TeacherID    string     `gorm:"column:teacher_id"`
	ClassGroupID string     `gorm:"column:class_group_id"`
	YearID       string     `gorm:"column:academic_year_id"`
	PlanID       string     `gorm:"column:plan_id"`
	Weekday      int        `gorm:"column:weekday"`
	StartsAt     string     `gorm:"column:starts_at"`
	EndsAt       string     `gorm:"column:ends_at"`
	From         time.Time  `gorm:"column:effective_from"`
	Until        *time.Time `gorm:"column:effective_until"`
	PlanActive   bool       `gorm:"column:plan_active"`
}

func (r *Repository) SaveOverride(ctx context.Context, value ScheduleOverride, actorID string) (ScheduleOverride, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var slot scheduleSlotContext
		query := `SELECT sl.id, p.id plan_id, p.course_id, p.teacher_id, c.class_group_id, c.academic_year_id, sl.weekday,
                         TIME_FORMAT(sl.starts_at, '%H:%i') starts_at, TIME_FORMAT(sl.ends_at, '%H:%i') ends_at,
                         p.effective_from, p.effective_until, p.is_active plan_active
                  FROM course_schedule_slots sl JOIN course_schedule_plans p ON p.id=sl.plan_id JOIN courses c ON c.id=p.course_id
                  WHERE sl.id=?`
		if err := tx.Raw(query, value.SlotID).Scan(&slot).Error; err != nil {
			return err
		}
		if slot.ID == "" {
			return ErrInvalidContext
		}
		teacherIDs := []string{slot.TeacherID}
		if value.OverrideType == "substitute" && value.SubstituteTeacherID != nil {
			teacherIDs = append(teacherIDs, *value.SubstituteTeacherID)
		}
		if err := lockScheduleResources(tx, teacherIDs, slot.CourseID); err != nil {
			return err
		}
		if err := lockSchoolCalendar(tx); err != nil {
			return err
		}
		var lockedSlot scheduleSlotContext
		if err := tx.Raw(query+" FOR UPDATE", value.SlotID).Scan(&lockedSlot).Error; err != nil {
			return err
		}
		slot = lockedSlot
		if slot.ID == "" || !slot.PlanActive || !dateWithin(value.OriginalDate, slot.From, slot.Until) || isoWeekday(value.OriginalDate) != slot.Weekday {
			return ErrInvalidContext
		}
		var context struct {
			CourseStatus string    `gorm:"column:course_status"`
			YearStatus   string    `gorm:"column:year_status"`
			YearStart    time.Time `gorm:"column:year_start"`
			YearEnd      time.Time `gorm:"column:year_end"`
			TeacherRole  string    `gorm:"column:teacher_role"`
			TeacherState string    `gorm:"column:teacher_status"`
		}
		if err := tx.Raw(`SELECT c.status AS course_status, ay.status AS year_status,
	                         u.role AS teacher_role, u.status AS teacher_status,
                         ay.starts_on AS year_start, ay.ends_on AS year_end
                  FROM courses c JOIN academic_years ay ON ay.id=c.academic_year_id JOIN subjects s ON s.id=c.subject_id
                  JOIN users u ON u.id=?
				  WHERE c.id=? FOR UPDATE`, slot.TeacherID, slot.CourseID).Scan(&context).Error; err != nil {
			return err
		}
		if context.TeacherRole != "teacher" || context.TeacherState != "active" || context.CourseStatus != "active" || context.YearStatus != "active" ||
			dateOnly(value.OriginalDate).Before(dateOnly(context.YearStart)) || dateOnly(value.OriginalDate).After(dateOnly(context.YearEnd)) {
			return ErrInvalidContext
		}
		var membership int64
		if err := tx.Table("course_teachers").Where("course_id = ? AND teacher_id = ?", slot.CourseID, slot.TeacherID).Count(&membership).Error; err != nil {
			return err
		}
		if membership == 0 {
			return ErrInvalidContext
		}
		if value.OverrideType == "substitute" && value.SubstituteTeacherID != nil {
			var active int64
			if err := tx.Table("users").Where("id=? AND role='teacher' AND status='active'", *value.SubstituteTeacherID).Count(&active).Error; err != nil {
				return err
			}
			if active != 1 {
				return ErrInvalidContext
			}
		}
		var holiday int64
		if err := tx.Table("school_holidays").Clauses(clause.Locking{Strength: "UPDATE"}).Where("is_active=1 AND starts_on <= ? AND ends_on >= ?", dateSQLValue(value.OriginalDate), dateSQLValue(value.OriginalDate)).Count(&holiday).Error; err != nil {
			return err
		}
		if holiday > 0 {
			return ErrInvalidContext
		}
		if value.OverrideType == "rescheduled" && value.ReplacementDate != nil {
			var yearBounds struct {
				Starts time.Time `gorm:"column:starts_on"`
				Ends   time.Time `gorm:"column:ends_on"`
			}
			if err := tx.Table("academic_years").Select("starts_on, ends_on").Where("id=?", slot.YearID).Scan(&yearBounds).Error; err != nil {
				return err
			}
			if dateOnly(*value.ReplacementDate).Before(dateOnly(yearBounds.Starts)) || dateOnly(*value.ReplacementDate).After(dateOnly(yearBounds.Ends)) {
				return ErrInvalidContext
			}
			var replacementHoliday int64
			if err := tx.Table("school_holidays").Clauses(clause.Locking{Strength: "UPDATE"}).Where("is_active=1 AND starts_on <= ? AND ends_on >= ?", dateSQLValue(*value.ReplacementDate), dateSQLValue(*value.ReplacementDate)).Count(&replacementHoliday).Error; err != nil {
				return err
			}
			if replacementHoliday > 0 {
				return ErrInvalidContext
			}
			if err := ensureOverrideNoConflict(tx, slot, value, slot.TeacherID); err != nil {
				return err
			}
		}
		if value.OverrideType == "substitute" {
			if err := ensureOverrideNoConflict(tx, slot, value, *value.SubstituteTeacherID); err != nil {
				return err
			}
		}
		var previous ScheduleOverride
		lookupErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("slot_id=? AND original_date=?", value.SlotID, dateSQLValue(value.OriginalDate)).First(&previous).Error
		if lookupErr == nil && previous.Status == "active" {
			return ErrDuplicate
		}
		if lookupErr != nil && !errors.Is(lookupErr, gorm.ErrRecordNotFound) {
			return lookupErr
		}
		value.ID = newID()
		if lookupErr == nil {
			value.ID = previous.ID
			value.CreatedBy = previous.CreatedBy
			value.CreatedAt = previous.CreatedAt
			value.UpdatedAt = time.Now().UTC()
			value.UpdatedBy = &actorID
			value.Status = "active"
			if err := insertOverrideEvent(tx, value.ID, actorID, "updated", &previous, &value); err != nil {
				return err
			}
			var replacementDate any
			if value.ReplacementDate != nil {
				replacementDate = dateSQLValue(*value.ReplacementDate)
			}
			return tx.Model(&previous).Updates(map[string]any{"override_type": value.OverrideType, "replacement_date": replacementDate, "replacement_starts_at": value.ReplacementStartsAt, "replacement_ends_at": value.ReplacementEndsAt, "substitute_teacher_id": value.SubstituteTeacherID, "reason": value.Reason, "status": "active", "updated_by": actorID, "updated_at": value.UpdatedAt}).Error
		}
		value.CreatedBy = &actorID
		value.UpdatedBy = &actorID
		value.CreatedAt = time.Now().UTC()
		value.UpdatedAt = value.CreatedAt
		value.Status = "active"
		var replacementDate any
		if value.ReplacementDate != nil {
			replacementDate = dateSQLValue(*value.ReplacementDate)
		}
		if err := tx.Table("course_schedule_overrides").Create(map[string]any{
			"id": value.ID, "slot_id": value.SlotID, "original_date": dateSQLValue(value.OriginalDate),
			"override_type": value.OverrideType, "replacement_date": replacementDate,
			"replacement_starts_at": value.ReplacementStartsAt, "replacement_ends_at": value.ReplacementEndsAt,
			"substitute_teacher_id": value.SubstituteTeacherID, "reason": value.Reason, "status": value.Status,
			"created_by": value.CreatedBy, "updated_by": value.UpdatedBy,
			"created_at": value.CreatedAt, "updated_at": value.UpdatedAt,
		}).Error; err != nil {
			return err
		}
		return insertOverrideEvent(tx, value.ID, actorID, "created", nil, &value)
	})
	return value, err
}

func insertOverrideEvent(tx *gorm.DB, overrideID, actorID, action string, before, after any) error {
	var beforeJSON *string
	if before != nil {
		encoded, err := json.Marshal(before)
		if err != nil {
			return err
		}
		text := string(encoded)
		beforeJSON = &text
	}
	afterBytes, err := json.Marshal(after)
	if err != nil {
		return err
	}
	return tx.Create(&ScheduleOverrideEvent{ID: newID(), OverrideID: overrideID, ActorID: &actorID, Action: action, BeforeState: beforeJSON, AfterState: string(afterBytes)}).Error
}

func (r *Repository) SetOverrideStatus(ctx context.Context, id, actorID, status string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var observed ScheduleOverride
		if err := tx.First(&observed, "id=?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		var slot struct {
			CourseID  string `gorm:"column:course_id"`
			TeacherID string `gorm:"column:teacher_id"`
		}
		if err := tx.Table("course_schedule_slots sl").Select("p.course_id, p.teacher_id").Joins("JOIN course_schedule_plans p ON p.id=sl.plan_id").Where("sl.id=?", observed.SlotID).Scan(&slot).Error; err != nil {
			return err
		}
		if err := lockSchedulingResources(tx, slot.TeacherID, slot.CourseID); err != nil {
			return err
		}
		var previous ScheduleOverride
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&previous, "id=?", id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if previous.Status == status {
			return nil
		}
		updated := previous
		updated.Status = status
		updated.UpdatedBy = &actorID
		action := "updated"
		if status == "cancelled" {
			action = "cancelled"
		}
		if err := insertOverrideEvent(tx, id, actorID, action, &previous, &updated); err != nil {
			return err
		}
		return tx.Model(&previous).Updates(map[string]any{"status": status, "updated_by": actorID}).Error
	})
}

func (r *Repository) OverrideHistory(ctx context.Context, id string) ([]OverrideEventResponse, error) {
	var events []struct {
		ID          string
		Action      string
		BeforeState sql.NullString
		AfterState  string
		ActorName   sql.NullString
		CreatedAt   time.Time
	}
	query := `SELECT e.id, e.action, e.before_state, e.after_state, u.full_name AS actor_name, e.created_at
              FROM course_schedule_override_events e LEFT JOIN users u ON u.id=e.actor_id WHERE e.override_id=? ORDER BY e.created_at`
	if err := r.db.WithContext(ctx).Raw(query, id).Scan(&events).Error; err != nil {
		return nil, err
	}
	if len(events) == 0 {
		var count int64
		if err := r.db.WithContext(ctx).Model(&ScheduleOverride{}).Where("id=?", id).Count(&count).Error; err != nil {
			return nil, err
		}
		if count == 0 {
			return nil, ErrNotFound
		}
	}
	result := make([]OverrideEventResponse, 0, len(events))
	for _, event := range events {
		var before, after any
		if event.BeforeState.Valid {
			_ = json.Unmarshal([]byte(event.BeforeState.String), &before)
		}
		_ = json.Unmarshal([]byte(event.AfterState), &after)
		result = append(result, OverrideEventResponse{ID: event.ID, Action: event.Action, ActorName: event.ActorName.String, Before: before, After: after, CreatedAt: event.CreatedAt})
	}
	return result, nil
}

type effectiveRule struct {
	Slot       slotRow
	Plan       SchedulePlan
	Course     ScheduleCourseSummary
	Teacher    ScheduleTeacherSummary
	Weekday    int
	YearStarts time.Time
	YearEnds   time.Time
}

func (r *Repository) TeacherOccurrences(ctx context.Context, teacherID string, from, until time.Time) ([]TeacherOccurrenceResponse, error) {
	var rules []effectiveRule
	query := `SELECT sl.id, sl.plan_id, sl.weekday, TIME_FORMAT(sl.starts_at,'%H:%i') starts_at, TIME_FORMAT(sl.ends_at,'%H:%i') ends_at,
                     p.course_id, p.teacher_id, p.effective_from, p.effective_until, p.is_active,
                     c.name course_name, c.status course_status, ay.id academic_year_id, ay.name academic_year_name,
                     ay.starts_on AS year_starts, ay.ends_on AS year_ends,
                     cg.id class_group_id, cg.name class_group_name, s.id subject_id, s.code subject_code, s.name subject_name,
                     u.identifier teacher_identifier, u.full_name teacher_name
              FROM course_schedule_slots sl JOIN course_schedule_plans p ON p.id=sl.plan_id JOIN courses c ON c.id=p.course_id
              JOIN academic_years ay ON ay.id=c.academic_year_id JOIN class_groups cg ON cg.id=c.class_group_id
                  JOIN subjects s ON s.id=c.subject_id JOIN users u ON u.id=p.teacher_id AND u.role='teacher'
              JOIN course_teachers ct ON ct.course_id=c.id AND ct.teacher_id=p.teacher_id
              WHERE p.is_active=1 AND c.status='active' AND ay.status='active' AND u.status='active' AND p.teacher_id=?
                AND p.effective_from <= ? AND (p.effective_until IS NULL OR p.effective_until >= ?)
                AND ay.starts_on <= ? AND ay.ends_on >= ?`
	var rows []struct {
		SlotID            string     `gorm:"column:id"`
		PlanID            string     `gorm:"column:plan_id"`
		Weekday           int        `gorm:"column:weekday"`
		StartsAt          string     `gorm:"column:starts_at"`
		EndsAt            string     `gorm:"column:ends_at"`
		CourseID          string     `gorm:"column:course_id"`
		TeacherID         string     `gorm:"column:teacher_id"`
		EffectiveFrom     time.Time  `gorm:"column:effective_from"`
		EffectiveUntil    *time.Time `gorm:"column:effective_until"`
		IsActive          bool       `gorm:"column:is_active"`
		CourseName        string     `gorm:"column:course_name"`
		CourseStatus      string     `gorm:"column:course_status"`
		AcademicYearID    string     `gorm:"column:academic_year_id"`
		AcademicYearName  string     `gorm:"column:academic_year_name"`
		YearStarts        time.Time  `gorm:"column:year_starts"`
		YearEnds          time.Time  `gorm:"column:year_ends"`
		ClassGroupID      string     `gorm:"column:class_group_id"`
		ClassGroupName    string     `gorm:"column:class_group_name"`
		SubjectID         string     `gorm:"column:subject_id"`
		SubjectCode       string     `gorm:"column:subject_code"`
		SubjectName       string     `gorm:"column:subject_name"`
		TeacherIdentifier string     `gorm:"column:teacher_identifier"`
		TeacherName       string     `gorm:"column:teacher_name"`
	}
	if err := r.db.WithContext(ctx).Raw(query, teacherID, dateSQLValue(until), dateSQLValue(from), dateSQLValue(until), dateSQLValue(from)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		rules = append(rules, effectiveRule{Slot: slotRow{ID: row.SlotID, PlanID: row.PlanID, Weekday: row.Weekday, StartsAt: row.StartsAt, EndsAt: row.EndsAt}, Plan: SchedulePlan{ID: row.PlanID, CourseID: row.CourseID, TeacherID: row.TeacherID, EffectiveFrom: row.EffectiveFrom, EffectiveUntil: row.EffectiveUntil, IsActive: row.IsActive}, Course: ScheduleCourseSummary{ID: row.CourseID, Name: row.CourseName, Status: row.CourseStatus, AcademicYearID: row.AcademicYearID, AcademicYearName: row.AcademicYearName, ClassGroupID: row.ClassGroupID, ClassGroupName: row.ClassGroupName, SubjectID: row.SubjectID, SubjectCode: row.SubjectCode, SubjectName: row.SubjectName}, Teacher: ScheduleTeacherSummary{ID: row.TeacherID, Identifier: row.TeacherIdentifier, FullName: row.TeacherName}, Weekday: row.Weekday, YearStarts: row.YearStarts, YearEnds: row.YearEnds})
	}
	return r.buildOccurrences(ctx, teacherID, rules, from, until)
}

func (r *Repository) buildOccurrences(ctx context.Context, teacherID string, rules []effectiveRule, from, until time.Time) ([]TeacherOccurrenceResponse, error) {
	var holidays []struct {
		Name     string
		StartsOn time.Time
		EndsOn   time.Time
	}
	if err := r.db.WithContext(ctx).Table("school_holidays").Select("name, starts_on, ends_on").Where("is_active=1 AND starts_on <= ? AND ends_on >= ?", dateSQLValue(until), dateSQLValue(from)).Scan(&holidays).Error; err != nil {
		return nil, err
	}
	isHoliday := func(date time.Time) string {
		for _, h := range holidays {
			if !dateOnly(date).Before(dateOnly(h.StartsOn)) && !dateOnly(date).After(dateOnly(h.EndsOn)) {
				return h.Name
			}
		}
		return ""
	}
	var activeOverrides []ScheduleOverride
	if len(rules) > 0 {
		ids := make([]string, len(rules))
		for i, rule := range rules {
			ids[i] = rule.Slot.ID
		}
		if err := r.db.WithContext(ctx).Where("slot_id IN ? AND status='active' AND original_date BETWEEN ? AND ?", ids, dateSQLValue(from), dateSQLValue(until)).Find(&activeOverrides).Error; err != nil {
			return nil, err
		}
	}
	// A substitute sees only the one-off meeting metadata; this does not add a
	// row to course_teachers and therefore grants no course content access.
	substituteRows, err := r.overrideRows(ctx, "", teacherID)
	if err != nil {
		return nil, err
	}
	overrideBySlotDate := make(map[string]ScheduleOverride, len(activeOverrides))
	for _, value := range activeOverrides {
		overrideBySlotDate[value.SlotID+"|"+value.OriginalDate.Format("2006-01-02")] = value
	}
	result := make([]TeacherOccurrenceResponse, 0)
	holidayOccurrences := make(map[string]bool)
	for _, rule := range rules {
		for date := dateOnly(from); !date.After(dateOnly(until)); date = date.AddDate(0, 0, 1) {
			if isoWeekday(date) != rule.Weekday || !dateWithin(date, rule.Plan.EffectiveFrom, rule.Plan.EffectiveUntil) || dateOnly(date).Before(dateOnly(rule.YearStarts)) || dateOnly(date).After(dateOnly(rule.YearEnds)) {
				continue
			}
			key := rule.Slot.ID + "|" + date.Format("2006-01-02")
			if holiday := isHoliday(date); holiday != "" {
				if !holidayOccurrences[date.Format("2006-01-02")] {
					result = append(result, TeacherOccurrenceResponse{ID: "holiday|" + date.Format("2006-01-02"), Date: date.Format("2006-01-02"), Kind: "holiday", HolidayName: holiday, Teacher: rule.Teacher})
					holidayOccurrences[date.Format("2006-01-02")] = true
				}
				continue
			}
			if override, found := overrideBySlotDate[key]; found {
				if override.OverrideType == "rescheduled" || override.OverrideType == "substitute" || override.OverrideType == "cancelled" {
					continue
				}
			}
			result = append(result, TeacherOccurrenceResponse{ID: rule.Slot.ID + "|" + date.Format("2006-01-02"), Date: date.Format("2006-01-02"), StartsAt: rule.Slot.StartsAt, EndsAt: rule.Slot.EndsAt, Kind: "regular", Course: rule.Course, Teacher: rule.Teacher})
		}
	}
	// Add replacement occurrences made by this teacher or assigned to them as a substitute.
	for _, row := range substituteRows {
		if row.Status != "active" {
			continue
		}
		original := dateOnly(row.OriginalDate)
		if row.CourseStatus != "active" || !row.YearActive || !row.PlanActive || original.Before(dateOnly(row.PlanEffectiveFrom)) || (row.PlanEffectiveUntil != nil && original.After(dateOnly(*row.PlanEffectiveUntil))) || original.Before(dateOnly(row.YearStarts)) || original.After(dateOnly(row.YearEnds)) {
			continue
		}
		if row.TeacherID == teacherID && row.OverrideType == "rescheduled" && row.ReplacementDate != nil {
			replacementDate := dateOnly(*row.ReplacementDate)
			if replacementDate.Before(dateOnly(from)) || replacementDate.After(dateOnly(until)) || isHoliday(replacementDate) != "" {
				continue
			}
			result = append(result, TeacherOccurrenceResponse{ID: row.ID + "|replacement", Date: replacementDate.Format("2006-01-02"), StartsAt: row.ReplacementStartsString.String, EndsAt: row.ReplacementEndsString.String, Kind: "rescheduled", Course: ScheduleCourseSummary{ID: row.CourseID, Name: row.CourseName, Status: row.CourseStatus, AcademicYearID: row.AcademicYearID, AcademicYearName: row.AcademicYearName, ClassGroupID: row.ClassGroupID, ClassGroupName: row.ClassGroupName, SubjectID: row.SubjectID, SubjectCode: row.SubjectCode, SubjectName: row.SubjectName}, Teacher: ScheduleTeacherSummary{ID: row.TeacherID, Identifier: row.TeacherIdentifier, FullName: row.TeacherName}})
		}
		if row.SubstituteTeacherID != nil && *row.SubstituteTeacherID == teacherID && !original.Before(dateOnly(from)) && !original.After(dateOnly(until)) && isHoliday(original) == "" {
			teacher := ScheduleTeacherSummary{ID: teacherID, FullName: row.SubstituteName.String, Identifier: row.SubstituteIdentifier.String}
			result = append(result, TeacherOccurrenceResponse{ID: row.ID + "|substitute", Date: row.OriginalDate.Format("2006-01-02"), StartsAt: row.OriginalStartsAt, EndsAt: row.OriginalEndsAt, Kind: "substitute", IsSubstitute: true, Course: ScheduleCourseSummary{ID: row.CourseID, Name: row.CourseName, Status: row.CourseStatus, AcademicYearID: row.AcademicYearID, AcademicYearName: row.AcademicYearName, ClassGroupID: row.ClassGroupID, ClassGroupName: row.ClassGroupName, SubjectID: row.SubjectID, SubjectCode: row.SubjectCode, SubjectName: row.SubjectName}, Teacher: teacher})
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Date == result[j].Date {
			return result[i].StartsAt < result[j].StartsAt
		}
		return result[i].Date < result[j].Date
	})
	return result, nil
}

func parseDate(value string) (time.Time, error) {
	parsed, err := time.ParseInLocation("2006-01-02", value, jakartaLocation())
	if err != nil {
		return time.Time{}, err
	}
	return dateOnly(parsed), nil
}

func dateSQLValue(value time.Time) string {
	return dateOnly(value).Format("2006-01-02")
}

func dateOnly(value time.Time) time.Time {
	local := value.In(jakartaLocation())
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, jakartaLocation())
}
func jakartaLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("WIB", 7*60*60)
	}
	return loc
}
func isoWeekday(value time.Time) int {
	day := int(value.Weekday())
	if day == 0 {
		return 7
	}
	return day
}
func dateWithin(value, from time.Time, until *time.Time) bool {
	day := dateOnly(value)
	if day.Before(dateOnly(from)) {
		return false
	}
	return until == nil || !day.After(dateOnly(*until))
}
func rangesOverlap(aFrom time.Time, aUntil *time.Time, bFrom time.Time, bUntil *time.Time) bool {
	aEnd := time.Date(9999, 12, 31, 0, 0, 0, 0, jakartaLocation())
	if aUntil != nil {
		aEnd = dateOnly(*aUntil)
	}
	bEnd := time.Date(9999, 12, 31, 0, 0, 0, 0, jakartaLocation())
	if bUntil != nil {
		bEnd = dateOnly(*bUntil)
	}
	return !dateOnly(aFrom).After(bEnd) && !dateOnly(bFrom).After(aEnd)
}
func rangesOverlapOnWeekday(aFrom time.Time, aUntil *time.Time, bFrom time.Time, bUntil *time.Time, weekday int) bool {
	if !rangesOverlap(aFrom, aUntil, bFrom, bUntil) {
		return false
	}
	start := dateOnly(aFrom)
	if other := dateOnly(bFrom); other.After(start) {
		start = other
	}
	end := time.Date(9999, 12, 31, 0, 0, 0, 0, jakartaLocation())
	if aUntil != nil {
		end = dateOnly(*aUntil)
	}
	if bUntil != nil && dateOnly(*bUntil).Before(end) {
		end = dateOnly(*bUntil)
	}
	daysUntil := (weekday - isoWeekday(start) + 7) % 7
	return !start.AddDate(0, 0, daysUntil).After(end)
}
func timesOverlap(aStart, aEnd, bStart, bEnd string) bool { return aStart < bEnd && aEnd > bStart }
func newID() string                                       { return recordid.New() }

func ensureOverrideNoConflict(tx *gorm.DB, slot any, value ScheduleOverride, teacherID string) error {
	// Validate one-off moves against recurring meetings on the target date. The
	// query locks the candidate class and teacher resources before this check.
	var candidate struct {
		CourseID      string `gorm:"column:course_id"`
		ClassGroupID  string `gorm:"column:class_group_id"`
		YearID        string `gorm:"column:academic_year_id"`
		OriginalStart string `gorm:"column:original_starts_at"`
		OriginalEnd   string `gorm:"column:original_ends_at"`
	}
	if err := tx.Raw("SELECT c.id course_id,c.class_group_id,c.academic_year_id,TIME_FORMAT(sl.starts_at,'%H:%i') original_starts_at,TIME_FORMAT(sl.ends_at,'%H:%i') original_ends_at FROM course_schedule_slots sl JOIN course_schedule_plans p ON p.id=sl.plan_id JOIN courses c ON c.id=p.course_id WHERE sl.id=?", value.SlotID).Scan(&candidate).Error; err != nil {
		return err
	}
	targetDate := value.OriginalDate
	start, end := candidate.OriginalStart, candidate.OriginalEnd
	if value.OverrideType == "rescheduled" && value.ReplacementDate != nil {
		targetDate = *value.ReplacementDate
		if value.ReplacementStartsAt != nil {
			start = (*value.ReplacementStartsAt)[:5]
		}
		if value.ReplacementEndsAt != nil {
			end = (*value.ReplacementEndsAt)[:5]
		}
	}
	weekday := isoWeekday(targetDate)
	var conflicts int64
	query := `SELECT COUNT(*) FROM course_schedule_slots sl JOIN course_schedule_plans p ON p.id=sl.plan_id JOIN courses c ON c.id=p.course_id
            JOIN academic_years ay ON ay.id=c.academic_year_id JOIN subjects subject ON subject.id=c.subject_id
            JOIN users active_teacher ON active_teacher.id=p.teacher_id AND active_teacher.role='teacher' AND active_teacher.status='active'
            JOIN course_teachers ct ON ct.course_id=c.id AND ct.teacher_id=p.teacher_id
            WHERE p.is_active=1 AND c.status='active' AND ay.status='active' AND c.academic_year_id=? AND (c.class_group_id=? OR p.teacher_id=?) AND sl.id<>?
              AND sl.weekday=? AND p.effective_from<=? AND (p.effective_until IS NULL OR p.effective_until>=?)
              AND sl.starts_at<? AND sl.ends_at>?
              AND NOT EXISTS (SELECT 1 FROM course_schedule_overrides used WHERE used.slot_id=sl.id AND used.original_date=? AND used.status='active')`
	if err := tx.Raw(query, candidate.YearID, candidate.ClassGroupID, teacherID, value.SlotID, weekday, dateSQLValue(targetDate), dateSQLValue(targetDate), end+":00", start+":00", dateSQLValue(targetDate)).Scan(&conflicts).Error; err != nil {
		return err
	}
	var moved, substitutes int64
	query = `SELECT COUNT(*) FROM course_schedule_overrides o JOIN course_schedule_slots sl ON sl.id=o.slot_id JOIN course_schedule_plans p ON p.id=sl.plan_id JOIN courses c ON c.id=p.course_id
	             JOIN academic_years ay ON ay.id=c.academic_year_id JOIN subjects subject ON subject.id=c.subject_id
	             JOIN users active_teacher ON active_teacher.id=p.teacher_id AND active_teacher.role='teacher' AND active_teacher.status='active'
	             WHERE o.status='active' AND p.is_active=1 AND c.status='active' AND ay.status='active' AND c.academic_year_id=? AND (c.class_group_id=? OR p.teacher_id=?) AND o.override_type='rescheduled' AND o.replacement_date=?
	               AND p.effective_from <= o.original_date AND (p.effective_until IS NULL OR p.effective_until >= o.original_date)
	               AND o.replacement_starts_at<? AND o.replacement_ends_at>?`
	if err := tx.Raw(query, candidate.YearID, candidate.ClassGroupID, teacherID, dateSQLValue(targetDate), end+":00", start+":00").Scan(&moved).Error; err != nil {
		return err
	}
	query = `SELECT COUNT(*) FROM course_schedule_overrides o JOIN course_schedule_slots sl ON sl.id=o.slot_id JOIN course_schedule_plans p ON p.id=sl.plan_id JOIN courses c ON c.id=p.course_id
	             JOIN academic_years ay ON ay.id=c.academic_year_id JOIN subjects subject ON subject.id=c.subject_id
	             JOIN users active_teacher ON active_teacher.id=p.teacher_id AND active_teacher.role='teacher' AND active_teacher.status='active'
	             JOIN users active_substitute ON active_substitute.id=o.substitute_teacher_id AND active_substitute.role='teacher' AND active_substitute.status='active'
	             WHERE o.status='active' AND p.is_active=1 AND c.status='active' AND ay.status='active' AND c.academic_year_id=? AND (c.class_group_id=? OR o.substitute_teacher_id=?) AND o.override_type='substitute' AND o.original_date=?
	               AND p.effective_from <= o.original_date AND (p.effective_until IS NULL OR p.effective_until >= o.original_date)
	               AND sl.starts_at<? AND sl.ends_at>?`
	if err := tx.Raw(query, candidate.YearID, candidate.ClassGroupID, teacherID, dateSQLValue(targetDate), end+":00", start+":00").Scan(&substitutes).Error; err != nil {
		return err
	}
	if conflicts+moved+substitutes > 0 {
		return ErrConflict
	}
	return nil
}
