package questions

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/recordid"

	"github.com/google/uuid"
)

type Service struct {
	repository *Repository
	academics  academics.CourseManagerAccess
	audit      audit.Recorder
}

func NewService(repository *Repository, academicsService academics.CourseManagerAccess, auditRecorder audit.Recorder) *Service {
	return &Service{repository: repository, academics: academicsService, audit: auditRecorder}
}

func (s *Service) WorkbookTemplate(actor authz.Principal) ([]byte, error) {
	if !actor.IsTeachingStaff() {
		return nil, apperror.New(http.StatusForbidden, "QUESTION_WORKBOOK_DENIED", "Template impor soal hanya tersedia untuk guru dan kurikulum")
	}
	data, err := questionTemplateWorkbook()
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "QUESTION_WORKBOOK_TEMPLATE_FAILED", "Template soal belum dapat dibuat", err)
	}
	return data, nil
}

func (s *Service) PreviewWorkbook(ctx context.Context, actor authz.Principal, courseID string, data []byte) (WorkbookPreview, error) {
	if err := s.requireWorkbookManager(ctx, actor, courseID); err != nil {
		return WorkbookPreview{}, err
	}
	preview, _, err := parseQuestionWorkbook(data)
	if err != nil {
		return WorkbookPreview{}, apperror.New(http.StatusUnprocessableEntity, "QUESTION_WORKBOOK_INVALID", err.Error())
	}
	existing, err := s.repository.ExistingQuestionFingerprints(ctx, courseID)
	if err != nil {
		return WorkbookPreview{}, apperror.Wrap(http.StatusInternalServerError, "QUESTION_WORKBOOK_PREVIEW_FAILED", "Bank soal belum dapat diperiksa", err)
	}
	for index := range preview.Rows {
		row := &preview.Rows[index]
		if !row.Valid {
			continue
		}
		fingerprint := questionFingerprint(row.Stem, row.Options)
		if _, duplicate := existing[fingerprint]; duplicate {
			row.Valid = false
			row.Issues = append(row.Issues, WorkbookIssue{Field: "Pertanyaan", Message: "Soal dengan pertanyaan dan opsi yang sama sudah ada di Bank Soal course ini."})
		}
	}
	updatePreviewCounts(&preview)
	return preview, nil
}

func (s *Service) ImportWorkbook(ctx context.Context, actor authz.Principal, courseID, idempotencyKey string, data []byte) (WorkbookImportSummary, error) {
	if err := s.requireWorkbookManager(ctx, actor, courseID); err != nil {
		return WorkbookImportSummary{}, err
	}
	if _, err := uuid.Parse(strings.TrimSpace(idempotencyKey)); err != nil {
		return WorkbookImportSummary{}, apperror.New(http.StatusBadRequest, "QUESTION_WORKBOOK_IDEMPOTENCY_REQUIRED", "Kunci impor yang valid wajib dikirim")
	}
	preview, questions, err := parseQuestionWorkbook(data)
	if err != nil {
		return WorkbookImportSummary{}, apperror.New(http.StatusUnprocessableEntity, "QUESTION_WORKBOOK_INVALID", err.Error())
	}
	if !preview.Importable {
		return WorkbookImportSummary{}, apperror.New(http.StatusUnprocessableEntity, "QUESTION_WORKBOOK_ROWS_INVALID", "Semua baris harus valid sebelum impor dapat disimpan")
	}
	for index := range questions {
		questions[index].CourseID = courseID
		questions[index].AuthorID = actor.UserID
	}
	count, replayed, err := s.repository.ImportQuestionBatch(ctx, courseID, actor.UserID, idempotencyKey, workbookDigest(data), questions)
	if errors.Is(err, ErrImportDuplicate) {
		return WorkbookImportSummary{}, apperror.New(http.StatusConflict, "QUESTION_WORKBOOK_DUPLICATE", "Ada soal yang sudah terdapat di Bank Soal course ini")
	}
	if errors.Is(err, ErrImportIdempotencyConflict) {
		return WorkbookImportSummary{}, apperror.New(http.StatusConflict, "QUESTION_WORKBOOK_IDEMPOTENCY_CONFLICT", "Kunci impor sudah digunakan untuk workbook yang berbeda")
	}
	if err != nil {
		return WorkbookImportSummary{}, apperror.Wrap(http.StatusInternalServerError, "QUESTION_WORKBOOK_IMPORT_FAILED", "Soal belum dapat disimpan", err)
	}
	if !replayed {
		audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "question.workbook_imported", EntityType: "course", EntityID: courseID, Metadata: map[string]any{"questions": count}})
	}
	return WorkbookImportSummary{Questions: count, Replayed: replayed}, nil
}

