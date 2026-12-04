package learningworkbooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/internal/modules/assignments"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/modules/materials"
	"lms-cn-api/internal/modules/practice"
	"lms-cn-api/pkg/apperror"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service struct {
	db        *gorm.DB
	academics academics.CourseAccess
	audit     audit.Recorder
	now       func() time.Time
}

func NewService(db *gorm.DB, academicAccess academics.CourseAccess, auditRecorder audit.Recorder) *Service {
	return &Service{db: db, academics: academicAccess, audit: auditRecorder, now: time.Now}
}

func (s *Service) Template(actor authz.Principal) ([]byte, error) {
	if !actor.IsTeachingStaff() {
		return nil, apperror.New(http.StatusForbidden, "LEARNING_WORKBOOK_DENIED", "Workbook pembelajaran hanya tersedia untuk guru")
	}
	data, err := templateWorkbook()
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "LEARNING_WORKBOOK_TEMPLATE_FAILED", "Template belum dapat dibuat", err)
	}
	return data, nil
}

func (s *Service) Export(ctx context.Context, actor authz.Principal, courseID string) ([]byte, error) {
	if err := s.requireManager(ctx, actor, courseID); err != nil {
		return nil, err
	}
	var course struct {
		ID   string
		Name string
	}
	if err := s.db.WithContext(ctx).Table("courses").Select("id,name").Where("id = ?", courseID).Take(&course).Error; err != nil {
		return nil, apperror.New(http.StatusNotFound, "COURSE_NOT_FOUND", "Course tidak ditemukan")
	}
	rows := workbookRows{}
	if err := s.db.WithContext(ctx).Table("course_materials").Where("course_id = ? AND status <> ?", courseID, materials.StatusArchived).Order("position ASC,created_at ASC").Scan(&rows.Materials).Error; err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "LEARNING_WORKBOOK_EXPORT_FAILED", "Data course belum dapat diekspor", err)
	}
	if err := s.db.WithContext(ctx).Table("assignments").Where("course_id = ? AND status <> ?", courseID, "archived").Order("due_at ASC,created_at ASC").Scan(&rows.Assignments).Error; err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "LEARNING_WORKBOOK_EXPORT_FAILED", "Data course belum dapat diekspor", err)
	}
	var quizzes []practice.Quiz
	if err := s.db.WithContext(ctx).Preload("Questions", func(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }).Preload("Questions.Options", func(db *gorm.DB) *gorm.DB { return db.Order("position ASC") }).Where("course_id = ? AND status <> ?", courseID, practice.StatusArchived).Order("position ASC,created_at ASC").Find(&quizzes).Error; err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "LEARNING_WORKBOOK_EXPORT_FAILED", "Data course belum dapat diekspor", err)
	}
	materialNames := map[string]string{}
	var courseMaterials []struct {
		ID    string
		Title string
	}
	if err := s.db.WithContext(ctx).Table("course_materials").Select("id,title").Where("course_id = ?", courseID).Find(&courseMaterials).Error; err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "LEARNING_WORKBOOK_EXPORT_FAILED", "Data course belum dapat diekspor", err)
	}
	for _, material := range courseMaterials {
		materialNames[material.ID] = material.Title
	}
	for _, quiz := range quizzes {
		item := QuizRow{Title: quiz.Title, Instructions: quiz.Instructions, MaxAttempts: quiz.MaxAttempts, Position: quiz.Position}
		if quiz.MaterialID != nil {
			item.MaterialTitle = materialNames[*quiz.MaterialID]
		}
		for _, question := range quiz.Questions {
			q := QuestionRow{Prompt: question.Prompt, Points: question.Points, CorrectOption: -1, Explanation: question.Explanation}
			for i, option := range question.Options {
				q.Options = append(q.Options, option.Content)
				if option.IsCorrect {
					q.CorrectOption = i
				}
			}
			item.Questions = append(item.Questions, q)
		}
		rows.Quizzes = append(rows.Quizzes, item)
	}
	_ = materialNames
	data, err := exportWorkbook(rows, course.Name)
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "LEARNING_WORKBOOK_EXPORT_FAILED", "Workbook course belum dapat dibuat", err)
	}
	return data, nil
}

