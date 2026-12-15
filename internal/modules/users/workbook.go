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

var userImportHeaders = []string{"Nama lengkap", "NIS", "NISN", "Username / NIP", "Peran", "Kelas", "Kata sandi sementara"}
var identityUserImportHeaders = []string{"Nama lengkap", "NIS", "NISN", "Username / NIP", "Peran", "Kata sandi sementara"}
var legacyUserImportHeaders = []string{"Nama lengkap", "Username / NIS / NIP", "Peran", "Kata sandi sementara"}
var userExportHeaders = []string{"Nama lengkap", "NIS", "NISN", "Username / NIP", "Peran", "Kelas", "Status", "Dibuat (WIB)", "Diperbarui (WIB)"}

type UserWorkbookExportRow struct {
	ID               string
	Identifier       string
	NIS              *string
	NISN             *string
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
	NIS        string `json:"nis"`
	NISN       string `json:"nisn"`
	Identifier string `json:"identifier"`
	Role       string `json:"role"`
	ClassName  string `json:"class_name"`
}

type UserImportPreview struct {
	Valid            bool                   `json:"valid"`
	TotalRows        int                    `json:"total_rows"`
	ValidRows        int                    `json:"valid_rows"`
	AcademicYearName string                 `json:"academic_year_name,omitempty"`
	Rows             []UserImportPreviewRow `json:"rows"`
	Errors           []UserImportRowError   `json:"errors"`
}

type UserImportSummary struct {
	Imported int                  `json:"imported"`
	Skipped  int                  `json:"skipped"`
	Errors   []UserImportRowError `json:"errors"`
}

type userImportRow struct {
	row            int
	fullName       string
	nis            string
	nisn           string
	identifier     string
	className      string
	classGroupID   string
	roleValue      string
	temporaryPass  string
	legacyLayout   bool
	identityLayout bool
	cellErrors     []UserImportRowError
}

type userImportRecord struct {
	row  int
	user User
}

type userImportCreateError struct {
	row   int
	user  User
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

func (s *Service) UserWorkbookTemplateForYear(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, academicYearID string) ([]byte, error) {
	if err := authorizeUserWorkbook(actor, scope); err != nil {
		return nil, err
	}
	classes, academicYearName, err := s.userWorkbookYearContext(ctx, academicYearID)
	if err != nil {
		return nil, err
	}
	return userWorkbookTemplateForActorWithClasses(scope, actor.Role, academicYearName, classes)
}

func (s *Service) PreviewUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte) (UserImportPreview, error) {
	_, preview, err := s.inspectUserWorkbook(ctx, actor, scope, data)
	return preview, err
}

func (s *Service) PreviewUserWorkbookForYear(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte, academicYearID string) (UserImportPreview, error) {
	_, preview, err := s.inspectUserWorkbookForYear(ctx, actor, scope, data, academicYearID)
	return preview, err
}

func (s *Service) ImportUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte) (UserImportSummary, error) {
	rows, preview, err := s.inspectUserWorkbook(ctx, actor, scope, data)
	return s.commitUserWorkbook(ctx, actor, scope, rows, preview, err)
}

func (s *Service) ImportUserWorkbookForYear(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte, academicYearID string) (UserImportSummary, error) {
	rows, preview, err := s.inspectUserWorkbookForYear(ctx, actor, scope, data, academicYearID)
	return s.commitUserWorkbook(ctx, actor, scope, rows, preview, err)
}

