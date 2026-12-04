package analytics

import (
	"context"
	"errors"
	"net/http"
	"time"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/pkg/apperror"
)

type Service struct {
	repository *Repository
	academics  academics.CourseManagerAccess
	now        func() time.Time
}

func NewService(repository *Repository, academicsService academics.CourseManagerAccess) *Service {
	return &Service{repository: repository, academics: academicsService, now: time.Now}
}

func (s *Service) Dashboard(ctx context.Context, actor authz.Principal) (Dashboard, error) {
	result := Dashboard{Role: actor.Role}
	now := s.now().UTC()
	switch actor.Role {
	case "admin", "superadmin", "principal", "curriculum":
		counts, err := s.repository.AdminDashboardCounts(ctx, now)
		if err != nil {
			return Dashboard{}, analyticsReadError(err)
		}
		result.Metrics = []Metric{
			{Key: "active_users", Label: "Pengguna aktif", Value: float64(counts.ActiveUsers)},
			{Key: "active_courses", Label: "Course aktif", Value: float64(counts.ActiveCourses)},
			{Key: "published_exams", Label: "Ujian dipublikasikan", Value: float64(counts.PublishedExams)},
			{Key: "active_attempts", Label: "Sesi berlangsung", Value: float64(counts.ActiveAttempts)},
		}
		result.Tasks, err = s.repository.AdminDashboardTasks(ctx, now)
		if err != nil {
			return Dashboard{}, analyticsReadError(err)
		}
	case "teacher":
		counts, err := s.repository.TeacherDashboardCounts(ctx, actor.UserID)
		if err != nil {
			return Dashboard{}, analyticsReadError(err)
		}
		result.Metrics = []Metric{
			{Key: "courses", Label: "Course saya", Value: float64(counts.Courses)},
			{Key: "questions", Label: "Bank soal", Value: float64(counts.Questions)},
			{Key: "exams", Label: "Ujian dikelola", Value: float64(counts.Exams)},
			{Key: "unpublished_results", Label: "Hasil belum dipublikasikan", Value: float64(counts.UnpublishedResults)},
		}
		result.Tasks, err = s.repository.TeacherDashboardTasks(ctx, actor.UserID)
		if err != nil {
			return Dashboard{}, analyticsReadError(err)
		}
	case "student":
		counts, err := s.repository.StudentDashboardCounts(ctx, actor.UserID, now)
		if err != nil {
			return Dashboard{}, analyticsReadError(err)
		}
		result.Metrics = []Metric{
			{Key: "courses", Label: "Course saya", Value: float64(counts.Courses)},
			{Key: "pending_assignments", Label: "Tugas perlu dikerjakan", Value: float64(counts.PendingAssignments)},
			{Key: "available_practice_quizzes", Label: "Kuis latihan tersedia", Value: float64(counts.AvailableQuizzes)},
			{Key: "completed_materials", Label: "Materi selesai", Value: float64(counts.CompletedMaterials)},
		}
		result.Tasks, err = s.repository.StudentDashboardTasks(ctx, actor.UserID, now)
		if err != nil {
			return Dashboard{}, analyticsReadError(err)
		}
	default:
		return Dashboard{}, apperror.New(http.StatusForbidden, "ANALYTICS_ACCESS_DENIED", "Ringkasan tidak tersedia untuk akun ini")
	}
	return result, nil
}

func analyticsReadError(err error) error {
	return apperror.Wrap(http.StatusInternalServerError, "ANALYTICS_READ_FAILED", "Gagal memuat ringkasan", err)
}

func (s *Service) Exam(ctx context.Context, actor authz.Principal, examID string) (ExamSummary, error) {
	courseID, err := s.repository.CourseID(ctx, examID)
	if errors.Is(err, ErrExamNotFound) {
		return ExamSummary{}, apperror.New(http.StatusNotFound, "EXAM_NOT_FOUND", "Ujian tidak ditemukan")
	}
	if err != nil {
		return ExamSummary{}, apperror.Wrap(http.StatusInternalServerError, "ANALYTICS_READ_FAILED", "Gagal memuat analitik ujian", err)
	}
	if err := s.academics.RequireCourseManager(ctx, actor, courseID); err != nil {
		return ExamSummary{}, err
	}
	summary, err := s.repository.ExamSummary(ctx, examID)
	if err != nil {
		return ExamSummary{}, apperror.Wrap(http.StatusInternalServerError, "ANALYTICS_READ_FAILED", "Gagal memuat analitik ujian", err)
	}
	summary.Items, err = s.repository.ItemAnalysis(ctx, examID)
	if err != nil {
		return ExamSummary{}, apperror.Wrap(http.StatusInternalServerError, "ANALYTICS_READ_FAILED", "Gagal memuat analisis soal", err)
	}
	return summary, nil
}

func (s *Service) CourseLearning(ctx context.Context, actor authz.Principal, courseID string) (CourseLearningSummary, error) {
	if !actor.IsTeachingStaff() {
		return CourseLearningSummary{}, apperror.New(http.StatusForbidden, "ANALYTICS_ACCESS_DENIED", "Ringkasan belajar course hanya tersedia untuk guru yang ditugaskan")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, courseID); err != nil {
		return CourseLearningSummary{}, err
	}
	summary, err := s.repository.CourseLearning(ctx, courseID)
	if err != nil {
		return CourseLearningSummary{}, apperror.Wrap(http.StatusInternalServerError, "ANALYTICS_READ_FAILED", "Gagal memuat ringkasan belajar course", err)
	}
	return summary, nil
}
