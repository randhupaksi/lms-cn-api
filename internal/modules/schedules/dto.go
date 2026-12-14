package schedules

import "time"

type SlotInput struct {
	Weekday  int    `json:"weekday" binding:"required,min=1,max=7"`
	StartsAt string `json:"starts_at" binding:"required"`
	EndsAt   string `json:"ends_at" binding:"required"`
}

type SavePlanRequest struct {
	CourseID       string      `json:"course_id" binding:"required"`
	TeacherID      string      `json:"teacher_id" binding:"required"`
	EffectiveFrom  string      `json:"effective_from" binding:"required,datetime=2006-01-02"`
	EffectiveUntil string      `json:"effective_until" binding:"omitempty,datetime=2006-01-02"`
	Slots          []SlotInput `json:"slots" binding:"required,min=1,max=42,dive"`
}

type PlanStatusRequest struct {
	IsActive bool `json:"is_active"`
}

type ScheduleCourseSummary struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Status           string `json:"status"`
	AcademicYearID   string `json:"academic_year_id"`
	AcademicYearName string `json:"academic_year_name"`
	ClassGroupID     string `json:"class_group_id"`
	ClassGroupName   string `json:"class_group_name"`
	SubjectID        string `json:"subject_id"`
	SubjectCode      string `json:"subject_code"`
	SubjectName      string `json:"subject_name"`
}

type ScheduleCourseOption struct {
	ID           string                     `json:"id"`
	Name         string                     `json:"name"`
	Status       string                     `json:"status"`
	AcademicYear ScheduleAcademicYearOption `json:"academic_year"`
	ClassGroup   ScheduleClassGroupOption   `json:"class_group"`
	Subject      ScheduleSubjectOption      `json:"subject"`
}

type ScheduleAcademicYearOption struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	StartsOn time.Time `json:"starts_on"`
	EndsOn   time.Time `json:"ends_on"`
	Status   string    `json:"status"`
}

type ScheduleClassGroupOption struct {
	ID               string `json:"id"`
	AcademicYearID   string `json:"academic_year_id"`
	AcademicYearName string `json:"academic_year_name"`
	Name             string `json:"name"`
	GradeLevel       int    `json:"grade_level"`
}

type ScheduleSubjectOption struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

type ScheduleTeacherSummary struct {
	ID         string `json:"id"`
	Identifier string `json:"identifier"`
	FullName   string `json:"full_name"`
}

type SlotResponse struct {
	ID       string `json:"id"`
	Weekday  int    `json:"weekday"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}

type PlanResponse struct {
	ID             string                 `json:"id"`
	Course         ScheduleCourseSummary  `json:"course"`
	Teacher        ScheduleTeacherSummary `json:"teacher"`
	EffectiveFrom  string                 `json:"effective_from"`
	EffectiveUntil *string                `json:"effective_until"`
	IsActive       bool                   `json:"is_active"`
	Slots          []SlotResponse         `json:"slots"`
	CreatedAt      time.Time              `json:"created_at"`
	UpdatedAt      time.Time              `json:"updated_at"`
}

type CreateHolidayRequest struct {
	Name     string `json:"name" binding:"required,max=120"`
	StartsOn string `json:"starts_on" binding:"required,datetime=2006-01-02"`
	EndsOn   string `json:"ends_on" binding:"required,datetime=2006-01-02"`
}

type HolidayStatusRequest struct {
	IsActive bool `json:"is_active"`
}

type HolidayResponse struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	StartsOn string `json:"starts_on"`
	EndsOn   string `json:"ends_on"`
	IsActive bool   `json:"is_active"`
}

type SaveOverrideRequest struct {
	SlotID              string `json:"slot_id" binding:"required"`
	OriginalDate        string `json:"original_date" binding:"required,datetime=2006-01-02"`
	OverrideType        string `json:"override_type" binding:"required,oneof=cancelled rescheduled substitute"`
	ReplacementDate     string `json:"replacement_date"`
	ReplacementStartsAt string `json:"replacement_starts_at"`
	ReplacementEndsAt   string `json:"replacement_ends_at"`
	SubstituteTeacherID string `json:"substitute_teacher_id"`
	Reason              string `json:"reason" binding:"required,max=500"`
}

type OverrideStatusRequest struct {
	Status string `json:"status" binding:"required,oneof=active cancelled"`
}

type OverrideResponse struct {
	ID                  string                  `json:"id"`
	SlotID              string                  `json:"slot_id"`
	Course              ScheduleCourseSummary   `json:"course"`
	Teacher             ScheduleTeacherSummary  `json:"teacher"`
	OriginalDate        string                  `json:"original_date"`
	OriginalStartsAt    string                  `json:"original_starts_at"`
	OriginalEndsAt      string                  `json:"original_ends_at"`
	OverrideType        string                  `json:"override_type"`
	ReplacementDate     *string                 `json:"replacement_date"`
	ReplacementStartsAt *string                 `json:"replacement_starts_at"`
	ReplacementEndsAt   *string                 `json:"replacement_ends_at"`
	SubstituteTeacher   *ScheduleTeacherSummary `json:"substitute_teacher"`
	Reason              string                  `json:"reason"`
	Status              string                  `json:"status"`
	CreatedAt           time.Time               `json:"created_at"`
	UpdatedAt           time.Time               `json:"updated_at"`
}

type OverrideEventResponse struct {
	ID        string    `json:"id"`
	Action    string    `json:"action"`
	ActorName string    `json:"actor_name"`
	Before    any       `json:"before"`
	After     any       `json:"after"`
	CreatedAt time.Time `json:"created_at"`
}

type TeacherOccurrenceResponse struct {
	ID           string                 `json:"id"`
	Date         string                 `json:"date"`
	StartsAt     string                 `json:"starts_at"`
	EndsAt       string                 `json:"ends_at"`
	Kind         string                 `json:"kind"`
	IsSubstitute bool                   `json:"is_substitute"`
	Course       ScheduleCourseSummary  `json:"course"`
	Teacher      ScheduleTeacherSummary `json:"teacher"`
	HolidayName  string                 `json:"holiday_name,omitempty"`
}