func (s *Service) commitUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, rows []userImportRow, preview UserImportPreview, err error) (UserImportSummary, error) {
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
		identifier := row.identifier
		userID := recordid.New()
		var nis, nisn *string
		if role == RoleStudent {
			cleanNIS, cleanNISN := strings.TrimSpace(row.nis), strings.TrimSpace(row.nisn)
			nis, nisn = &cleanNIS, &cleanNISN
			identifier = "siswa." + strings.ReplaceAll(userID, "-", "")
		}
		var classGroupID *string
		if row.classGroupID != "" {
			id := row.classGroupID
			classGroupID = &id
		}
		records = append(records, userImportRecord{
			row: row.row,
			user: User{
				ID: userID, Identifier: identifier, NIS: nis, NISN: nisn, FullName: row.fullName,
				Role: role, Status: StatusActive, PasswordHash: string(hash), MustChangePassword: true,
				ClassGroupID: classGroupID,
			},
		})
	}
	if err := s.repository.CreateImported(ctx, actor.UserID, records); err != nil {
		var createErr *userImportCreateError
		if errors.As(err, &createErr) && errors.Is(createErr.cause, gorm.ErrDuplicatedKey) {
			field, conflictErr := s.repository.StudentIdentityConflict(ctx, createErr.user.NIS, createErr.user.NISN, "")
			if conflictErr == nil && field != "" {
				label := "NIS"
				if field == "nisn" {
					label = "NISN"
				}
				message := label + " sudah digunakan oleh siswa lain."
				return UserImportSummary{}, apperror.WithFields(http.StatusConflict, strings.ToUpper(field)+"_EXISTS", "Workbook tidak disimpan karena ada identitas siswa duplikat.", map[string][]string{
					fmt.Sprintf("row_%d_%s", createErr.row, field): {message},
				})
			}
			field, message := "identifier", "Username sudah digunakan."
			if createErr.user.Role == RoleStudent {
				field, message = "nis", "NIS bentrok dengan identitas masuk akun lain."
			}
			return UserImportSummary{}, apperror.WithFields(http.StatusConflict, "IDENTIFIER_EXISTS", "Workbook tidak disimpan karena ada identitas masuk yang sudah digunakan.", map[string][]string{
				fmt.Sprintf("row_%d_%s", createErr.row, field): {message},
			})
		}
		return UserImportSummary{}, apperror.Wrap(http.StatusInternalServerError, "USER_IMPORT_FAILED", "Workbook belum dapat diimpor. Tidak ada baris yang disimpan.", err)
	}
	return UserImportSummary{Imported: len(records), Errors: []UserImportRowError{}}, nil
}

func (s *Service) ExportUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, search, role string) ([]byte, error) {
	return s.exportUserWorkbook(ctx, actor, scope, search, role, "", "")
}

func (s *Service) ExportUserWorkbookForYear(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, search, role, academicYearID string) ([]byte, error) {
	if err := authorizeUserWorkbook(actor, scope); err != nil {
		return nil, err
	}
	_, academicYearName, err := s.userWorkbookYearContext(ctx, academicYearID)
	if err != nil {
		return nil, err
	}
	return s.exportUserWorkbook(ctx, actor, scope, search, role, academicYearID, academicYearName)
}

func (s *Service) exportUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, search, role, academicYearID, academicYearName string) ([]byte, error) {
	if err := authorizeUserWorkbook(actor, scope); err != nil {
		return nil, err
	}
	if !validUserExportRole(actor.Role, scope, role) {
		return nil, apperror.New(http.StatusUnprocessableEntity, "USER_EXPORT_FILTER_INVALID", "Filter peran tidak sesuai dengan cakupan ekspor.")
	}
	rows, err := s.repository.ListForWorkbookForYear(ctx, actor.Role, scope, strings.TrimSpace(search), role, academicYearID, maxUserExportRows+1)
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "USER_EXPORT_READ_FAILED", "Pengguna belum dapat diekspor.", err)
	}
	if len(rows) > maxUserExportRows {
		return nil, apperror.New(http.StatusRequestEntityTooLarge, "USER_EXPORT_TOO_LARGE", "Ekspor maksimal memuat 10.000 akun. Persempit pencarian lalu coba lagi.")
	}
	data, err := userExportWorkbook(rows, academicYearName)
	if err != nil {
		return nil, apperror.Wrap(http.StatusInternalServerError, "USER_EXPORT_FAILED", "Workbook pengguna belum dapat dibuat.", err)
	}
	return data, nil
}

func (s *Service) inspectUserWorkbook(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte) ([]userImportRow, UserImportPreview, error) {
	return s.inspectUserWorkbookForYear(ctx, actor, scope, data, "")
}

