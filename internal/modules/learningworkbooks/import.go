package learningworkbooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

var wib = time.FixedZone("WIB", 7*60*60)

var (
	errWorkbookConflict  = errors.New("learning workbook conflicts with existing course content")
	errWorkbookReference = errors.New("learning workbook refers to a missing material")
)

func parseWorkbook(data []byte, now time.Time) (workbookRows, error) {
	f, err := openWorkbook(data)
	if err != nil {
		return workbookRows{}, fmt.Errorf("file bukan workbook XLSX yang dapat dibaca")
	}
	defer f.Close()
	for _, sheet := range f.GetSheetList() {
		if sheet != "Panduan" && sheet != "Materi" && sheet != "Tugas" && sheet != "Kuis" {
			return workbookRows{}, fmt.Errorf("sheet %q tidak dikenali; gunakan template LMS Citra Negara", sheet)
		}
	}
	materials, err := readRows(f, "Materi", materialHeaders)
	if err != nil {
		return workbookRows{}, err
	}
	assignments, err := readRows(f, "Tugas", assignmentHeaders)
	if err != nil {
		return workbookRows{}, err
	}
	quizzes, err := readRows(f, "Kuis", quizHeaders)
	if err != nil {
		return workbookRows{}, err
	}
	result := workbookRows{}
	for i, row := range materials {
		if blankRow(row) || isLearningWorkbookExampleRow("Materi", row) {
			continue
		}
		item := MaterialRow{Title: valueAt(row, 0), Description: valueAt(row, 1), Content: valueAt(row, 2), Position: uintAt(row, 3, defaultWorkbookRowPosition("Materi", materials, i)), EstimatedMinutes: uintAt(row, 4, 5)}
		if item.Title == "" || item.Content == "" {
			return workbookRows{}, fmt.Errorf("Materi baris %d: judul dan isi materi wajib diisi", i+4)
		}
		if len([]rune(item.Title)) > 180 || len(item.Content) > 50000 || item.EstimatedMinutes < 1 || item.EstimatedMinutes > 360 || item.Position < 1 || item.Position > 1000 {
			return workbookRows{}, fmt.Errorf("Materi baris %d: panjang judul, urutan, atau estimasi baca di luar batas", i+4)
		}
		result.Materials = append(result.Materials, item)
	}
	if len(result.Materials) > maxWorkbookRows {
		return workbookRows{}, fmt.Errorf("Sheet Materi maksimal berisi %d baris data", maxWorkbookRows)
	}
	for i, row := range assignments {
		if blankRow(row) || isLearningWorkbookExampleRow("Tugas", row) {
			continue
		}
		item := AssignmentRow{Title: valueAt(row, 0), Instructions: valueAt(row, 1)}
		if item.Title == "" || item.Instructions == "" {
			return workbookRows{}, fmt.Errorf("Tugas baris %d: judul dan instruksi wajib diisi", i+4)
		}
		if len([]rune(item.Title)) > 180 || len(item.Instructions) > 20000 {
			return workbookRows{}, fmt.Errorf("Tugas baris %d: panjang judul atau instruksi melebihi batas", i+4)
		}
		item.DueAt, err = time.ParseInLocation("2006-01-02 15:04", valueAt(row, 2), wib)
		if err != nil || !item.DueAt.After(now) {
			return workbookRows{}, fmt.Errorf("Tugas baris %d: tenggat WIB harus valid dan berada di masa depan", i+4)
		}
		item.MaxScore, err = floatAt(row, 3, 100)
		if err != nil || item.MaxScore <= 0 || item.MaxScore > 10000 || math.IsNaN(item.MaxScore) || math.IsInf(item.MaxScore, 0) {
			return workbookRows{}, fmt.Errorf("Tugas baris %d: skor maksimal harus lebih dari 0 dan tidak lebih dari 10000", i+4)
		}
		if rubricText := strings.TrimSpace(valueAt(row, 4)); rubricText != "" {
			var rubric []workbookRubricCriterion
			if json.Unmarshal([]byte(rubricText), &rubric) != nil || !validRubric(rubric, item.MaxScore) {
				return workbookRows{}, fmt.Errorf("Tugas baris %d: format rubrik JSON atau jumlah poin rubrik tidak valid", i+4)
			}
			encoded, _ := json.Marshal(rubric)
			encodedText := string(encoded)
			item.RubricJSON = &encodedText
		}
		result.Assignments = append(result.Assignments, item)
	}
	if len(result.Assignments) > maxWorkbookRows {
		return workbookRows{}, fmt.Errorf("Sheet Tugas maksimal berisi %d baris data", maxWorkbookRows)
	}
	quizIndex := make(map[string]int)
	for i, row := range quizzes {
		if blankRow(row) || isLearningWorkbookExampleRow("Kuis", row) {
			continue
		}
		title := valueAt(row, 0)
		prompt := valueAt(row, 5)
		if title == "" || prompt == "" {
			return workbookRows{}, fmt.Errorf("Kuis baris %d: judul kuis dan pertanyaan wajib diisi", i+4)
		}
		if len([]rune(title)) > 180 || len(prompt) > 10000 {
			return workbookRows{}, fmt.Errorf("Kuis baris %d: judul atau pertanyaan melebihi batas", i+4)
		}
		attempts := uintAt(row, 2, 3)
		position := uintAt(row, 3, 1)
		quizKey := strings.ToLower(strings.TrimSpace(title))
		groupIndex, exists := quizIndex[quizKey]
		if !exists {
			if len(quizIndex) >= maxWorkbookRows {
				return workbookRows{}, fmt.Errorf("Workbook maksimal memuat %d kuis", maxWorkbookRows)
			}
			quizIndex[quizKey] = len(result.Quizzes)
			result.Quizzes = append(result.Quizzes, QuizRow{Title: title, Instructions: valueAt(row, 1), MaxAttempts: attempts, Position: position, MaterialTitle: valueAt(row, 4)})
			groupIndex = len(result.Quizzes) - 1
		} else {
			group := result.Quizzes[groupIndex]
			if group.Instructions != valueAt(row, 1) || group.MaxAttempts != attempts || group.Position != position || group.MaterialTitle != valueAt(row, 4) {
				return workbookRows{}, fmt.Errorf("Kuis baris %d: pengaturan kuis harus sama pada semua baris dengan judul yang sama", i+4)
			}
		}
		group := &result.Quizzes[groupIndex]
		if attempts < 1 || attempts > 99 || position < 1 || position > 1000 || len(group.Questions) >= 50 {
			return workbookRows{}, fmt.Errorf("Kuis baris %d: batas kesempatan, urutan, atau jumlah pertanyaan tidak valid", i+4)
		}
		points, numberErr := floatAt(row, 6, 1)
		if numberErr != nil || points <= 0 || points > 1000 {
			return workbookRows{}, fmt.Errorf("Kuis baris %d: poin soal harus lebih dari 0 dan maksimal 1000", i+4)
		}
		options := []string{valueAt(row, 7), valueAt(row, 8), valueAt(row, 9), valueAt(row, 10)}
		key := strings.ToUpper(strings.TrimSpace(valueAt(row, 11)))
		correct := -1
		if len(key) == 1 && key[0] >= 'A' && key[0] <= 'D' {
			correct = int(key[0] - 'A')
		}
		if correct < 0 || options[correct] == "" {
			return workbookRows{}, fmt.Errorf("Kuis baris %d: kunci jawaban harus menunjuk ke pilihan A–D yang terisi", i+4)
		}
		cleanOptions := make([]string, 0, 4)
		correctOption := -1
		for optionIndex, option := range options {
			if option == "" {
				continue
			}
			if len(option) > 2000 {
				return workbookRows{}, fmt.Errorf("Kuis baris %d: pilihan jawaban melebihi 2000 karakter", i+4)
			}
			if optionIndex == correct {
				correctOption = len(cleanOptions)
			}
			cleanOptions = append(cleanOptions, option)
		}
		if len(cleanOptions) < 2 {
			return workbookRows{}, fmt.Errorf("Kuis baris %d: sedikitnya dua pilihan jawaban harus diisi", i+4)
		}
		group.Questions = append(group.Questions, QuestionRow{Prompt: prompt, Points: points, Options: cleanOptions, CorrectOption: correctOption, Explanation: valueAt(row, 12)})
	}
	questionCount := 0
	for _, quiz := range result.Quizzes {
		questionCount += len(quiz.Questions)
	}
	if questionCount > maxWorkbookRows {
		return workbookRows{}, fmt.Errorf("Sheet Kuis maksimal berisi %d baris pertanyaan", maxWorkbookRows)
	}
	for i, quiz := range result.Quizzes {
		if len(quiz.Questions) == 0 {
			return workbookRows{}, fmt.Errorf("Kuis %q tidak memiliki pertanyaan", quiz.Title)
		}
		if len(quiz.Instructions) > 2000 {
			return workbookRows{}, fmt.Errorf("Kuis baris %d: petunjuk melebihi 2000 karakter", i+4)
		}
	}
	if len(result.Materials)+len(result.Assignments)+questionCount == 0 {
		return workbookRows{}, fmt.Errorf("Workbook belum berisi materi, tugas, atau pertanyaan kuis")
	}
	return result, nil
}

