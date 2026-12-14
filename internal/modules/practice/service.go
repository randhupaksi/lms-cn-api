package practice

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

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
	academics  academics.CourseAccess
	audit      audit.Recorder
	now        func() time.Time
}

func NewService(repository *Repository, academicsService academics.CourseAccess, auditRecorder audit.Recorder) *Service {
	return &Service{repository: repository, academics: academicsService, audit: auditRecorder, now: time.Now}
}

func (s *Service) WorkbookTemplate(ctx context.Context, actor authz.Principal, courseID string) ([]byte, error) {
	if err := s.requireWorkbookManager(ctx, actor, courseID); err != nil {
		return nil, err
	}
	workbook, err := practiceWorkbookTemplate()
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "PRACTICE_WORKBOOK_TEMPLATE_FAILED", "Template soal kuis belum dapat disiapkan", err)
	}
	return workbook, nil
}

func (s *Service) PreviewWorkbook(ctx context.Context, actor authz.Principal, courseID string, data []byte) (PracticeWorkbookPreview, error) {
	if err := s.requireWorkbookManager(ctx, actor, courseID); err != nil {
		return PracticeWorkbookPreview{}, err
	}
	preview, err := parsePracticeWorkbook(data)
	if err != nil {
		return PracticeWorkbookPreview{}, apperror.New(http.StatusUnprocessableEntity, "PRACTICE_WORKBOOK_INVALID", err.Error())
	}
	return preview, nil
}

func (s *Service) requireWorkbookManager(ctx context.Context, actor authz.Principal, courseID string) error {
	if !actor.IsTeachingStaff() {
		return apperror.New(http.StatusForbidden, "PRACTICE_WORKBOOK_DENIED", "Hanya pengelola pembelajaran yang dapat menggunakan workbook soal Kuis Latihan")
	}
	if strings.TrimSpace(courseID) == "" {
		return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_WORKBOOK_COURSE_REQUIRED", "Pilih Course tujuan sebelum menggunakan workbook")
	}
	return s.academics.RequireCourseManager(ctx, actor, courseID)
}
func (s *Service) List(ctx context.Context, actor authz.Principal, courseID string, page pagination.Request) ([]QuizResponse, int64, error) {
	if courseID != "" {
		if actor.Role == string(users.RoleStudent) {
			if err := s.academics.RequireCourseStudent(ctx, actor, courseID); err != nil {
				return nil, 0, err
			}
		} else if !actor.IsSchoolAdmin() {
			if err := s.academics.RequireCourseManager(ctx, actor, courseID); err != nil {
				return nil, 0, err
			}
		}
	} else if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin), string(users.RoleTeacher), string(users.RoleStudent)); err != nil {
		return nil, 0, err
	}
	rows, total, err := s.repository.ListPaged(ctx, courseID, actor.Role, actor.UserID, page)
	if err != nil {
		return nil, 0, apperror.Wrap(http.StatusInternalServerError, "PRACTICE_QUIZZES_READ_FAILED", "Gagal memuat kuis latihan", err)
	}
	result := make([]QuizResponse, len(rows))
	for i := range rows {
		result[i] = toQuizResponse(rows[i], false)
	}
	return result, total, nil
}

func (s *Service) Get(ctx context.Context, actor authz.Principal, id string) (QuizResponse, error) {
	quiz, err := s.repository.Find(ctx, id)
	if err != nil {
		return QuizResponse{}, mapQuizError(err)
	}
	if actor.Role == string(users.RoleStudent) {
		if quiz.Status != StatusPublished {
			return QuizResponse{}, apperror.New(http.StatusNotFound, "PRACTICE_QUIZ_NOT_FOUND", "Kuis latihan tidak ditemukan")
		}
		if err := s.academics.RequireCourseStudent(ctx, actor, quiz.CourseID); err != nil {
			return QuizResponse{}, err
		}
	} else if !actor.IsSchoolAdmin() {
		if !actor.IsTeachingStaff() {
			return QuizResponse{}, apperror.New(http.StatusForbidden, "PRACTICE_QUIZ_READ_DENIED", "Kamu tidak memiliki izin untuk membuka kuis ini")
		}
		if err := s.academics.RequireCourseManager(ctx, actor, quiz.CourseID); err != nil {
			return QuizResponse{}, err
		}
	}
	return toQuizResponse(quizRow{Quiz: quiz}, actor.Role != string(users.RoleStudent)), nil
}

