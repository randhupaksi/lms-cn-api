package results

import (
	"context"
	"errors"
	"strings"
	"time"

	"lms-cn-api/internal/modules/exams"
	"lms-cn-api/pkg/pagination"

	"gorm.io/gorm"
)

var ErrNotFound = errors.New("result not found")

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) ExamCourseID(ctx context.Context, examID string) (string, error) {
	var exam exams.Exam
	err := r.db.WithContext(ctx).Select("course_id").First(&exam, "id = ?", examID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", ErrNotFound
	}
	return exam.CourseID, err
}

func (r *Repository) ListScoped(ctx context.Context, role, userID string, filter ListFilter, page pagination.Request) ([]resultRow, int64, error) {
	query := r.scopedResultsQuery(ctx, role, userID, filter)
	var total int64
	if err := query.Session(&gorm.Session{}).Distinct("r.id").Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []resultRow
	err := query.Select("r.*, e.title AS exam_title, e.course_id AS course_id, c.name AS course_name, u.full_name AS student_name, u.identifier").
		Order("c.name ASC, e.title ASC, u.full_name ASC").Offset(page.Offset()).Limit(page.PerPage).Scan(&rows).Error
	return rows, total, err
}

func (r *Repository) ExportScoped(ctx context.Context, role, userID string, filter ListFilter) ([]resultRow, error) {
	var rows []resultRow
	err := r.scopedResultsQuery(ctx, role, userID, filter).
		Select("r.*, e.title AS exam_title, e.course_id AS course_id, c.name AS course_name, u.full_name AS student_name, u.identifier").
		Order("c.name ASC, e.title ASC, u.full_name ASC").Scan(&rows).Error
	return rows, err
}

func (r *Repository) scopedResultsQuery(ctx context.Context, role, userID string, filter ListFilter) *gorm.DB {
	query := r.db.WithContext(ctx).Table("results r").
		Joins("JOIN exams e ON e.id = r.exam_id").
		Joins("JOIN courses c ON c.id = e.course_id").
		Joins("JOIN users u ON u.id = r.student_id")
	if role == "teacher" || role == "curriculum" {
		query = query.Joins("JOIN course_teachers ct ON ct.course_id = e.course_id AND ct.teacher_id = ?", userID)
	}
	if filter.CourseID != "" {
		query = query.Where("e.course_id = ?", filter.CourseID)
	}
	if filter.ExamID != "" {
		query = query.Where("r.exam_id = ?", filter.ExamID)
	}
	if filter.Search != "" {
		pattern := "%" + strings.TrimSpace(filter.Search) + "%"
		query = query.Where("e.title LIKE ? OR u.full_name LIKE ? OR u.identifier LIKE ?", pattern, pattern, pattern)
	}
	return query
}

func (r *Repository) ReportScopeLabels(ctx context.Context, courseID, examID string) (string, string, error) {
	if examID != "" {
		var labels struct {
			CourseName string
			ExamTitle  string
		}
		err := r.db.WithContext(ctx).Table("exams e").
			Select("c.name AS course_name, e.title AS exam_title").
			Joins("JOIN courses c ON c.id = e.course_id").
			Where("e.id = ?", examID).Take(&labels).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", ErrNotFound
		}
		return labels.CourseName, labels.ExamTitle, err
	}
	if courseID != "" {
		var course struct{ Name string }
		err := r.db.WithContext(ctx).Table("courses").Select("name").Where("id = ?", courseID).Take(&course).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", "", ErrNotFound
		}
		return course.Name, "", err
	}
	return "", "", nil
}

func (r *Repository) PublishByExam(ctx context.Context, examID string, now time.Time) (int64, error) {
	result := r.db.WithContext(ctx).Model(&Result{}).Where("exam_id = ? AND status IN ?", examID, []string{"draft", "reviewed"}).Updates(map[string]any{"status": "published", "published_at": now})
	return result.RowsAffected, result.Error
}

func (r *Repository) ListPublishedForStudent(ctx context.Context, studentID string, page pagination.Request, searches ...string) ([]resultRow, int64, error) {
	query := r.db.WithContext(ctx).Table("results r").
		Joins("JOIN exams e ON e.id = r.exam_id").
		Joins("JOIN courses c ON c.id = e.course_id").
		Where("r.student_id = ? AND r.status = 'published'", studentID)
	if len(searches) > 0 && strings.TrimSpace(searches[0]) != "" {
		pattern := "%" + strings.TrimSpace(searches[0]) + "%"
		query = query.Where("e.title LIKE ? OR c.name LIKE ?", pattern, pattern)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []resultRow
	err := query.Select("r.*, e.title AS exam_title, e.course_id AS course_id, c.name AS course_name").
		Order("r.published_at DESC").Offset(page.Offset()).Limit(page.PerPage).Scan(&rows).Error
	return rows, total, err
}
