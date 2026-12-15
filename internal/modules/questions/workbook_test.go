package questions

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"lms-cn-api/internal/authz"

	"github.com/xuri/excelize/v2"
)

func TestQuestionTemplateRoundTripsSingleChoiceQuestions(t *testing.T) {
	data, err := questionTemplateWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	file, err := openQuestionWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(file.GetSheetList(), "|"); got != "Panduan|Soal" {
		t.Fatalf("unexpected template sheets: %s", got)
	}
	rows, err := file.GetRows("Soal")
	if err != nil || len(rows) < 3 || strings.Join(rows[2], "|") != strings.Join(questionWorkbookHeaders, "|") {
		t.Fatalf("template header contract changed: rows=%#v err=%v", rows, err)
	}
	merges, err := file.GetMergeCells("Soal", true)
	if err != nil {
		t.Fatal(err)
	}
	mergeRefs := make(map[string]bool, len(merges))
	for _, merge := range merges {
		mergeRefs[merge[0]] = true
	}
	if !mergeRefs["A1:H1"] || !mergeRefs["A2:H2"] {
		t.Fatalf("title and description must span the real table width: %#v", merges)
	}
	assertQuestionWorkbookHasNoAutoFilter(t, data)
	if err := file.SetCellValue("Soal", "A4", "Contoh pertanyaan sintetis?"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellValue("Soal", "B4", "Opsi satu"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellValue("Soal", "C4", "Opsi dua"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellValue("Soal", "F4", "B"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellValue("Soal", "G4", 2.5); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellValue("Soal", "H4", "Pembahasan sintetis."); err != nil {
		t.Fatal(err)
	}
	encoded, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	preview, questions, err := parseQuestionWorkbook(encoded.Bytes())
	if err != nil || !preview.Importable || preview.Total != 1 || preview.Valid != 1 || len(questions) != 1 {
		t.Fatalf("synthetic question did not round trip: preview=%#v questions=%#v err=%v", preview, questions, err)
	}
	if questions[0].Type != TypeSingleChoice || questions[0].Options[0].IsCorrect || !questions[0].Options[1].IsCorrect || questions[0].Explanation != "Pembahasan sintetis." || questions[0].DefaultPoints != 2.5 {
		t.Fatalf("question data was not mapped accurately: %#v", questions[0])
	}
}

func TestQuestionWorkbookPreviewReportsRowErrorsAndRejectsFormula(t *testing.T) {
	data := workbookWithQuestion(t, "Pertanyaan sintetis", "Opsi A", "", "", "", "B", 1, "")
	preview, questions, err := parseQuestionWorkbook(data)
	if err != nil || preview.Total != 1 || preview.Invalid != 1 || preview.Importable || len(questions) != 0 {
		t.Fatalf("invalid synthetic row should be previewed without an importable question: %#v %#v %v", preview, questions, err)
	}
	foundOptionIssue := false
	for _, issue := range preview.Rows[0].Issues {
		if issue.Field == "Opsi A-D" {
			foundOptionIssue = true
		}
	}
	if !foundOptionIssue {
		t.Fatalf("row preview did not identify missing choices: %#v", preview.Rows[0].Issues)
	}

	file, err := openQuestionWorkbook(workbookWithQuestion(t, "Pertanyaan rumus", "A", "B", "", "", "A", 1, ""))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellFormula("Soal", "A4", `="Formula"`); err != nil {
		t.Fatal(err)
	}
	encoded, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	if _, _, err := parseQuestionWorkbook(encoded.Bytes()); err == nil || !strings.Contains(err.Error(), "formula") {
		t.Fatalf("formula cell should be rejected: %v", err)
	}

	guide, err := openQuestionWorkbook(mustQuestionTemplate(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := guide.SetCellFormula("Panduan", "B3", `="Formula panduan"`); err != nil {
		t.Fatal(err)
	}
	guideWorkbook, err := guide.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = guide.Close()
	if _, err := openQuestionWorkbook(guideWorkbook.Bytes()); err == nil || !strings.Contains(err.Error(), "formula") {
		t.Fatalf("formula in any workbook sheet should be rejected: %v", err)
	}
}

func TestQuestionWorkbookRejectsDuplicateRowsAndWrongNumericTypes(t *testing.T) {
	file, err := openQuestionWorkbook(mustQuestionTemplate(t))
	if err != nil {
		t.Fatal(err)
	}
	for row := 4; row <= 5; row++ {
		for col, value := range []any{"Pertanyaan duplikat", "Opsi A", "Opsi B", "", "", "A", 1, ""} {
			cell, _ := excelize.CoordinatesToCellName(col+1, row)
			if err := file.SetCellValue("Soal", cell, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := file.SetCellValue("Soal", "G5", "dua"); err != nil {
		t.Fatal(err)
	}
	encoded, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	preview, questions, err := parseQuestionWorkbook(encoded.Bytes())
	if err != nil || preview.Total != 2 || preview.Invalid != 1 || preview.Valid != 1 || preview.Importable || len(questions) != 1 {
		t.Fatalf("duplicate and bad-type rows should invalidate the whole file: %#v %#v %v", preview, questions, err)
	}
}

func TestQuestionWorkbookAuthorizationStopsBeforeParsing(t *testing.T) {
	service := NewService(nil, nil, nil)
	if _, err := service.WorkbookTemplate(structPrincipal("student")); err == nil {
		t.Fatal("student received the teacher question template")
	}
	if _, err := service.PreviewWorkbook(context.Background(), structPrincipal("student"), "synthetic-course", []byte("not xlsx")); err == nil {
		t.Fatal("student reached workbook parsing")
	}
	if _, err := service.ImportWorkbook(context.Background(), structPrincipal("student"), "synthetic-course", "", []byte("not xlsx")); err == nil {
		t.Fatal("student reached import")
	}
}

func TestExternalWorkbookRelationshipsAreRejected(t *testing.T) {
	unsafe := []byte(`<Relationships><Relationship Target="https://example.invalid/book.xlsx" TargetMode = "External" /></Relationships>`)
	external, err := hasExternalRelationship(unsafe)
	if err != nil || !external {
		t.Fatalf("external relation should be detected despite attribute spacing: external=%v err=%v", external, err)
	}
	if _, err := hasExternalRelationship([]byte(`<Relationships>`)); err == nil {
		t.Fatal("malformed relationship XML should be rejected")
	}
}

func structPrincipal(role string) authz.Principal {
	return authz.Principal{Role: role, UserID: "synthetic-user"}
}

func workbookWithQuestion(t *testing.T, stem, a, b, c, d, key string, points any, explanation string) []byte {
	t.Helper()
	file, err := openQuestionWorkbook(mustQuestionTemplate(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.RemoveRow("Soal", 4); err != nil {
		t.Fatal(err)
	}
	values := []any{stem, a, b, c, d, key, points, explanation}
	for index, value := range values {
		cell, _ := excelize.CoordinatesToCellName(index+1, 4)
		if value == "" {
			continue
		}
		if err := file.SetCellValue("Soal", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	data, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	return data.Bytes()
}

func mustQuestionTemplate(t *testing.T) []byte {
	t.Helper()
	data, err := questionTemplateWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertQuestionWorkbookHasNoAutoFilter(t *testing.T, data []byte) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range archive.File {
		if !strings.HasPrefix(entry.Name, "xl/") {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("cannot read workbook entry %s: %v %v", entry.Name, readErr, closeErr)
		}
		if strings.Contains(string(content), "<autoFilter") || strings.Contains(entry.Name, "xl/tables/") {
			t.Fatalf("unexpected filter/table metadata in %s", entry.Name)
		}
	}
}
