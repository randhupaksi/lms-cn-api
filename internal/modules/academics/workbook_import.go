package academics

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/xlsxstyle"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/recordid"

	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

const (
	maxAcademicStructureWorkbookBytes    = 5 << 20
	maxAcademicStructureWorkbookExpanded = 24 << 20
	maxAcademicStructureWorkbookRows     = 1000
)

type AcademicStructureWorkbookImportResult struct {
	MajorsCreated   int `json:"majors_created"`
	MajorsSkipped   int `json:"majors_skipped"`
	ClassesCreated  int `json:"classes_created"`
	ClassesSkipped  int `json:"classes_skipped"`
	SubjectsCreated int `json:"subjects_created"`
	SubjectsSkipped int `json:"subjects_skipped"`
}

type academicStructureWorkbookRows struct {
	majors   []academicMajorWorkbookRow
	classes  []academicClassWorkbookRow
	subjects []academicSubjectWorkbookRow
}

type academicMajorWorkbookRow struct {
	row    int
	code   string
	name   string
	active bool
}

type academicClassWorkbookRow struct {
	row         int
	yearName    string
	gradeLevel  int
	majorCode   string
	classNumber int
}

type academicSubjectWorkbookRow struct {
	row    int
	code   string
	name   string
	active bool
}

type academicWorkbookSheetRow struct {
	row    int
	values []string
}

type academicWorkbookProblem struct {
	sheet   string
	row     int
	column  string
	message string
}

func (problem academicWorkbookProblem) field() string {
	return fmt.Sprintf("%s!%s%d", problem.sheet, problem.column, problem.row)
}

func (problem academicWorkbookProblem) Error() string {
	return fmt.Sprintf("%s baris %d, %s: %s", problem.sheet, problem.row, problem.column, problem.message)
}

type academicWorkbookValidationFailure struct {
	problems []academicWorkbookProblem
}

func (failure *academicWorkbookValidationFailure) Error() string {
	return "academic structure workbook has invalid rows"
}

func (s *Service) ImportAcademicStructureWorkbook(ctx context.Context, actor authz.Principal, data []byte) (AcademicStructureWorkbookImportResult, error) {
	if err := requireAcademicManager(actor); err != nil {
		return AcademicStructureWorkbookImportResult{}, err
	}
	rows, err := parseAcademicStructureWorkbook(data)
	if err != nil {
		return AcademicStructureWorkbookImportResult{}, err
	}

	result := AcademicStructureWorkbookImportResult{}
	err = s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return importAcademicStructureRows(tx, rows, &result)
	})
	if err != nil {
		var rowFailure *academicWorkbookValidationFailure
		if errors.As(err, &rowFailure) {
			return AcademicStructureWorkbookImportResult{}, academicWorkbookProblemError(rowFailure.problems)
		}
		return AcademicStructureWorkbookImportResult{}, mapWriteError(err, "Ada data struktur yang baru saja dibuat. Muat ulang data, lalu periksa workbook.")
	}

	audit.RecordBestEffort(ctx, s.audit, audit.Record{
		ActorID: actor.UserID, Action: "academic_structure.workbook_imported", EntityType: "academic_structure",
		Metadata: map[string]any{
			"majors_created": result.MajorsCreated, "majors_skipped": result.MajorsSkipped,
			"classes_created": result.ClassesCreated, "classes_skipped": result.ClassesSkipped,
			"subjects_created": result.SubjectsCreated, "subjects_skipped": result.SubjectsSkipped,
		},
	})
	return result, nil
}