func (s *Service) inspectUserWorkbookForYear(ctx context.Context, actor authz.Principal, scope UserWorkbookScope, data []byte, academicYearID string) ([]userImportRow, UserImportPreview, error) {
	if err := authorizeUserWorkbook(actor, scope); err != nil {
		return nil, UserImportPreview{}, err
	}
	var classGroups []UserWorkbookClassGroupOption
	academicYearName := ""
	if academicYearID != "" {
		var err error
		classGroups, academicYearName, err = s.userWorkbookYearContext(ctx, academicYearID)
		if err != nil {
			return nil, UserImportPreview{}, err
		}
	}
	rows, err := parseUserWorkbook(data)
	if err != nil {
		preview := UserImportPreview{
			Rows:   []UserImportPreviewRow{},
			Errors: []UserImportRowError{{Row: 0, Field: "Workbook", Message: err.Error()}},
		}
		return nil, preview, nil
	}
	classErrors := validateWorkbookClassAssignments(rows, classGroups, academicYearID != "")
	for index := range rows {
		rows[index].cellErrors = append(rows[index].cellErrors, classErrors[index]...)
	}
	identifierSet, nisSet, nisnSet := make(map[string]struct{}), make(map[string]struct{}), make(map[string]struct{})
	for _, row := range rows {
		role, roleOK := parseWorkbookRole(row.roleValue)
		if roleOK && role == RoleStudent {
			if row.nis != "" && utf8.RuneCountInString(row.nis) <= 10 {
				nisSet[identityKey(row.nis)] = struct{}{}
				identifierSet[normalizeIdentifier(row.nis)] = struct{}{}
			}
			if row.nisn != "" && utf8.RuneCountInString(row.nisn) <= 10 {
				nisnSet[identityKey(row.nisn)] = struct{}{}
			}
			continue
		}
		if utf8.RuneCountInString(row.identifier) >= 3 && utf8.RuneCountInString(row.identifier) <= 64 && !rowHasWorkbookFieldError(row, "Username") {
			identifierSet[row.identifier] = struct{}{}
		}
	}
	identifiers := make([]string, 0, len(identifierSet))
	for identifier := range identifierSet {
		identifiers = append(identifiers, identifier)
	}
	existing, err := s.repository.ExistingIdentifiers(ctx, identifiers)
	if err != nil {
		return nil, UserImportPreview{}, apperror.Wrap(http.StatusInternalServerError, "USER_IMPORT_CHECK_FAILED", "Username belum dapat divalidasi.", err)
	}
	existingNIS, existingNISN, err := s.repository.ExistingStudentIdentities(ctx, keys(nisSet), keys(nisnSet))
	if err != nil {
		return nil, UserImportPreview{}, apperror.Wrap(http.StatusInternalServerError, "USER_IMPORT_CHECK_FAILED", "NIS dan NISN belum dapat divalidasi.", err)
	}
	preview := validateUserImportRows(actor, scope, rows, existing, existingNIS, existingNISN)
	preview.AcademicYearName = academicYearName
	return rows, preview, nil
}

func (s *Service) userWorkbookYearContext(ctx context.Context, rawAcademicYearID string) ([]UserWorkbookClassGroupOption, string, error) {
	academicYearID, err := recordid.Normalize(strings.TrimSpace(rawAcademicYearID))
	if err != nil {
		return nil, "", apperror.WithFields(http.StatusUnprocessableEntity, "USER_WORKBOOK_YEAR_REQUIRED", "Pilih tahun ajaran untuk memetakan kolom Kelas.", map[string][]string{
			"academic_year_id": {"Tahun ajaran wajib dipilih."},
		})
	}
	classes, yearName, err := s.repository.UserWorkbookClassGroups(ctx, academicYearID)
	if errors.Is(err, ErrNotFound) {
		return nil, "", apperror.WithFields(http.StatusUnprocessableEntity, "USER_WORKBOOK_YEAR_INVALID", "Tahun ajaran yang dipilih tidak ditemukan.", map[string][]string{
			"academic_year_id": {"Pilih tahun ajaran yang valid."},
		})
	}
	if err != nil {
		return nil, "", apperror.Wrap(http.StatusInternalServerError, "USER_WORKBOOK_YEAR_READ_FAILED", "Tahun ajaran dan daftar kelas belum dapat dimuat.", err)
	}
	return classes, yearName, nil
}

