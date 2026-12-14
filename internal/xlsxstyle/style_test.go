package xlsxstyle

import (
	"fmt"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestWriteTableSheetUsesWhiteBodyRows(t *testing.T) {
	file := excelize.NewFile()
	defer file.Close()

	if err := WriteTableSheet(file, "Data", "Catatan", []string{"Nama", "Peran"}, [][]any{
		{"Akun Satu", "Guru"},
		{"Akun Dua", "Siswa"},
	}, []float64{24, 18}, 2); err != nil {
		t.Fatalf("write table sheet: %v", err)
	}

	assertWhiteBodyRows(t, file, "Data", 4, 5, 2)
}

func TestApplyUsesWhiteRowsOnGuideSheet(t *testing.T) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Panduan"); err != nil {
		t.Fatalf("rename guide sheet: %v", err)
	}
	for row := 1; row <= 11; row++ {
		if err := file.SetCellValue("Panduan", fmt.Sprintf("A%d", row), "Panduan sintetis"); err != nil {
			t.Fatalf("write guide row %d: %v", row, err)
		}
	}
	if err := Apply(file, "Panduan", 2, 11, []float64{22, 108}); err != nil {
		t.Fatalf("apply guide style: %v", err)
	}

	assertWhiteBodyRows(t, file, "Panduan", 4, 11, 2)
}

func assertWhiteBodyRows(t *testing.T, file *excelize.File, sheet string, firstRow, lastRow, columnCount int) {
	t.Helper()
	var expectedStyleID int
	for row := firstRow; row <= lastRow; row++ {
		for column := 1; column <= columnCount; column++ {
			cell, err := excelize.CoordinatesToCellName(column, row)
			if err != nil {
				t.Fatalf("get %s row %d column %d: %v", sheet, row, column, err)
			}
			styleID, err := file.GetCellStyle(sheet, cell)
			if err != nil {
				t.Fatalf("get %s!%s style: %v", sheet, cell, err)
			}
			if row == firstRow && column == 1 {
				expectedStyleID = styleID
			} else if styleID != expectedStyleID {
				t.Errorf("%s!%s should use the same white body style as the other data cells", sheet, cell)
			}
			style, err := file.GetStyle(styleID)
			if err != nil {
				t.Fatalf("read %s!%s style: %v", sheet, cell, err)
			}
			if style.Fill.Type != "pattern" || len(style.Fill.Color) == 0 || style.Fill.Color[0] != "FFFFFF" {
				t.Errorf("%s!%s should have an explicit white fill, got %#v", sheet, cell, style.Fill)
			}
		}
	}
}
