package schedules

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/recordid"
)

type Service struct {
	repository *Repository
	audit      audit.Recorder
}

func NewService(repository *Repository, auditRecorder audit.Recorder) *Service {
	return &Service{repository: repository, audit: auditRecorder}
}

func requireManager(actor authz.Principal) error {
	return actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin))
}

func (s *Service) ListPlans(ctx context.Context, actor authz.Principal) ([]PlanResponse, error) {
	if err := requireManager(actor); err != nil {
		return nil, err
	}
	values, err := s.repository.ListPlans(ctx)
	if err != nil {
		return nil, readError(err)
	}
	return values, nil
}

func (s *Service) ListCourseOptions(ctx context.Context, actor authz.Principal) ([]ScheduleCourseOption, error) {
	if err := requireManager(actor); err != nil {
		return nil, err
	}
	values, err := s.repository.ListCourseOptions(ctx)
	if err != nil {
		return nil, readError(err)
	}
	return values, nil
}

func (s *Service) ListCourseTeachers(ctx context.Context, actor authz.Principal, courseID string) ([]ScheduleTeacherSummary, error) {
	if err := requireManager(actor); err != nil {
		return nil, err
	}
	if !uuidValidate(courseID) {
		return nil, invalidSchedule("Course yang dipilih tidak valid.")
	}
	values, err := s.repository.ListCourseTeachers(ctx, courseID)
	if err != nil {
		return nil, mapScheduleError(err)
	}
	return values, nil
}

func (s *Service) SavePlan(ctx context.Context, actor authz.Principal, request SavePlanRequest, replaceID string) (PlanResponse, error) {
	if err := requireManager(actor); err != nil {
		return PlanResponse{}, err
	}
	draft, err := validatePlanInput(request)
	if err != nil {
		return PlanResponse{}, err
	}
	draft.ID, draft.ActorID = recordid.New(), actor.UserID
	if err := s.repository.SavePlan(ctx, draft, replaceID); err != nil {
		return PlanResponse{}, mapScheduleError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "schedule.plan_saved", EntityType: "course_schedule_plan", EntityID: draft.ID, Metadata: map[string]any{"course_id": draft.CourseID, "teacher_id": draft.TeacherID, "slot_count": len(draft.Slots)}})
	values, err := s.repository.ListPlans(ctx)
	if err != nil {
		return PlanResponse{}, readError(err)
	}
	for _, value := range values {
		if value.ID == draft.ID {
			return value, nil
		}
	}
	return PlanResponse{}, readError(ErrNotFound)
}

func (s *Service) SetPlanActive(ctx context.Context, actor authz.Principal, id string, active bool) error {
	if err := requireManager(actor); err != nil {
		return err
	}
	if active {
		return apperror.New(http.StatusUnprocessableEntity, "SCHEDULE_RECREATE_REQUIRED", "Jadwal lama tidak dapat diaktifkan kembali. Buat versi jadwal baru dengan tanggal mulai yang akan datang.")
	}
	if err := s.repository.SetPlanActive(ctx, id, false); err != nil {
		return mapScheduleError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "schedule.plan_deactivated", EntityType: "course_schedule_plan", EntityID: id})
	return nil
}

func (s *Service) ListHolidays(ctx context.Context, actor authz.Principal) ([]HolidayResponse, error) {
	if err := requireManager(actor); err != nil {
		return nil, err
	}
	values, err := s.repository.ListHolidays(ctx)
	if err != nil {
		return nil, readError(err)
	}
	return values, nil
}