func validateWorkbookClassAssignments(rows []userImportRow, classes []UserWorkbookClassGroupOption, hasAcademicYear bool) map[int][]UserImportRowError {
	byName := make(map[string][]UserWorkbookClassGroupOption, len(classes))
	for _, classGroup := range classes {
		byName[classGroup.Name] = append(byName[classGroup.Name], classGroup)
	}
	rowErrors := make(map[int][]UserImportRowError)
	for index := range rows {
		row := &rows[index]
		className := strings.TrimSpace(row.className)
		if className == "" {
			continue
		}
		role, roleOK := parseWorkbookRole(row.roleValue)
		if !roleOK || role != RoleStudent {
			rowErrors[index] = append(rowErrors[index], UserImportRowError{row.row, "Kelas", "Kolom Kelas hanya boleh diisi untuk akun Siswa."})
			continue
		}
		if !hasAcademicYear {
			rowErrors[index] = append(rowErrors[index], UserImportRowError{row.row, "Kelas", "Pilih tahun ajaran saat mengunduh atau memeriksa workbook agar kelas dapat dipetakan."})
			continue
		}
		matches := byName[className]
		if len(matches) == 0 {
			rowErrors[index] = append(rowErrors[index], UserImportRowError{row.row, "Kelas", "Kelas tidak dikenal pada tahun ajaran yang dipilih. Pilih kelas dari daftar template; kelas baru tidak dibuat otomatis."})
			continue
		}
		if len(matches) > 1 {
			rowErrors[index] = append(rowErrors[index], UserImportRowError{row.row, "Kelas", "Nama kelas ambigu pada tahun ajaran yang dipilih. Minta admin memperbaiki data kelas terlebih dahulu."})
			continue
		}
		row.classGroupID = matches[0].ID
	}
	return rowErrors
}

