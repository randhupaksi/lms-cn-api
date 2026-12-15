package academics

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/xlsxstyle"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/recordid"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxCourseWorkbookBytes    = 5 << 20
	maxCourseWorkbookExpanded = 24 << 20
	maxCourseWorkbookRows     = 1000
)

type CourseWorkbookImportResult struct {
	Created int `json:"created"`
	Skipped int `json:"skipped"`
}

type courseWorkbookRow struct {
	row          int
	classLabel   string
	subjectLabel string
}

type courseWorkbookProblem struct {
	row     int
	column  string
	message string
}

type courseWorkbookValidationFailure struct {
	problems []courseWorkbookProblem
}

func (failure *courseWorkbookValidationFailure) Error() string {
	return "course workbook has invalid rows"
}

func (s *Service) CourseWorkbookTemplate(ctx context.Context, actor authz.Principal, academicYearID, classGroupID string) ([]byte, error) {
	if err := requireAcademicManager(actor); err != nil {
		return nil, err
	}
	academicYearID = strings.TrimSpace(academicYearID)
	if academicYearID != "" {
		normalizedID, err := recordid.Normalize(academicYearID)
		if err != nil {
			return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_FILTER_INVALID", "Filter tahun ajaran tidak valid.")
		}
		year, err := s.repository.FindAcademicYear(ctx, normalizedID)
		if errors.Is(err, ErrNotFound) {
			return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_YEAR_INVALID", "Tahun ajaran yang dipilih tidak ditemukan.")
		}
		if err != nil {
			return nil, internalReadError(err)
		}
		if year.Status != "active" {
			return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_YEAR_INACTIVE", "Template hanya memuat kelas pada tahun ajaran aktif.")
		}
		academicYearID = normalizedID
	}

	classGroups, err := s.repository.ListClassGroups(ctx, academicYearID)
	if err != nil {
		return nil, internalReadError(err)
	}
	if classGroupID != "" {
		normalizedID, normalizeErr := recordid.Normalize(strings.TrimSpace(classGroupID))
		if normalizeErr != nil {
			return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_FILTER_INVALID", "Filter kelas tidak valid.")
		}
		found := false
		for _, classGroup := range classGroups {
			if classGroup.ID == normalizedID {
				if classGroup.AcademicYear.Status != "active" {
					return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_YEAR_INACTIVE", "Template hanya memuat kelas pada tahun ajaran aktif.")
				}
				classGroups = []ClassGroup{classGroup}
				found = true
				break
			}
		}
		if !found {
			return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_CLASS_INVALID", "Kelas yang dipilih tidak tersedia pada filter tahun ajaran.")
		}
	}
	activeClasses := make([]ClassGroup, 0, len(classGroups))
	for _, classGroup := range classGroups {
		if classGroup.AcademicYear.Status == "active" {
			activeClasses = append(activeClasses, classGroup)
		}
	}
	if len(activeClasses) == 0 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_NO_CLASSES", "Belum ada kelas pada tahun ajaran aktif untuk dimasukkan ke template.")
	}

	subjects, err := s.repository.ListSubjects(ctx)
	if err != nil {
		return nil, internalReadError(err)
	}
	activeSubjects := make([]Subject, 0, len(subjects))
	for _, subject := range subjects {
		if subject.IsActive {
			activeSubjects = append(activeSubjects, subject)
		}
	}
	if len(activeSubjects) == 0 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_NO_SUBJECTS", "Belum ada mata pelajaran aktif untuk dimasukkan ke template.")
	}

	data, err := courseWorkbookTemplate(activeClasses, activeSubjects, time.Now())
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "COURSE_WORKBOOK_TEMPLATE_FAILED", "Template Course belum dapat dibuat.", err)
	}
	return data, nil
}

func (s *Service) ImportCourseWorkbook(ctx context.Context, actor authz.Principal, data []byte) (CourseWorkbookImportResult, error) {
	if err := requireAcademicManager(actor); err != nil {
		return CourseWorkbookImportResult{}, err
	}
	rows, err := parseCourseWorkbook(data)
	if err != nil {
		return CourseWorkbookImportResult{}, err
	}

	result := CourseWorkbookImportResult{}
	err = s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return importCourseWorkbookRows(tx, rows, &result)
	})
	if err != nil {
		var rowFailure *courseWorkbookValidationFailure
		if errors.As(err, &rowFailure) {
			return CourseWorkbookImportResult{}, courseWorkbookProblemError(rowFailure.problems)
		}
		return CourseWorkbookImportResult{}, mapWriteError(err, "Ada Course dengan kombinasi kelas dan mata pelajaran yang sama. Muat ulang data, lalu periksa workbook.")
	}
	if s.audit != nil {
		audit.RecordBestEffort(ctx, s.audit, audit.Record{
			ActorID: actor.UserID, Action: "course.workbook_imported", EntityType: "course",
			Metadata: map[string]any{"created": result.Created, "skipped": result.Skipped},
		})
	}
	return result, nil
}

