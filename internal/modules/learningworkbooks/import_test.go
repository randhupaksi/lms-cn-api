package learningworkbooks

import (
	"fmt"
	"testing"
	"time"
)

func TestTemplateWorkbookUsesLmsSheetsAndReadableRows(t *testing.T) {
	data, err := templateWorkbook()
	if err != nil {
		t.Fatal(err)
	}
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
	rows, err := f.GetRows("Materi")
	if err != nil || len(rows) < 3 {
		t.Fatalf("material template header is missing: rows=%d err=%v", len(rows), err)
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
			"A": title, "C": 3, "D": 1, "F": fmt.Sprintf("Pertanyaan %d", row-3),
			"G": 1, "H": "Pilihan A", "I": "Pilihan B", "L": "A",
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
