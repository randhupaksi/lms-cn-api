package learningworkbooks

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestTemplateWorkbookUsesLmsSheetsAndReadableRows(t *testing.T) {
	data, err := templateWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	assertNoAutoFilters(t, data)
	f, err := openWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, sheet := range []string{"Panduan", "Materi", "Tugas", "Kuis"} {
		index, err := f.GetSheetIndex(sheet)
		if err != nil || index < 0 {
			t.Fatalf("template is missing %s sheet", sheet)
		}
	}
	assertLearningTableLayout(t, f, "Tugas", "E")
	rows, err := f.GetRows("Materi")
	if err != nil || len(rows) < 3 {
		t.Fatalf("material template header is missing: rows=%d err=%v", len(rows), err)
	}
	taskRows, err := f.GetRows("Tugas")
	if err != nil || len(taskRows) < 3 || taskRows[2][0] != assignmentHeaders[0] || taskRows[2][2] != assignmentHeaders[2] {
		t.Fatalf("assignment header row must retain its import contract: rows=%#v err=%v", taskRows, err)
	}
}

func TestAssignmentExportKeepsSharedWorkbookLayoutAndWibDate(t *testing.T) {
	dueAt := time.Date(2027, 1, 15, 2, 30, 0, 0, time.UTC)
	data, err := exportWorkbook(workbookRows{Assignments: []AssignmentRow{{
		Title: "Tugas sintetis", Instructions: strings.Repeat("Instruksi sintetis dengan pembungkus baris. ", 8),
		DueAt: dueAt, MaxScore: 100,
	}}}, "Course sintetis")
	if err != nil {
		t.Fatal(err)
	}
	assertNoAutoFilters(t, data)
	f, err := openWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got := strings.Join(f.GetSheetList(), "|"); got != "Materi|Tugas|Kuis" {
		t.Fatalf("learning report export should contain only contextual data sheets, got %q", got)
	}
	assertLearningTableLayout(t, f, "Tugas", "E")
	rows, err := f.GetRows("Tugas")
	if err != nil || len(rows) < 4 || len(rows[2]) != len(assignmentHeaders) || rows[3][0] != "Tugas sintetis" || rows[3][2] != "2027-01-15 09:30" {
		t.Fatalf("task export changed the header/data row or WIB date contract: %#v err=%v", rows, err)
	}
	headerStyle, err := f.GetCellStyle("Tugas", "A3")
	if err != nil {
		t.Fatal(err)
	}
	bodyStyle, err := f.GetCellStyle("Tugas", "A4")
	if err != nil || headerStyle == bodyStyle {
		t.Fatalf("task export should retain differentiated heading/body style: header=%d body=%d err=%v", headerStyle, bodyStyle, err)
	}
	rowHeight, err := f.GetRowHeight("Tugas", 4)
	if err != nil || rowHeight <= 20 {
		t.Fatalf("wrapped task content should receive a readable row height: height=%v err=%v", rowHeight, err)
	}
	parsed, err := parseWorkbook(data, time.Now())
	if err != nil || len(parsed.Assignments) != 1 || parsed.Assignments[0].Title != "Tugas sintetis" {
		t.Fatalf("learning report export should remain a valid import round trip: %#v err=%v", parsed, err)
	}
}

func assertLearningTableLayout(t *testing.T, file *excelize.File, sheet, lastColumn string) {
	t.Helper()
	merges, err := file.GetMergeCells(sheet, true)
	if err != nil {
		t.Fatalf("read %s title merges: %v", sheet, err)
	}
	got := make(map[string]bool, len(merges))
	for _, merge := range merges {
		got[merge[0]] = true
	}
	for _, ref := range []string{"A1:" + lastColumn + "1", "A2:" + lastColumn + "2"} {
		if !got[ref] {
			t.Errorf("%s title/note should span the actual table width (%s), merges=%v", sheet, ref, got)
		}
	}
	for _, cell := range []string{"A3", "A4"} {
		styleID, err := file.GetCellStyle(sheet, cell)
		if err != nil {
			t.Fatalf("read %s!%s style: %v", sheet, cell, err)
		}
		style, err := file.GetStyle(styleID)
		if err != nil || style.Alignment == nil || style.Alignment.Horizontal != "center" || style.Alignment.Vertical != "center" || !style.Alignment.WrapText {
			t.Errorf("%s!%s should be centered in both directions and wrap text: style=%#v err=%v", sheet, cell, style, err)
		}
	}
}