func courseWorkbookTemplate(classes []ClassGroup, subjects []Subject, generatedAt time.Time) ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Panduan"); err != nil {
		return nil, err
	}
	if _, err := file.NewSheet("Course"); err != nil {
		return nil, err
	}
	if _, err := file.NewSheet("Referensi"); err != nil {
		return nil, err
	}

	guideRows := [][]any{
		{"Dibuat pada (WIB)", generatedAt.In(time.FixedZone("WIB", 7*60*60)).Format("2006-01-02 15:04")},
		{"Cara mengisi", "Isi satu baris untuk satu kombinasi kelas dan mata pelajaran. Pilih nilai dari dropdown."},
		{"Kelas", "Pilihan berisi tahun ajaran aktif dan nama kelas kanonis; kelas dari tahun ajaran nonaktif tidak disertakan."},
		{"Mata pelajaran", "Pilih mata pelajaran aktif. Kode dan nama ditampilkan agar pilihan mudah dibedakan."},
		{"Nama Course", "Nama Course dibuat otomatis dari nama mata pelajaran dan kelas. Jangan isi atau ubah nama manual."},
		{"Impor", "Course yang sudah ada akan dilewati. Jika ada baris tidak valid, seluruh workbook batal tanpa membuat perubahan."},
	}
	if err := xlsxstyle.WriteTableSheet(file, "Panduan", "Template untuk membuat Course baru secara massal.", []string{"Bagian", "Petunjuk"}, guideRows, []float64{24, 108}); err != nil {
		return nil, err
	}
	if err := xlsxstyle.WriteTableSheet(file, "Course", "Gunakan dropdown untuk memilih Kelas dan Mata Pelajaran. Nama Course dibentuk oleh LMS.", []string{
		"Kelas (Tahun Ajaran · Kelas)", "Mata Pelajaran (Kode — Nama)",
	}, nil, []float64{44, 48}, maxCourseWorkbookRows); err != nil {
		return nil, err
	}

	for index, classGroup := range classes {
		cell, _ := excelize.CoordinatesToCellName(1, index+2)
		label := courseWorkbookClassLabel(classGroup.AcademicYear.Name, classGroup.Name)
		if err := file.SetCellValue("Referensi", cell, label); err != nil {
			return nil, err
		}
	}
	for index, subject := range subjects {
		cell, _ := excelize.CoordinatesToCellName(3, index+2)
		if err := file.SetCellValue("Referensi", cell, courseWorkbookSubjectLabel(subject)); err != nil {
			return nil, err
		}
	}
	classLastRow := max(2, len(classes)+1)
	subjectLastRow := max(2, len(subjects)+1)
	if err := file.SetDefinedName(&excelize.DefinedName{Name: "CourseClassOptions", RefersTo: fmt.Sprintf("'Referensi'!$A$2:$A$%d", classLastRow)}); err != nil {
		return nil, err
	}
	if err := file.SetDefinedName(&excelize.DefinedName{Name: "CourseSubjectOptions", RefersTo: fmt.Sprintf("'Referensi'!$C$2:$C$%d", subjectLastRow)}); err != nil {
		return nil, err
	}
	for column, optionsName := range map[string]string{"A": "CourseClassOptions", "B": "CourseSubjectOptions"} {
		validation := excelize.NewDataValidation(true)
		validation.Sqref = fmt.Sprintf("%s4:%s%d", column, column, maxCourseWorkbookRows+3)
		validation.Type = "list"
		validation.Formula1 = "=" + optionsName
		validation.SetError(excelize.DataValidationErrorStyleStop, "Pilihan tidak tersedia", "Pilih nilai dari dropdown yang disediakan.")
		if err := file.AddDataValidation("Course", validation); err != nil {
			return nil, err
		}
	}
	if err := file.SetSheetVisible("Referensi", false); err != nil {
		return nil, err
	}
	file.SetActiveSheet(0)
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func parseCourseWorkbook(data []byte) ([]courseWorkbookRow, error) {
	if len(data) == 0 || len(data) > maxCourseWorkbookBytes {
		return nil, apperror.New(http.StatusRequestEntityTooLarge, "COURSE_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB.")
	}
	file, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{RawCellValue: true, UnzipSizeLimit: maxCourseWorkbookExpanded, UnzipXMLSizeLimit: maxCourseWorkbookExpanded})
	if err != nil {
		return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_INVALID", "File bukan workbook XLSX yang dapat dibaca.")
	}
	defer file.Close()
	sheets := map[string]bool{"Panduan": false, "Course": false, "Referensi": false}
	for _, sheet := range file.GetSheetList() {
		if _, ok := sheets[sheet]; !ok {
			return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_SHEET_INVALID", fmt.Sprintf("Sheet %q tidak dikenali. Gunakan template Course LMS.", sheet))
		}
		sheets[sheet] = true
	}
	for sheet, found := range sheets {
		if !found {
			return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_SHEET_MISSING", fmt.Sprintf("Sheet %s tidak ditemukan.", sheet))
		}
	}

	const sheet = "Course"
	rows, err := file.GetRows(sheet, excelize.Options{RawCellValue: true})
	if err != nil || len(rows) < 3 || len(rows[2]) != 2 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_HEADER_INVALID", "Header Course harus berada pada baris 3 sesuai template.")
	}
	wantHeaders := []string{"Kelas (Tahun Ajaran · Kelas)", "Mata Pelajaran (Kode — Nama)"}
	for index, expected := range wantHeaders {
		cell, _ := excelize.CoordinatesToCellName(index+1, 3)
		cellType, typeErr := file.GetCellType(sheet, cell)
		if typeErr != nil || !courseWorkbookTextCell(cellType) || strings.TrimSpace(rows[2][index]) != expected {
			return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_HEADER_INVALID", "Kolom Course harus sama persis dengan template.")
		}
	}
	if len(rows)-3 > maxCourseWorkbookRows {
		return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_TOO_MANY_ROWS", fmt.Sprintf("Maksimal %d baris Course per workbook.", maxCourseWorkbookRows))
	}

	result := make([]courseWorkbookRow, 0, len(rows)-3)
	problems := make([]courseWorkbookProblem, 0)
	seen := map[string]int{}
	for index, values := range rows[3:] {
		sourceRow := index + 4
		classLabel, subjectLabel := strings.TrimSpace(courseWorkbookValue(values, 0)), strings.TrimSpace(courseWorkbookValue(values, 1))
		if classLabel == "" && subjectLabel == "" {
			continue
		}
		for column := 0; column < 2; column++ {
			cell, _ := excelize.CoordinatesToCellName(column+1, sourceRow)
			formula, formulaErr := file.GetCellFormula(sheet, cell)
			cellType, typeErr := file.GetCellType(sheet, cell)
			if formulaErr != nil || typeErr != nil {
				return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_CELL_INVALID", fmt.Sprintf("Course baris %d tidak dapat dibaca.", sourceRow))
			}
			if formula != "" {
				problems = append(problems, courseWorkbookProblem{sourceRow, courseWorkbookColumn(column), "Formula tidak diizinkan; pilih nilai dari dropdown."})
			} else if courseWorkbookValue(values, column) != "" && !courseWorkbookTextCell(cellType) {
				problems = append(problems, courseWorkbookProblem{sourceRow, courseWorkbookColumn(column), "Isi pilihan sebagai teks biasa."})
			}
		}
		if classLabel == "" {
			problems = append(problems, courseWorkbookProblem{sourceRow, "A", "Pilih kelas dari dropdown."})
		}
		if subjectLabel == "" {
			problems = append(problems, courseWorkbookProblem{sourceRow, "B", "Pilih mata pelajaran dari dropdown."})
		}
		key := classLabel + "|" + subjectLabel
		if firstRow, exists := seen[key]; exists {
			problems = append(problems, courseWorkbookProblem{sourceRow, "B", fmt.Sprintf("Kombinasi duplikat dengan baris %d.", firstRow)})
		} else {
			seen[key] = sourceRow
		}
		result = append(result, courseWorkbookRow{row: sourceRow, classLabel: classLabel, subjectLabel: subjectLabel})
	}
	if len(result) == 0 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_EMPTY", "Isi setidaknya satu baris pada sheet Course.")
	}
	if len(problems) > 0 {
		return nil, courseWorkbookProblemError(problems)
	}
	return result, nil
}

