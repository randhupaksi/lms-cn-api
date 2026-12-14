package practice

import "time"

const (
	StatusDraft      = "draft"
	StatusPublished  = "published"
	StatusArchived   = "archived"
	AttemptOpen      = "in_progress"
	AttemptSubmitted = "submitted"
)

type Quiz struct {
	ID           string  `gorm:"type:char(36);primaryKey"`
	CourseID     string  `gorm:"type:char(36);not null"`
	MaterialID   *string `gorm:"type:char(36)"`
	AuthorID     string  `gorm:"type:char(36);not null"`
	Title        string  `gorm:"size:180;not null"`
	Instructions string  `gorm:"type:text"`
	Position     uint    `gorm:"not null;default:1"`
	MaxAttempts  uint    `gorm:"column:max_attempts;not null;default:3"`
	Status       string  `gorm:"size:20;not null"`
	PublishedAt  *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Questions    []QuizQuestion `gorm:"foreignKey:QuizID"`
}

func (Quiz) TableName() string { return "practice_quizzes" }

type QuizQuestion struct {
	ID          string  `gorm:"type:char(36);primaryKey"`
	QuizID      string  `gorm:"type:char(36);not null"`
	CourseID    string  `gorm:"type:char(36);not null"`
	Prompt      string  `gorm:"type:text;not null"`
	Explanation string  `gorm:"type:text"`
	Points      float64 `gorm:"type:decimal(8,2);not null"`
	Position    uint    `gorm:"not null"`
	CreatedAt   time.Time
	Options     []QuizOption `gorm:"foreignKey:QuestionID"`
}

func (QuizQuestion) TableName() string { return "practice_quiz_questions" }

type QuizOption struct {
	ID         string `gorm:"type:char(36);primaryKey"`
	QuestionID string `gorm:"type:char(36);not null"`
	Content    string `gorm:"type:text;not null"`
	IsCorrect  bool
	Position   uint `gorm:"not null"`
}

func (QuizOption) TableName() string { return "practice_quiz_options" }

type Attempt struct {
	ID            string   `gorm:"type:char(36);primaryKey"`
	QuizID        string   `gorm:"type:char(36);not null"`
	CourseID      string   `gorm:"type:char(36);not null"`
	StudentID     string   `gorm:"type:char(36);not null"`
	AttemptNumber uint     `gorm:"not null"`
	Status        string   `gorm:"size:20;not null"`
	Score         *float64 `gorm:"type:decimal(10,2)"`
	MaxScore      float64  `gorm:"type:decimal(10,2);not null"`
	StartedAt     time.Time
	SubmittedAt   *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (Attempt) TableName() string { return "practice_quiz_attempts" }

type Answer struct {
	ID               string  `gorm:"type:char(36);primaryKey"`
	AttemptID        string  `gorm:"type:char(36);not null"`
	QuestionID       string  `gorm:"type:char(36);not null"`
	SelectedOptionID *string `gorm:"type:char(36)"`
	IsCorrect        bool
	PointsEarned     float64 `gorm:"type:decimal(10,2);not null"`
	CreatedAt        time.Time
}

func (Answer) TableName() string { return "practice_quiz_answers" }

type quizRow struct {
	Quiz
	CourseName     string
	QuestionCount  uint
	MaxScore       float64
	AttemptCount   uint
	HasOpenAttempt bool
	BestScore      *float64
}
