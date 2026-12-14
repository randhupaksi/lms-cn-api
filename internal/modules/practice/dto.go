package practice

import "time"

type OptionInput struct {
	Content   string `json:"content" binding:"required,max=2000"`
	IsCorrect bool   `json:"is_correct"`
}

type QuestionInput struct {
	Prompt      string        `json:"prompt" binding:"required,max=10000"`
	Explanation string        `json:"explanation" binding:"max=5000"`
	Points      float64       `json:"points" binding:"required,gt=0,lte=1000"`
	Options     []OptionInput `json:"options" binding:"required,min=2,max=6,dive"`
}

type WriteRequest struct {
	CourseID     string          `json:"course_id" binding:"required"`
	MaterialID   *string         `json:"material_id" binding:"omitempty"`
	Title        string          `json:"title" binding:"required,max=180"`
	Instructions string          `json:"instructions" binding:"max=2000"`
	Position     uint            `json:"position" binding:"required,min=1,max=1000"`
	MaxAttempts  uint            `json:"max_attempts" binding:"required,min=1,max=99"`
	Questions    []QuestionInput `json:"questions" binding:"required,min=1,max=50,dive"`
}

type OptionView struct {
	ID        string `json:"id"`
	Content   string `json:"content"`
	Position  uint   `json:"position"`
	IsCorrect *bool  `json:"is_correct,omitempty"`
}

type QuestionView struct {
	ID          string       `json:"id"`
	Prompt      string       `json:"prompt"`
	Points      float64      `json:"points"`
	Position    uint         `json:"position"`
	Explanation *string      `json:"explanation,omitempty"`
	Options     []OptionView `json:"options"`
}

type QuizResponse struct {
	ID             string         `json:"id"`
	CourseID       string         `json:"course_id"`
	CourseName     string         `json:"course_name,omitempty"`
	MaterialID     *string        `json:"material_id,omitempty"`
	AuthorID       string         `json:"author_id,omitempty"`
	Title          string         `json:"title"`
	Instructions   string         `json:"instructions"`
	Position       uint           `json:"position"`
	MaxAttempts    uint           `json:"max_attempts"`
	Status         string         `json:"status"`
	PublishedAt    *time.Time     `json:"published_at"`
	QuestionCount  uint           `json:"question_count"`
	MaxScore       float64        `json:"max_score"`
	AttemptCount   uint           `json:"attempt_count,omitempty"`
	HasOpenAttempt bool           `json:"has_open_attempt,omitempty"`
	BestScore      *float64       `json:"best_score,omitempty"`
	Questions      []QuestionView `json:"questions,omitempty"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

type StartAttemptResponse struct {
	ID            string         `json:"id"`
	QuizID        string         `json:"quiz_id"`
	AttemptNumber uint           `json:"attempt_number"`
	Status        string         `json:"status"`
	StartedAt     time.Time      `json:"started_at"`
	Questions     []QuestionView `json:"questions"`
}

type AnswerInput struct {
	QuestionID       string `json:"question_id" binding:"required"`
	SelectedOptionID string `json:"selected_option_id" binding:"omitempty"`
}

type SubmitRequest struct {
	Answers []AnswerInput `json:"answers" binding:"max=50,dive"`
}

type AnswerReview struct {
	QuestionID       string  `json:"question_id"`
	SelectedOptionID *string `json:"selected_option_id"`
	CorrectOptionID  string  `json:"correct_option_id"`
	IsCorrect        bool    `json:"is_correct"`
	PointsEarned     float64 `json:"points_earned"`
	Points           float64 `json:"points"`
	Explanation      string  `json:"explanation"`
}

type AttemptResponse struct {
	ID            string         `json:"id"`
	QuizID        string         `json:"quiz_id"`
	QuizTitle     string         `json:"quiz_title"`
	AttemptNumber uint           `json:"attempt_number"`
	Status        string         `json:"status"`
	Score         *float64       `json:"score"`
	MaxScore      float64        `json:"max_score"`
	StartedAt     time.Time      `json:"started_at"`
	SubmittedAt   *time.Time     `json:"submitted_at"`
	Questions     []QuestionView `json:"questions,omitempty"`
	Answers       []AnswerReview `json:"answers,omitempty"`
}

func toQuizResponse(row quizRow, includeAnswers bool) QuizResponse {
	questions := make([]QuestionView, len(row.Questions))
	var maxScore float64
	for i, question := range row.Questions {
		options := make([]OptionView, len(question.Options))
		for j, option := range question.Options {
			view := OptionView{ID: option.ID, Content: option.Content, Position: option.Position}
			if includeAnswers {
				correct := option.IsCorrect
				view.IsCorrect = &correct
			}
			options[j] = view
		}
		view := QuestionView{ID: question.ID, Prompt: question.Prompt, Points: question.Points, Position: question.Position, Options: options}
		if includeAnswers {
			explanation := question.Explanation
			view.Explanation = &explanation
		}
		questions[i] = view
		maxScore += question.Points
	}
	questionCount := uint(len(row.Questions))
	if questionCount == 0 {
		questionCount = row.QuestionCount
		maxScore = row.MaxScore
	}
	return QuizResponse{ID: row.ID, CourseID: row.CourseID, CourseName: row.CourseName, MaterialID: row.MaterialID, AuthorID: row.AuthorID, Title: row.Title, Instructions: row.Instructions, Position: row.Position, MaxAttempts: row.MaxAttempts, Status: row.Status, PublishedAt: row.PublishedAt, QuestionCount: questionCount, MaxScore: maxScore, AttemptCount: row.AttemptCount, HasOpenAttempt: row.HasOpenAttempt, BestScore: row.BestScore, Questions: questions, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}
