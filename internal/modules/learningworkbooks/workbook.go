package learningworkbooks

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const (
	maxWorkbookBytes    = 5 << 20
	maxWorkbookRows     = 500
	maxWorkbookExpanded = 24 << 20
)

var (
	materialHeaders   = []string{"Judul", "Ringkasan", "Isi materi", "Urutan", "Menit baca"}
	assignmentHeaders = []string{"Judul", "Instruksi", "Tenggat WIB (YYYY-MM-DD HH:mm)", "Skor maksimal", "Rubrik JSON opsional"}
	quizHeaders       = []string{"Judul kuis", "Petunjuk kuis", "Maks. percobaan", "Urutan", "Materi terkait (judul opsional)", "Pertanyaan", "Poin", "Pilihan A", "Pilihan B", "Pilihan C", "Pilihan D", "Kunci (A-D)", "Pembahasan"}
)

func templateWorkbook() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", "Panduan"); err != nil {
		return nil, err
	}
	if err := writeGuide(f); err != nil {
		return nil, err
	}
	for _, sheet := range []struct {
		name    string
		headers []string
		note    string
	}{
		{"Materi", materialHeaders, "Satu baris untuk satu materi. Isi materi dapat berupa teks biasa; teks diimpor sebagai konten terformat dasar."},
		{"Tugas", assignmentHeaders, "Tugas masuk sebagai draft. Tenggat wajib menggunakan waktu WIB pada masa depan. Rubrik opsional ditulis sebagai array JSON."},
		{"Kuis", quizHeaders, "Satu baris untuk satu pertanyaan. Ulangi judul kuis dan pengaturannya pada semua baris dalam kuis yang sama. Kuis masuk sebagai draft."},
	} {
		if err := writeDataSheet(f, sheet.name, sheet.headers, sheet.note, nil); err != nil {
			return nil, err
		}
	}
	buffer, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func exportWorkbook(rows workbookRows, courseName string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", "Panduan"); err != nil {
		return nil, err
	}
	if err := writeGuide(f); err != nil {
		return nil, err
	}
	materialData := make([][]any, 0, len(rows.Materials))
	for _, item := range rows.Materials {
		materialData = append(materialData, []any{item.Title, item.Description, item.Content, item.Position, item.EstimatedMinutes})
	}
	assignmentData := make([][]any, 0, len(rows.Assignments))
	for _, item := range rows.Assignments {
		rubric := ""
		if item.RubricJSON != nil {
			rubric = *item.RubricJSON
		}
		assignmentData = append(assignmentData, []any{item.Title, item.Instructions, item.DueAt.In(time.FixedZone("WIB", 7*3600)).Format("2006-01-02 15:04"), item.MaxScore, rubric})
	}
	quizData := make([][]any, 0)
	for _, quiz := range rows.Quizzes {
		for _, question := range quiz.Questions {
			options := []string{"", "", "", ""}
			for i := 0; i < len(question.Options) && i < len(options); i++ {
				options[i] = question.Options[i]
			}
			key := ""
			if question.CorrectOption >= 0 && question.CorrectOption < 4 {
				key = string(rune('A' + question.CorrectOption))
			}
			quizData = append(quizData, []any{quiz.Title, quiz.Instructions, quiz.MaxAttempts, quiz.Position, quiz.MaterialTitle, question.Prompt, question.Points, options[0], options[1], options[2], options[3], key, question.Explanation})
		}
	}
	if err := writeDataSheet(f, "Materi", materialHeaders, "Course: "+courseName+" · Isi konten siswa dan metadata materi.", materialData); err != nil {
		return nil, err
	}
	if err := writeDataSheet(f, "Tugas", assignmentHeaders, "Course: "+courseName+" · Rubrik tersimpan sebagai JSON pada satu sel.", assignmentData); err != nil {
		return nil, err
	}
	if err := writeDataSheet(f, "Kuis", quizHeaders, "Course: "+courseName+" · Setiap baris mewakili satu soal kuis latihan.", quizData); err != nil {
		return nil, err
	}
	buffer, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func writeGuide(f *excelize.File) error {
	for index, row := range [][]any{
		{"CITRA NEGARA LMS · PUSAT DATA PEMBELAJARAN"},
		{"Template materi, tugas, dan kuis latihan untuk satu course."},
		{"Mulai di sini", "Cara menggunakan workbook"},
		{"1", "Isi baris pada sheet Materi, Tugas, atau Kuis. Baris contoh dapat diganti atau dihapus."},
		{"2", "Semua data yang diimpor menjadi draft. Tinjau kembali lalu publikasikan dari LMS."},
		{"3", "Judul dalam kategori yang sama harus unik dalam course. Impor ditolak seluruhnya jika ada satu baris bermasalah."},
		{"4", "Tenggat tugas ditulis dalam WIB: YYYY-MM-DD HH:mm. Contoh: 2027-01-15 09:30."},
		{"5", "Kuis memakai pilihan A–D dan harus memiliki satu kunci jawaban yang benar."},
		{"6", "Rubrik tugas opsional menggunakan JSON array dengan id, title, description, dan max_score."},
		{"Batas file", "Maksimal 500 materi, 500 tugas, dan 500 pertanyaan per workbook; file maksimal 5 MiB."},
		{"Privasi", "Ekspor berisi konten course, instruksi, kunci kuis, dan rubrik. Simpan file di lokasi sekolah yang tepercaya."},
	} {
		if err := f.SetSheetRow("Panduan", fmt.Sprintf("A%d", index+1), &row); err != nil {
			return err
		}
	}
	return styleSheet(f, "Panduan", 2, 2, []float64{18, 112})
}