func parseAcademicStructureWorkbook(data []byte) (academicStructureWorkbookRows, error) {
	if len(data) == 0 || len(data) > maxAcademicStructureWorkbookBytes {
		return academicStructureWorkbookRows{}, apperror.New(http.StatusRequestEntityTooLarge, "ACADEMIC_WORKBOOK_TOO_LARGE", "Workbook struktur harus berukuran maksimal 5 MiB.")
	}
	file, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
		RawCellValue: true, UnzipSizeLimit: maxAcademicStructureWorkbookExpanded, UnzipXMLSizeLimit: maxAcademicStructureWorkbookExpanded,
	})
	if err != nil {
		return academicStructureWorkbookRows{}, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_INVALID", "File bukan workbook XLSX yang dapat dibaca.")
	}
	defer file.Close()

	wantedSheets := map[string]bool{"Jurusan": true, "Kelas": true, "Mata Pelajaran": true}
	for _, sheet := range file.GetSheetList() {
		if !wantedSheets[sheet] {
			return academicStructureWorkbookRows{}, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_SHEET_INVALID", fmt.Sprintf("Sheet %q tidak dikenali. Gunakan template struktur akademik LMS.", sheet))
		}
		delete(wantedSheets, sheet)
	}
	if len(wantedSheets) > 0 {
		return academicStructureWorkbookRows{}, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_SHEET_MISSING", "Workbook harus memiliki sheet Jurusan, Kelas, dan Mata Pelajaran.")
	}

	majorSheet, majorErr := readAcademicWorkbookSheet(file, "Jurusan", []string{"Kode Jurusan", "Nama Jurusan", "Status (Aktif/Nonaktif)"}, nil)
	classSheet, classErr := readAcademicWorkbookSheet(file, "Kelas", []string{"Tahun Ajaran", "Tingkat (1–12)", "Kode Jurusan", "Nomor Rombel"}, map[int]bool{1: true, 3: true})
	subjectSheet, subjectErr := readAcademicWorkbookSheet(file, "Mata Pelajaran", []string{"Kode Mata Pelajaran", "Nama Mata Pelajaran", "Status (Aktif/Nonaktif)"}, nil)
	for _, sheetErr := range []error{majorErr, classErr, subjectErr} {
		if sheetErr != nil {
			return academicStructureWorkbookRows{}, sheetErr
		}
	}

	result := academicStructureWorkbookRows{}
	problems := make([]academicWorkbookProblem, 0)
	seenMajorCodes := map[string]int{}
	for _, row := range majorSheet {
		code := strings.ToUpper(strings.TrimSpace(academicWorkbookValue(row.values, 0)))
		name := strings.TrimSpace(academicWorkbookValue(row.values, 1))
		active, statusErr := parseAcademicWorkbookActive(academicWorkbookValue(row.values, 2))
		if len(code) < 2 || len(code) > 16 {
			problems = append(problems, academicWorkbookProblem{"Jurusan", row.row, "A", "Kode harus berisi 2–16 huruf atau angka."})
		} else if !validMajorWorkbookCode(code) {
			problems = append(problems, academicWorkbookProblem{"Jurusan", row.row, "A", "Kode hanya boleh berisi huruf dan angka."})
		}
		if utf8.RuneCountInString(name) < 2 || utf8.RuneCountInString(name) > 120 {
			problems = append(problems, academicWorkbookProblem{"Jurusan", row.row, "B", "Nama wajib berisi 2–120 karakter."})
		}
		if statusErr != nil {
			problems = append(problems, academicWorkbookProblem{"Jurusan", row.row, "C", statusErr.Error()})
		}
		if firstRow, exists := seenMajorCodes[code]; exists {
			problems = append(problems, academicWorkbookProblem{"Jurusan", row.row, "A", fmt.Sprintf("Kode duplikat dengan baris %d.", firstRow)})
		} else {
			seenMajorCodes[code] = row.row
		}
		result.majors = append(result.majors, academicMajorWorkbookRow{row: row.row, code: code, name: name, active: active})
	}

	seenSubjectsByCode := map[string]int{}
	seenSubjectsByName := map[string]int{}
	for _, row := range subjectSheet {
		code := strings.ToUpper(strings.TrimSpace(academicWorkbookValue(row.values, 0)))
		name := strings.TrimSpace(academicWorkbookValue(row.values, 1))
		active, statusErr := parseAcademicWorkbookActive(academicWorkbookValue(row.values, 2))
		if code == "" || utf8.RuneCountInString(code) > 32 {
			problems = append(problems, academicWorkbookProblem{"Mata Pelajaran", row.row, "A", "Kode wajib diisi dan maksimal 32 karakter."})
		}
		if name == "" || utf8.RuneCountInString(name) > 120 {
			problems = append(problems, academicWorkbookProblem{"Mata Pelajaran", row.row, "B", "Nama wajib diisi dan maksimal 120 karakter."})
		}
		if statusErr != nil {
			problems = append(problems, academicWorkbookProblem{"Mata Pelajaran", row.row, "C", statusErr.Error()})
		}
		if firstRow, exists := seenSubjectsByCode[code]; exists {
			problems = append(problems, academicWorkbookProblem{"Mata Pelajaran", row.row, "A", fmt.Sprintf("Kode duplikat dengan baris %d.", firstRow)})
		} else {
			seenSubjectsByCode[code] = row.row
		}
		nameKey := strings.ToLower(name)
		if firstRow, exists := seenSubjectsByName[nameKey]; exists {
			problems = append(problems, academicWorkbookProblem{"Mata Pelajaran", row.row, "B", fmt.Sprintf("Nama duplikat dengan baris %d.", firstRow)})
		} else {
			seenSubjectsByName[nameKey] = row.row
		}
		result.subjects = append(result.subjects, academicSubjectWorkbookRow{row: row.row, code: code, name: name, active: active})
	}

	seenClasses := map[string]int{}
	for _, row := range classSheet {
		yearName := strings.TrimSpace(academicWorkbookValue(row.values, 0))
		gradeLevel, gradeErr := academicWorkbookInteger(academicWorkbookValue(row.values, 1))
		majorCode := strings.ToUpper(strings.TrimSpace(academicWorkbookValue(row.values, 2)))
		classNumber, numberErr := academicWorkbookInteger(academicWorkbookValue(row.values, 3))
		if yearName == "" {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "A", "Tahun ajaran wajib diisi dengan nama yang sudah terdaftar."})
		}
		if gradeErr != nil || gradeLevel < 1 || gradeLevel > 12 {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "B", "Tingkat harus berupa angka 1–12."})
		}
		if majorCode == "" {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "C", "Kode jurusan wajib diisi dari master Jurusan."})
		}
		if numberErr != nil || classNumber < 1 {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "D", "Nomor rombel harus berupa bilangan positif."})
		}
		key := fmt.Sprintf("%s|%d|%s|%d", strings.ToLower(yearName), gradeLevel, majorCode, classNumber)
		if firstRow, exists := seenClasses[key]; exists {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "D", fmt.Sprintf("Kombinasi ini duplikat dengan baris %d.", firstRow)})
		} else {
			seenClasses[key] = row.row
		}
		result.classes = append(result.classes, academicClassWorkbookRow{row: row.row, yearName: yearName, gradeLevel: gradeLevel, majorCode: majorCode, classNumber: classNumber})
	}

	if len(result.majors)+len(result.classes)+len(result.subjects) == 0 {
		return academicStructureWorkbookRows{}, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_EMPTY", "Isi setidaknya satu baris pada sheet Jurusan, Kelas, atau Mata Pelajaran.")
	}
	if len(problems) > 0 {
		return academicStructureWorkbookRows{}, academicWorkbookProblemError(problems)
	}
	return result, nil
}