type workbookRubricCriterion struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	MaxScore    float64 `json:"max_score"`
}

func validRubric(criteria []workbookRubricCriterion, maxScore float64) bool {
	if len(criteria) == 0 || len(criteria) > 12 {
		return false
	}
	seen := map[string]bool{}
	total := 0.0
	for _, criterion := range criteria {
		if strings.TrimSpace(criterion.ID) == "" || strings.TrimSpace(criterion.Title) == "" || criterion.MaxScore <= 0 || criterion.MaxScore > maxScore || seen[criterion.ID] {
			return false
		}
		seen[criterion.ID] = true
		total += criterion.MaxScore
	}
	return math.Abs(total-maxScore) <= 0.01
}

func readRows(f *excelize.File, sheet string, headers []string) ([][]string, error) {
	rows, err := f.GetRows(sheet, excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, fmt.Errorf("Sheet %s tidak dapat dibaca", sheet)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("Sheet %s tidak memiliki header template", sheet)
	}
	if len(rows) < 3 || len(rows[2]) != len(headers) {
		return nil, fmt.Errorf("Header sheet %s tidak sesuai template", sheet)
	}
	for column, expected := range headers {
		if strings.TrimSpace(rows[2][column]) != expected {
			return nil, fmt.Errorf("Header kolom %d pada sheet %s tidak sesuai template", column+1, sheet)
		}
	}
	for r, row := range rows[3:] {
		for c := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+4)
			formula, _ := f.GetCellFormula(sheet, cell)
			if formula != "" {
				return nil, fmt.Errorf("Sheet %s baris %d memuat formula; gunakan nilai biasa", sheet, r+4)
			}
		}
	}
	dataRows := rows[3:]
	dataCount := 0
	for _, row := range dataRows {
		if !blankRow(row) && !isLearningWorkbookExampleRow(sheet, row) {
			dataCount++
		}
	}
	if dataCount > maxWorkbookRows {
		return nil, fmt.Errorf("Sheet %s maksimal memiliki %d baris data", sheet, maxWorkbookRows)
	}
	return rows[3:], nil
}

func isLearningWorkbookExampleRow(sheet string, row []string) bool {
	example, ok := templateExampleRows[sheet]
	if !ok {
		return false
	}
	for index, expected := range example {
		if valueAt(row, index) != fmt.Sprint(expected) {
			return false
		}
	}
	for index := len(example); index < len(row); index++ {
		if strings.TrimSpace(row[index]) != "" {
			return false
		}
	}
	return true
}

func defaultWorkbookRowPosition(sheet string, rows [][]string, currentIndex int) uint {
	position := currentIndex + 1
	for index := 0; index < currentIndex; index++ {
		if isLearningWorkbookExampleRow(sheet, rows[index]) {
			position--
		}
	}
	return uint(max(position, 1))
}

func blankRow(row []string) bool {
	for _, value := range row {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}
func valueAt(row []string, index int) string {
	if index >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[index])
}
func uintAt(row []string, index int, fallback uint) uint {
	raw := valueAt(row, index)
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		return 0
	}
	return uint(value)
}
func floatAt(row []string, index int, fallback float64) (float64, error) {
	raw := valueAt(row, index)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseFloat(raw, 64)
	return value, err
}
