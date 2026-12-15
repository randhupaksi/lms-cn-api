package results

import (
	"strings"
	"time"

	"lms-cn-api/internal/xlsxstyle"

	"github.com/xuri/excelize/v2"
)

type resultReportFilters struct {
	Search     string
	CourseName string
	ExamTitle  string
}

func resultReportWorkbook(rows []Response, filters resultReportFilters, generatedAt time.Time) ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Ringkasan"); err != nil {
		return nil, err
	}
	if _, err := file.NewSheet("Hasil Ujian"); err != nil {
		return nil, err
	}

	search := strings.TrimSpace(filters.Search)
	if search == "" {
		search = "Semua siswa dan judul ujian"
	}
	course := filters.CourseName
	if course == "" {
		course = "Semua course"
	}
	exam := filters.ExamTitle
	if exam == "" {
		exam = "Semua ujian"
	}
	statusCounts := map[string]int{}
	resultRows := make([][]any, 0, len(rows))
	for _, item := range rows {
		statusCounts[item.Status]++
		publishedAt := ""
		if item.PublishedAt != nil {
			publishedAt = reportTimestamp(*item.PublishedAt)
		}
		resultRows = append(resultRows, []any{
			item.ExamTitle, item.CourseName, item.StudentName, item.Identifier,
			item.Score, item.MaxScore, item.Percentage, resultStatusLabel(item.Status),
			reportTimestamp(item.GradedAt), publishedAt,
		})
	}
	summaryRows := [][]any{
		{"Dibuat pada (WIB)", reportTimestamp(generatedAt)},
		{"Pencarian", search},
		{"Course", course},
		{"Ujian", exam},
		{"Jumlah hasil", len(rows)},
		{"Draft", statusCounts["draft"]},
		{"Sudah ditinjau", statusCounts["reviewed"]},
		{"Dipublikasikan", statusCounts["published"]},
	}
	if err := xlsxstyle.WriteTableSheet(file, "Ringkasan", "Ringkasan ini mengikuti pencarian, course, dan ujian yang sedang dipilih. Sheet Hasil Ujian memuat seluruh halaman yang cocok dengan filter.", []string{"Indikator", "Nilai"}, summaryRows, []float64{32, 74}); err != nil {
		return nil, err
	}
	if err := xlsxstyle.WriteTableSheet(file, "Hasil Ujian", "Seluruh hasil yang cocok dengan filter saat ekspor, termasuk halaman berikutnya.", []string{
		"Ujian", "Course", "Nama siswa", "Identitas", "Nilai", "Skor maksimal", "Persentase", "Status", "Dinilai pada (WIB)", "Dipublikasikan pada (WIB)",
	}, resultRows, []float64{44, 44, 32, 24, 14, 16, 16, 22, 25, 28}); err != nil {
		return nil, err
	}
	file.SetActiveSheet(0)
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func resultStatusLabel(status string) string {
	switch status {
	case "draft":
		return "Draft"
	case "reviewed":
		return "Sudah ditinjau"
	case "published":
		return "Dipublikasikan"
	default:
		return status
	}
}

func reportTimestamp(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.In(time.FixedZone("WIB", 7*60*60)).Format("2006-01-02 15:04:05")
}