func readAcademicWorkbookSheet(file *excelize.File, sheet string, headers []string, numericColumns map[int]bool) ([]academicWorkbookSheetRow, error) {
	rows, err := file.GetRows(sheet, excelize.Options{RawCellValue: true})
	if err != nil || len(rows) < 3 {
		return nil, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_HEADER_INVALID", fmt.Sprintf("Header sheet %s harus berada di baris 3 sesuai template.", sheet))
	}
	if len(rows[2]) != len(headers) {
		return nil, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_HEADER_INVALID", fmt.Sprintf("Kolom sheet %s harus sama persis dengan template.", sheet))
	}
	for index, expected := range headers {
		cell, _ := excelize.CoordinatesToCellName(index+1, 3)
		cellType, typeErr := file.GetCellType(sheet, cell)
		if typeErr != nil || !academicWorkbookTextCell(cellType) || strings.TrimSpace(rows[2][index]) != expected {
			return nil, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_HEADER_INVALID", fmt.Sprintf("Header kolom %d pada sheet %s harus berupa %q.", index+1, sheet, expected))
		}
	}
	if len(rows)-3 > maxAcademicStructureWorkbookRows {
		return nil, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_TOO_MANY_ROWS", fmt.Sprintf("Maksimal %d baris data per sheet.", maxAcademicStructureWorkbookRows))
	}

	result := make([]academicWorkbookSheetRow, 0, len(rows)-3)
	problems := make([]academicWorkbookProblem, 0)
	for index, values := range rows[3:] {
		sourceRow := index + 4
		blank, formulaPresent := true, false
		for column := 0; column < len(values); column++ {
			cell, _ := excelize.CoordinatesToCellName(column+1, sourceRow)
			formula, formulaErr := file.GetCellFormula(sheet, cell)
			if formulaErr != nil {
				return nil, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_CELL_INVALID", fmt.Sprintf("Sheet %s baris %d tidak dapat dibaca.", sheet, sourceRow))
			}
			cellType, typeErr := file.GetCellType(sheet, cell)
			if typeErr != nil {
				return nil, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_CELL_INVALID", fmt.Sprintf("Sheet %s baris %d tidak dapat dibaca.", sheet, sourceRow))
			}
			if strings.TrimSpace(academicWorkbookValue(values, column)) != "" || formula != "" {
				blank = false
			}
			if formula != "" {
				formulaPresent = true
				problems = append(problems, academicWorkbookProblem{sheet, sourceRow, academicWorkbookColumn(column), "Formula tidak diizinkan; isi nilai biasa."})
				continue
			}
			if strings.TrimSpace(academicWorkbookValue(values, column)) == "" && cellType == excelize.CellTypeUnset {
				continue
			}
			if numericColumns[column] {
				if cellType != excelize.CellTypeNumber && !academicWorkbookTextCell(cellType) {
					problems = append(problems, academicWorkbookProblem{sheet, sourceRow, academicWorkbookColumn(column), "Isi angka atau teks biasa."})
				}
			} else if !academicWorkbookTextCell(cellType) {
				problems = append(problems, academicWorkbookProblem{sheet, sourceRow, academicWorkbookColumn(column), "Kolom ini harus berupa teks biasa."})
			}
		}
		for column := len(headers); column < len(values); column++ {
			if strings.TrimSpace(values[column]) != "" {
				problems = append(problems, academicWorkbookProblem{sheet, sourceRow, academicWorkbookColumn(column), "Kolom tambahan tidak diizinkan."})
			}
		}
		if blank && !formulaPresent {
			continue
		}
		result = append(result, academicWorkbookSheetRow{row: sourceRow, values: values})
	}
	if len(problems) > 0 {
		return nil, academicWorkbookProblemError(problems)
	}
	return result, nil
}