func (s *Service) Import(ctx context.Context, actor authz.Principal, courseID string, data []byte) (ImportSummary, error) {
	if err := s.requireManager(ctx, actor, courseID); err != nil {
		return ImportSummary{}, err
	}
	rows, err := parseWorkbook(data, s.now().In(wib))
	if err != nil {
		return ImportSummary{}, apperror.New(http.StatusUnprocessableEntity, "LEARNING_WORKBOOK_INVALID", err.Error())
	}
	created := ImportSummary{Materials: len(rows.Materials), Assignments: len(rows.Assignments), Quizzes: len(rows.Quizzes)}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		existingMaterials := map[string]string{}
		var materialsInCourse []struct {
			ID    string
			Title string
		}
		if err := tx.Table("course_materials").Select("id,title").Where("course_id = ? AND status <> ?", courseID, materials.StatusArchived).Find(&materialsInCourse).Error; err != nil {
			return err
		}
		for _, item := range materialsInCourse {
			existingMaterials[strings.ToLower(strings.TrimSpace(item.Title))] = item.ID
		}
		existingAssignments := map[string]bool{}
		var assignmentTitles []string
		if err := tx.Table("assignments").Where("course_id = ?", courseID).Pluck("title", &assignmentTitles).Error; err != nil {
			return err
		}
		for _, title := range assignmentTitles {
			existingAssignments[strings.ToLower(strings.TrimSpace(title))] = true
		}
		existingQuizzes := map[string]bool{}
		var quizTitles []string
		if err := tx.Table("practice_quizzes").Where("course_id = ?", courseID).Pluck("title", &quizTitles).Error; err != nil {
			return err
		}
		for _, title := range quizTitles {
			existingQuizzes[strings.ToLower(strings.TrimSpace(title))] = true
		}
		for _, item := range rows.Materials {
			key := strings.ToLower(item.Title)
			if _, exists := existingMaterials[key]; exists {
				return fmt.Errorf("%w: judul materi %q sudah digunakan pada course ini", errWorkbookConflict, item.Title)
			}
			existingMaterials[key] = ""
		}
		for _, item := range rows.Assignments {
			key := strings.ToLower(item.Title)
			if existingAssignments[key] {
				return fmt.Errorf("%w: judul tugas %q sudah digunakan pada course ini", errWorkbookConflict, item.Title)
			}
			existingAssignments[key] = true
		}
		for _, item := range rows.Quizzes {
			key := strings.ToLower(item.Title)
			if existingQuizzes[key] {
				return fmt.Errorf("%w: judul kuis %q sudah digunakan pada course ini", errWorkbookConflict, item.Title)
			}
			existingQuizzes[key] = true
			if item.MaterialTitle != "" {
				if _, exists := existingMaterials[strings.ToLower(item.MaterialTitle)]; !exists {
					return fmt.Errorf("%w: materi terkait %q pada kuis %q tidak ditemukan di course ini", errWorkbookReference, item.MaterialTitle, item.Title)
				}
			}
		}
		for _, item := range rows.Materials {
			id := uuid.NewString()
			doc, _ := json.Marshal(map[string]any{"type": "doc", "content": richParagraphs(item.Content)})
			rich := string(doc)
			material := materials.Material{ID: id, CourseID: courseID, AuthorID: actor.UserID, Title: item.Title, Description: item.Description, Content: item.Content, ContentJSON: &rich, Position: item.Position, EstimatedMinutes: item.EstimatedMinutes, Status: materials.StatusDraft}
			if err := tx.Create(&material).Error; err != nil {
				return err
			}
			existingMaterials[strings.ToLower(item.Title)] = id
		}
		for _, item := range rows.Assignments {
			assignment := assignments.Assignment{ID: uuid.NewString(), CourseID: courseID, AuthorID: actor.UserID, Title: item.Title, Instructions: item.Instructions, DueAt: item.DueAt.UTC(), MaxScore: item.MaxScore, RubricJSON: item.RubricJSON, Status: assignments.StatusDraft}
			if err := tx.Create(&assignment).Error; err != nil {
				return err
			}
		}
		for _, item := range rows.Quizzes {
			quiz := practice.Quiz{ID: uuid.NewString(), CourseID: courseID, AuthorID: actor.UserID, Title: item.Title, Instructions: item.Instructions, Position: item.Position, MaxAttempts: item.MaxAttempts, Status: practice.StatusDraft}
			if item.MaterialTitle != "" {
				id := existingMaterials[strings.ToLower(item.MaterialTitle)]
				quiz.MaterialID = &id
			}
			if err := tx.Create(&quiz).Error; err != nil {
				return err
			}
			for qi, source := range item.Questions {
				question := practice.QuizQuestion{ID: uuid.NewString(), QuizID: quiz.ID, CourseID: courseID, Prompt: source.Prompt, Points: source.Points, Explanation: source.Explanation, Position: uint(qi + 1)}
				if err := tx.Create(&question).Error; err != nil {
					return err
				}
				for oi, content := range source.Options {
					option := practice.QuizOption{ID: uuid.NewString(), QuestionID: question.ID, Content: content, Position: uint(oi + 1), IsCorrect: oi == source.CorrectOption}
					if err := tx.Create(&option).Error; err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errWorkbookConflict) {
			return ImportSummary{}, apperror.New(http.StatusConflict, "LEARNING_WORKBOOK_CONFLICT", err.Error())
		}
		if errors.Is(err, errWorkbookReference) {
			return ImportSummary{}, apperror.New(http.StatusUnprocessableEntity, "LEARNING_WORKBOOK_INVALID_REFERENCE", err.Error())
		}
		return ImportSummary{}, apperror.Wrap(http.StatusInternalServerError, "LEARNING_WORKBOOK_IMPORT_FAILED", "Data workbook belum dapat diimpor", err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "learning_workbook.imported", EntityType: "course", EntityID: courseID, Metadata: map[string]any{"materials": created.Materials, "assignments": created.Assignments, "quizzes": created.Quizzes}})
	return created, nil
}

func (s *Service) requireManager(ctx context.Context, actor authz.Principal, courseID string) error {
	if !actor.IsTeachingStaff() {
		return apperror.New(http.StatusForbidden, "LEARNING_WORKBOOK_DENIED", "Workbook pembelajaran hanya dapat dikelola oleh guru yang ditugaskan")
	}
	if strings.TrimSpace(courseID) == "" {
		return apperror.New(http.StatusBadRequest, "COURSE_ID_REQUIRED", "Pilih course untuk workbook")
	}
	return s.academics.RequireCourseManager(ctx, actor, courseID)
}

func richParagraphs(content string) []map[string]any {
	return []map[string]any{{"type": "paragraph", "content": []map[string]any{{"type": "text", "text": content}}}}
}
