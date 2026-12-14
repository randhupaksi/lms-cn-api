package questions

import (
	"context"
	"errors"

	"lms-cn-api/pkg/recordid"

	"lms-cn-api/pkg/pagination"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrNotFound                  = errors.New("question not found")
	ErrImportDuplicate           = errors.New("question import contains a duplicate")
	ErrImportIdempotencyConflict = errors.New("question import idempotency key conflict")
)

type Repository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *Repository { return &Repository{db: db} }

func (r *Repository) Create(ctx context.Context, question *Question) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Options").Create(question).Error; err != nil {
			return err
		}
		return tx.Create(&question.Options).Error
	})
}

func (r *Repository) Find(ctx context.Context, id string) (Question, error) {
	var question Question
	err := r.db.WithContext(ctx).Preload("Options", func(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }).First(&question, "questions.id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Question{}, ErrNotFound
	}
	return question, err
}

func (r *Repository) List(ctx context.Context, courseID string, page pagination.Request, filter ListFilter, scope ...string) ([]Question, int64, error) {
	query := r.db.WithContext(ctx).Model(&Question{}).Where("course_id = ?", courseID)
	if courseID == "" {
		query = r.db.WithContext(ctx).Model(&Question{})
		if len(scope) >= 2 && (scope[0] == "teacher" || scope[0] == "curriculum") {
			query = query.Joins("JOIN course_teachers ct ON ct.course_id = questions.course_id AND ct.teacher_id = ?", scope[1])
		}
	}
	if filter.Category != "" {
		query = query.Where("category = ?", filter.Category)
	}
	if filter.Tag != "" {
		query = query.Where("JSON_CONTAINS(tags, JSON_QUOTE(?))", filter.Tag)
	}
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.Search != "" {
		query = query.Where("stem LIKE ?", "%"+filter.Search+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var result []Question
	err := query.Preload("Options", func(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }).
		Order("updated_at DESC").Offset(page.Offset()).Limit(page.PerPage).Find(&result).Error
	return result, total, err
}

func (r *Repository) Update(ctx context.Context, id string, apply func(*Question)) (Question, error) {
	var result Question
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var question Question
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&question, "id = ?", id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		apply(&question)
		question.Version++
		if err := tx.Omit("Options").Save(&question).Error; err != nil {
			return err
		}
		if err := tx.Where("question_id = ?", id).Delete(&Option{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&question.Options).Error; err != nil {
			return err
		}
		result = question
		return nil
	})
	return result, err
}

func (r *Repository) Archive(ctx context.Context, id string) error {
	result := r.db.WithContext(ctx).Model(&Question{}).Where("id = ?", id).Update("status", "archived")
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) ExistingQuestionFingerprints(ctx context.Context, courseID string) (map[string]struct{}, error) {
	var values []Question
	if err := r.db.WithContext(ctx).Preload("Options", func(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }).Where("course_id = ? AND status = ?", courseID, "active").Find(&values).Error; err != nil {
		return nil, err
	}
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		options := make([]string, len(value.Options))
		for index, option := range value.Options {
			options[index] = option.Content
		}
		if fingerprint := questionFingerprint(value.Stem, options); fingerprint != "" {
			result[fingerprint] = struct{}{}
		}
	}
	return result, nil
}

func (r *Repository) ImportQuestionBatch(ctx context.Context, courseID, actorID, idempotencyKey, digest string, values []Question) (int, bool, error) {
	if existing, err := r.findImportBatch(ctx, courseID, actorID, idempotencyKey); err == nil {
		return replayImport(existing, digest)
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, false, err
	}

	count := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var lockedCourse struct{ ID string }
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Table("courses").Select("id").Where("id = ?", courseID).Take(&lockedCourse).Error; err != nil {
			return err
		}
		batch := ImportBatch{ID: recordid.New(), CourseID: courseID, ActorID: actorID, IdempotencyKey: idempotencyKey, ContentSHA256: digest, QuestionCount: len(values)}
		if err := tx.Create(&batch).Error; err != nil {
			return err
		}
		var existing []Question
		if err := tx.Preload("Options", func(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }).Where("course_id = ? AND status = ?", courseID, "active").Find(&existing).Error; err != nil {
			return err
		}
		fingerprints := make(map[string]struct{}, len(existing))
		for _, question := range existing {
			options := make([]string, len(question.Options))
			for index, option := range question.Options {
				options[index] = option.Content
			}
			fingerprints[questionFingerprint(question.Stem, options)] = struct{}{}
		}
		for index := range values {
			question := &values[index]
			fingerprint := questionFingerprint(question.Stem, optionContents(question.Options))
			if _, duplicate := fingerprints[fingerprint]; duplicate {
				return ErrImportDuplicate
			}
			fingerprints[fingerprint] = struct{}{}
			question.ID = recordid.New()
			question.CourseID = courseID
			question.AuthorID = actorID
			for optionIndex := range question.Options {
				question.Options[optionIndex].ID = recordid.New()
				question.Options[optionIndex].QuestionID = question.ID
				question.Options[optionIndex].Position = uint(optionIndex + 1)
			}
			if err := tx.Omit("Options").Create(question).Error; err != nil {
				return err
			}
			if err := tx.Create(&question.Options).Error; err != nil {
				return err
			}
			count++
		}
		return nil
	})
	if err == nil {
		return count, false, nil
	}
	if errors.Is(err, ErrImportDuplicate) {
		return 0, false, ErrImportDuplicate
	}
	// A unique batch key serializes concurrent retries; read the committed receipt after rollback.
	existing, lookupErr := r.findImportBatch(ctx, courseID, actorID, idempotencyKey)
	if lookupErr == nil {
		return replayImport(existing, digest)
	}
	return 0, false, err
}

func (r *Repository) findImportBatch(ctx context.Context, courseID, actorID, key string) (ImportBatch, error) {
	var batch ImportBatch
	err := r.db.WithContext(ctx).Where("course_id = ? AND actor_id = ? AND idempotency_key = ?", courseID, actorID, key).Take(&batch).Error
	return batch, err
}

func replayImport(batch ImportBatch, digest string) (int, bool, error) {
	if batch.ContentSHA256 != digest {
		return 0, false, ErrImportIdempotencyConflict
	}
	return batch.QuestionCount, true, nil
}

func optionContents(values []Option) []string {
	result := make([]string, len(values))
	for index, option := range values {
		result[index] = option.Content
	}
	return result
}