func importCourseWorkbookRows(tx *gorm.DB, rows []courseWorkbookRow, result *CourseWorkbookImportResult) error {
	var classGroups []ClassGroup
	if err := tx.Preload("AcademicYear").Find(&classGroups).Error; err != nil {
		return err
	}
	classesByLabel := make(map[string]ClassGroup, len(classGroups))
	for _, classGroup := range classGroups {
		if classGroup.AcademicYear.Status == "active" {
			classesByLabel[courseWorkbookClassLabel(classGroup.AcademicYear.Name, classGroup.Name)] = classGroup
		}
	}
	var subjects []Subject
	if err := tx.Find(&subjects).Error; err != nil {
		return err
	}
	subjectsByLabel := make(map[string]Subject, len(subjects))
	for _, subject := range subjects {
		if subject.IsActive {
			subjectsByLabel[courseWorkbookSubjectLabel(subject)] = subject
		}
	}
	var courses []Course
	if err := tx.Find(&courses).Error; err != nil {
		return err
	}
	coursesByContext := make(map[string]struct{}, len(courses)+len(rows))
	for _, course := range courses {
		coursesByContext[courseWorkbookCourseKey(course.AcademicYearID, course.ClassGroupID, course.SubjectID)] = struct{}{}
	}

	problems := make([]courseWorkbookProblem, 0)
	for _, row := range rows {
		classGroup, classExists := classesByLabel[row.classLabel]
		if !classExists {
			problems = append(problems, courseWorkbookProblem{row.row, "A", "Kelas tidak dikenal atau tahun ajarannya tidak aktif. Unduh ulang template agar pilihan terbaru tersedia."})
			continue
		}
		var currentClass ClassGroup
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("AcademicYear").First(&currentClass, "id = ?", classGroup.ID).Error; err != nil {
			return err
		}
		var academicYear AcademicYear
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&academicYear, "id = ?", currentClass.AcademicYearID).Error; err != nil {
			return err
		}
		if academicYear.Status != "active" || courseWorkbookClassLabel(academicYear.Name, currentClass.Name) != row.classLabel {
			problems = append(problems, courseWorkbookProblem{row.row, "A", "Kelas berubah atau tahun ajarannya tidak aktif. Unduh ulang template agar pilihan terbaru tersedia."})
			continue
		}
		subject, subjectExists := subjectsByLabel[row.subjectLabel]
		if !subjectExists {
			problems = append(problems, courseWorkbookProblem{row.row, "B", "Mata pelajaran tidak dikenal atau sudah nonaktif. Unduh ulang template agar pilihan terbaru tersedia."})
			continue
		}
		var currentSubject Subject
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&currentSubject, "id = ?", subject.ID).Error; err != nil {
			return err
		}
		if !currentSubject.IsActive || courseWorkbookSubjectLabel(currentSubject) != row.subjectLabel {
			problems = append(problems, courseWorkbookProblem{row.row, "B", "Mata pelajaran berubah atau sudah nonaktif. Unduh ulang template agar pilihan terbaru tersedia."})
			continue
		}
		key := courseWorkbookCourseKey(currentClass.AcademicYearID, currentClass.ID, currentSubject.ID)
		if _, exists := coursesByContext[key]; exists {
			result.Skipped++
			continue
		}
		value := Course{
			ID: recordid.New(), AcademicYearID: currentClass.AcademicYearID, ClassGroupID: currentClass.ID,
			SubjectID: currentSubject.ID, Name: canonicalCourseTitle(currentSubject.Name, currentClass.Name), Status: "active",
		}
		if err := tx.Create(&value).Error; err != nil {
			return err
		}
		coursesByContext[key] = struct{}{}
		result.Created++
	}
	if len(problems) > 0 {
		return &courseWorkbookValidationFailure{problems: problems}
	}
	return nil
}

