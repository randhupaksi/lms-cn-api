package governance

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"lms-cn-api/internal/authz"
	"lms-cn-api/pkg/apperror"
	"net/http"
	"strings"
	"time"
)

type governanceRepository interface {
	Exams(context.Context, int, int, string, string, string) ([]ExamReadiness, int64, error)
	UpcomingExams(context.Context, time.Time) ([]ExamReadiness, error)
	Overview(context.Context, time.Time) (Overview, []StateCount, error)
	Quality(context.Context, ...string) ([]QualityGroup, error)
	ExamAgenda(context.Context, time.Time, time.Time) ([]AgendaItem, error)
	Settings(context.Context) (Settings, error)
	History(context.Context) ([]ChangeRow, error)
	Reports(context.Context, string, string, int, int, ...string) ([]CourseReport, int64, error)
	SaveSettings(context.Context, Settings, string, string) error
}

type Service struct {
	repository governanceRepository
	now        func() time.Time
}

func NewService(repository governanceRepository) *Service {
	return &Service{repository: repository, now: time.Now}
}
func owner(actor authz.Principal) error { return actor.RequireRole("superadmin", "principal") }
func academicCoordinator(actor authz.Principal) error {
	return actor.RequireRole("superadmin", "principal", "curriculum")
}

type PublicProfile struct {
	SchoolName     string `json:"school_name"`
	Motto          string `json:"motto"`
	ContactEmail   string `json:"contact_email"`
	SupportMessage string `json:"support_message"`
}

func (s *Service) PublicProfile(ctx context.Context) (PublicProfile, error) {
	v, err := s.repository.Settings(ctx)
	return PublicProfile{SchoolName: v.SchoolName, Motto: v.Motto, ContactEmail: v.ContactEmail, SupportMessage: v.SupportMessage}, failure(err)
}
func staff(actor authz.Principal) error {
	return actor.RequireRole("superadmin", "principal", "curriculum", "admin", "teacher")
}
func failure(err error) error {
	if err == nil {
		return nil
	}
	var app *apperror.Error
	if errors.As(err, &app) {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.New(404, "GOVERNANCE_NOT_FOUND", "Data tidak ditemukan")
	}
	return apperror.Wrap(500, "GOVERNANCE_FAILED", "Data tata kelola belum dapat diproses", err)
}
func decorate(row *ExamReadiness, now time.Time) {
	row.Issues = []string{}
	if row.QuestionCount == 0 {
		row.Issues = append(row.Issues, "Belum ada soal")
	}
	if row.ParticipantCount == 0 {
		row.Issues = append(row.Issues, "Belum ada peserta")
	}
	if row.TeacherCount == 0 {
		row.Issues = append(row.Issues, "Belum ada guru aktif")
	}
	if row.InactiveParticipants > 0 {
		row.Issues = append(row.Issues, "Ada peserta nonaktif")
	}
	if row.ConflictCount > 0 {
		row.Issues = append(row.Issues, "Jadwal kelas bertabrakan")
	}
	row.Lifecycle = "running"
	if row.Status == "draft" {
		row.Lifecycle = "draft"
	} else if row.Status == "closed" || row.Status == "archived" || !row.EndsAt.After(now) {
		row.Lifecycle = "ended"
	} else if row.StartsAt.After(now) {
		row.Lifecycle = "scheduled"
	}
}
func (s *Service) Overview(ctx context.Context, a authz.Principal) (Overview, error) {
	if err := academicCoordinator(a); err != nil {
		return Overview{}, err
	}
	now := s.now().UTC()
	value, states, err := s.repository.Overview(ctx, now)
	if err != nil {
		return value, failure(err)
	}
	value.ExamStates = states
	value.Exams, err = s.repository.UpcomingExams(ctx, now)
	if err != nil {
		return value, failure(err)
	}
	for i := range value.Exams {
		decorate(&value.Exams[i], now)
	}
	value.Quality, err = s.repository.Quality(ctx)
	if err != nil {
		return value, failure(err)
	}
	value.Agenda, err = s.Agenda(ctx, a, now, now.AddDate(0, 0, 30))
	return value, err
}
func (s *Service) Exams(ctx context.Context, a authz.Principal, page, size int, search string) ([]ExamReadiness, int64, error) {
	if err := academicCoordinator(a); err != nil {
		return nil, 0, err
	}
	rows, total, err := s.repository.Exams(ctx, page, size, strings.TrimSpace(search), a.Role, a.UserID)
	for i := range rows {
		decorate(&rows[i], s.now().UTC())
	}
	return rows, total, failure(err)
}
func (s *Service) Quality(ctx context.Context, a authz.Principal) ([]QualityGroup, error) {
	if err := academicCoordinator(a); err != nil {
		return nil, err
	}
	var v []QualityGroup
	var e error
	if a.Role == "curriculum" {
		v, e = s.repository.Quality(ctx, a.Role, a.UserID)
	} else {
		v, e = s.repository.Quality(ctx)
	}
	return v, failure(e)
}
func (s *Service) Agenda(ctx context.Context, a authz.Principal, from, to time.Time) ([]AgendaItem, error) {
	if err := academicCoordinator(a); err != nil {
		return nil, err
	}
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return nil, apperror.New(422, "INVALID_DATE_RANGE", "Rentang agenda maksimal 366 hari")
	}
	exams, err := s.repository.ExamAgenda(ctx, from, to)
	if err != nil {
		return nil, failure(err)
	}
	return exams, nil
}
func (s *Service) Settings(ctx context.Context, a authz.Principal) (Settings, error) {
	if err := owner(a); err != nil {
		return Settings{}, err
	}
	v, e := s.repository.Settings(ctx)
	return v, failure(e)
}
func (s *Service) SaveSettings(ctx context.Context, a authz.Principal, input SettingsInput) error {
	if err := owner(a); err != nil {
		return err
	}
	if len([]rune(strings.TrimSpace(input.Reason))) < 10 {
		return apperror.New(422, "SETTINGS_REASON_REQUIRED", "Alasan perubahan minimal 10 karakter")
	}
	if len([]rune(strings.TrimSpace(input.SchoolName))) < 2 {
		return apperror.New(http.StatusUnprocessableEntity, "INVALID_SCHOOL_NAME", "Nama sekolah wajib diisi")
	}
	value := Settings{ID: 1, SchoolName: strings.TrimSpace(input.SchoolName), Motto: strings.TrimSpace(input.Motto), ContactEmail: strings.TrimSpace(input.ContactEmail), SupportMessage: strings.TrimSpace(input.SupportMessage), PassingReference: input.PassingReference, Version: input.Version, UpdatedAt: s.now().UTC()}
	return failure(s.repository.SaveSettings(ctx, value, a.UserID, strings.TrimSpace(input.Reason)))
}
func (s *Service) History(ctx context.Context, a authz.Principal) ([]ChangeRow, error) {
	if err := owner(a); err != nil {
		return nil, err
	}
	v, e := s.repository.History(ctx)
	return v, failure(e)
}
func (s *Service) Reports(ctx context.Context, a authz.Principal, year, classID string, page, size int) ([]CourseReport, int64, error) {
	if err := academicCoordinator(a); err != nil {
		return nil, 0, err
	}
	v, n, e := s.repository.Reports(ctx, year, classID, page, size, a.Role, a.UserID)
	return v, n, failure(e)
}