func (s *Service) Create(ctx context.Context, actor authz.Principal, request WriteRequest) (QuizResponse, error) {
	if !actor.IsTeachingStaff() {
		return QuizResponse{}, apperror.New(http.StatusForbidden, "PRACTICE_QUIZ_WRITE_DENIED", "Hanya guru yang ditugaskan dapat mengelola kuis latihan")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, request.CourseID); err != nil {
		return QuizResponse{}, err
	}
	if err := validateWrite(request); err != nil {
		return QuizResponse{}, err
	}
	if request.MaterialID != nil {
		if err := s.repository.RequireMaterial(ctx, request.CourseID, *request.MaterialID); err != nil {
			return QuizResponse{}, mapQuizError(err)
		}
	}
	quiz := buildQuiz(actor.UserID, request)
	if err := s.repository.Create(ctx, &quiz); err != nil {
		return QuizResponse{}, apperror.Wrap(http.StatusInternalServerError, "PRACTICE_QUIZ_CREATE_FAILED", "Gagal membuat kuis latihan", err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "practice_quiz.created", EntityType: "practice_quiz", EntityID: quiz.ID})
	return toQuizResponse(quizRow{Quiz: quiz}, true), nil
}

func (s *Service) Update(ctx context.Context, actor authz.Principal, id string, request WriteRequest) (QuizResponse, error) {
	if !actor.IsTeachingStaff() {
		return QuizResponse{}, apperror.New(http.StatusForbidden, "PRACTICE_QUIZ_WRITE_DENIED", "Hanya guru yang ditugaskan dapat mengelola kuis latihan")
	}
	current, err := s.repository.Find(ctx, id)
	if err != nil {
		return QuizResponse{}, mapQuizError(err)
	}
	if current.CourseID != request.CourseID {
		return QuizResponse{}, apperror.New(http.StatusConflict, "PRACTICE_QUIZ_COURSE_IMMUTABLE", "Course kuis tidak dapat dipindahkan")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, current.CourseID); err != nil {
		return QuizResponse{}, err
	}
	if err := validateWrite(request); err != nil {
		return QuizResponse{}, err
	}
	if request.MaterialID != nil {
		if err := s.repository.RequireMaterial(ctx, request.CourseID, *request.MaterialID); err != nil {
			return QuizResponse{}, mapQuizError(err)
		}
	}
	updated, err := s.repository.UpdateDraft(ctx, id, func(quiz *Quiz) {
		quiz.MaterialID = request.MaterialID
		quiz.Title = strings.TrimSpace(request.Title)
		quiz.Instructions = strings.TrimSpace(request.Instructions)
		quiz.Position = request.Position
		quiz.MaxAttempts = request.MaxAttempts
		quiz.Questions = buildQuestions(quiz.ID, quiz.CourseID, request.Questions)
	})
	if err != nil {
		return QuizResponse{}, mapQuizError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "practice_quiz.updated", EntityType: "practice_quiz", EntityID: id})
	return toQuizResponse(quizRow{Quiz: updated}, true), nil
}

func (s *Service) Publish(ctx context.Context, actor authz.Principal, id string) error {
	quiz, err := s.repository.Find(ctx, id)
	if err != nil {
		return mapQuizError(err)
	}
	if !actor.IsTeachingStaff() {
		return apperror.New(http.StatusForbidden, "PRACTICE_QUIZ_WRITE_DENIED", "Hanya guru yang ditugaskan dapat mengelola kuis latihan")
	}
	if err := s.academics.RequireCourseManager(ctx, actor, quiz.CourseID); err != nil {
		return err
	}
	if err := s.repository.Publish(ctx, id, s.now().UTC()); err != nil {
		return mapQuizError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "practice_quiz.published", EntityType: "practice_quiz", EntityID: id})
	return nil
}

