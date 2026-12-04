package learning

import "time"

type AnnouncementWriteRequest struct {
	CourseID    string     `json:"course_id" binding:"required"`
	Title       string     `json:"title" binding:"required,max=180"`
	Body        string     `json:"body" binding:"required,max=5000"`
	Priority    string     `json:"priority" binding:"required,oneof=normal important"`
	ScheduledAt *time.Time `json:"scheduled_at"`
}

type AnnouncementResponse struct {
	ID          string     `json:"id"`
	CourseID    string     `json:"course_id"`
	CourseName  string     `json:"course_name,omitempty"`
	AuthorID    string     `json:"author_id,omitempty"`
	Title       string     `json:"title"`
	Body        string     `json:"body"`
	Priority    string     `json:"priority"`
	Status      string     `json:"status"`
	ScheduledAt *time.Time `json:"scheduled_at"`
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func toAnnouncementResponse(row announcementRow) AnnouncementResponse {
	return AnnouncementResponse{ID: row.ID, CourseID: row.CourseID, CourseName: row.CourseName, AuthorID: row.AuthorID, Title: row.Title, Body: row.Body, Priority: row.Priority, Status: row.Status, ScheduledAt: row.ScheduledAt, PublishedAt: row.PublishedAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}
