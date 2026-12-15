package practice

import (
	"context"
	"errors"
	"time"

	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/recordid"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrNotFound         = errors.New("practice quiz not found")
	ErrLocked           = errors.New("practice quiz is locked")
	ErrAttemptsLimit    = errors.New("practice quiz attempts limit reached")
	ErrAttemptNotFound  = errors.New("practice attempt not found")
	ErrAttemptClosed    = errors.New("practice attempt is already submitted")
	ErrAnswerInvalid    = errors.New("practice answer is invalid")
	ErrMaterialNotFound = errors.New("practice material not found")
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

const quizListSelect = `q.*, c.name AS course_name,
	(SELECT COUNT(*) FROM practice_quiz_questions qq WHERE qq.quiz_id = q.id) AS question_count,
	(SELECT COALESCE(SUM(qq.points), 0) FROM practice_quiz_questions qq WHERE qq.quiz_id = q.id) AS max_score,
	(SELECT COUNT(*) FROM practice_quiz_attempts qa WHERE qa.quiz_id = q.id AND qa.student_id = ?) AS attempt_count,
	EXISTS (SELECT 1 FROM practice_quiz_attempts qa WHERE qa.quiz_id = q.id AND qa.student_id = ? AND qa.status = 'in_progress') AS has_open_attempt,
	(SELECT MAX(qa.score) FROM practice_quiz_attempts qa WHERE qa.quiz_id = q.id AND qa.student_id = ? AND qa.status = 'submitted') AS best_score`

func quizListSelectArgs(userID string) []any {
	return []any{userID, userID, userID}
}

func (r *Repository) RequireMaterial(ctx context.Context, courseID, materialID string) error {
	var count int64
	err := r.db.WithContext(ctx).Table("course_materials").Where("id = ? AND course_id = ? AND status <> ?", materialID, courseID, "archived").Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrMaterialNotFound
	}
	return nil
}

func (r *Repository) ListPaged(ctx context.Context, courseID, role, userID string, page pagination.Request) ([]quizRow, int64, error) {
	query := r.db.WithContext(ctx).Table("practice_quizzes q").
		Select(quizListSelect, quizListSelectArgs(userID)...).
		Joins("JOIN courses c ON c.id = q.course_id")
	switch role {
	case "student":
		query = query.Where(academics.CurrentStudentCourseAccessSQL("q.course_id"), userID).Where("q.status = ?", StatusPublished)
	case "teacher", "curriculum":
		query = query.Joins("JOIN course_teachers ct ON ct.course_id = q.course_id AND ct.teacher_id = ?", userID)
	case "admin", "superadmin", "principal":
	default:
		return nil, 0, errors.New("unsupported practice quiz role")
	}
	if courseID != "" {
		query = query.Where("q.course_id = ?", courseID)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]quizRow, 0)
	err := query.Order("c.name ASC, q.position ASC, q.created_at ASC").Offset(page.Offset()).Limit(page.PerPage).Scan(&rows).Error
	return rows, total, err
}

func (r *Repository) Find(ctx context.Context, id string) (Quiz, error) {
	var quiz Quiz
	err := r.db.WithContext(ctx).Preload("Questions", func(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }).
		Preload("Questions.Options", func(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }).First(&quiz, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Quiz{}, ErrNotFound
	}
	return quiz, err
}

func (r *Repository) Create(ctx context.Context, quiz *Quiz) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(quiz).Error; err != nil {
			return err
		}
		return createQuestions(tx, quiz)
	})
}

func (r *Repository) UpdateDraft(ctx context.Context, id string, apply func(*Quiz)) (Quiz, error) {
	var result Quiz
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var quiz Quiz
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&quiz, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if quiz.Status != StatusDraft {
			return ErrLocked
		}
		apply(&quiz)
		if err := tx.Model(&quiz).Updates(map[string]any{"material_id": quiz.MaterialID, "title": quiz.Title, "instructions": quiz.Instructions, "position": quiz.Position, "max_attempts": quiz.MaxAttempts}).Error; err != nil {
			return err
		}
		if err := tx.Where("quiz_id = ?", id).Delete(&QuizQuestion{}).Error; err != nil {
			return err
		}
		if err := createQuestions(tx, &quiz); err != nil {
			return err
		}
		result = quiz
		return nil
	})
	return result, err
}

