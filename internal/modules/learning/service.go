package learning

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

	"github.com/google/uuid"
)

var schoolTimezone = time.FixedZone("Asia/Jakarta", 7*60*60)

type Service struct {
	repository *Repository
	academics  academics.CourseAccess
	audit      audit.Recorder
	now        func() time.Time
}

func NewService(repository *Repository, academicsService academics.CourseAccess, auditRecorder audit.Recorder) *Service {
	return &Service{repository: repository, academics: academicsService, audit: auditRecorder, now: time.Now}
}

func (s *Service) ListAnnouncements(ctx context.Context, actor authz.Principal, courseID string, page pagination.Request) ([]AnnouncementResponse, int64, error) {
	if err := s.requireReadScope(ctx, actor, courseID); err != nil {
		return nil, 0, err
	}
	rows, total, err := s.repository.ListAnnouncements(ctx, courseID, actor.Role, actor.UserID, page, s.now().UTC())
	if err != nil {
		return nil, 0, apperror.Wrap(http.StatusInternalServerError, "ANNOUNCEMENTS_READ_FAILED", "Gagal memuat pengumuman", err)
	}
	result := make([]AnnouncementResponse, len(rows))
	for i := range rows {
		result[i] = toAnnouncementResponse(rows[i])
	}
	return result, total, nil
}

func (s *Service) CreateAnnouncement(ctx context.Context, actor authz.Principal, request AnnouncementWriteRequest) (AnnouncementResponse, error) {
	if !actor.IsTeachingStaff() {
		return AnnouncementResponse{}, apperror.New(http.StatusForbidden, "ANNOUNCEMENT_WRITE_DENIED", "Hanya guru yang ditugaskan dapat membuat pengumuman course")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, request.CourseID); err != nil {
		return AnnouncementResponse{}, err
	}
	if err := validateAnnouncement(request, s.now().UTC()); err != nil {
		return AnnouncementResponse{}, err
	}
	announcement := Announcement{ID: uuid.NewString(), CourseID: request.CourseID, AuthorID: actor.UserID, Title: strings.TrimSpace(request.Title), Body: strings.TrimSpace(request.Body), Priority: request.Priority, Status: AnnouncementDraft, ScheduledAt: request.ScheduledAt}
	if err := s.repository.CreateAnnouncement(ctx, &announcement); err != nil {
		return AnnouncementResponse{}, apperror.Wrap(http.StatusInternalServerError, "ANNOUNCEMENT_CREATE_FAILED", "Gagal membuat pengumuman", err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "announcement.created", EntityType: "course_announcement", EntityID: announcement.ID})
	return toAnnouncementResponse(announcementRow{Announcement: announcement}), nil
}

func (s *Service) UpdateAnnouncement(ctx context.Context, actor authz.Principal, id string, request AnnouncementWriteRequest) (AnnouncementResponse, error) {
	if !actor.IsTeachingStaff() {
		return AnnouncementResponse{}, apperror.New(http.StatusForbidden, "ANNOUNCEMENT_WRITE_DENIED", "Hanya guru yang ditugaskan dapat mengelola pengumuman course")
	}
	current, err := s.repository.FindAnnouncement(ctx, id)
	if err != nil {
		return AnnouncementResponse{}, mapAnnouncementError(err)
	}
	if request.CourseID != current.CourseID {
		return AnnouncementResponse{}, apperror.New(http.StatusConflict, "ANNOUNCEMENT_COURSE_IMMUTABLE", "Course pengumuman tidak dapat dipindahkan")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, current.CourseID); err != nil {
		return AnnouncementResponse{}, err
	}
	if err := validateAnnouncement(request, s.now().UTC()); err != nil {
		return AnnouncementResponse{}, err
	}
	updated, err := s.repository.UpdateDraft(ctx, id, func(announcement *Announcement) {
		announcement.Title = request.Title
		announcement.Body = request.Body
		announcement.Priority = request.Priority
		announcement.ScheduledAt = request.ScheduledAt
	})
	if err != nil {
		return AnnouncementResponse{}, mapAnnouncementError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "announcement.updated", EntityType: "course_announcement", EntityID: id})
	return toAnnouncementResponse(announcementRow{Announcement: updated, CourseName: current.CourseName}), nil
}