func (s *Service) requireWorkbookManager(ctx context.Context, actor authz.Principal, courseID string) error {
	if !actor.IsTeachingStaff() {
		return apperror.New(http.StatusForbidden, "QUESTION_WORKBOOK_DENIED", "Impor soal hanya dapat dikelola guru dan kurikulum")
	}
	if strings.TrimSpace(courseID) == "" {
		return apperror.New(http.StatusBadRequest, "COURSE_ID_REQUIRED", "Pilih course untuk mengimpor soal")
	}
	return s.academics.RequireCourseManager(ctx, actor, courseID)
}

type WorkbookImportSummary struct {
	Questions int  `json:"questions"`
	Replayed  bool `json:"replayed"`
}

func (s *Service) Create(ctx context.Context, actor authz.Principal, request WriteRequest) (Response, error) {
	if !actor.IsTeachingStaff() {
		return Response{}, apperror.New(http.StatusForbidden, "QUESTION_WRITE_DENIED", "Hanya guru yang ditugaskan dapat membuat soal")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, request.CourseID); err != nil {
		return Response{}, err
	}
	if err := validateOptions(request.Options); err != nil {
		return Response{}, err
	}
	question := Question{
		ID: recordid.New(), CourseID: request.CourseID, AuthorID: actor.UserID,
		Type: request.Type, Stem: strings.TrimSpace(request.Stem), DefaultPoints: request.DefaultPoints,
		Explanation: strings.TrimSpace(request.Explanation),
		Category:    strings.TrimSpace(request.Category), Tags: normalizeTags(request.Tags),
		Status: "active", Version: 1,
	}
	question.Options = buildOptions(question.ID, request.Options)
	if err := s.repository.Create(ctx, &question); err != nil {
		return Response{}, apperror.Wrap(http.StatusInternalServerError, "QUESTION_CREATE_FAILED", "Gagal membuat soal", err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "question.created", EntityType: "question", EntityID: question.ID})
	return toResponse(question), nil
}

func (s *Service) List(ctx context.Context, actor authz.Principal, courseID string, page pagination.Request, filter ListFilter) ([]Response, int64, error) {
	if actor.Role == string(users.RolePrincipal) {
		return nil, 0, apperror.New(http.StatusForbidden, "QUESTION_ACCESS_DENIED", "Bank soal tidak tersedia untuk akun ini")
	}
	if courseID != "" {
		if err := s.academics.RequireCourseManager(ctx, actor, courseID); err != nil {
			return nil, 0, err
		}
	} else if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RoleAdmin), string(users.RoleTeacher), string(users.RoleCurriculum)); err != nil {
		return nil, 0, err
	}
	filter.Category = strings.TrimSpace(filter.Category)
	filter.Tag = strings.ToLower(strings.TrimSpace(filter.Tag))
	filter.Search = strings.TrimSpace(filter.Search)
	if filter.Status != "" && filter.Status != "active" && filter.Status != "archived" {
		return nil, 0, apperror.New(http.StatusBadRequest, "QUESTION_STATUS_INVALID", "Status soal tidak valid")
	}
	values, total, err := s.repository.List(ctx, courseID, page, filter, actor.Role, actor.UserID)
	if err != nil {
		return nil, 0, apperror.Wrap(http.StatusInternalServerError, "QUESTIONS_READ_FAILED", "Gagal memuat bank soal", err)
	}
	result := make([]Response, len(values))
	for i, value := range values {
		result[i] = toResponse(value)
	}
	return result, total, nil
}

