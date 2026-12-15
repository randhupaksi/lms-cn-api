package learningworkbooks

import (
	"bytes"
	"fmt"
	"time"

	"lms-cn-api/internal/xlsxstyle"

	"github.com/xuri/excelize/v2"
)

const (
	maxWorkbookBytes    = 5 << 20
	maxWorkbookRows     = 500
	maxWorkbookExpanded = 24 << 20
)

var (
	materialHeaders     = []string{"Judul", "Ringkasan", "Isi materi", "Urutan", "Menit baca"}
	assignmentHeaders   = []string{"Judul", "Instruksi", "Tenggat WIB (YYYY-MM-DD HH:mm)", "Skor maksimal", "Rubrik JSON opsional"}
	quizHeaders         = []string{"Judul kuis", "Petunjuk kuis", "Maks. percobaan", "Urutan", "Materi terkait (judul opsional)", "Pertanyaan", "Poin", "Pilihan A", "Pilihan B", "Pilihan C", "Pilihan D", "Kunci (A-D)", "Pembahasan"}
	templateExampleRows = map[string][]any{
		"Materi": {"Pengenalan basis data", "Ringkasan singkat materi.", "Basis data menyimpan dan mengelola informasi secara terstruktur.", 1, 15},
		"Tugas":  {"Latihan Bab 1", "Jawab pertanyaan berikut berdasarkan materi yang dipelajari.", "2027-01-15 09:30", 100, ""},
		"Kuis":   {"Kuis pengantar", "Pilih satu jawaban yang benar.", 2, 1, "", "Berapakah hasil 2 + 3?", 1, "4", "5", "", "", "B", "2 + 3 = 5."},
	}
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
		rows    [][]any
	}{
		{"Materi", materialHeaders, "Satu baris untuk satu materi. Baris 4 adalah contoh format dan diabaikan saat belum diubah; ganti atau hapus sebelum impor.", [][]any{templateExampleRows["Materi"]}},
		{"Tugas", assignmentHeaders, "Tugas masuk sebagai draft. Baris 4 adalah contoh format dan diabaikan saat belum diubah; tenggat wajib WIB dan berada di masa depan. Rubrik opsional ditulis sebagai array JSON.", [][]any{templateExampleRows["Tugas"]}},
		{"Kuis", quizHeaders, "Satu baris untuk satu pertanyaan. Baris 4 adalah contoh format dan diabaikan saat belum diubah. Ulangi judul kuis dan pengaturannya pada semua baris dalam kuis yang sama.", [][]any{templateExampleRows["Kuis"]}},
	} {
		if err := writeDataSheet(f, sheet.name, sheet.headers, sheet.note, sheet.rows, maxWorkbookRows); err != nil {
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
	if err := f.SetSheetName("Sheet1", "Materi"); err != nil {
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
		{"1", "Baris 4 pada setiap sheet adalah contoh format. Baris contoh diabaikan jika masih utuh; ganti nilainya atau hapus sebelum impor."},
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

func writeDataSheet(f *excelize.File, name string, headers []string, note string, rows [][]any, emptyRows ...int) error {
	return xlsxstyle.WriteTableSheet(f, name, note, headers, rows, widthsFor(name), emptyRows...)
}

func styleSheet(f *excelize.File, sheet string, columnCount, lastRow int, widths []float64) error {
	return xlsxstyle.Apply(f, sheet, columnCount, lastRow, widths)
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