func createQuestions(tx *gorm.DB, quiz *Quiz) error {
	for qi := range quiz.Questions {
		question := &quiz.Questions[qi]
		question.QuizID = quiz.ID
		question.CourseID = quiz.CourseID
		if err := tx.Create(question).Error; err != nil {
			return err
		}
		for oi := range question.Options {
			question.Options[oi].QuestionID = question.ID
			if err := tx.Create(&question.Options[oi]).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func (r *Repository) Publish(ctx context.Context, id string, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var quiz Quiz
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&quiz, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if quiz.Status != StatusDraft {
			return ErrLocked
		}
		var questions int64
		if err := tx.Model(&QuizQuestion{}).Where("quiz_id = ?", id).Count(&questions).Error; err != nil {
			return err
		}
		if questions == 0 {
			return ErrLocked
		}
		return tx.Model(&quiz).Updates(map[string]any{"status": StatusPublished, "published_at": now}).Error
	})
}

func (r *Repository) StartAttempt(ctx context.Context, quizID, studentID, attemptID string, now time.Time) (Attempt, error) {
	var attempt Attempt
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var quiz Quiz
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&quiz, "id = ?", quizID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if quiz.Status != StatusPublished {
			return ErrNotFound
		}
		if err := academics.LockCourseStudent(tx, quiz.CourseID, studentID); err != nil {
			return err
		}
		var openAttempt Attempt
		if err := tx.Where("quiz_id = ? AND student_id = ? AND status = ?", quizID, studentID, AttemptOpen).Order("attempt_number ASC").First(&openAttempt).Error; err == nil {
			attempt = openAttempt
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var count int64
		if err := tx.Model(&Attempt{}).Where("quiz_id = ? AND student_id = ?", quizID, studentID).Count(&count).Error; err != nil {
			return err
		}
		if uint64(count) >= uint64(quiz.MaxAttempts) {
			return ErrAttemptsLimit
		}
		var maxScore float64
		if err := tx.Model(&QuizQuestion{}).Where("quiz_id = ?", quizID).Select("COALESCE(SUM(points), 0)").Scan(&maxScore).Error; err != nil {
			return err
		}
		if maxScore <= 0 {
			return ErrLocked
		}
		attempt = Attempt{ID: attemptID, QuizID: quizID, CourseID: quiz.CourseID, StudentID: studentID, AttemptNumber: uint(count + 1), Status: AttemptOpen, MaxScore: maxScore, StartedAt: now}
		return tx.Create(&attempt).Error
	})
	return attempt, err
}

func (r *Repository) FindAttempt(ctx context.Context, id string) (Attempt, error) {
	var attempt Attempt
	err := r.db.WithContext(ctx).First(&attempt, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Attempt{}, ErrAttemptNotFound
	}
	return attempt, err
}

func (r *Repository) CompleteAttempt(ctx context.Context, attemptID, studentID string, selected map[string]string, now time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var attempt Attempt
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&attempt, "id = ? AND student_id = ?", attemptID, studentID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrAttemptNotFound
			}
			return err
		}
		if attempt.Status == AttemptSubmitted {
			return nil
		}
		var quiz Quiz
		if err := tx.First(&quiz, "id = ?", attempt.QuizID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if err := academics.LockCourseStudent(tx, quiz.CourseID, studentID); err != nil {
			return err
		}
		var questions []QuizQuestion
		if err := tx.Preload("Options").Where("quiz_id = ?", quiz.ID).Order("position ASC").Find(&questions).Error; err != nil {
			return err
		}
		if len(selected) > len(questions) {
			return ErrAnswerInvalid
		}
		knownQuestions := make(map[string]struct{}, len(questions))
		var score float64
		for _, question := range questions {
			knownQuestions[question.ID] = struct{}{}
			var selectedOption *string
			correct := false
			if optionID := selected[question.ID]; optionID != "" {
				selectedOption = &optionID
				found := false
				for _, option := range question.Options {
					if option.ID == optionID {
						found = true
						correct = option.IsCorrect
						break
					}
				}
				if !found {
					return ErrAnswerInvalid
				}
			}
			points := 0.0
			if correct {
				points = question.Points
				score += points
			}
			answer := Answer{ID: newUUID(), AttemptID: attempt.ID, QuestionID: question.ID, SelectedOptionID: selectedOption, IsCorrect: correct, PointsEarned: points}
			if err := tx.Create(&answer).Error; err != nil {
				return err
			}
		}
		for questionID := range selected {
			if _, ok := knownQuestions[questionID]; !ok {
				return ErrAnswerInvalid
			}
		}
		score = roundScore(score)
		return tx.Model(&attempt).Updates(map[string]any{"status": AttemptSubmitted, "score": score, "submitted_at": now}).Error
	})
}

func (r *Repository) ListAnswers(ctx context.Context, attemptID string) ([]Answer, error) {
	answers := make([]Answer, 0)
	err := r.db.WithContext(ctx).Where("attempt_id = ?", attemptID).Order("created_at ASC, id ASC").Find(&answers).Error
	return answers, err
}

func roundScore(score float64) float64 { return float64(int64(score*100+0.5)) / 100 }

// newUUID is assigned in this package to keep persistence creation independent
// from a web request's identifiers.
func newUUID() string { return recordid.New() }
