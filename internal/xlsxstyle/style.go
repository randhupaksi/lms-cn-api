package xlsxstyle

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// WriteTableSheet preserves the LMS workbook's fixed title, note, header and
// data rows so existing template importers keep their row/column coordinates.
func WriteTableSheet(file *excelize.File, sheet, note string, headers []string, rows [][]any, widths []float64, emptyRows ...int) error {
	if len(headers) == 0 || len(widths) < len(headers) {
		return fmt.Errorf("lebar kolom sheet %s tidak lengkap", sheet)
	}
	if !hasSheet(file, sheet) {
		if _, err := file.NewSheet(sheet); err != nil {
			return err
		}
	}
	lastCol := ColumnName(len(headers))
	if err := file.SetCellValue(sheet, "A1", "CITRA NEGARA LMS · "+strings.ToUpper(sheet)); err != nil {
		return err
	}
	if err := file.MergeCell(sheet, "A1", lastCol+"1"); err != nil {
		return err
	}
	if err := file.SetCellValue(sheet, "A2", note); err != nil {
		return err
	}
	if err := file.MergeCell(sheet, "A2", lastCol+"2"); err != nil {
		return err
	}
	for index, header := range headers {
		cell, err := excelize.CoordinatesToCellName(index+1, 3)
		if err != nil {
			return err
		}
		if err := file.SetCellValue(sheet, cell, header); err != nil {
			return err
		}
	}
	for rowIndex, row := range rows {
		for columnIndex, value := range row {
			if columnIndex >= len(headers) {
				return fmt.Errorf("sheet %s memiliki lebih banyak nilai daripada kolom header", sheet)
			}
			cell, err := excelize.CoordinatesToCellName(columnIndex+1, rowIndex+4)
			if err != nil {
				return err
			}
			if err := file.SetCellValue(sheet, cell, value); err != nil {
				return err
			}
		}
	}
	lastRow := len(rows) + 3
	if len(emptyRows) > 0 {
		lastRow = max(lastRow, emptyRows[0]+3)
	}
	return Apply(file, sheet, len(headers), lastRow, widths)
}

func hasSheet(file *excelize.File, sheet string) bool {
	for _, existing := range file.GetSheetList() {
		if existing == sheet {
			return true
		}
	}
	return false
}