func importAcademicStructureRows(tx *gorm.DB, rows academicStructureWorkbookRows, result *AcademicStructureWorkbookImportResult) error {
	var years []AcademicYear
	if err := tx.Find(&years).Error; err != nil {
		return err
	}
	yearsByName := make(map[string]AcademicYear, len(years))
	for _, year := range years {
		yearsByName[strings.ToLower(strings.TrimSpace(year.Name))] = year
	}

	var majors []ClassMajor
	if err := tx.Find(&majors).Error; err != nil {
		return err
	}
	majorsByCode := make(map[string]ClassMajor, len(majors)+len(rows.majors))
	for _, major := range majors {
		majorsByCode[strings.ToUpper(strings.TrimSpace(major.Code))] = major
	}

	var subjects []Subject
	if err := tx.Find(&subjects).Error; err != nil {
		return err
	}
	subjectsByCode := make(map[string]Subject, len(subjects)+len(rows.subjects))
	subjectsByName := make(map[string]Subject, len(subjects)+len(rows.subjects))
	for _, subject := range subjects {
		subjectsByCode[strings.ToUpper(strings.TrimSpace(subject.Code))] = subject
		subjectsByName[strings.ToLower(strings.TrimSpace(subject.Name))] = subject
	}

	var classes []ClassGroup
	if err := tx.Find(&classes).Error; err != nil {
		return err
	}
	classesByStructure := make(map[string]ClassGroup, len(classes)+len(rows.classes))
	classesByLabel := make(map[string]ClassGroup, len(classes)+len(rows.classes))
	for _, classGroup := range classes {
		classesByLabel[classLabelKey(classGroup.AcademicYearID, classGroup.Name)] = classGroup
		if classGroup.MajorID != nil && classGroup.ClassNumber != nil {
			classesByStructure[classStructureKey(classGroup.AcademicYearID, classGroup.GradeLevel, *classGroup.MajorID, *classGroup.ClassNumber)] = classGroup
		}
	}

	problems := make([]academicWorkbookProblem, 0)
	for _, row := range rows.majors {
		if existing, ok := majorsByCode[row.code]; ok {
			if !strings.EqualFold(strings.TrimSpace(existing.Name), row.name) || existing.IsActive != row.active {
				problems = append(problems, academicWorkbookProblem{"Jurusan", row.row, "A", "Kode sudah terdaftar dengan nama atau status berbeda. Perbarui data dari halaman Jurusan."})
				continue
			}
			result.MajorsSkipped++
			continue
		}
		value := ClassMajor{ID: recordid.New(), Code: row.code, Name: row.name, IsActive: row.active}
		if err := tx.Create(&value).Error; err != nil {
			return err
		}
		majorsByCode[row.code] = value
		result.MajorsCreated++
	}

	for _, row := range rows.subjects {
		byCode, codeExists := subjectsByCode[row.code]
		byName, nameExists := subjectsByName[strings.ToLower(row.name)]
		if codeExists || nameExists {
			if codeExists && nameExists && byCode.ID == byName.ID && strings.EqualFold(strings.TrimSpace(byCode.Name), row.name) && byCode.IsActive == row.active {
				result.SubjectsSkipped++
				continue
			}
			problems = append(problems, academicWorkbookProblem{"Mata Pelajaran", row.row, "A", "Kode atau nama sudah terdaftar dengan nilai berbeda. Perbarui data dari halaman Mata Pelajaran."})
			continue
		}
		value := Subject{ID: recordid.New(), Code: row.code, Name: row.name, IsActive: row.active}
		if err := tx.Create(&value).Error; err != nil {
			return err
		}
		subjectsByCode[row.code] = value
		subjectsByName[strings.ToLower(row.name)] = value
		result.SubjectsCreated++
	}

	for _, row := range rows.classes {
		year, yearExists := yearsByName[strings.ToLower(strings.TrimSpace(row.yearName))]
		if !yearExists {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "A", "Nama tahun ajaran tidak ditemukan. Pilih tahun ajaran yang sudah ada."})
			continue
		}
		major, majorExists := majorsByCode[row.majorCode]
		if !majorExists {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "C", "Kode jurusan tidak ditemukan pada sheet Jurusan atau master Jurusan."})
			continue
		}
		name, err := FormatClassGroupName(row.gradeLevel, major.Code, row.classNumber)
		if err != nil {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "D", "Tingkat, jurusan, dan nomor rombel tidak membentuk nama kelas yang valid."})
			continue
		}
		structureKey := classStructureKey(year.ID, row.gradeLevel, major.ID, row.classNumber)
		if existing, exists := classesByStructure[structureKey]; exists {
			if existing.Name != name {
				problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "D", "Kombinasi sudah terdaftar dengan nama kelas berbeda. Periksa data kelas lama."})
				continue
			}
			result.ClassesSkipped++
			continue
		}
		labelKey := classLabelKey(year.ID, name)
		if _, exists := classesByLabel[labelKey]; exists {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "D", "Nama kelas sudah digunakan di tahun ajaran ini dengan atribut berbeda."})
			continue
		}
		if !major.IsActive {
			problems = append(problems, academicWorkbookProblem{"Kelas", row.row, "C", "Jurusan nonaktif hanya dapat dipertahankan pada kelas yang sudah ada."})
			continue
		}
		majorID, classNumber := major.ID, row.classNumber
		value := ClassGroup{
			ID: recordid.New(), AcademicYearID: year.ID, Name: name, GradeLevel: row.gradeLevel,
			MajorID: &majorID, ClassNumber: &classNumber, AcademicYear: year, Major: major,
		}
		if err := tx.Create(&value).Error; err != nil {
			return err
		}
		classesByStructure[structureKey] = value
		classesByLabel[labelKey] = value
		result.ClassesCreated++
	}

	if len(problems) > 0 {
		return &academicWorkbookValidationFailure{problems: problems}
	}
	return nil
}