func (s *Service) CreateHoliday(ctx context.Context, actor authz.Principal, request CreateHolidayRequest) (HolidayResponse, error) {
	if err := requireManager(actor); err != nil {
		return HolidayResponse{}, err
	}
	name := strings.TrimSpace(request.Name)
	starts, _ := parseDate(request.StartsOn)
	ends, _ := parseDate(request.EndsOn)
	if name == "" || ends.Before(starts) {
		return HolidayResponse{}, invalidSchedule("Periksa nama dan rentang tanggal hari libur.")
	}
	value := SchoolHoliday{ID: recordid.New(), Name: name, StartsOn: starts, EndsOn: ends, IsActive: true, CreatedBy: &actor.UserID}
	if err := s.repository.CreateHoliday(ctx, value); err != nil {
		return HolidayResponse{}, mapScheduleError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "schedule.holiday_created", EntityType: "school_holiday", EntityID: value.ID})
	return HolidayResponse{ID: value.ID, Name: value.Name, StartsOn: value.StartsOn.Format("2006-01-02"), EndsOn: value.EndsOn.Format("2006-01-02"), IsActive: true}, nil
}

func (s *Service) SetHolidayActive(ctx context.Context, actor authz.Principal, id string, active bool) error {
	if err := requireManager(actor); err != nil {
		return err
	}
	if err := s.repository.SetHolidayActive(ctx, id, active); err != nil {
		return mapScheduleError(err)
	}
	action := "schedule.holiday_deactivated"
	if active {
		action = "schedule.holiday_activated"
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: action, EntityType: "school_holiday", EntityID: id})
	return nil
}

func (s *Service) ListOverrides(ctx context.Context, actor authz.Principal) ([]OverrideResponse, error) {
	if err := requireManager(actor); err != nil {
		return nil, err
	}
	values, err := s.repository.ListOverrides(ctx)
	if err != nil {
		return nil, readError(err)
	}
	return values, nil
}

func (s *Service) SaveOverride(ctx context.Context, actor authz.Principal, request SaveOverrideRequest) (OverrideResponse, error) {
	if err := requireManager(actor); err != nil {
		return OverrideResponse{}, err
	}
	value, err := validateOverrideInput(request)
	if err != nil {
		return OverrideResponse{}, err
	}
	saved, err := s.repository.SaveOverride(ctx, value, actor.UserID)
	if err != nil {
		return OverrideResponse{}, mapScheduleError(err)
	}
	value = saved
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "schedule.override_saved", EntityType: "course_schedule_override", EntityID: value.ID, Metadata: map[string]any{"slot_id": value.SlotID, "date": value.OriginalDate.Format("2006-01-02"), "type": value.OverrideType}})
	values, err := s.repository.overrideRows(ctx, value.ID, "")
	if err != nil {
		return OverrideResponse{}, readError(err)
	}
	if len(values) == 0 {
		return OverrideResponse{}, readError(ErrNotFound)
	}
	return values[0].response(), nil
}

func (s *Service) SetOverrideStatus(ctx context.Context, actor authz.Principal, id, status string) error {
	if err := requireManager(actor); err != nil {
		return err
	}
	if status != "cancelled" {
		return invalidSchedule("Override yang dibatalkan tidak dapat dipulihkan. Buat perubahan jadwal baru agar histori tetap utuh.")
	}
	if err := s.repository.SetOverrideStatus(ctx, id, actor.UserID, status); err != nil {
		return mapScheduleError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "schedule.override_cancelled", EntityType: "course_schedule_override", EntityID: id})
	return nil
}

func (s *Service) OverrideHistory(ctx context.Context, actor authz.Principal, id string) ([]OverrideEventResponse, error) {
	if err := requireManager(actor); err != nil {
		return nil, err
	}
	values, err := s.repository.OverrideHistory(ctx, id)
	if err != nil {
		return nil, mapScheduleError(err)
	}
	return values, nil
}

func (s *Service) TeacherOccurrences(ctx context.Context, actor authz.Principal, fromValue, untilValue string) ([]TeacherOccurrenceResponse, error) {
	if err := actor.RequireRole(string(users.RoleTeacher)); err != nil {
		return nil, err
	}
	if strings.TrimSpace(actor.UserID) == "" {
		return nil, apperror.New(http.StatusForbidden, "SCHEDULE_ACCESS_DENIED", "Jadwal mengajar tidak tersedia untuk akun ini")
	}
	from, until, err := scheduleWindow(fromValue, untilValue)
	if err != nil {
		return nil, err
	}
	values, err := s.repository.TeacherOccurrences(ctx, actor.UserID, from, until)
	if err != nil {
		return nil, readError(err)
	}
	return values, nil
}