// Apply standardizes the layout shared by LMS workbooks without changing the
// row or column contract consumed by importers.
func Apply(file *excelize.File, sheet string, columnCount, lastRow int, widths []float64) error {
	if columnCount < 1 || len(widths) < columnCount {
		return fmt.Errorf("lebar kolom sheet %s tidak lengkap", sheet)
	}
	title, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Calibri", Size: 16, Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"064E3B"}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
	})
	if err != nil {
		return err
	}
	meta, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Calibri", Size: 10, Color: "36574B"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E8F2EC"}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
	})
	if err != nil {
		return err
	}
	header, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Calibri", Size: 11, Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"176B4A"}},
		Alignment: &excelize.Alignment{Vertical: "center", WrapText: true},
		Border:    []excelize.Border{{Type: "bottom", Color: "A3E635", Style: 2}},
	})
	if err != nil {
		return err
	}
	body, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Calibri", Size: 11, Color: "18352B"},
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true},
		Border:    []excelize.Border{{Type: "bottom", Color: "D5E4DC", Style: 1}},
	})
	if err != nil {
		return err
	}
	alt, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Calibri", Size: 11, Color: "18352B"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F2F7F3"}},
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true},
		Border:    []excelize.Border{{Type: "bottom", Color: "D5E4DC", Style: 1}},
	})
	if err != nil {
		return err
	}
	tableHeader, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Calibri", Size: 11, Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"176B4A"}},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border:    []excelize.Border{{Type: "bottom", Color: "A3E635", Style: 2}},
	})
	if err != nil {
		return err
	}
	tableBody, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Calibri", Size: 11, Color: "18352B"},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border:    []excelize.Border{{Type: "bottom", Color: "D5E4DC", Style: 1}},
	})
	if err != nil {
		return err
	}
	tableAlt, err := file.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "Calibri", Size: 11, Color: "18352B"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F2F7F3"}},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border:    []excelize.Border{{Type: "bottom", Color: "D5E4DC", Style: 1}},
	})
	if err != nil {
		return err
	}
	lastCol := ColumnName(columnCount)
	if sheet == "Panduan" {
		if err := file.MergeCell(sheet, "A1", "B1"); err != nil {
			return err
		}
		if err := file.MergeCell(sheet, "A2", "B2"); err != nil {
			return err
		}
		if err := file.SetRowHeight(sheet, 1, 36); err != nil {
			return err
		}
		if err := file.SetCellStyle(sheet, "A1", "B1", title); err != nil {
			return err
		}
		if err := file.SetCellStyle(sheet, "A2", "B2", meta); err != nil {
			return err
		}
		if err := file.SetCellStyle(sheet, "A3", "B3", header); err != nil {
			return err
		}
		for row := 4; row <= 11; row++ {
			style := body
			if row%2 == 0 {
				style = alt
			}
			if err := file.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("B%d", row), style); err != nil {
				return err
			}
			if err := file.SetRowHeight(sheet, row, 36); err != nil {
				return err
			}
		}
		if err := file.SetColWidth(sheet, "A", "A", widths[0]); err != nil {
			return err
		}
		return file.SetColWidth(sheet, "B", "B", widths[1])
	}
	if err := file.SetRowHeight(sheet, 1, 36); err != nil {
		return err
	}
	if err := file.SetRowHeight(sheet, 2, 38); err != nil {
		return err
	}
	if err := file.SetRowHeight(sheet, 3, 32); err != nil {
		return err
	}
	if err := file.SetCellStyle(sheet, "A1", lastCol+"1", title); err != nil {
		return err
	}
	if err := file.SetCellStyle(sheet, "A2", lastCol+"2", meta); err != nil {
		return err
	}
	if err := file.SetCellStyle(sheet, "A3", lastCol+"3", tableHeader); err != nil {
		return err
	}
	for row := 4; row <= lastRow; row++ {
		style := tableBody
		if row%2 == 0 {
			style = tableAlt
		}
		if err := file.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("%s%d", lastCol, row), style); err != nil {
			return err
		}
		height, err := wrappedRowHeight(file, sheet, row, columnCount, widths)
		if err != nil {
			return err
		}
		if err := file.SetRowHeight(sheet, row, height); err != nil {
			return err
		}
	}
	if err := file.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 3, TopLeftCell: "A4", ActivePane: "bottomLeft"}); err != nil {
		return err
	}
	for col := 0; col < columnCount; col++ {
		column := ColumnName(col + 1)
		if err := file.SetColWidth(sheet, column, column, widths[col]); err != nil {
			return err
		}
	}
	return nil
}

func wrappedRowHeight(file *excelize.File, sheet string, row, columnCount int, widths []float64) (float64, error) {
	maxLines := 1
	for column := 1; column <= columnCount; column++ {
		cell, err := excelize.CoordinatesToCellName(column, row)
		if err != nil {
			return 0, err
		}
		value, err := file.GetCellValue(sheet, cell)
		if err != nil {
			return 0, err
		}
		capacity := max(8, int(widths[column-1]*1.15))
		lines := 0
		for _, explicitLine := range strings.Split(value, "\n") {
			length := utf8.RuneCountInString(explicitLine)
			lines += max(1, (length+capacity-1)/capacity)
		}
		maxLines = max(maxLines, lines)
	}
	height := float64(max(2, maxLines)*16 + 4)
	return min(height, 300), nil
}

func ColumnName(index int) string {
	var result string
	for index > 0 {
		index--
		result = string(rune('A'+index%26)) + result
		index /= 26
	}
	return result
}