func writeDataSheet(f *excelize.File, name string, headers []string, note string, rows [][]any) error {
	if _, err := f.NewSheet(name); err != nil {
		return err
	}
	if err := f.SetCellValue(name, "A1", "CITRA NEGARA LMS · "+strings.ToUpper(name)); err != nil {
		return err
	}
	if err := f.MergeCell(name, "A1", fmt.Sprintf("%s1", colName(len(headers)))); err != nil {
		return err
	}
	if err := f.SetCellValue(name, "A2", note); err != nil {
		return err
	}
	if err := f.MergeCell(name, "A2", fmt.Sprintf("%s2", colName(len(headers)))); err != nil {
		return err
	}
	for index, header := range headers {
		cell, _ := excelize.CoordinatesToCellName(index+1, 3)
		if err := f.SetCellValue(name, cell, header); err != nil {
			return err
		}
	}
	for r, row := range rows {
		for c, value := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+4)
			if err := f.SetCellValue(name, cell, value); err != nil {
				return err
			}
		}
	}
	return styleSheet(f, name, len(headers), len(rows)+3, widthsFor(name))
}

func styleSheet(f *excelize.File, sheet string, columnCount, lastRow int, widths []float64) error {
	if sheet != "Panduan" && len(widths) < columnCount {
		return fmt.Errorf("lebar kolom sheet %s tidak lengkap", sheet)
	}
	title, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "Aptos Display", Size: 16, Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"064E3B"}}, Alignment: &excelize.Alignment{Vertical: "center"}})
	if err != nil {
		return err
	}
	meta, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "Aptos", Size: 10, Color: "36574B"}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E8F2EC"}}, Alignment: &excelize.Alignment{Vertical: "center", WrapText: true}})
	if err != nil {
		return err
	}
	header, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "Aptos", Size: 10, Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"176B4A"}}, Alignment: &excelize.Alignment{Vertical: "center", WrapText: true}, Border: []excelize.Border{{Type: "bottom", Color: "A3E635", Style: 2}}})
	if err != nil {
		return err
	}
	body, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "Aptos", Size: 10, Color: "18352B"}, Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}, Border: []excelize.Border{{Type: "bottom", Color: "D5E4DC", Style: 1}}})
	if err != nil {
		return err
	}
	alt, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Family: "Aptos", Size: 10, Color: "18352B"}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F2F7F3"}}, Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}, Border: []excelize.Border{{Type: "bottom", Color: "D5E4DC", Style: 1}}})
	if err != nil {
		return err
	}
	lastCol := colName(columnCount)
	if sheet != "Panduan" {
		if err := f.SetRowHeight(sheet, 1, 34); err != nil {
			return err
		}
		if err := f.SetRowHeight(sheet, 2, 32); err != nil {
			return err
		}
		if err := f.SetRowHeight(sheet, 3, 30); err != nil {
			return err
		}
		if err := f.SetCellStyle(sheet, "A1", lastCol+"1", title); err != nil {
			return err
		}
		if err := f.SetCellStyle(sheet, "A2", lastCol+"2", meta); err != nil {
			return err
		}
		if err := f.SetCellStyle(sheet, "A3", lastCol+"3", header); err != nil {
			return err
		}
		if lastRow >= 4 {
			if err := f.SetCellStyle(sheet, "A4", lastCol+fmt.Sprint(lastRow), body); err != nil {
				return err
			}
			for row := 4; row <= lastRow; row += 2 {
				if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("%s%d", lastCol, row), alt); err != nil {
					return err
				}
			}
		}
		if err := f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 3, TopLeftCell: "A4", ActivePane: "bottomLeft"}); err != nil {
			return err
		}
		if lastRow >= 3 {
			if err := f.AutoFilter(sheet, fmt.Sprintf("A3:%s%d", lastCol, max(lastRow, 4)), []excelize.AutoFilterOptions{}); err != nil {
				return err
			}
		}
		for col, width := range widths {
			column := colName(col + 1)
			if err := f.SetColWidth(sheet, column, column, width); err != nil {
				return err
			}
		}
	} else {
		if err := f.SetRowHeight(sheet, 1, 34); err != nil {
			return err
		}
		if err := f.SetCellStyle(sheet, "A1", "B1", title); err != nil {
			return err
		}
		if err := f.SetCellStyle(sheet, "A2", "B2", meta); err != nil {
			return err
		}
		if err := f.SetCellStyle(sheet, "A3", "B3", header); err != nil {
			return err
		}
		for row := 4; row <= 11; row++ {
			if row%2 == 0 {
				if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("B%d", row), alt); err != nil {
					return err
				}
			} else {
				if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", row), fmt.Sprintf("B%d", row), body); err != nil {
					return err
				}
			}
		}
		if err := f.SetColWidth(sheet, "A", "A", 18); err != nil {
			return err
		}
		if err := f.SetColWidth(sheet, "B", "B", 108); err != nil {
			return err
		}
		for row := 4; row <= 11; row++ {
			if err := f.SetRowHeight(sheet, row, 36); err != nil {
				return err
			}
		}
	}
	return nil
}

func widthsFor(name string) []float64 {
	switch name {
	case "Materi":
		return []float64{32, 45, 72, 12, 14}
	case "Tugas":
		return []float64{32, 72, 28, 16, 72}
	default:
		return []float64{30, 46, 15, 12, 34, 64, 12, 34, 34, 34, 34, 16, 48}
	}
}

func colName(index int) string {
	var result string
	for index > 0 {
		index--
		result = string(rune('A'+index%26)) + result
		index /= 26
	}
	return result
}

func openWorkbook(data []byte) (*excelize.File, error) {
	if len(data) == 0 || len(data) > maxWorkbookBytes {
		return nil, fmt.Errorf("ukuran workbook harus maksimal 5 MiB")
	}
	return excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true, UnzipSizeLimit: maxWorkbookExpanded, UnzipXMLSizeLimit: maxWorkbookExpanded})
}
