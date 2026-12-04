package learningworkbooks

import "time"

type MaterialRow struct {
	Title            string
	Description      string
	Content          string
	Position         uint
	EstimatedMinutes uint
}

type AssignmentRow struct {
	Title        string
	Instructions string
	DueAt        time.Time
	MaxScore     float64
	RubricJSON   *string
}

type QuizRow struct {
	Title         string
	Instructions  string
	MaxAttempts   uint
	Position      uint
	MaterialTitle string
	Questions     []QuestionRow
}

type QuestionRow struct {
	Prompt        string
	Points        float64
	Options       []string
	CorrectOption int
	Explanation   string
}

type workbookRows struct {
	Materials   []MaterialRow
	Assignments []AssignmentRow
	Quizzes     []QuizRow
}