func academicWorkbookProblemError(problems []academicWorkbookProblem) error {
	fields := make(map[string][]string, len(problems))
	labels := make([]string, 0, min(5, len(problems)))
	for index, problem := range problems {
		fields[problem.field()] = append(fields[problem.field()], problem.message)
		if index < 5 {
			labels = append(labels, problem.Error())
		}
	}
	message := "Workbook tidak diimpor. Perbaiki: " + strings.Join(labels, "; ")
	if len(problems) > len(labels) {
		message += fmt.Sprintf("; dan %d masalah lain.", len(problems)-len(labels))
	}
	return apperror.WithFields(http.StatusUnprocessableEntity, "ACADEMIC_WORKBOOK_ROWS_INVALID", message, fields)
}

func academicWorkbookTextCell(cellType excelize.CellType) bool {
	return cellType == excelize.CellTypeSharedString || cellType == excelize.CellTypeInlineString
}

func academicWorkbookColumn(index int) string {
	return xlsxstyle.ColumnName(index + 1)
}

func academicWorkbookValue(values []string, index int) string {
	if index < 0 || index >= len(values) {
		return ""
	}
	return values[index]
}

func academicWorkbookInteger(value string) (int, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	return int(parsed), err
}

func parseAcademicWorkbookActive(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "aktif", "active":
		return true, nil
	case "nonaktif", "inactive":
		return false, nil
	default:
		return false, errors.New("Status harus Aktif atau Nonaktif; jika kosong akan dianggap Aktif.")
	}
}

func validMajorWorkbookCode(code string) bool {
	for _, character := range code {
		if (character < 'A' || character > 'Z') && (character < '0' || character > '9') {
			return false
		}
	}
	return true
}

func classStructureKey(yearID string, gradeLevel int, majorID string, classNumber int) string {
	return fmt.Sprintf("%s|%d|%s|%d", yearID, gradeLevel, majorID, classNumber)
}

func classLabelKey(yearID, name string) string {
	return yearID + "|" + strings.ToLower(strings.TrimSpace(name))
}
