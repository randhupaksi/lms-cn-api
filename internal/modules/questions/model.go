package questions

import "time"

const TypeSingleChoice = "single_choice"

type Question struct {
	ID            string `gorm:"type:char(36);primaryKey"`
	CourseID      string `gorm:"type:char(36);not null"`
	AuthorID      string `gorm:"type:char(36);not null"`
	Type          string `gorm:"size:32;not null"`
	Stem          string `gorm:"type:text;not null"`
	Explanation   string `gorm:"type:text"`
	DefaultPoints float64
	Category      string   `gorm:"size:80"`
	Tags          []string `gorm:"type:json;serializer:json"`
	Status        string   `gorm:"size:20;not null"`
	Version       uint
	Options       []Option `gorm:"foreignKey:QuestionID"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type Option struct {
	ID         string `gorm:"type:char(36);primaryKey"`
	QuestionID string `gorm:"type:char(36);not null"`
	Content    string `gorm:"type:text;not null"`
	IsCorrect  bool
	Position   uint
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (Option) TableName() string { return "question_options" }

type ImportBatch struct {
	ID              string `gorm:"type:char(36);primaryKey"`
	CourseID        string `gorm:"type:char(36);not null"`
	ActorID         string `gorm:"type:char(36);not null"`
	IdempotencyKey  string `gorm:"size:120;not null"`
	ContentSHA256   string `gorm:"size:64;not null"`
	QuestionCount   int    `gorm:"not null"`
	CreatedAt       time.Time
}

func (ImportBatch) TableName() string { return "question_import_batches" }