func validatePlanInput(request SavePlanRequest) (planDraft, error) {
	if !uuidValidate(request.CourseID) || !uuidValidate(request.TeacherID) {
		return planDraft{}, invalidSchedule("Pilih course dan guru yang valid.")
	}
	from, err := parseDate(request.EffectiveFrom)
	if err != nil {
		return planDraft{}, invalidSchedule("Tanggal mulai jadwal tidak valid.")
	}
	var until *time.Time
	if strings.TrimSpace(request.EffectiveUntil) != "" {
		parsed, parseErr := parseDate(request.EffectiveUntil)
		if parseErr != nil {
			return planDraft{}, invalidSchedule("Tanggal akhir jadwal tidak valid.")
		}
		until = &parsed
	}
	if until != nil && until.Before(from) {
		return planDraft{}, invalidSchedule("Tanggal akhir harus sama dengan atau setelah tanggal mulai.")
	}
	if len(request.Slots) == 0 || len(request.Slots) > 42 {
		return planDraft{}, invalidSchedule("Tambahkan minimal satu slot jadwal.")
	}
	seen := make([]SlotInput, 0, len(request.Slots))
	for _, slot := range request.Slots {
		if slot.Weekday < 1 || slot.Weekday > 7 {
			return planDraft{}, invalidSchedule("Pilih hari yang valid untuk setiap slot.")
		}
		start, parseStart := time.Parse("15:04", slot.StartsAt)
		end, parseEnd := time.Parse("15:04", slot.EndsAt)
		if parseStart != nil || parseEnd != nil || !end.After(start) {
			return planDraft{}, invalidSchedule("Jam selesai harus setelah jam mulai dan menggunakan format WIB.")
		}
		for _, other := range seen {
			if other.Weekday == slot.Weekday && timesOverlap(slot.StartsAt, slot.EndsAt, other.StartsAt, other.EndsAt) {
				return planDraft{}, invalidSchedule("Ada slot pada hari yang sama dengan jam bertumpuk. Slot yang berurutan langsung tetap diperbolehkan.")
			}
		}
		seen = append(seen, slot)
	}
	return planDraft{CourseID: request.CourseID, TeacherID: request.TeacherID, EffectiveFrom: from, EffectiveUntil: until, Slots: seen}, nil
}

func validateOverrideInput(request SaveOverrideRequest) (ScheduleOverride, error) {
	if !uuidValidate(request.SlotID) {
		return ScheduleOverride{}, invalidSchedule("Pilih slot jadwal yang valid.")
	}
	original, err := parseDate(request.OriginalDate)
	if err != nil {
		return ScheduleOverride{}, invalidSchedule("Tanggal pertemuan asal tidak valid.")
	}
	reason := strings.TrimSpace(request.Reason)
	if reason == "" {
		return ScheduleOverride{}, invalidSchedule("Tuliskan alasan perubahan jadwal.")
	}
	value := ScheduleOverride{SlotID: request.SlotID, OriginalDate: original, OverrideType: request.OverrideType, Reason: reason}
	switch request.OverrideType {
	case "cancelled":
		if request.ReplacementDate != "" || request.ReplacementStartsAt != "" || request.ReplacementEndsAt != "" || request.SubstituteTeacherID != "" {
			return ScheduleOverride{}, invalidSchedule("Pertemuan yang dibatalkan tidak memerlukan jadwal pengganti.")
		}
	case "rescheduled":
		date, parseDateErr := parseDate(request.ReplacementDate)
		if parseDateErr != nil {
			return ScheduleOverride{}, invalidSchedule("Tanggal pengganti tidak valid.")
		}
		start, parseStart := time.Parse("15:04", request.ReplacementStartsAt)
		end, parseEnd := time.Parse("15:04", request.ReplacementEndsAt)
		if parseStart != nil || parseEnd != nil || !end.After(start) || request.SubstituteTeacherID != "" {
			return ScheduleOverride{}, invalidSchedule("Isi jam pengganti dengan benar. Jam selesai harus setelah jam mulai.")
		}
		startText, endText := request.ReplacementStartsAt, request.ReplacementEndsAt
		value.ReplacementDate = &date
		value.ReplacementStartsAt = &startText
		value.ReplacementEndsAt = &endText
	case "substitute":
		if !uuidValidate(request.SubstituteTeacherID) || request.ReplacementDate != "" || request.ReplacementStartsAt != "" || request.ReplacementEndsAt != "" {
			return ScheduleOverride{}, invalidSchedule("Pilih guru pengganti yang valid. Waktu pertemuan mengikuti slot asal.")
		}
		value.SubstituteTeacherID = &request.SubstituteTeacherID
	default:
		return ScheduleOverride{}, invalidSchedule("Pilih jenis perubahan jadwal yang valid.")
	}
	return value, nil
}