func (s *Service) StartAttempt(ctx context.Context, actor authz.Principal, quizID string) (StartAttemptResponse, error) {
	if actor.Role != string(users.RoleStudent) {
		return StartAttemptResponse{}, apperror.New(http.StatusForbidden, "PRACTICE_ATTEMPT_DENIED", "Kuis latihan hanya dapat dikerjakan oleh siswa")
	}
	quiz, err := s.repository.Find(ctx, quizID)
	if err != nil {
		return StartAttemptResponse{}, mapQuizError(err)
	}
	if quiz.Status != StatusPublished {
		return StartAttemptResponse{}, apperror.New(http.StatusNotFound, "PRACTICE_QUIZ_NOT_FOUND", "Kuis latihan tidak ditemukan")
	}
	if err := s.academics.RequireCourseStudent(ctx, actor, quiz.CourseID); err != nil {
		return StartAttemptResponse{}, err
	}
	attempt, err := s.repository.StartAttempt(ctx, quiz.ID, actor.UserID, uuid.NewString(), s.now().UTC())
	if err != nil {
		return StartAttemptResponse{}, mapQuizError(err)
	}
	return StartAttemptResponse{ID: attempt.ID, QuizID: quiz.ID, AttemptNumber: attempt.AttemptNumber, Status: attempt.Status, StartedAt: attempt.StartedAt, Questions: toQuizResponse(quizRow{Quiz: quiz}, false).Questions}, nil
}

func (s *Service) SubmitAttempt(ctx context.Context, actor authz.Principal, attemptID string, request SubmitRequest) (AttemptResponse, error) {
	if actor.Role != string(users.RoleStudent) {
		return AttemptResponse{}, apperror.New(http.StatusForbidden, "PRACTICE_ATTEMPT_DENIED", "Kuis latihan hanya dapat dikerjakan oleh siswa")
	}
	attempt, err := s.repository.FindAttempt(ctx, attemptID)
	if err != nil {
		return AttemptResponse{}, mapQuizError(err)
	}
	if attempt.StudentID != actor.UserID {
		return AttemptResponse{}, apperror.New(http.StatusNotFound, "PRACTICE_ATTEMPT_NOT_FOUND", "Attempt kuis tidak ditemukan")
	}
	if err := s.academics.RequireCourseStudent(ctx, actor, attempt.CourseID); err != nil {
		return AttemptResponse{}, err
	}
	quiz, err := s.repository.Find(ctx, attempt.QuizID)
	if err != nil {
		return AttemptResponse{}, mapQuizError(err)
	}
	selected, err := normalizeAnswers(request.Answers)
	if err != nil {
		return AttemptResponse{}, err
	}
	if attempt.Status != AttemptSubmitted {
		if err := s.repository.CompleteAttempt(ctx, attempt.ID, actor.UserID, selected, s.now().UTC()); err != nil {
			return AttemptResponse{}, mapQuizError(err)
		}
	}
	return s.attemptResponse(ctx, attempt.ID, quiz, true)
}

