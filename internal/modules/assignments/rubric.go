package assignments

import (
	"encoding/json"
	"math"
	"net/http"
	"strings"

	"lms-cn-api/pkg/apperror"
)

func encodeRubric(criteria []RubricCriterion, maxScore float64) (*string, error) {
	if len(criteria) == 0 {
		return nil, nil
	}
	if len(criteria) > 12 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_INVALID", "Rubrik maksimal memiliki 12 kriteria")
	}
	seen := make(map[string]struct{}, len(criteria))
	var total float64
	for i := range criteria {
		criteria[i].ID = strings.TrimSpace(criteria[i].ID)
		criteria[i].Title = strings.TrimSpace(criteria[i].Title)
		criteria[i].Description = strings.TrimSpace(criteria[i].Description)
		if criteria[i].ID == "" || criteria[i].Title == "" || criteria[i].MaxScore <= 0 || math.IsNaN(criteria[i].MaxScore) || math.IsInf(criteria[i].MaxScore, 0) {
			return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_INVALID", "Setiap kriteria rubrik memerlukan nama dan poin maksimal yang valid")
		}
		if _, ok := seen[criteria[i].ID]; ok {
			return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_INVALID", "ID kriteria rubrik harus unik")
		}
		seen[criteria[i].ID] = struct{}{}
		total += criteria[i].MaxScore
	}
	if math.Abs(total-maxScore) > 0.01 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_TOTAL_INVALID", "Jumlah poin rubrik harus sama dengan skor maksimal tugas")
	}
	encoded, err := json.Marshal(criteria)
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "ASSIGNMENT_RUBRIC_FAILED", "Rubrik tugas belum dapat disimpan", err)
	}
	value := string(encoded)
	return &value, nil
}

func validateRubricScores(raw *string, scores []RubricScore, totalScore float64) (*string, error) {
	criteria := decodeRubric(raw)
	if len(criteria) == 0 {
		if len(scores) != 0 {
			return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_SCORE_INVALID", "Tugas ini tidak menggunakan rubrik")
		}
		return nil, nil
	}
	if len(scores) != len(criteria) {
		return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_SCORE_REQUIRED", "Nilai untuk setiap kriteria rubrik harus diisi")
	}
	byID := make(map[string]RubricCriterion, len(criteria))
	for _, criterion := range criteria {
		byID[criterion.ID] = criterion
	}
	seen := make(map[string]struct{}, len(scores))
	var sum float64
	for i := range scores {
		scores[i].CriterionID = strings.TrimSpace(scores[i].CriterionID)
		criterion, ok := byID[scores[i].CriterionID]
		if !ok || scores[i].Score < 0 || scores[i].Score > criterion.MaxScore || math.IsNaN(scores[i].Score) || math.IsInf(scores[i].Score, 0) {
			return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_SCORE_INVALID", "Nilai kriteria harus berada dalam rentang poin rubrik")
		}
		if _, ok := seen[scores[i].CriterionID]; ok {
			return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_SCORE_INVALID", "Setiap kriteria hanya dapat dinilai satu kali")
		}
		seen[scores[i].CriterionID] = struct{}{}
		scores[i].Feedback = strings.TrimSpace(scores[i].Feedback)
		sum += scores[i].Score
	}
	if math.Abs(sum-totalScore) > 0.01 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_RUBRIC_TOTAL_INVALID", "Nilai akhir harus sama dengan jumlah nilai setiap kriteria")
	}
	encoded, err := json.Marshal(scores)
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "ASSIGNMENT_RUBRIC_FAILED", "Rincian penilaian belum dapat disimpan", err)
	}
	value := string(encoded)
	return &value, nil
}

func decodeRubric(raw *string) []RubricCriterion {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	var criteria []RubricCriterion
	if json.Unmarshal([]byte(*raw), &criteria) != nil {
		return nil
	}
	return criteria
}

func decodeRubricScores(raw *string) []RubricScore {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	var scores []RubricScore
	if json.Unmarshal([]byte(*raw), &scores) != nil {
		return nil
	}
	return scores
}