func scheduleWindow(fromValue, untilValue string) (time.Time, time.Time, error) {
	from := dateOnly(time.Now().In(jakartaLocation()))
	var err error
	if fromValue != "" {
		from, err = parseDate(fromValue)
		if err != nil {
			return time.Time{}, time.Time{}, invalidSchedule("Tanggal awal tampilan jadwal tidak valid.")
		}
	}
	until := from.AddDate(0, 0, 13)
	if untilValue != "" {
		until, err = parseDate(untilValue)
		if err != nil {
			return time.Time{}, time.Time{}, invalidSchedule("Tanggal akhir tampilan jadwal tidak valid.")
		}
	}
	if until.Before(from) || until.Sub(from) > 90*24*time.Hour {
		return time.Time{}, time.Time{}, invalidSchedule("Rentang jadwal harus berurutan dan tidak lebih dari 90 hari.")
	}
	return from, until, nil
}

func uuidValidate(value string) bool { _, err := recordid.Normalize(value); return err == nil }
func invalidSchedule(message string) error {
	return apperror.New(http.StatusUnprocessableEntity, "INVALID_SCHEDULE", message)
}
func mapScheduleError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperror.New(http.StatusNotFound, "SCHEDULE_NOT_FOUND", "Jadwal atau perubahan tanggal tidak ditemukan.")
	case errors.Is(err, ErrConflict):
		return apperror.New(http.StatusConflict, "SCHEDULE_CONFLICT", "Jadwal bertabrakan dengan guru atau kelas lain pada tahun ajaran yang sama.")
	case errors.Is(err, ErrDuplicate):
		return apperror.New(http.StatusConflict, "SCHEDULE_DUPLICATE", "Data jadwal dengan konteks dan tanggal tersebut sudah aktif.")
	case errors.Is(err, ErrHistoricalEdit):
		return apperror.New(http.StatusConflict, "SCHEDULE_HISTORY_PROTECTED", "Jadwal yang sudah berjalan hanya dapat diubah dengan tanggal efektif baru di masa mendatang.")
	case errors.Is(err, ErrInvalidContext):
		return apperror.New(http.StatusUnprocessableEntity, "INVALID_SCHEDULE_CONTEXT", "Course, guru, tahun ajaran, tanggal, atau slot tidak aktif maupun tidak saling sesuai.")
	default:
		return apperror.Wrap(http.StatusInternalServerError, "SCHEDULE_FAILED", "Perubahan jadwal belum dapat diproses.", err)
	}
}
func readError(err error) error {
	return apperror.Wrap(http.StatusInternalServerError, "SCHEDULE_READ_FAILED", "Data jadwal belum dapat dimuat.", err)
}
