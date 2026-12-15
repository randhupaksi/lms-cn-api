package results

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/pagination"
)

type Service struct {
	repository *Repository
	academics  academics.CourseManagerAccess
	audit      audit.Recorder
	now        func() time.Time
}

func NewService(repository *Repository, academicsService academics.CourseManagerAccess, auditRecorder audit.Recorder) *Service {
	return &Service{repository: repository, academics: academicsService, audit: auditRecorder, now: time.Now}
}

func (s *Service) ListScoped(ctx context.Context, actor authz.Principal, filter ListFilter, page pagination.Request) ([]Response, int64, error) {
	if err := s.requireListScope(ctx, actor, filter); err != nil {
		return nil, 0, err
	}
	filter.Search = strings.TrimSpace(filter.Search)
	rows, total, err := s.repository.ListScoped(ctx, actor.Role, actor.UserID, filter, page)
	if err != nil {
		return nil, 0, mapResultError(err)
	}
	result := make([]Response, len(rows))
	for index, row := range rows {
		result[index] = toResponse(row, true)
	}
	return result, total, nil
}

func (s *Service) requireListScope(ctx context.Context, actor authz.Principal, filter ListFilter) error {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin), string(users.RoleTeacher)); err != nil {
		return err
	}
	if filter.ExamID != "" {
		courseID, err := s.repository.ExamCourseID(ctx, filter.ExamID)
		if err != nil {
			return mapResultError(err)
		}
		if filter.CourseID != "" && filter.CourseID != courseID {
			return apperror.New(http.StatusBadRequest, "RESULT_SCOPE_INVALID", "Ujian tidak termasuk dalam course yang dipilih")
		}
		if err := s.academics.RequireCourseManager(ctx, actor, courseID); err != nil {
			return err
		}
	} else if filter.CourseID != "" {
		if err := s.academics.RequireCourseManager(ctx, actor, filter.CourseID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) ExportReport(ctx context.Context, actor authz.Principal, filter ListFilter) ([]byte, error) {
	if err := s.requireListScope(ctx, actor, filter); err != nil {
		return nil, err
	}
	filter.Search = strings.TrimSpace(filter.Search)
	rows, err := s.repository.ExportScoped(ctx, actor.Role, actor.UserID, filter)
	if err != nil {
		return nil, mapResultError(err)
	}
	courseName, examTitle, err := s.repository.ReportScopeLabels(ctx, filter.CourseID, filter.ExamID)
	if err != nil {
		return nil, mapResultError(err)
	}
	result := make([]Response, len(rows))
	for index, row := range rows {
		result[index] = toResponse(row, true)
	}
	data, err := resultReportWorkbook(result, resultReportFilters{Search: filter.Search, CourseName: courseName, ExamTitle: examTitle}, s.now())
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "RESULT_EXPORT_FAILED", "Gagal membuat laporan hasil ujian", err)
	}
	return data, nil
}

func (s *Service) PublishByExam(ctx context.Context, actor authz.Principal, examID string) (int64, error) {
	if !actor.IsTeachingStaff() {
		return 0, apperror.New(http.StatusForbidden, "RESULT_PUBLISH_DENIED", "Hanya guru yang ditugaskan dapat mempublikasikan hasil")
	}
	courseID, err := s.repository.ExamCourseID(ctx, examID)
	if err != nil {
		return 0, mapResultError(err)
	}
	if err := s.academics.RequireCourseManager(ctx, actor, courseID); err != nil {
		return 0, err
	}
	count, err := s.repository.PublishByExam(ctx, examID, s.now().UTC())
	if err != nil {
		return 0, mapResultError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "results.published", EntityType: "exam", EntityID: examID, Metadata: map[string]any{"count": count}})
	return count, nil
}

func (s *Service) ListStudent(ctx context.Context, actor authz.Principal, page pagination.Request, searches ...string) ([]Response, int64, error) {
	if actor.Role != string(users.RoleStudent) {
		return nil, 0, apperror.New(http.StatusForbidden, "STUDENT_ONLY", "Hasil ini hanya tersedia untuk siswa")
	}
	search := ""
	if len(searches) > 0 {
		search = strings.TrimSpace(searches[0])
	}
	rows, total, err := s.repository.ListPublishedForStudent(ctx, actor.UserID, page, search)
	if err != nil {
		return nil, 0, mapResultError(err)
	}
	result := make([]Response, len(rows))
	for i, row := range rows {
		result[i] = toResponse(row, false)
	}
	return result, total, nil
}

func mapResultError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusNotFound, "RESULT_NOT_FOUND", "Hasil tidak ditemukan atau belum dipublikasikan")
	}
	return apperror.Wrap(http.StatusInternalServerError, "RESULT_READ_FAILED", "Gagal memproses hasil ujian", err)
}
