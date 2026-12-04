package learning

import "time"

const (
	AnnouncementDraft     = "draft"
	AnnouncementPublished = "published"
	AnnouncementArchived  = "archived"
)

type Announcement struct {
	ID          string `gorm:"type:char(36);primaryKey"`
	CourseID    string `gorm:"type:char(36);not null"`
	AuthorID    string `gorm:"type:char(36);not null"`
	Title       string `gorm:"size:180;not null"`
	Body        string `gorm:"type:text;not null"`
	Priority    string `gorm:"size:20;not null"`
	Status      string `gorm:"size:20;not null"`
	ScheduledAt *time.Time
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (Announcement) TableName() string { return "course_announcements" }

type announcementRow struct {
	Announcement
	CourseName string
}

type CalendarEvent struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Title      string    `json:"title"`
	CourseName string    `json:"course_name"`
	StartsAt   time.Time `json:"starts_at"`
	Href       string    `json:"href"`
}

type calendarRow struct {
	ID         string
	Kind       string
	Title      string
	CourseName string
	StartsAt   time.Time
}
