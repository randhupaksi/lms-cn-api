package schedules

import "time"

// SchedulePlan is a dated version of a recurring teaching assignment. Course
// owns learning data; this record only describes when an assigned teacher
// meets the existing class.
type SchedulePlan struct {
	ID             string     `gorm:"type:char(36);primaryKey"`
	CourseID       string     `gorm:"type:char(36);not null"`
	TeacherID      string     `gorm:"type:char(36);not null"`
	EffectiveFrom  time.Time  `gorm:"type:date;not null"`
	EffectiveUntil *time.Time `gorm:"type:date"`
	IsActive       bool       `gorm:"not null;default:true"`
	CreatedBy      *string    `gorm:"type:char(36)"`
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (SchedulePlan) TableName() string { return "course_schedule_plans" }

type ScheduleSlot struct {
	ID        string `gorm:"type:char(36);primaryKey"`
	PlanID    string `gorm:"type:char(36);not null"`
	Weekday   int    `gorm:"not null"`
	StartsAt  string `gorm:"type:time;not null"`
	EndsAt    string `gorm:"type:time;not null"`
	CreatedAt time.Time
}

func (ScheduleSlot) TableName() string { return "course_schedule_slots" }

type SchoolHoliday struct {
	ID        string    `gorm:"type:char(36);primaryKey"`
	Name      string    `gorm:"size:120;not null"`
	StartsOn  time.Time `gorm:"type:date;not null"`
	EndsOn    time.Time `gorm:"type:date;not null"`
	IsActive  bool      `gorm:"not null;default:true"`
	CreatedBy *string   `gorm:"type:char(36)"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (SchoolHoliday) TableName() string { return "school_holidays" }

type ScheduleOverride struct {
	ID                  string     `gorm:"type:char(36);primaryKey"`
	SlotID              string     `gorm:"type:char(36);not null"`
	OriginalDate        time.Time  `gorm:"type:date;not null"`
	OverrideType        string     `gorm:"size:20;not null"`
	ReplacementDate     *time.Time `gorm:"type:date"`
	ReplacementStartsAt *string    `gorm:"type:time"`
	ReplacementEndsAt   *string    `gorm:"type:time"`
	SubstituteTeacherID *string    `gorm:"type:char(36)"`
	Reason              string     `gorm:"size:500;not null"`
	Status              string     `gorm:"size:20;not null;default:active"`
	CreatedBy           *string    `gorm:"type:char(36)"`
	UpdatedBy           *string    `gorm:"type:char(36)"`
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (ScheduleOverride) TableName() string { return "course_schedule_overrides" }

type ScheduleOverrideEvent struct {
	ID          string  `gorm:"type:char(36);primaryKey"`
	OverrideID  string  `gorm:"type:char(36);not null"`
	ActorID     *string `gorm:"type:char(36)"`
	Action      string  `gorm:"size:20;not null"`
	BeforeState *string `gorm:"type:json"`
	AfterState  string  `gorm:"type:json;not null"`
	CreatedAt   time.Time
}

func (ScheduleOverrideEvent) TableName() string { return "course_schedule_override_events" }