func (s *Service) GetAttempt(ctx context.Context, actor authz.Principal, attemptID string) (AttemptResponse, error) {
	if actor.Role != string(users.RoleStudent) {
		return AttemptResponse{}, apperror.New(http.StatusForbidden, "PRACTICE_ATTEMPT_READ_DENIED", "Attempt kuis hanya tersedia untuk pemiliknya")
	}
	attempt, err := s.repository.FindAttempt(ctx, attemptID)
	if err != nil {
		return AttemptResponse{}, mapQuizError(err)
	}
	if attempt.StudentID != actor.UserID {
		return AttemptResponse{}, apperror.New(http.StatusNotFound, "PRACTICE_ATTEMPT_NOT_FOUND", "Attempt kuis tidak ditemukan")
	}
	if err := s.academics.RequireCourseStudent(ctx, actor, attempt.CourseID); err != nil {
		return AttemptResponse{}, err
	}
	quiz, err := s.repository.Find(ctx, attempt.QuizID)
	if err != nil {
		return AttemptResponse{}, mapQuizError(err)
	}
	return s.attemptResponse(ctx, attempt.ID, quiz, attempt.Status == AttemptSubmitted)
}

func (s *Service) attemptResponse(ctx context.Context, id string, quiz Quiz, submitted bool) (AttemptResponse, error) {
	attempt, err := s.repository.FindAttempt(ctx, id)
	if err != nil {
		return AttemptResponse{}, mapQuizError(err)
	}
	result := AttemptResponse{ID: attempt.ID, QuizID: quiz.ID, QuizTitle: quiz.Title, AttemptNumber: attempt.AttemptNumber, Status: attempt.Status, Score: attempt.Score, MaxScore: attempt.MaxScore, StartedAt: attempt.StartedAt, SubmittedAt: attempt.SubmittedAt}
	if !submitted {
		result.Questions = toQuizResponse(quizRow{Quiz: quiz}, false).Questions
		return result, nil
	}
	answers, err := s.repository.ListAnswers(ctx, attempt.ID)
	if err != nil {
		return AttemptResponse{}, apperror.Wrap(http.StatusInternalServerError, "PRACTICE_ATTEMPT_READ_FAILED", "Gagal memuat hasil kuis", err)
	}
	answerByQuestion := make(map[string]Answer, len(answers))
	for _, answer := range answers {
		answerByQuestion[answer.QuestionID] = answer
	}
	reviews := make([]AnswerReview, 0, len(quiz.Questions))
	for _, question := range quiz.Questions {
		answer := answerByQuestion[question.ID]
		correctID := ""
		for _, option := range question.Options {
			if option.IsCorrect {
				correctID = option.ID
				break
			}
		}
		reviews = append(reviews, AnswerReview{QuestionID: question.ID, SelectedOptionID: answer.SelectedOptionID, CorrectOptionID: correctID, IsCorrect: answer.IsCorrect, PointsEarned: answer.PointsEarned, Points: question.Points, Explanation: question.Explanation})
	}
	result.Questions = toQuizResponse(quizRow{Quiz: quiz}, true).Questions
	result.Answers = reviews
	return result, nil
}

func validateWrite(request WriteRequest) error {
	if len(request.Questions) == 0 {
		return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_QUIZ_QUESTIONS_REQUIRED", "Tambahkan sedikitnya satu pertanyaan pada kuis latihan")
	}
	var total float64
	for _, question := range request.Questions {
		if strings.TrimSpace(question.Prompt) == "" || len(question.Options) < 2 || len(question.Options) > 6 {
			return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_QUIZ_QUESTION_INVALID", "Setiap pertanyaan harus memiliki 2 sampai 6 pilihan jawaban")
		}
		correct := 0
		for _, option := range question.Options {
			if strings.TrimSpace(option.Content) == "" {
				return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_QUIZ_OPTION_INVALID", "Semua pilihan jawaban harus diisi")
			}
			if option.IsCorrect {
				correct++
			}
		}
		if correct != 1 {
			return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_QUIZ_CORRECT_OPTION_INVALID", "Setiap pertanyaan harus memiliki tepat satu jawaban benar")
		}
		if question.Points <= 0 || question.Points > 1000 {
			return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_QUIZ_POINTS_INVALID", "Poin pertanyaan harus lebih dari 0 dan maksimal 1000")
		}
		total += question.Points
	}
	if total > 10000 || math.IsNaN(total) || math.IsInf(total, 0) {
		return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_QUIZ_SCORE_INVALID", "Total poin kuis melebihi batas")
	}
	if request.MaxAttempts < 1 || request.MaxAttempts > 99 {
		return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_QUIZ_ATTEMPTS_INVALID", "Kesempatan mengerjakan kuis harus antara 1 dan 99")
	}
	return nil
}