func courseWorkbookProblemError(problems []courseWorkbookProblem) error {
	fields := make(map[string][]string, len(problems))
	labels := make([]string, 0, min(5, len(problems)))
	for index, problem := range problems {
		fields[fmt.Sprintf("row_%d_%s", problem.row, problem.column)] = append(fields[fmt.Sprintf("row_%d_%s", problem.row, problem.column)], problem.message)
		if index < 5 {
			labels = append(labels, fmt.Sprintf("Course baris %d kolom %s: %s", problem.row, problem.column, problem.message))
		}
	}
	message := "Workbook tidak diimpor. Perbaiki: " + strings.Join(labels, "; ")
	if len(problems) > len(labels) {
		message += fmt.Sprintf("; dan %d masalah lain.", len(problems)-len(labels))
	}
	return apperror.WithFields(http.StatusUnprocessableEntity, "COURSE_WORKBOOK_ROWS_INVALID", message, fields)
}

func courseWorkbookClassLabel(yearName, className string) string {
	return strings.TrimSpace(yearName) + " · " + strings.TrimSpace(className)
}

func courseWorkbookSubjectLabel(subject Subject) string {
	return strings.TrimSpace(subject.Code) + " — " + strings.TrimSpace(subject.Name)
}

func courseWorkbookCourseKey(yearID, classGroupID, subjectID string) string {
	return yearID + "|" + classGroupID + "|" + subjectID
}

func courseWorkbookValue(values []string, index int) string {
	if index < 0 || index >= len(values) {
		return ""
	}
	return values[index]
}

func courseWorkbookTextCell(cellType excelize.CellType) bool {
	return cellType == excelize.CellTypeSharedString || cellType == excelize.CellTypeInlineString
}

func courseWorkbookColumn(index int) string {
	return xlsxstyle.ColumnName(index + 1)
}
