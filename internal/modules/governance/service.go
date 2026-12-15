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
	SystemReport(context.Context, SystemReportQuery) (SystemReport, error)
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

func (s *Service) SystemReport(ctx context.Context, a authz.Principal, yearID, classID string, months, page, pageSize int) (SystemReport, error) {
	if err := a.RequireRole("admin", "superadmin"); err != nil {
		return SystemReport{}, err
	}
	if months != 6 && months != 12 {
		return SystemReport{}, apperror.New(http.StatusUnprocessableEntity, "INVALID_REPORT_PERIOD", "Periode laporan harus 6 atau 12 bulan")
	}
	if page < 1 || pageSize < 1 || pageSize > 100 {
		return SystemReport{}, apperror.New(http.StatusUnprocessableEntity, "INVALID_REPORT_PAGINATION", "Pagination laporan tidak valid")
	}

	now := s.now().UTC()
	zone := time.FixedZone("Asia/Jakarta", 7*60*60)
	localNow := now.In(zone)
	currentMonth := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, zone)
	from := currentMonth.AddDate(0, -(months - 1), 0)
	to := currentMonth.AddDate(0, 1, 0)
	query := SystemReportQuery{
		Now: now, From: from.UTC(), To: to.UTC(), YearID: strings.TrimSpace(yearID),
		ClassID: strings.TrimSpace(classID), Page: page, PageSize: pageSize,
	}
	report, err := s.repository.SystemReport(ctx, query)
	if err != nil {
		return SystemReport{}, failure(err)
	}
	report.GeneratedAt = now
	report.Period = SystemReportPeriod{Months: months, FromMonth: from.Format("2006-01"), ToMonth: localNow.Format("2006-01")}
	report.ActivityTrend = completeSystemReportTrend(report.ActivityTrend, from, months)
	report.MonthlyAccounts = completeSystemReportMonthlyAccounts(report.MonthlyAccounts, from, months)
	if report.RoleCounts == nil {
		report.RoleCounts = []RoleCount{}
	}
	if report.ExamStates == nil {
		report.ExamStates = []StateCount{}
	}
	if report.ContentStates == nil {
		report.ContentStates = []SystemReportContentState{}
	}
	if report.SubmissionStates == nil {
		report.SubmissionStates = []SystemReportSubmissionState{}
	}
	if report.ScoreBands == nil {
		report.ScoreBands = []SystemReportScoreBand{}
	}
	if report.Classes == nil {
		report.Classes = []SystemReportClassRow{}
	}
	if report.CourseActivity == nil {
		report.CourseActivity = []SystemReportCourseActivity{}
	}
	if report.Courses == nil {
		report.Courses = []CourseReport{}
	}
	report.CourseMeta.Page = page
	report.CourseMeta.PageSize = pageSize
	if report.CourseMeta.Total > 0 {
		report.CourseMeta.TotalPages = int((report.CourseMeta.Total + int64(pageSize) - 1) / int64(pageSize))
	} else {
		report.CourseMeta.TotalPages = 1
	}
	for _, item := range report.RoleCounts {
		report.Summary.ActiveUsers += item.Active
		report.Summary.InactiveUsers += item.Inactive
	}
	return report, nil
}

func (s *Service) ExportSystemReport(ctx context.Context, a authz.Principal, yearID, classID string, months int) ([]byte, error) {
	report, err := s.SystemReport(ctx, a, yearID, classID, months, 1, 100)
	if err != nil {
		return nil, err
	}

	courses, total, err := s.repository.Reports(ctx, strings.TrimSpace(yearID), strings.TrimSpace(classID), 1, 10001)
	if err != nil {
		return nil, failure(err)
	}
	if total > 10000 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "EXPORT_TOO_LARGE", "Persempit filter agar laporan tidak melebihi 10.000 course")
	}
	report.Courses = courses
	yearName, className := "", ""
	if len(report.Classes) > 0 {
		yearName = report.Classes[0].YearName
		if strings.TrimSpace(classID) != "" {
			className = report.Classes[0].Name
		}
	}
	if yearName == "" && len(courses) > 0 {
		yearName = courses[0].YearName
	}
	if className == "" && len(courses) > 0 && strings.TrimSpace(classID) != "" {
		className = courses[0].ClassName
	}
	if yearName == "" && strings.TrimSpace(yearID) != "" {
		yearName = "ID: " + strings.TrimSpace(yearID)
	}
	if className == "" && strings.TrimSpace(classID) != "" {
		className = "ID: " + strings.TrimSpace(classID)
	}
	return systemReportWorkbook(report, yearName, className)
}

func completeSystemReportTrend(rows []SystemReportActivityPoint, from time.Time, months int) []SystemReportActivityPoint {
	byMonth := make(map[string]SystemReportActivityPoint, len(rows))
	for _, row := range rows {
		byMonth[row.Month] = row
	}
	zone := from.Location()
	if zone == nil {
		zone = time.FixedZone("Asia/Jakarta", 7*60*60)
	}
	first := from.In(zone)
	trend := make([]SystemReportActivityPoint, 0, months)
	for index := 0; index < months; index++ {
		month := first.AddDate(0, index, 0).Format("2006-01")
		point := byMonth[month]
		point.Month = month
		trend = append(trend, point)
	}
	return trend
}

func completeSystemReportMonthlyAccounts(rows []SystemReportMonthlyAccounts, from time.Time, months int) []SystemReportMonthlyAccounts {
	byMonth := make(map[string]SystemReportMonthlyAccounts, len(rows))
	for _, row := range rows {
		byMonth[row.Month] = row
	}
	zone := from.Location()
	if zone == nil {
		zone = time.FixedZone("Asia/Jakarta", 7*60*60)
	}
	first := from.In(zone)
	trend := make([]SystemReportMonthlyAccounts, 0, months)
	for index := 0; index < months; index++ {
		month := first.AddDate(0, index, 0).Format("2006-01")
		point := byMonth[month]
		point.Month = month
		trend = append(trend, point)
	}
	return trend
}