func validateUserImportRows(actor authz.Principal, scope UserWorkbookScope, rows []userImportRow, existing map[string]struct{}, existingIdentitySets ...map[string]struct{}) UserImportPreview {
	existingNIS, existingNISN := map[string]struct{}{}, map[string]struct{}{}
	if len(existingIdentitySets) > 0 && existingIdentitySets[0] != nil {
		existingNIS = existingIdentitySets[0]
	}
	if len(existingIdentitySets) > 1 && existingIdentitySets[1] != nil {
		existingNISN = existingIdentitySets[1]
	}
	preview := UserImportPreview{
		TotalRows: len(rows),
		Rows:      make([]UserImportPreviewRow, 0, len(rows)),
		Errors:    make([]UserImportRowError, 0),
	}
	rowHasError := make(map[int]bool, len(rows))
	identifiers := make(map[string][]userImportRow, len(rows))
	nises, nisns := make(map[string][]int, len(rows)), make(map[string][]int, len(rows))
	for _, row := range rows {
		role, roleOK := parseWorkbookRole(row.roleValue)
		preview.Rows = append(preview.Rows, UserImportPreviewRow{
			Row: row.row, FullName: row.fullName, NIS: row.nis, NISN: row.nisn,
			Identifier: row.identifier, ClassName: row.className,
			Role: displayRoleValue(row.roleValue),
		})
		if roleOK && role == RoleStudent {
			preview.Rows[len(preview.Rows)-1].Identifier = ""
		}
		for _, cellErr := range row.cellErrors {
			preview.Errors = append(preview.Errors, cellErr)
			rowHasError[row.row] = true
		}

		if length := utf8.RuneCountInString(row.fullName); length < 2 || length > 160 {
			preview.Errors = append(preview.Errors, UserImportRowError{row.row, "Nama lengkap", "Nama lengkap harus berisi 2–160 karakter."})
			rowHasError[row.row] = true
		}
		if !roleOK || !workbookRoleAllowed(actor, scope, role) {
			preview.Errors = append(preview.Errors, UserImportRowError{row.row, "Peran", "Peran ini tidak dapat dibuat melalui cakupan impor yang dipilih."})
			rowHasError[row.row] = true
		} else if role == RoleStudent {
			if row.legacyLayout {
				preview.Errors = append(preview.Errors, UserImportRowError{row.row, "NIS", "Template lama tidak memuat kolom NIS dan NISN. Gunakan template terbaru; username lama tidak ditafsirkan sebagai NIS."})
				rowHasError[row.row] = true
			}
			for field, message := range studentIdentityErrors(row.nis, row.nisn, true) {
				label := "NIS"
				if field == "nisn" {
					label = "NISN"
				}
				preview.Errors = append(preview.Errors, UserImportRowError{row.row, label, message})
				rowHasError[row.row] = true
			}
			if row.nis != "" && utf8.RuneCountInString(row.nis) <= 10 {
				nises[identityKey(row.nis)] = append(nises[identityKey(row.nis)], row.row)
				identifiers[normalizeIdentifier(row.nis)] = append(identifiers[normalizeIdentifier(row.nis)], row)
			}
			if row.nisn != "" && utf8.RuneCountInString(row.nisn) <= 10 {
				nisns[identityKey(row.nisn)] = append(nisns[identityKey(row.nisn)], row.row)
			}
		} else {
			if length := utf8.RuneCountInString(row.identifier); length < 3 || length > 64 {
				preview.Errors = append(preview.Errors, UserImportRowError{row.row, "Username", "Username atau NIP harus berisi 3–64 karakter."})
				rowHasError[row.row] = true
			} else {
				identifiers[row.identifier] = append(identifiers[row.identifier], row)
			}
		}
		passwordLength := utf8.RuneCountInString(row.temporaryPass)
		if passwordLength < 8 || len([]byte(row.temporaryPass)) > 72 {
			preview.Errors = append(preview.Errors, UserImportRowError{row.row, "Password sementara", "Password sementara harus berisi minimal 8 karakter dan maksimal 72 byte."})
			rowHasError[row.row] = true
		}
	}

	for key, duplicateRows := range nises {
		if len(duplicateRows) > 1 {
			for _, row := range duplicateRows {
				preview.Errors = append(preview.Errors, UserImportRowError{row, "NIS", fmt.Sprintf("NIS duplikat di workbook (muncul %d kali).", len(duplicateRows))})
				rowHasError[row] = true
			}
		}
		if _, found := existingNIS[key]; found {
			for _, row := range duplicateRows {
				preview.Errors = append(preview.Errors, UserImportRowError{row, "NIS", "NIS sudah digunakan oleh siswa lain."})
				rowHasError[row] = true
			}
		}
	}
	for key, duplicateRows := range nisns {
		if len(duplicateRows) > 1 {
			for _, row := range duplicateRows {
				preview.Errors = append(preview.Errors, UserImportRowError{row, "NISN", fmt.Sprintf("NISN duplikat di workbook (muncul %d kali).", len(duplicateRows))})
				rowHasError[row] = true
			}
		}
		if _, found := existingNISN[key]; found {
			for _, row := range duplicateRows {
				preview.Errors = append(preview.Errors, UserImportRowError{row, "NISN", "NISN sudah digunakan oleh siswa lain."})
				rowHasError[row] = true
			}
		}
	}
	for identifier, duplicateRows := range identifiers {
		if len(duplicateRows) < 2 {
			continue
		}
		studentOnly := true
		for _, row := range duplicateRows {
			if role, _ := parseWorkbookRole(row.roleValue); role != RoleStudent {
				studentOnly = false
			}
		}
		if !studentOnly {
			for _, row := range duplicateRows {
				field, message := "Username", "Username duplikat di workbook."
				if role, _ := parseWorkbookRole(row.roleValue); role == RoleStudent {
					field, message = "NIS", "NIS bertabrakan dengan username akun lain di workbook."
				}
				preview.Errors = append(preview.Errors, UserImportRowError{row.row, field, message})
				rowHasError[row.row] = true
			}
		}
		delete(identifiers, identifier)
	}
	for identifier, rowNumbers := range identifiers {
		if _, found := existing[identifier]; !found {
			continue
		}
		for _, row := range rowNumbers {
			if role, _ := parseWorkbookRole(row.roleValue); role == RoleStudent {
				if _, found := existingNIS[identityKey(row.nis)]; found {
					continue
				}
			}
			field, message := "Username", "Username sudah digunakan."
			if role, _ := parseWorkbookRole(row.roleValue); role == RoleStudent {
				field, message = "NIS", "NIS sudah digunakan sebagai identitas masuk akun lain."
			}
			preview.Errors = append(preview.Errors, UserImportRowError{row.row, field, message})
			rowHasError[row.row] = true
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
		if sheet != "Panduan" && sheet != "Referensi Kelas" {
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
	header := userImportHeaders
	legacyLayout, identityLayout := false, false
	switch len(rows[2]) {
	case len(legacyUserImportHeaders):
		header, legacyLayout = legacyUserImportHeaders, true
	case len(identityUserImportHeaders):
		header, identityLayout = identityUserImportHeaders, true
	case len(userImportHeaders):
	default:
		return nil, fmt.Errorf("header harus berisi %d kolom sesuai template terbaru", len(userImportHeaders))
	}
	for index, expected := range header {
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
		fullNameColumn, identifierColumn, roleColumn, passwordColumn := 0, 1, 2, 3
		nisColumn, nisnColumn, classColumn := -1, -1, -1
		if !legacyLayout {
			nisColumn, nisnColumn, identifierColumn, roleColumn = 1, 2, 3, 4
			if identityLayout {
				passwordColumn = 5
			} else {
				classColumn, passwordColumn = 5, 6
			}
		}
		item := userImportRow{
			row:            sourceRow,
			fullName:       strings.TrimSpace(workbookValueAt(row, fullNameColumn)),
			identifier:     normalizeIdentifier(workbookValueAt(row, identifierColumn)),
			className:      strings.TrimSpace(workbookValueAt(row, classColumn)),
			roleValue:      strings.TrimSpace(workbookValueAt(row, roleColumn)),
			temporaryPass:  workbookValueAt(row, passwordColumn),
			legacyLayout:   legacyLayout,
			identityLayout: identityLayout,
		}
		if nisColumn >= 0 {
			item.nis = strings.TrimSpace(workbookValueAt(row, nisColumn))
			item.nisn = strings.TrimSpace(workbookValueAt(row, nisnColumn))
			if role, _ := parseWorkbookRole(item.roleValue); role == RoleStudent {
				if strings.TrimSpace(workbookValueAt(row, identifierColumn)) != "" {
					item.cellErrors = append(item.cellErrors, UserImportRowError{sourceRow, "Username", "Kosongkan kolom Username / NIP untuk siswa; gunakan NIS sebagai identitas masuk."})
				}
			} else if item.nis != "" || item.nisn != "" {
				item.cellErrors = append(item.cellErrors, UserImportRowError{sourceRow, "NIS", "Kolom NIS dan NISN hanya boleh diisi untuk akun siswa."})
			}
		}
		formulaPresent := false
		for column := range header {
			cell, _ := excelize.CoordinatesToCellName(column+1, sourceRow)
			formula, formulaErr := file.GetCellFormula("Pengguna", cell)
			if formulaErr != nil {
				return nil, fmt.Errorf("Pengguna baris %d tidak dapat dibaca", sourceRow)
			}
			if formula != "" {
				formulaPresent = true
				item.cellErrors = append(item.cellErrors, UserImportRowError{sourceRow, workbookFieldName(column, legacyLayout, identityLayout), "Formula tidak diizinkan; masukkan teks biasa."})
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
				item.cellErrors = append(item.cellErrors, UserImportRowError{sourceRow, workbookFieldName(column, legacyLayout, identityLayout), "Kolom ini harus berupa teks. Isi nilai identitas sebagai teks agar nol di depan tidak hilang."})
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
	return userWorkbookTemplateForActorWithClasses(scope, actorRole, "", nil)
}

func userWorkbookTemplateForActorWithClasses(scope UserWorkbookScope, actorRole, academicYearName string, classGroups []UserWorkbookClassGroupOption) ([]byte, error) {
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "Panduan"); err != nil {
		return nil, err
	}
	roles := userWorkbookRoles(scope, actorRole)
	if err := writeUserWorkbookGuide(file, scope, roles, academicYearName); err != nil {
		return nil, err
	}
	note := "Impor menambahkan akun baru. Password sementara tidak ditampilkan pada preview atau ringkasan, dan pengguna wajib menggantinya saat login pertama."
	if err := xlsxstyle.WriteTableSheet(file, "Pengguna", note, userImportHeaders, nil, []float64{34, 16, 18, 28, 20, 30, 34}, maxUserWorkbookRows); err != nil {
		return nil, err
	}
	textStyle, err := file.NewStyle(&excelize.Style{NumFmt: 49})
	if err != nil {
		return nil, err
	}
	if err := file.SetColStyle("Pengguna", "B:C", textStyle); err != nil {
		return nil, err
	}
	if err := file.SetColStyle("Pengguna", "F:G", textStyle); err != nil {
		return nil, err
	}
	roleValidation := excelize.NewDataValidation(true)
	roleValidation.Sqref = fmt.Sprintf("E4:E%d", maxUserWorkbookRows+3)
	roleValidation.SetInput("Pilih peran", "Pilih salah satu peran yang tersedia.")
	roleValidation.SetError(excelize.DataValidationErrorStyleStop, "Peran tidak valid", "Pilih peran dari daftar.")
	if err := roleValidation.SetDropList(roles); err != nil {
		return nil, err
	}
	if err := file.AddDataValidation("Pengguna", roleValidation); err != nil {
		return nil, err
	}
	if _, err := file.NewSheet("Referensi Kelas"); err != nil {
		return nil, err
	}
	for index, classGroup := range classGroups {
		cell, _ := excelize.CoordinatesToCellName(1, index+2)
		if err := file.SetCellStr("Referensi Kelas", cell, classGroup.Name); err != nil {
			return nil, err
		}
	}
	lastClassRow := len(classGroups) + 1
	if lastClassRow < 2 {
		lastClassRow = 2
	}
	if err := file.SetDefinedName(&excelize.DefinedName{
		Name: "ClassOptions", RefersTo: fmt.Sprintf("'Referensi Kelas'!$A$2:$A$%d", lastClassRow),
	}); err != nil {
		return nil, err
	}
	classValidation := excelize.NewDataValidation(true)
	classValidation.Sqref = fmt.Sprintf("F4:F%d", maxUserWorkbookRows+3)
	classValidation.Type = "list"
	classValidation.Formula1 = "=ClassOptions"
	classValidation.SetInput("Pilih kelas", "Kelas dibatasi pada tahun ajaran yang tercantum di Panduan.")
	classValidation.SetError(excelize.DataValidationErrorStyleStop, "Kelas tidak tersedia", "Pilih kelas dari daftar. Jangan mengetik atau membuat kelas baru dari workbook.")
	if err := file.AddDataValidation("Pengguna", classValidation); err != nil {
		return nil, err
	}
	if err := file.SetSheetVisible("Referensi Kelas", false); err != nil {
		return nil, err
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func userExportWorkbook(rows []UserWorkbookExportRow, academicYearContext ...string) ([]byte, error) {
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
		}
		username := user.Identifier
		if user.Role == RoleStudent {
			username = ""
		}
		data = append(data, []any{
			user.FullName, identityValue(user.NIS), identityValue(user.NISN), username,
			string(user.Role), className, status,
			user.CreatedAt.In(wib).Format("2006-01-02 15:04"),
			user.UpdatedAt.In(wib).Format("2006-01-02 15:04"),
		})
	}
	context := "seluruh tahun ajaran"
	if len(academicYearContext) > 0 && strings.TrimSpace(academicYearContext[0]) != "" {
		context = strings.TrimSpace(academicYearContext[0])
	}
	note := "Ekspor pengguna · Tahun ajaran kelas: " + context + ". Kolom Kelas hanya memuat label kanonis; siswa yang ditempatkan di tahun lain tidak disertakan, sedangkan siswa tanpa kelas tetap ditampilkan. Siswa ditampilkan dengan NIS dan NISN; akun lain memakai username atau NIP. Password dan hash password tidak disertakan. Waktu ditampilkan dalam WIB."
	if err := xlsxstyle.WriteTableSheet(file, "Pengguna", note, userExportHeaders, data, []float64{34, 16, 18, 28, 20, 30, 18, 22, 22}); err != nil {
		return nil, err
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func writeUserWorkbookGuide(file *excelize.File, scope UserWorkbookScope, roles []string, academicYearName string) error {
	roleGuidance := "Gunakan nilai role yang diizinkan: " + formatUserWorkbookRoleChoices(roles) + "."
	if scope == UserWorkbookAll {
		roleGuidance += " Peran superadmin tidak dapat dibuat melalui impor."
	}
	classGuidance := "Kolom Kelas boleh kosong; jika diisi, pilih nama dari daftar pada tahun ajaran yang dipilih saat impor. Kelas yang tidak dikenal atau ambigu ditolak per baris."
	if academicYearName == "" {
		academicYearName = "belum dipilih"
	}
	rows := [][]any{
		{"CITRA NEGARA LMS · PENGELOLAAN PENGGUNA"},
		{"Workbook pengguna · Tahun ajaran: " + academicYearName},
		{"Bagian", "Petunjuk"},
		{"Sheet Pengguna", "Header berada pada baris 3. Jangan mengubah nama sheet, nama kolom, atau urutan kolom."},
		{"Baris data", "Satu baris untuk satu akun. Baris data dimulai pada baris 4; baris kosong diabaikan."},
		{"Nama lengkap", "Wajib berisi 2–160 karakter."},
		{"Identitas siswa", "Untuk siswa, NIS dan NISN wajib berupa teks maksimal 10 karakter dan unik secara terpisah. Jangan menafsirkan username lama sebagai NIS; isi hanya identitas yang sudah terverifikasi."},
		{"Username atau NIP", "Untuk peran selain siswa, isi username atau NIP berupa teks 3–64 karakter. Kosongkan kolom ini untuk siswa."},
		{"Kelas", classGuidance},
		{"Tahun ajaran", "Kelas hanya dicocokkan ke daftar pada tahun ajaran di atas; label yang sama di tahun berbeda tidak akan ditebak atau dipetakan silang."},
		{"Peran", roleGuidance},
		{"Password sementara", "Wajib berisi 8–72 byte untuk akun baru. Password tidak tampil pada preview, ringkasan, atau ekspor; pengguna wajib menggantinya setelah login pertama."},
		{"Validasi", "Seluruh workbook ditolak tanpa menyimpan akun apa pun jika ada satu baris tidak valid atau identitas duplikat."},
		{"Privasi", "Jangan menyimpan workbook berisi password sementara pada lokasi bersama atau mencetak kredensial."},
	}
	for index, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, index+1)
		if err := file.SetSheetRow("Panduan", cell, &row); err != nil {
			return err
		}
	}
	return xlsxstyle.Apply(file, "Panduan", 2, len(rows), []float64{22, 108})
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
		case "NIS":
			field = "nis"
		case "NISN":
			field = "nisn"
		case "Peran":
			field = "role"
		case "Kelas":
			field = "class_group_id"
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
	if index < 0 || index >= len(row) {
		return ""
	}
	return row[index]
}

func workbookFieldName(index int, legacyLayout bool, identityLayout ...bool) string {
	if !legacyLayout {
		if len(identityLayout) > 0 && identityLayout[0] && index == 5 {
			return "Password sementara"
		}
		switch index {
		case 0:
			return "Nama lengkap"
		case 1:
			return "NIS"
		case 2:
			return "NISN"
		case 3:
			return "Username"
		case 4:
			return "Peran"
		case 5:
			return "Kelas"
		case 6:
			return "Password sementara"
		default:
			return "Workbook"
		}
	}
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

func identityKey(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func identityValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func keys(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	return result
}

func blankWorkbookRow(row []string) bool {
	for _, value := range row {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}