func assertNoAutoFilters(t *testing.T, data []byte) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open synthetic XLSX archive: %v", err)
	}
	for _, entry := range archive.File {
		if !strings.HasPrefix(entry.Name, "xl/") {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatalf("read XLSX entry %s: %v", entry.Name, err)
		}
		contents, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read XLSX entry %s: %v %v", entry.Name, readErr, closeErr)
		}
		if strings.Contains(string(contents), "<autoFilter") || strings.Contains(entry.Name, "xl/tables/") {
			t.Fatalf("unexpected filter/table metadata in %s", entry.Name)
		}
	}
}

func TestParseWorkbookValidatesRowsAndRejectsFormulaCells(t *testing.T) {
	data, err := templateWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	f, err := openWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Materi", "A4", "Energi dan perubahannya"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Materi", "C4", "Energi dapat berubah dari satu bentuk ke bentuk lain."); err != nil {
		t.Fatal(err)
	}
	encoded, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	rows, err := parseWorkbook(encoded.Bytes(), time.Now().Add(-time.Hour))
	if err != nil || len(rows.Materials) != 1 || rows.Materials[0].Title != "Energi dan perubahannya" {
		t.Fatalf("valid row was not parsed: %#v err=%v", rows.Materials, err)
	}

	formulaFile, err := openWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := formulaFile.SetCellFormula("Materi", "A4", `="Formula"`); err != nil {
		t.Fatal(err)
	}
	formulaBook, err := formulaFile.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = formulaFile.Close()
	if _, err := parseWorkbook(formulaBook.Bytes(), time.Now()); err == nil {
		t.Fatal("formula cell must be rejected")
	}
}

func TestParseWorkbookRejectsOversizedInput(t *testing.T) {
	if _, err := openWorkbook(make([]byte, maxWorkbookBytes+1)); err == nil {
		t.Fatal("oversized workbook must be rejected")
	}
}

func TestParseWorkbookGroupsQuizTitlesWithoutCaseDifferences(t *testing.T) {
	data, err := templateWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	f, err := openWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	for row, title := range map[int]string{4: "Pecahan", 5: "pecahan"} {
		values := map[string]any{
			"A": title, "B": "Petunjuk sama", "C": 3, "D": 1, "E": "Materi sama",
			"F": fmt.Sprintf("Pertanyaan %d", row-3), "G": 1, "H": "Pilihan A", "I": "Pilihan B", "L": "A",
		}
		for column, value := range values {
			cell := fmt.Sprintf("%s%d", column, row)
			if err := f.SetCellValue("Kuis", cell, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	encoded, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	parsed, err := parseWorkbook(encoded.Bytes(), time.Now())
	if err != nil || len(parsed.Quizzes) != 1 || len(parsed.Quizzes[0].Questions) != 2 {
		t.Fatalf("case-insensitive quiz group was not parsed: %#v err=%v", parsed.Quizzes, err)
	}
}

func TestParseWorkbookRejectsTrailingCharactersInNumericCells(t *testing.T) {
	data, err := templateWorkbook()
	if err != nil {
		t.Fatal(err)
	}
	f, err := openWorkbook(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Materi", "A4", "Pengukuran"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Materi", "C4", "Mengukur panjang dan waktu."); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Materi", "D4", "4salah"); err != nil {
		t.Fatal(err)
	}
	encoded, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := parseWorkbook(encoded.Bytes(), time.Now()); err == nil {
		t.Fatal("numeric cells with trailing text must be rejected")
	}
}