func (s *Service) Update(ctx context.Context, actor authz.Principal, id string, request WriteRequest) (Response, error) {
	if !actor.IsTeachingStaff() {
		return Response{}, apperror.New(http.StatusForbidden, "QUESTION_WRITE_DENIED", "Hanya guru yang ditugaskan dapat mengubah soal")
	}
	current, err := s.repository.Find(ctx, id)
	if err != nil {
		return Response{}, mapQuestionError(err)
	}
	if current.CourseID != request.CourseID {
		return Response{}, apperror.New(http.StatusConflict, "QUESTION_COURSE_IMMUTABLE", "Course soal tidak dapat dipindahkan")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, current.CourseID); err != nil {
		return Response{}, err
	}
	if err := validateOptions(request.Options); err != nil {
		return Response{}, err
	}
	updated, err := s.repository.Update(ctx, id, func(question *Question) {
		question.Type = request.Type
		question.Stem = strings.TrimSpace(request.Stem)
		question.Explanation = strings.TrimSpace(request.Explanation)
		question.DefaultPoints = request.DefaultPoints
		question.Category = strings.TrimSpace(request.Category)
		question.Tags = normalizeTags(request.Tags)
		question.Options = buildOptions(question.ID, request.Options)
	})
	if err != nil {
		return Response{}, mapQuestionError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "question.updated", EntityType: "question", EntityID: id, Metadata: map[string]any{"version": updated.Version}})
	return toResponse(updated), nil
}

func (s *Service) Archive(ctx context.Context, actor authz.Principal, id string) error {
	if !actor.IsTeachingStaff() {
		return apperror.New(http.StatusForbidden, "QUESTION_WRITE_DENIED", "Hanya guru yang ditugaskan dapat mengarsipkan soal")
	}
	question, err := s.repository.Find(ctx, id)
	if err != nil {
		return mapQuestionError(err)
	}
	if err := s.academics.RequireCourseManager(ctx, actor, question.CourseID); err != nil {
		return err
	}
	if err := s.repository.Archive(ctx, id); err != nil {
		return mapQuestionError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "question.archived", EntityType: "question", EntityID: id})
	return nil
}

func validateOptions(options []OptionRequest) error {
	correct := 0
	for _, option := range options {
		if strings.TrimSpace(option.Content) == "" {
			return apperror.New(http.StatusUnprocessableEntity, "QUESTION_OPTION_EMPTY", "Semua opsi jawaban wajib diisi")
		}
		if option.IsCorrect {
			correct++
		}
	}
	if correct != 1 {
		return apperror.New(http.StatusUnprocessableEntity, "QUESTION_CORRECT_OPTION_INVALID", "Pilihan ganda harus memiliki tepat satu jawaban benar")
	}
	return nil
}

func buildOptions(questionID string, requests []OptionRequest) []Option {
	result := make([]Option, len(requests))
	for index, option := range requests {
		result[index] = Option{ID: recordid.New(), QuestionID: questionID, Content: strings.TrimSpace(option.Content), IsCorrect: option.IsCorrect, Position: uint(index + 1)}
	}
	return result
}

func normalizeTags(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		tag := strings.ToLower(strings.TrimSpace(value))
		if tag == "" {
			continue
		}
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		result = append(result, tag)
	}
	return result
}

func mapQuestionError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusNotFound, "QUESTION_NOT_FOUND", "Soal tidak ditemukan")
	}
	return apperror.Wrap(http.StatusInternalServerError, "QUESTION_WRITE_FAILED", "Gagal memproses soal", err)
}