func (s *Service) PublishAnnouncement(ctx context.Context, actor authz.Principal, id string) error {
	announcement, err := s.repository.FindAnnouncement(ctx, id)
	if err != nil {
		return mapAnnouncementError(err)
	}
	if !actor.IsTeachingStaff() {
		return apperror.New(http.StatusForbidden, "ANNOUNCEMENT_WRITE_DENIED", "Hanya guru yang ditugaskan dapat mengelola pengumuman course")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, announcement.CourseID); err != nil {
		return err
	}
	if err := s.repository.Publish(ctx, id, s.now().UTC()); err != nil {
		return mapAnnouncementError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "announcement.published", EntityType: "course_announcement", EntityID: id})
	return nil
}

func (s *Service) Calendar(ctx context.Context, actor authz.Principal, from, to string) ([]CalendarEvent, error) {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin), string(users.RoleTeacher), string(users.RoleStudent)); err != nil {
		return nil, err
	}
	startDate, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil, apperror.New(http.StatusBadRequest, "LEARNING_CALENDAR_RANGE_INVALID", "Tanggal awal kalender harus menggunakan format YYYY-MM-DD")
	}
	endDate, err := time.Parse(time.DateOnly, to)
	if err != nil {
		return nil, apperror.New(http.StatusBadRequest, "LEARNING_CALENDAR_RANGE_INVALID", "Tanggal akhir kalender harus menggunakan format YYYY-MM-DD")
	}
	if endDate.Before(startDate) || endDate.Sub(startDate) > 89*24*time.Hour {
		return nil, apperror.New(http.StatusBadRequest, "LEARNING_CALENDAR_RANGE_INVALID", "Rentang kalender harus berurutan dan maksimal 90 hari")
	}
	start := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, schoolTimezone).UTC()
	endExclusive := time.Date(endDate.Year(), endDate.Month(), endDate.Day(), 0, 0, 0, 0, schoolTimezone).AddDate(0, 0, 1).UTC()
	events, err := s.repository.Calendar(ctx, actor.Role, actor.UserID, start, endExclusive)
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "LEARNING_CALENDAR_READ_FAILED", "Gagal memuat kalender belajar", err)
	}
	return events, nil
}

func (s *Service) requireReadScope(ctx context.Context, actor authz.Principal, courseID string) error {
	if courseID != "" {
		if actor.Role == string(users.RoleStudent) {
			return s.academics.RequireCourseStudent(ctx, actor, courseID)
		}
		if actor.IsSchoolAdmin() {
			return nil
		}
		return s.academics.RequireCourseManager(ctx, actor, courseID)
	}
	return actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin), string(users.RoleTeacher), string(users.RoleStudent))
}

func validateAnnouncement(request AnnouncementWriteRequest, now time.Time) error {
	if strings.TrimSpace(request.Title) == "" || strings.TrimSpace(request.Body) == "" {
		return apperror.New(http.StatusUnprocessableEntity, "ANNOUNCEMENT_CONTENT_REQUIRED", "Judul dan isi pengumuman wajib diisi")
	}
	if request.Priority != "normal" && request.Priority != "important" {
		return apperror.New(http.StatusUnprocessableEntity, "ANNOUNCEMENT_PRIORITY_INVALID", "Prioritas pengumuman tidak valid")
	}
	if request.ScheduledAt != nil && !request.ScheduledAt.After(now) {
		return apperror.New(http.StatusUnprocessableEntity, "ANNOUNCEMENT_SCHEDULE_INVALID", "Waktu pengumuman terjadwal harus berada di masa depan")
	}
	return nil
}

func mapAnnouncementError(err error) error {
	switch {
	case errors.Is(err, ErrAnnouncementNotFound):
		return apperror.New(http.StatusNotFound, "ANNOUNCEMENT_NOT_FOUND", "Pengumuman tidak ditemukan")
	case errors.Is(err, ErrAnnouncementLocked):
		return apperror.New(http.StatusConflict, "ANNOUNCEMENT_LOCKED", "Pengumuman yang sudah dipublikasikan tidak dapat diubah")
	default:
		return apperror.Wrap(http.StatusInternalServerError, "ANNOUNCEMENT_FAILED", "Gagal memproses pengumuman", err)
	}
}
