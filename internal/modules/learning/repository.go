package learning

import (
	"context"
	"errors"
	"strings"
	"time"

	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/pkg/pagination"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrAnnouncementNotFound = errors.New("announcement not found")
	ErrAnnouncementLocked   = errors.New("announcement is locked")
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) ListAnnouncements(ctx context.Context, courseID, role, userID string, page pagination.Request, now time.Time) ([]announcementRow, int64, error) {
	query := r.db.WithContext(ctx).Table("course_announcements a").Select("a.*, c.name AS course_name").Joins("JOIN courses c ON c.id = a.course_id")
	switch role {
	case "student":
		query = query.Where(academics.CurrentStudentCourseAccessSQL("a.course_id"), userID).
			Where("a.status = ? AND (a.scheduled_at IS NULL OR a.scheduled_at <= ?)", AnnouncementPublished, now)
	case "teacher", "curriculum":
		query = query.Joins("JOIN course_teachers ct ON ct.course_id = a.course_id AND ct.teacher_id = ?", userID)
	case "admin", "superadmin", "principal":
	default:
		return nil, 0, errors.New("unsupported announcement role")
	}
	if courseID != "" {
		query = query.Where("a.course_id = ?", courseID)
	}
	if role != "student" {
		query = query.Where("a.status <> ?", AnnouncementArchived)
	}
	var total int64
	if err := query.Distinct("a.id").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]announcementRow, 0)
	err := query.Order("COALESCE(a.scheduled_at, a.published_at, a.updated_at) DESC, a.created_at DESC").Offset(page.Offset()).Limit(page.PerPage).Scan(&rows).Error
	return rows, total, err
}

func (r *Repository) FindAnnouncement(ctx context.Context, id string) (announcementRow, error) {
	var row announcementRow
	err := r.db.WithContext(ctx).Table("course_announcements a").Select("a.*, c.name AS course_name").Joins("JOIN courses c ON c.id = a.course_id").Where("a.id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return announcementRow{}, ErrAnnouncementNotFound
	}
	return row, err
}

func (r *Repository) CreateAnnouncement(ctx context.Context, announcement *Announcement) error {
	return r.db.WithContext(ctx).Create(announcement).Error
}

func (r *Repository) UpdateDraft(ctx context.Context, id string, apply func(*Announcement)) (Announcement, error) {
	var result Announcement
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var announcement Announcement
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&announcement, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAnnouncementNotFound
			}
			return err
		}
		if announcement.Status != AnnouncementDraft {
			return ErrAnnouncementLocked
		}
		apply(&announcement)
		if err := tx.Model(&announcement).Updates(map[string]any{"title": strings.TrimSpace(announcement.Title), "body": strings.TrimSpace(announcement.Body), "priority": announcement.Priority, "scheduled_at": announcement.ScheduledAt}).Error; err != nil {
			return err
		}
		result = announcement
		return nil
	})
	return result, err
}

func (r *Repository) Publish(ctx context.Context, id string, now time.Time) error {
	result := r.db.WithContext(ctx).Model(&Announcement{}).Where("id = ? AND status = ?", id, AnnouncementDraft).
		Updates(map[string]any{"status": AnnouncementPublished, "published_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrAnnouncementLocked
	}
	return nil
}

func (r *Repository) Calendar(ctx context.Context, role, userID string, start, end time.Time) ([]CalendarEvent, error) {
	assignmentScope, assignmentArgs := courseScope("a.course_id", role, userID)
	examScope, examArgs := examCalendarScope("e.id", "e.course_id", role, userID)
	announcementScope, announcementArgs := courseScope("n.course_id", role, userID)
	query := `SELECT * FROM (
		SELECT a.id, 'assignment_due' AS kind, a.title, c.name AS course_name, a.due_at AS starts_at
		FROM assignments a JOIN courses c ON c.id = a.course_id
		WHERE a.status = 'published' AND a.due_at >= ? AND a.due_at < ? AND ` + assignmentScope + `
		UNION ALL
		SELECT e.id, 'exam_start' AS kind, e.title, c.name AS course_name, e.starts_at
		FROM exams e JOIN courses c ON c.id = e.course_id
		WHERE e.status = 'published' AND e.starts_at >= ? AND e.starts_at < ? AND ` + examScope + `
		UNION ALL
		SELECT n.id, 'announcement' AS kind, n.title, c.name AS course_name, n.scheduled_at AS starts_at
		FROM course_announcements n JOIN courses c ON c.id = n.course_id
		WHERE n.status = 'published' AND n.scheduled_at IS NOT NULL AND n.scheduled_at >= ? AND n.scheduled_at < ? AND ` + announcementScope + `
	) events ORDER BY starts_at ASC, kind ASC LIMIT 500`
	args := []any{start, end}
	args = append(args, assignmentArgs...)
	args = append(args, start, end)
	args = append(args, examArgs...)
	args = append(args, start, end)
	args = append(args, announcementArgs...)
	rows := make([]calendarRow, 0)
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]CalendarEvent, len(rows))
	for i, row := range rows {
		base := "/student"
		managerRoute := true
		if role == "teacher" || role == "curriculum" {
			base = "/teacher"
		}
		if role == "admin" || role == "superadmin" || role == "principal" {
			managerRoute = false
		}
		href := "/dashboard"
		if managerRoute {
			href = base + "/assignments"
		}
		switch row.Kind {
		case "exam_start":
			if managerRoute {
				href = base + "/exams"
			}
		case "announcement":
			if managerRoute {
				href = base + "/announcements"
			}
		case "assignment_due":
			if managerRoute {
				href = base + "/assignments"
			}
		}
		result[i] = CalendarEvent{ID: row.ID, Kind: row.Kind, Title: row.Title, CourseName: row.CourseName, StartsAt: row.StartsAt, Href: href}
	}
	return result, nil
}

func courseScope(courseColumn, role, userID string) (string, []any) {
	switch role {
	case "student":
		return academics.CurrentStudentCourseAccessSQL(courseColumn), []any{userID}
	case "teacher", "curriculum":
		return "EXISTS (SELECT 1 FROM course_teachers ct WHERE ct.course_id = " + courseColumn + " AND ct.teacher_id = ?)", []any{userID}
	default:
		return "1 = 1", nil
	}
}

func examCalendarScope(examColumn, courseColumn, role, userID string) (string, []any) {
	if role == "student" {
		return "EXISTS (SELECT 1 FROM exam_participants ep WHERE ep.exam_id = " + examColumn + " AND ep.student_id = ?)", []any{userID}
	}
	return courseScope(courseColumn, role, userID)
}
