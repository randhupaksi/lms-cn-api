package assignments

import (
	"net/http"

	"lms-cn-api/pkg/apperror"
)

func validateGradeScore(score *float64) (float64, error) {
	if score == nil {
		return 0, apperror.New(
			http.StatusUnprocessableEntity,
			"ASSIGNMENT_SCORE_REQUIRED",
			"Nilai wajib diisi. Masukkan 0 jika hasil penilaian memang nol",
		)
	}
	if *score < 0 {
		return 0, apperror.New(
			http.StatusUnprocessableEntity,
			"ASSIGNMENT_SCORE_INVALID",
			"Nilai tidak boleh kurang dari 0",
		)
	}
	return *score, nil
}
