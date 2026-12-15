package governance

import (
	"fmt"
	"time"

	"lms-cn-api/internal/xlsxstyle"

	"github.com/xuri/excelize/v2"
)

func systemReportWorkbook(report SystemReport, yearName, className string) ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Ringkasan"); err != nil {
		return nil, err
	}

	if yearName == "" {
		yearName = "Semua tahun ajaran"
	}
	if className == "" {
		className = "Semua kelas"
	}
	period := fmt.Sprintf("%s – %s (%d bulan)", report.Period.FromMonth, report.Period.ToMonth, report.Period.Months)
	generatedAt := report.GeneratedAt.In(time.FixedZone("WIB", 7*60*60)).Format("2006-01-02 15:04:05")
	averageScore := workbookNumber(report.ResultSummary.AverageScore)
	scopeNote := fmt.Sprintf("Rentang tren %s · Tahun ajaran: %s · Kelas: %s", period, yearName, className)

	summaryRows := [][]any{
		{"Dibuat pada (WIB)", generatedAt},
		{"Rentang tren", period},
		{"Tahun ajaran", yearName},
		{"Kelas", className},
		{"Pengguna aktif", report.Summary.ActiveUsers},
		{"Pengguna nonaktif", report.Summary.InactiveUsers},
		{"Course aktif", report.Summary.ActiveCourses},
		{"Ujian terbit", report.Summary.PublishedExams},
		{"Tugas perlu dinilai", report.Summary.PendingGrading},
		{"Hasil ujian publik", report.ResultSummary.Total},
		{"Hasil di bawah referensi", report.ResultSummary.BelowReference},
		{"Hasil memenuhi referensi", report.ResultSummary.MeetsReference},
		{"Referensi ketuntasan (%)", report.ResultSummary.PassingReference},
		{"Rerata hasil publik (%)", averageScore},
		{"Jumlah course dalam rekap", len(report.Courses)},
		{"Cakupan akun", "Jumlah akun aktif/nonaktif mengikuti laporan layar dan dihitung untuk seluruh sistem."},
	}
	if err := xlsxstyle.WriteTableSheet(file, "Ringkasan", "Ringkasan dan semua sheet data mengikuti filter aktif pada laporan sistem.", []string{"Indikator", "Nilai"}, summaryRows, []float64{34, 92}); err != nil {
		return nil, err
	}

	activityRows := make([][]any, 0, len(report.ActivityTrend))
	for _, row := range report.ActivityTrend {
		activityRows = append(activityRows, []any{row.Month, row.ExamAttempts, row.PracticeAttempts, row.AssignmentSubmissions, row.MaterialCompletions})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Aktivitas Bulanan", scopeNote, []string{"Bulan", "Attempt ujian", "Attempt kuis latihan", "Pengumpulan tugas", "Materi selesai"}, activityRows, []float64{18, 20, 24, 24, 22}); err != nil {
		return nil, err
	}

	accountRows := make([][]any, 0, len(report.MonthlyAccounts))
	for _, row := range report.MonthlyAccounts {
		accountRows = append(accountRows, []any{row.Month, row.Created})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Akun Baru", "Jumlah akun baru dihitung untuk seluruh sistem, sesuai laporan layar.", []string{"Bulan", "Akun dibuat"}, accountRows, []float64{20, 20}); err != nil {
		return nil, err
	}

	roleRows := make([][]any, 0, len(report.RoleCounts))
	for _, row := range report.RoleCounts {
		roleRows = append(roleRows, []any{row.Role, row.Active, row.Inactive})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Peran Akun", "Jumlah akun aktif dan nonaktif per peran untuk seluruh sistem.", []string{"Peran", "Aktif", "Nonaktif"}, roleRows, []float64{24, 18, 18}); err != nil {
		return nil, err
	}

	contentRows := make([][]any, 0, len(report.ContentStates))
	for _, row := range report.ContentStates {
		contentRows = append(contentRows, []any{reportKindLabel(row.Kind), reportStatusLabel(row.Status), row.Count})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Publikasi Konten", scopeNote, []string{"Jenis konten", "Status", "Jumlah"}, contentRows, []float64{28, 24, 18}); err != nil {
		return nil, err
	}

	submissionRows := make([][]any, 0, len(report.SubmissionStates))
	for _, row := range report.SubmissionStates {
		submissionRows = append(submissionRows, []any{reportKindLabel(row.Kind), reportStatusLabel(row.Status), row.Count})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Alur Pengumpulan", scopeNote, []string{"Jenis aktivitas", "Status", "Jumlah"}, submissionRows, []float64{28, 24, 18}); err != nil {
		return nil, err
	}

	examRows := make([][]any, 0, len(report.ExamStates))
	for _, row := range report.ExamStates {
		examRows = append(examRows, []any{reportStatusLabel(row.Key), row.Count})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Siklus Ujian", scopeNote, []string{"Tahap ujian", "Jumlah"}, examRows, []float64{28, 18}); err != nil {
		return nil, err
	}

	if err := xlsxstyle.WriteTableSheet(file, "Ringkasan Hasil", scopeNote, []string{"Indikator", "Nilai"}, [][]any{
		{"Jumlah hasil publik", report.ResultSummary.Total},
		{"Di bawah referensi", report.ResultSummary.BelowReference},
		{"Memenuhi referensi", report.ResultSummary.MeetsReference},
		{"Referensi ketuntasan (%)", report.ResultSummary.PassingReference},
		{"Rerata nilai (%)", averageScore},
	}, []float64{34, 24}); err != nil {
		return nil, err
	}

	scoreRows := make([][]any, 0, len(report.ScoreBands))
	for _, row := range report.ScoreBands {
		scoreRows = append(scoreRows, []any{row.Band, row.Count})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Distribusi Nilai", scopeNote, []string{"Rentang nilai (%)", "Jumlah hasil"}, scoreRows, []float64{24, 22}); err != nil {
		return nil, err
	}

	classRows := make([][]any, 0, len(report.Classes))
	for _, row := range report.Classes {
		classRows = append(classRows, []any{row.Name, row.YearName, row.ActiveStudents, row.ActiveCourses, row.PublishedExams, row.ExamAttempts, workbookNumber(row.AverageScore)})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Perbandingan Kelas", scopeNote, []string{"Kelas", "Tahun ajaran", "Siswa aktif", "Course aktif", "Ujian terbit", "Attempt selesai", "Rerata nilai (%)"}, classRows, []float64{28, 22, 17, 17, 17, 20, 22}); err != nil {
		return nil, err
	}

	activityCourseRows := make([][]any, 0, len(report.CourseActivity))
	for _, row := range report.CourseActivity {
		activityCourseRows = append(activityCourseRows, []any{row.Name, row.ClassName, row.ActivityCount})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Aktivitas Course", scopeNote, []string{"Course", "Kelas", "Event belajar"}, activityCourseRows, []float64{48, 30, 20}); err != nil {
		return nil, err
	}

	courseRows := make([][]any, 0, len(report.Courses))
	for _, row := range report.Courses {
		courseRows = append(courseRows, []any{
			row.ID, row.Name, row.ClassName, row.YearName, row.Students, row.Teachers,
			row.Exams, row.SubmittedAttempts, row.PublishedResults, workbookNumber(row.AverageScore),
			row.BelowReference, row.PassingReference, row.Assignments, row.PendingGrading,
		})
	}
	if err := xlsxstyle.WriteTableSheet(file, "Laporan per Course", "Seluruh course pada filter aktif; sheet ini tidak dibatasi halaman tabel di layar.", []string{
		"ID Course", "Course", "Kelas", "Tahun ajaran", "Siswa", "Guru", "Ujian", "Attempt selesai", "Hasil publik", "Rerata (%)", "Di bawah referensi", "Referensi (%)", "Tugas", "Perlu dinilai",
	}, courseRows, []float64{38, 44, 28, 22, 14, 14, 14, 18, 18, 16, 22, 17, 14, 18}); err != nil {
		return nil, err
	}

	file.SetActiveSheet(0)
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func workbookNumber(value *float64) any {
	if value == nil {
		return ""
	}
	return *value
}

func reportKindLabel(value string) string {
	switch value {
	case "materials":
		return "Materi"
	case "assignments":
		return "Tugas"
	case "practice_quizzes", "practice":
		return "Kuis latihan"
	case "exam":
		return "Ujian"
	default:
		return value
	}
}

func reportStatusLabel(value string) string {
	switch value {
	case "draft":
		return "Draft"
	case "published":
		return "Dipublikasikan"
	case "scheduled":
		return "Terjadwal"
	case "running":
		return "Berlangsung"
	case "ended":
		return "Berakhir"
	case "in_progress":
		return "Sedang dikerjakan"
	case "submitted":
		return "Dikumpulkan"
	case "graded":
		return "Dinilai"
	case "returned":
		return "Dikembalikan"
	case "cancelled":
		return "Dibatalkan"
	default:
		return value
	}
}