func buildQuiz(authorID string, request WriteRequest) Quiz {
	id := recordid.New()
	return Quiz{ID: id, CourseID: request.CourseID, MaterialID: request.MaterialID, AuthorID: authorID, Title: strings.TrimSpace(request.Title), Instructions: strings.TrimSpace(request.Instructions), Position: request.Position, MaxAttempts: request.MaxAttempts, Status: StatusDraft, Questions: buildQuestions(id, request.CourseID, request.Questions)}
}

func buildQuestions(quizID, courseID string, inputs []QuestionInput) []QuizQuestion {
	questions := make([]QuizQuestion, len(inputs))
	for i, input := range inputs {
		questionID := recordid.New()
		options := make([]QuizOption, len(input.Options))
		for j, option := range input.Options {
			options[j] = QuizOption{ID: recordid.New(), QuestionID: questionID, Content: strings.TrimSpace(option.Content), IsCorrect: option.IsCorrect, Position: uint(j + 1)}
		}
		questions[i] = QuizQuestion{ID: questionID, QuizID: quizID, CourseID: courseID, Prompt: strings.TrimSpace(input.Prompt), Explanation: strings.TrimSpace(input.Explanation), Points: input.Points, Position: uint(i + 1), Options: options}
	}
	return questions
}

func normalizeAnswers(answers []AnswerInput) (map[string]string, error) {
	selected := make(map[string]string, len(answers))
	for _, answer := range answers {
		questionID := strings.TrimSpace(answer.QuestionID)
		if questionID == "" {
			return nil, apperror.New(http.StatusUnprocessableEntity, "PRACTICE_ANSWER_INVALID", "Jawaban kuis tidak valid")
		}
		if _, exists := selected[questionID]; exists {
			return nil, apperror.New(http.StatusUnprocessableEntity, "PRACTICE_ANSWER_DUPLICATE", "Setiap pertanyaan hanya dapat memiliki satu jawaban")
		}
		selected[questionID] = strings.TrimSpace(answer.SelectedOptionID)
	}
	return selected, nil
}

func mapQuizError(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return apperror.New(http.StatusNotFound, "PRACTICE_QUIZ_NOT_FOUND", "Kuis latihan tidak ditemukan")
	case errors.Is(err, ErrLocked):
		return apperror.New(http.StatusConflict, "PRACTICE_QUIZ_LOCKED", "Kuis yang sudah dipublikasikan tidak dapat diubah")
	case errors.Is(err, ErrAttemptsLimit):
		return apperror.New(http.StatusConflict, "PRACTICE_ATTEMPTS_LIMIT", "Kesempatan mengerjakan kuis sudah habis")
	case errors.Is(err, ErrAttemptNotFound):
		return apperror.New(http.StatusNotFound, "PRACTICE_ATTEMPT_NOT_FOUND", "Attempt kuis tidak ditemukan")
	case errors.Is(err, ErrAttemptClosed):
		return apperror.New(http.StatusConflict, "PRACTICE_ATTEMPT_CLOSED", "Attempt kuis sudah dikumpulkan")
	case errors.Is(err, ErrAnswerInvalid):
		return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_ANSWER_INVALID", "Pilihan jawaban tidak sesuai dengan pertanyaan")
	case errors.Is(err, ErrMaterialNotFound):
		return apperror.New(http.StatusUnprocessableEntity, "PRACTICE_MATERIAL_INVALID", "Materi yang dipilih tidak tersedia di course ini")
	default:
		return apperror.Wrap(http.StatusInternalServerError, "PRACTICE_QUIZ_FAILED", "Gagal memproses kuis latihan", err)
	}
}
