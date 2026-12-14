package practice

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"lms-cn-api/internal/authz"
	"lms-cn-api/pkg/apperror"

	"github.com/xuri/excelize/v2"
)

func TestPracticeWorkbookTemplateHasOnlyQuestionFields(t *testing.T) {
	data, err := practiceWorkbookTemplate()
	if err != nil {
		t.Fatal(err)
	}
	file, err := openPracticeWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	sheets := file.GetSheetList()
	if len(sheets) != 1 || sheets[0] != "Soal" {
		t.Fatalf("template sheets = %#v, want only Soal", sheets)
	}
	rows, err := file.GetRows("Soal")
	if err != nil || len(rows) != 3 || strings.Join(rows[2], "|") != strings.Join(practiceWorkbookHeaders, "|") {
		t.Fatalf("template must contain only title, note, and question headers: rows=%#v err=%v", rows, err)
	}
	if strings.Contains(strings.Join(practiceWorkbookHeaders, "|"), "Ujian") {
		t.Fatal("practice template must not contain exam settings")
	}
}

func TestPracticeWorkbookPreviewImportsValidRowsAndReportsInvalidRows(t *testing.T) {
	data := practiceWorkbookWithRows(t, [][]any{
		{"Hitung 2 + 2?", "1", "2", "3", "4", "5", "6", "D", 2.5, "Pembahasan sintetis"},
		{"Pertanyaan rusak?", "A", "B", "", "", "", "", "F", "dua", ""},
	})
	preview, err := parsePracticeWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Total != 2 || preview.Valid != 1 || preview.Invalid != 1 || !preview.Importable {
		t.Fatalf("partial preview counts = %#v", preview)
	}
	if preview.Rows[0].ExcelRow != 4 || preview.Rows[0].AnswerKey != "D" || preview.Rows[0].Points != 2.5 || len(preview.Rows[0].Options) != 6 || !preview.Rows[0].Valid {
		t.Fatalf("valid row mapping = %#v", preview.Rows[0])
	}
	issueFields := make(map[string]bool)
	for _, issue := range preview.Rows[1].Issues {
		issueFields[issue.Field] = true
	}
	if preview.Rows[1].Valid || !issueFields["Poin"] || !issueFields["Kunci (A-F)"] {
		t.Fatalf("invalid row did not identify points and answer-key errors: %#v", preview.Rows[1])
	}

	allInvalid, err := parsePracticeWorkbook(practiceWorkbookWithRows(t, [][]any{
		{"Pertanyaan tanpa jawaban", "A", "", "", "", "", "", "B", 1, ""},
	}))
	if err != nil || allInvalid.Importable || allInvalid.Valid != 0 || allInvalid.Invalid != 1 {
		t.Fatalf("all-invalid preview should not be importable: preview=%#v err=%v", allInvalid, err)
	}
}

func TestPracticeWorkbookRejectsWrongHeadersAndFormulaCells(t *testing.T) {
	file, err := openPracticeWorkbook(mustPracticeTemplate(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellValue("Soal", "A3", "Judul Ujian"); err != nil {
		t.Fatal(err)
	}
	encoded, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if _, err := parsePracticeWorkbook(encoded.Bytes()); err == nil || !strings.Contains(err.Error(), "header") {
		t.Fatalf("wrong workbook header should be rejected: %v", err)
	}

	file, err = openPracticeWorkbook(practiceWorkbookWithRows(t, [][]any{
		{"Pertanyaan rumus?", "A", "B", "", "", "", "", "A", 1, ""},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellFormula("Soal", "A4", "=1+1"); err != nil {
		t.Fatal(err)
	}
	encoded, err = file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if _, err := parsePracticeWorkbook(encoded.Bytes()); err == nil || !strings.Contains(err.Error(), "formula") {
		t.Fatalf("formula cell should be rejected: %v", err)
	}
}

func TestPracticeWorkbookAccessIsDeniedBeforeParsing(t *testing.T) {
	service := NewService(nil, nil, nil)
	actor := authz.Principal{Role: "student", UserID: "synthetic-student"}
	if _, err := service.WorkbookTemplate(context.Background(), actor, "course"); err == nil {
		t.Fatal("student received a Practice workbook template")
	}
	if _, err := service.PreviewWorkbook(context.Background(), actor, "course", []byte("not an XLSX")); err == nil {
		t.Fatal("student reached Practice workbook parsing")
	} else if appErr, ok := apperror.As(err); !ok || appErr.Status != http.StatusForbidden {
		t.Fatalf("student preview error = %#v, want forbidden", err)
	}
}

func practiceWorkbookWithRows(t *testing.T, rows [][]any) []byte {
	t.Helper()
	file, err := openPracticeWorkbook(mustPracticeTemplate(t))
	if err != nil {
		t.Fatal(err)
	}
	for rowIndex, row := range rows {
		for column, value := range row {
			cell, err := excelize.CoordinatesToCellName(column+1, rowIndex+4)
			if err != nil {
				t.Fatal(err)
			}
			if err := file.SetCellValue("Soal", cell, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	encoded, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

func mustPracticeTemplate(t *testing.T) []byte {
	t.Helper()
	data, err := practiceWorkbookTemplate()
	if err != nil {
		t.Fatal(err)
	}
	return data
}
