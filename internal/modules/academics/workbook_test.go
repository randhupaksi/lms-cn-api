package academics

import (
	"bytes"
	"testing"

	"lms-cn-api/internal/authz"

	"github.com/xuri/excelize/v2"
)

func TestStructureWorkbookTemplateContainsAllStructureSheets(t *testing.T) {
	data, err := NewService(nil, nil).StructureWorkbookTemplate(authz.Principal{Role: "admin"})
	if err != nil {
		t.Fatalf("create academic structure template: %v", err)
	}
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open academic structure template: %v", err)
	}
	defer file.Close()

	want := map[string][]string{
		"Jurusan":        {"Kode Jurusan", "Nama Jurusan", "Status (Aktif/Nonaktif)"},
		"Kelas":          {"Tahun Ajaran", "Tingkat (1–12)", "Kode Jurusan", "Nomor Rombel"},
		"Mata Pelajaran": {"Kode Mata Pelajaran", "Nama Mata Pelajaran", "Status (Aktif/Nonaktif)"},
	}
	sheets := file.GetSheetList()
	if len(sheets) != len(want) {
		t.Fatalf("template sheets = %#v, want exactly the three structure sheets", sheets)
	}
	for sheet, headers := range want {
		if !containsString(sheets, sheet) {
			t.Errorf("template is missing sheet %q", sheet)
			continue
		}
		for column, expected := range headers {
			cell, _ := excelize.CoordinatesToCellName(column+1, 3)
			actual, err := file.GetCellValue(sheet, cell)
			if err != nil || actual != expected {
				t.Errorf("%s!%s = %q, %v; want %q", sheet, cell, actual, err, expected)
			}
		}
	}
}

func TestStructureWorkbookTemplateRequiresAcademicManager(t *testing.T) {
	_, err := NewService(nil, nil).StructureWorkbookTemplate(authz.Principal{Role: "teacher"})
	if err == nil {
		t.Fatal("teacher must not download the academic structure template")
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
