package users

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/xlsxstyle"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/recordid"

	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	maxUserWorkbookBytes    = 5 << 20
	maxUserWorkbookExpanded = 24 << 20
	maxUserWorkbookRows     = 200
	maxUserExportRows       = 10000
)

type UserWorkbookScope string

const (
	UserWorkbookManaged UserWorkbookScope = "managed"
	UserWorkbookAll     UserWorkbookScope = "all"
)

var userImportHeaders = []string{"Nama lengkap", "Username / NIS / NIP", "Peran", "Kata sandi sementara"}
var userExportHeaders = []string{"Nama lengkap", "Username / NIS / NIP", "Peran", "Kelas", "Status", "Dibuat (WIB)", "Diperbarui (WIB)"}

type UserWorkbookExportRow struct {
	ID               string
	Identifier       string
	FullName         string
	Role             Role
	Status           Status
	CreatedAt        time.Time
	UpdatedAt        time.Time
	ClassGroupName   string `gorm:"column:class_group_name"`
	AcademicYearName string `gorm:"column:academic_year_name"`
}

type UserImportRowError struct {
	Row     int    `json:"row"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type UserImportPreviewRow struct {
	Row        int    `json:"row"`
	FullName   string `json:"full_name"`
	Identifier string `json:"identifier"`
	Role       string `json:"role"`
}

type UserImportPreview struct {
	Valid     bool                   `json:"valid"`
	TotalRows int                    `json:"total_rows"`
	ValidRows int                    `json:"valid_rows"`
	Rows      []UserImportPreviewRow `json:"rows"`
	Errors    []UserImportRowError   `json:"errors"`
}

type UserImportSummary struct {
	Imported int                  `json:"imported"`
	Skipped  int                  `json:"skipped"`
	Errors   []UserImportRowError `json:"errors"`
}

type userImportRow struct {
	row           int
	fullName      string
	identifier    string
	roleValue     string
	temporaryPass string
	cellErrors    []UserImportRowError
}

type userImportRecord struct {
	row  int
	user User
}

type userImportCreateError struct {
	row   int
	cause error
}

func (e *userImportCreateError) Error() string { return e.cause.Error() }
func (e *userImportCreateError) Unwrap() error { return e.cause }

func (s *Service) UserWorkbookTemplate(actor authz.Principal, scope UserWorkbookScope) ([]byte, error) {
	if err := authorizeUserWorkbook(actor, scope); err != nil {
		return nil, err
	}
	return userWorkbookTemplateForActor(scope, actor.Role)
}

func (s *Service) PreviewUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte) (UserImportPreview, error) {
	_, preview, err := s.inspectUserWorkbook(ctx, actor, scope, data)
	return preview, err
}

func (s *Service) ImportUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte) (UserImportSummary, error) {
	rows, preview, err := s.inspectUserWorkbook(ctx, actor, scope, data)
	if err != nil {
		return UserImportSummary{}, err
	}
	if !preview.Valid {
		return UserImportSummary{}, userImportValidationError(preview.Errors)
	}

	records := make([]userImportRecord, 0, len(rows))
	for _, row := range rows {
		hash, err := bcrypt.GenerateFromPassword([]byte(row.temporaryPass), bcrypt.DefaultCost)
		if err != nil {
			return UserImportSummary{}, apperror.Wrap(http.StatusInternalServerError, "USER_IMPORT_HASH_FAILED", "Kredensial awal belum dapat disiapkan", err)
		}
		// The cell holds a template label such as "Guru", so store the role it
		// names. A valid preview guarantees that every label is known.
		role, _ := parseWorkbookRole(row.roleValue)
		records = append(records, userImportRecord{
			row: row.row,
			user: User{
				ID: recordid.New(), Identifier: row.identifier, FullName: row.fullName,
				Role: role, Status: StatusActive, PasswordHash: string(hash), MustChangePassword: true,
			},
		})
	}
	if err := s.repository.CreateImported(ctx, actor.UserID, records); err != nil {
		var createErr *userImportCreateError
		if errors.As(err, &createErr) && errors.Is(createErr.cause, gorm.ErrDuplicatedKey) {
			return UserImportSummary{}, apperror.WithFields(http.StatusConflict, "IDENTIFIER_EXISTS", "Username sudah digunakan. Tidak ada akun dari workbook ini yang disimpan.", map[string][]string{
				fmt.Sprintf("row_%d_identifier", createErr.row): {"Username sudah digunakan."},
			})
		}
		return UserImportSummary{}, apperror.Wrap(http.StatusInternalServerError, "USER_IMPORT_FAILED", "Workbook belum dapat diimpor. Tidak ada baris yang disimpan.", err)
	}
	return UserImportSummary{Imported: len(records), Errors: []UserImportRowError{}}, nil
}

func (s *Service) ExportUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, search, role string) ([]byte, error) {
	if err := authorizeUserWorkbook(actor, scope); err != nil {
		return nil, err
	}
	if !validUserExportRole(actor.Role, scope, role) {
		return nil, apperror.New(http.StatusUnprocessableEntity, "USER_EXPORT_FILTER_INVALID", "Filter peran tidak sesuai dengan cakupan ekspor.")
	}
	rows, err := s.repository.ListForWorkbook(ctx, actor.Role, scope, strings.TrimSpace(search), role, maxUserExportRows+1)
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "USER_EXPORT_READ_FAILED", "Pengguna belum dapat diekspor.", err)
	}
	if len(rows) > maxUserExportRows {
		return nil, apperror.New(http.StatusRequestEntityTooLarge, "USER_EXPORT_TOO_LARGE", "Ekspor maksimal memuat 10.000 akun. Persempit pencarian lalu coba lagi.")
	}
	data, err := userExportWorkbook(rows)
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "USER_EXPORT_FAILED", "Workbook pengguna belum dapat dibuat.", err)
	}
	return data, nil
}

func (s *Service) inspectUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte) ([]userImportRow, UserImportPreview, error) {
	if err := authorizeUserWorkbook(actor, scope); err != nil {
		return nil, UserImportPreview{}, err
	}
	rows, err := parseUserWorkbook(data)
	if err != nil {
		preview := UserImportPreview{Errors: []UserImportRowError{{Row: 0, Field: "Workbook", Message: err.Error()}}}
		return nil, preview, nil
	}
	identifierSet := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if utf8.RuneCountInString(row.identifier) < 3 || utf8.RuneCountInString(row.identifier) > 64 || rowHasWorkbookFieldError(row, "Username") {
			continue
		}
		identifierSet[row.identifier] = struct{}{}
	}
	identifiers := make([]string, 0, len(identifierSet))
	for identifier := range identifierSet {
		identifiers = append(identifiers, identifier)
	}
	existing, err := s.repository.ExistingIdentifiers(ctx, identifiers)
	if err != nil {
		return nil, UserImportPreview{}, apperror.Wrap(http.StatusInternalServerError, "USER_IMPORT_CHECK_FAILED", "Username belum dapat divalidasi.", err)
	}
	return rows, validateUserImportRows(actor, scope, rows, existing), nil
}

func validateUserImportRows(actor authz.Principal, scope UserWorkbookScope, rows []userImportRow, existing map[string]struct{}) UserImportPreview {
	preview := UserImportPreview{
		TotalRows: len(rows),
		Rows:      make([]UserImportPreviewRow, 0, len(rows)),
		Errors:    make([]UserImportRowError, 0),
	}
	rowHasError := make(map[int]bool, len(rows))
	identifiers := make(map[string][]int, len(rows))
	for _, row := range rows {
		preview.Rows = append(preview.Rows, UserImportPreviewRow{
			Row: row.row, FullName: row.fullName, Identifier: row.identifier,
			Role: displayRoleValue(row.roleValue),
		})
		for _, cellErr := range row.cellErrors {
			preview.Errors = append(preview.Errors, cellErr)
			rowHasError[row.row] = true
		}

		if length := utf8.RuneCountInString(row.fullName); length < 2 || length > 160 {
			preview.Errors = append(preview.Errors, UserImportRowError{row.row, "Nama lengkap", "Nama lengkap harus berisi 2–160 karakter."})
			rowHasError[row.row] = true
		}
		if length := utf8.RuneCountInString(row.identifier); length < 3 || length > 64 {
			preview.Errors = append(preview.Errors, UserImportRowError{row.row, "Username", "Username harus berisi 3–64 karakter."})
			rowHasError[row.row] = true
		} else {
			identifiers[row.identifier] = append(identifiers[row.identifier], row.row)
		}
		role, ok := parseWorkbookRole(row.roleValue)
		if !ok || !workbookRoleAllowed(actor, scope, role) {
			preview.Errors = append(preview.Errors, UserImportRowError{row.row, "Peran", "Peran ini tidak dapat dibuat melalui cakupan impor yang dipilih."})
			rowHasError[row.row] = true
		}
		passwordLength := utf8.RuneCountInString(row.temporaryPass)
		if passwordLength < 8 || len([]byte(row.temporaryPass)) > 72 {
			preview.Errors = append(preview.Errors, UserImportRowError{row.row, "Password sementara", "Password sementara harus berisi minimal 8 karakter dan maksimal 72 byte."})
			rowHasError[row.row] = true
		}
	}

	for identifier, duplicateRows := range identifiers {
		if len(duplicateRows) < 2 {
			continue
		}
		for _, row := range duplicateRows {
			preview.Errors = append(preview.Errors, UserImportRowError{row, "Username", fmt.Sprintf("Username duplikat di workbook (muncul %d kali).", len(duplicateRows))})
			rowHasError[row] = true
		}
		delete(identifiers, identifier)
	}
	for identifier, rowNumbers := range identifiers {
		if _, found := existing[identifier]; !found {
			continue
		}
		for _, row := range rowNumbers {
			preview.Errors = append(preview.Errors, UserImportRowError{row, "Username", "Username sudah digunakan."})
			rowHasError[row] = true
		}
	}

	for _, row := range rows {
		if !rowHasError[row.row] {
			preview.ValidRows++
		}
	}
	sort.SliceStable(preview.Errors, func(i, j int) bool {
		if preview.Errors[i].Row != preview.Errors[j].Row {
			return preview.Errors[i].Row < preview.Errors[j].Row
		}
		return preview.Errors[i].Field < preview.Errors[j].Field
	})
	preview.Valid = len(rows) > 0 && len(preview.Errors) == 0
	return preview
}

func rowHasWorkbookFieldError(row userImportRow, field string) bool {
	for _, rowErr := range row.cellErrors {
		if rowErr.Field == field {
			return true
		}
	}
	return false
}

func authorizeUserWorkbook(actor authz.Principal, scope UserWorkbookScope) error {
	allowed := (scope == UserWorkbookManaged && (actor.Role == string(RoleAdmin) || actor.Role == string(RoleSuperadmin))) ||
		(scope == UserWorkbookAll && actor.Role == string(RoleSuperadmin))
	if !allowed {
		return apperror.New(http.StatusForbidden, "USER_WORKBOOK_DENIED", "Workbook pengguna hanya tersedia dalam cakupan pengelolaan akun Anda.")
	}
	return nil
}

func validUserExportRole(actorRole string, scope UserWorkbookScope, role string) bool {
	if role == "" {
		return true
	}
	if scope == UserWorkbookManaged {
		if actorRole == string(RoleAdmin) {
			return role == string(RoleTeacher) || role == string(RoleStudent) || role == string(RoleAdmin) || role == string(RoleCurriculum)
		}
		return role == string(RoleTeacher) || role == string(RoleStudent)
	}
	switch Role(role) {
	case RoleSuperadmin, RolePrincipal, RoleCurriculum, RoleAdmin, RoleTeacher, RoleStudent:
		return scope == UserWorkbookAll
	default:
		return false
	}
}

func workbookRoleAllowed(actor authz.Principal, scope UserWorkbookScope, role Role) bool {
	return authorizeUserWorkbook(actor, scope) == nil &&
		validUserExportRole(actor.Role, scope, string(role)) &&
		requireCreateRole(actor, role) == nil
}

func parseUserWorkbook(data []byte) ([]userImportRow, error) {
	if len(data) == 0 || len(data) > maxUserWorkbookBytes {
		return nil, fmt.Errorf("file XLSX harus berukuran maksimal 5 MiB")
	}
	file, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{
		RawCellValue: true, UnzipSizeLimit: maxUserWorkbookExpanded, UnzipXMLSizeLimit: maxUserWorkbookExpanded,
	})
	if err != nil {
		return nil, fmt.Errorf("file bukan workbook XLSX yang dapat dibaca")
	}
	defer file.Close()
	hasUsersSheet := false
	for _, sheet := range file.GetSheetList() {
		if sheet == "Pengguna" {
			hasUsersSheet = true
			continue
		}
		if sheet != "Panduan" {
			return nil, fmt.Errorf("sheet %q tidak dikenali; gunakan template pengguna LMS Citra Negara", sheet)
		}
	}
	if !hasUsersSheet {
		return nil, fmt.Errorf("sheet Pengguna tidak ditemukan")
	}
	rows, err := file.GetRows("Pengguna")
	if err != nil {
		return nil, fmt.Errorf("sheet Pengguna tidak dapat dibaca")
	}
	if len(rows) < 3 {
		return nil, fmt.Errorf("header harus berada pada baris 3 sesuai template")
	}
	if len(rows[2]) != len(userImportHeaders) {
		return nil, fmt.Errorf("header harus berisi tepat %d kolom sesuai template", len(userImportHeaders))
	}
	for index, expected := range userImportHeaders {
		cell, _ := excelize.CoordinatesToCellName(index+1, 3)
		cellType, err := file.GetCellType("Pengguna", cell)
		if err != nil || (cellType != excelize.CellTypeSharedString && cellType != excelize.CellTypeInlineString) || strings.TrimSpace(rows[2][index]) != expected {
			return nil, fmt.Errorf("header kolom %d harus berupa teks %q", index+1, expected)
		}
	}
	if len(rows)-3 > maxUserWorkbookRows {
		return nil, fmt.Errorf("maksimal %d baris pengguna per workbook", maxUserWorkbookRows)
	}
	result := make([]userImportRow, 0, len(rows)-3)
	for index, row := range rows[3:] {
		sourceRow := index + 4
		item := userImportRow{
			row:           sourceRow,
			fullName:      strings.TrimSpace(workbookValueAt(row, 0)),
			identifier:    normalizeIdentifier(workbookValueAt(row, 1)),
			roleValue:     strings.TrimSpace(workbookValueAt(row, 2)),
			temporaryPass: workbookValueAt(row, 3),
		}
		formulaPresent := false
		for column := range userImportHeaders {
			cell, _ := excelize.CoordinatesToCellName(column+1, sourceRow)
			formula, formulaErr := file.GetCellFormula("Pengguna", cell)
			if formulaErr != nil {
				return nil, fmt.Errorf("Pengguna baris %d tidak dapat dibaca", sourceRow)
			}
			if formula != "" {
				formulaPresent = true
				item.cellErrors = append(item.cellErrors, UserImportRowError{sourceRow, workbookFieldName(column), "Formula tidak diizinkan; masukkan teks biasa."})
			}
			cellType, typeErr := file.GetCellType("Pengguna", cell)
			if typeErr != nil {
				return nil, fmt.Errorf("Pengguna baris %d tidak dapat dibaca", sourceRow)
			}
			value := workbookValueAt(row, column)
			if strings.TrimSpace(value) == "" && cellType == excelize.CellTypeUnset {
				continue
			}
			if cellType != excelize.CellTypeSharedString && cellType != excelize.CellTypeInlineString {
				item.cellErrors = append(item.cellErrors, UserImportRowError{sourceRow, workbookFieldName(column), "Kolom ini harus berupa teks. Isi nilai identitas sebagai teks agar nol di depan tidak hilang."})
			}
		}
		if blankWorkbookRow(row) && !formulaPresent {
			continue
		}
		result = append(result, item)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("workbook harus memuat setidaknya satu baris data")
	}
	return result, nil
}

func userWorkbookTemplate(scope UserWorkbookScope) ([]byte, error) {
	return userWorkbookTemplateForActor(scope, string(RoleSuperadmin))
}

func userWorkbookTemplateForActor(scope UserWorkbookScope, actorRole string) ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Panduan"); err != nil {
		return nil, err
	}
	roles := userWorkbookRoles(scope, actorRole)
	if err := writeUserWorkbookGuide(file, scope, roles); err != nil {
		return nil, err
	}
	note := "Impor menambahkan akun baru. Password sementara tidak ditampilkan pada preview atau ringkasan, dan pengguna wajib menggantinya saat login pertama."
	if err := xlsxstyle.WriteTableSheet(file, "Pengguna", note, userImportHeaders, nil, []float64{34, 32, 22, 36}, maxUserWorkbookRows); err != nil {
		return nil, err
	}
	roleValidation := excelize.NewDataValidation(true)
	roleValidation.Sqref = fmt.Sprintf("C4:C%d", maxUserWorkbookRows+3)
	roleValidation.SetInput("Pilih peran", "Pilih salah satu peran yang tersedia.")
	roleValidation.SetError(excelize.DataValidationErrorStyleStop, "Peran tidak valid", "Pilih peran dari daftar.")
	if err := roleValidation.SetDropList(roles); err != nil {
		return nil, err
	}
	if err := file.AddDataValidation("Pengguna", roleValidation); err != nil {
		return nil, err
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func userExportWorkbook(rows []UserWorkbookExportRow) ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Pengguna"); err != nil {
		return nil, err
	}
	data := make([][]any, 0, len(rows))
	wib := time.FixedZone("WIB", 7*60*60)
	for _, user := range rows {
		status := "Aktif"
		if user.Status == StatusInactive {
			status = "Nonaktif"
		}
		className := ""
		if user.Role == RoleStudent {
			className = user.ClassGroupName
			if className != "" && user.AcademicYearName != "" {
				className += " · " + user.AcademicYearName
			}
		}
		data = append(data, []any{
			user.FullName,
			user.Identifier,
			string(user.Role),
			className,
			status,
			user.CreatedAt.In(wib).Format("2006-01-02 15:04"),
			user.UpdatedAt.In(wib).Format("2006-01-02 15:04"),
		})
	}
	note := "Kelas menunjukkan penempatan administratif siswa saat file dibuat; untuk peran lain atau siswa tanpa kelas nilainya kosong. Password dan hash password tidak pernah disertakan. Waktu ditampilkan dalam WIB."
	if err := xlsxstyle.WriteTableSheet(file, "Pengguna", note, userExportHeaders, data, []float64{34, 32, 22, 30, 18, 22, 22}); err != nil {
		return nil, err
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func writeUserWorkbookGuide(file *excelize.File, scope UserWorkbookScope, roles []string) error {
	roleGuidance := "Gunakan nilai role yang diizinkan: " + formatUserWorkbookRoleChoices(roles) + "."
	if scope == UserWorkbookAll {
		roleGuidance += " Peran superadmin tidak dapat dibuat melalui impor."
	}
	rows := [][]any{
		{"CITRA NEGARA LMS · PENGELOLAAN PENGGUNA"},
		{"Workbook pengguna untuk pengelolaan akun sekolah."},
		{"Bagian", "Petunjuk"},
		{"Sheet Pengguna", "Header berada pada baris 3. Jangan mengubah nama sheet, nama kolom, atau urutan kolom."},
		{"Baris data", "Satu baris untuk satu akun. Baris data dimulai pada baris 4; baris kosong diabaikan."},
		{"Nama lengkap", "Wajib berisi 2–160 karakter."},
		{"Username", "Wajib berupa teks 3–64 karakter dan harus unik. Nol di depan harus disimpan sebagai teks."},
		{"Peran", roleGuidance},
		{"Password sementara", "Wajib berisi 8–72 byte untuk akun baru. Password tidak tampil pada preview, ringkasan, atau ekspor; pengguna wajib menggantinya setelah login pertama."},
		{"Validasi", "Seluruh workbook ditolak tanpa menyimpan akun apa pun jika ada satu baris tidak valid atau username duplikat."},
		{"Privasi", "Jangan menyimpan workbook berisi password sementara pada lokasi bersama atau mencetak kredensial."},
	}
	for index, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, index+1)
		if err := file.SetSheetRow("Panduan", cell, &row); err != nil {
			return err
		}
	}
	return xlsxstyle.Apply(file, "Panduan", 2, 11, []float64{22, 108})
}

func userWorkbookRoles(scope UserWorkbookScope, actorRole string) []string {
	if scope == UserWorkbookAll {
		return []string{"Kepala Sekolah", "Guru Kurikulum", "Admin", "Guru", "Siswa"}
	}
	if scope == UserWorkbookManaged && actorRole == string(RoleAdmin) {
		return []string{"Guru Kurikulum", "Admin", "Guru", "Siswa"}
	}
	return []string{"Guru", "Siswa"}
}

func formatUserWorkbookRoleChoices(roles []string) string {
	if len(roles) == 0 {
		return ""
	}
	if len(roles) == 1 {
		return roles[0]
	}
	if len(roles) == 2 {
		return roles[0] + " atau " + roles[1]
	}
	return strings.Join(roles[:len(roles)-1], ", ") + ", atau " + roles[len(roles)-1]
}

func userImportValidationError(rowErrors []UserImportRowError) error {
	fields := make(map[string][]string, len(rowErrors))
	for _, rowErr := range rowErrors {
		field := "workbook"
		switch rowErr.Field {
		case "Nama lengkap":
			field = "full_name"
		case "Username":
			field = "identifier"
		case "Peran":
			field = "role"
		case "Password sementara":
			field = "temporary_password"
		}
		key := fmt.Sprintf("row_%d_%s", rowErr.Row, field)
		fields[key] = append(fields[key], rowErr.Message)
	}
	return apperror.WithFields(http.StatusUnprocessableEntity, "USER_WORKBOOK_INVALID", "Workbook tidak disimpan. Periksa baris yang bermasalah.", fields)
}

func parseWorkbookRole(value string) (Role, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "teacher", "guru":
		return RoleTeacher, true
	case "student", "siswa":
		return RoleStudent, true
	case "admin", "administrator":
		return RoleAdmin, true
	case "curriculum", "guru kurikulum":
		return RoleCurriculum, true
	case "principal", "kepala sekolah":
		return RolePrincipal, true
	default:
		return "", false
	}
}

func displayRoleValue(value string) string {
	if role, ok := parseWorkbookRole(value); ok {
		return string(role)
	}
	return strings.TrimSpace(value)
}

func workbookValueAt(row []string, index int) string {
	if index >= len(row) {
		return ""
	}
	return row[index]
}

func workbookFieldName(index int) string {
	switch index {
	case 0:
		return "Nama lengkap"
	case 1:
		return "Username"
	case 2:
		return "Peran"
	case 3:
		return "Password sementara"
	default:
		return "Workbook"
	}
}

func blankWorkbookRow(row []string) bool {
	for _, value := range row {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}
