package users

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"lms-cn-api/internal/authz"

	"github.com/xuri/excelize/v2"
)

func TestInvalidUserWorkbookPreviewUsesEmptyRowsArray(t *testing.T) {
	preview, err := NewService(nil).PreviewUserWorkbook(
		context.Background(),
		authz.Principal{Role: string(RoleAdmin)},
		UserWorkbookManaged,
		[]byte("not an xlsx workbook"),
	)
	if err != nil {
		t.Fatalf("preview invalid workbook: %v", err)
	}
	if preview.Rows == nil || len(preview.Rows) != 0 {
		t.Fatalf("invalid preview rows = %#v, want an empty array", preview.Rows)
	}
	if len(preview.Errors) != 1 || preview.Errors[0].Field != "Workbook" {
		t.Fatalf("invalid preview errors = %#v", preview.Errors)
	}
}

func TestSyntheticUserWorkbookRoundTripKeepsPasswordPrivate(t *testing.T) {
	const secretPassword = "Synthetic-password-2026"
	template, err := userWorkbookTemplate(UserWorkbookManaged)
	if err != nil {
		t.Fatalf("create synthetic template: %v", err)
	}
	assertNoWorkbookAutoFilters(t, template)
	guide := zipEntry(t, template, "xl/worksheets/sheet1.xml")
	if !bytes.Contains(guide, []byte(`ref="A1:B1"`)) || !bytes.Contains(guide, []byte(`ref="A2:B2"`)) {
		t.Fatal("guide title and description should span the two guide columns")
	}
	input := openSyntheticWorkbook(t, template)
	if got := strings.Join(input.GetSheetList(), "|"); got != "Panduan|Pengguna|Referensi Kelas" {
		t.Fatalf("import template should retain its guide and data sheets, got %q", got)
	}
	assertUserTableLayout(t, input, "Pengguna", "G")
	for cell, value := range map[string]any{
		"A4": "Guru Uji Sintetis", "D4": "Synthetic.001", "E4": "teacher", "G4": secretPassword,
	} {
		if err := input.SetCellValue("Pengguna", cell, value); err != nil {
			t.Fatalf("write synthetic import row: %v", err)
		}
	}
	inputBuffer, err := input.WriteToBuffer()
	if err != nil {
		t.Fatalf("serialize synthetic import: %v", err)
	}
	if err := input.Close(); err != nil {
		t.Fatalf("close synthetic import: %v", err)
	}
	parsed, err := parseUserWorkbook(inputBuffer.Bytes())
	if err != nil {
		t.Fatalf("parse synthetic import: %v", err)
	}
	if len(parsed) != 1 || parsed[0].identifier != "synthetic.001" || parsed[0].fullName != "Guru Uji Sintetis" || parsed[0].temporaryPass != secretPassword {
		t.Fatalf("synthetic import did not round-trip: %#v", parsed)
	}
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	preview := validateUserImportRows(admin, UserWorkbookManaged, parsed, map[string]struct{}{})
	if !preview.Valid || preview.ValidRows != 1 || preview.Rows[0].Role != string(RoleTeacher) {
		t.Fatalf("expected a valid sanitized preview, got %#v", preview)
	}
	previewJSON, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(previewJSON, []byte(secretPassword)) {
		t.Fatal("preview exposed the synthetic temporary password")
	}

	createdAt := time.Date(2026, 12, 7, 18, 30, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 12, 8, 1, 15, 0, 0, time.UTC)
	export, err := userExportWorkbook([]UserWorkbookExportRow{{
		ID: "synthetic-user", Identifier: "synthetic.001", FullName: "Guru Uji Sintetis",
		Role: RoleTeacher, Status: StatusActive,
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}, {
		ID: "synthetic-student", Identifier: "cn260002", NIS: stringPointer("CN260002"), NISN: stringPointer("0260000002"), FullName: "Siswa Uji Sintetis",
		Role: RoleStudent, Status: StatusActive, ClassGroupName: "XI PPLG 2", AcademicYearName: "2026/2027",
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}, {
		ID: "synthetic-unassigned", Identifier: "cn260003", NIS: stringPointer("CN260003"), NISN: stringPointer("0260000003"), FullName: "Siswa Belum Ditempatkan",
		Role: RoleStudent, Status: StatusActive,
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}})
	if err != nil {
		t.Fatalf("export synthetic account: %v", err)
	}
	assertNoWorkbookAutoFilters(t, export)
	if bytes.Contains(export, []byte(secretPassword)) || bytes.Contains(export, []byte("synthetic-hash-do-not-export")) {
		t.Fatal("export exposed a password or password hash")
	}
	output, err := excelize.OpenReader(bytes.NewReader(export))
	if err != nil {
		t.Fatalf("open synthetic export: %v", err)
	}
	defer output.Close()
	if got := strings.Join(output.GetSheetList(), "|"); got != "Pengguna" {
		t.Fatalf("user report export should contain only its data sheet, got %q", got)
	}
	assertUserTableLayout(t, output, "Pengguna", "I")
	exportRows, err := output.GetRows("Pengguna")
	if err != nil {
		t.Fatalf("read synthetic export: %v", err)
	}
	if len(exportRows) < 4 || strings.Join(exportRows[2], "|") != strings.Join(userExportHeaders, "|") {
		t.Fatalf("unexpected export header contract: %#v", exportRows)
	}
	if got := exportRows[3]; len(got) != len(userExportHeaders) || got[3] != "synthetic.001" || got[7] != "2026-12-08 01:30" || got[8] != "2026-12-08 08:15" {
		t.Fatalf("export dates should be formatted in WIB: %#v", got)
	}
	if got := exportRows[4]; len(got) != len(userExportHeaders) || got[1] != "CN260002" || got[2] != "0260000002" || got[3] != "" || got[5] != "XI PPLG 2" {
		t.Fatalf("student export should use the direct administrative class label: %#v", got)
	}
	if got := exportRows[5]; len(got) != len(userExportHeaders) || got[3] != "" || got[5] != "" {
		t.Fatalf("unassigned students should have a blank class cell: %#v", got)
	}
	if _, err := parseUserWorkbook(export); err == nil {
		t.Fatal("user report export should remain distinct from the import template")
	}
	styles := zipEntry(t, export, "xl/styles.xml")
	if !bytes.Contains(styles, []byte("Calibri")) || !bytes.Contains(styles, []byte(`val="11"`)) {
		t.Fatal("shared XLSX styles should use Calibri with 11 pt body text")
	}
}

func TestValidUserExportRoleRespectsActorManagedScope(t *testing.T) {
	for _, test := range []struct {
		name      string
		actorRole string
		scope     UserWorkbookScope
		role      string
		want      bool
	}{
		{name: "admin can export curriculum role it manages", actorRole: string(RoleAdmin), scope: UserWorkbookManaged, role: string(RoleCurriculum), want: true},
		{name: "admin managed export excludes principal", actorRole: string(RoleAdmin), scope: UserWorkbookManaged, role: string(RolePrincipal), want: false},
		{name: "superadmin managed scope stays teacher student", actorRole: string(RoleSuperadmin), scope: UserWorkbookManaged, role: string(RoleAdmin), want: false},
		{name: "superadmin all scope allows principal", actorRole: string(RoleSuperadmin), scope: UserWorkbookAll, role: string(RolePrincipal), want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := validUserExportRole(test.actorRole, test.scope, test.role); got != test.want {
				t.Fatalf("validUserExportRole(%q, %q, %q) = %v, want %v", test.actorRole, test.scope, test.role, got, test.want)
			}
		})
	}
}

func assertUserTableLayout(t *testing.T, file *excelize.File, sheet, lastColumn string) {
	t.Helper()
	merges, err := file.GetMergeCells(sheet, true)
	if err != nil {
		t.Fatalf("read %s title merges: %v", sheet, err)
	}
	got := make(map[string]bool, len(merges))
	for _, merge := range merges {
		got[merge[0]] = true
	}
	for _, ref := range []string{"A1:" + lastColumn + "1", "A2:" + lastColumn + "2"} {
		if !got[ref] {
			t.Errorf("%s title/note should span the actual table width (%s), merges=%v", sheet, ref, got)
		}
	}
	for _, cell := range []string{"A3", "A4"} {
		styleID, err := file.GetCellStyle(sheet, cell)
		if err != nil {
			t.Fatalf("read %s!%s style: %v", sheet, cell, err)
		}
		style, err := file.GetStyle(styleID)
		if err != nil || style.Alignment == nil || style.Alignment.Horizontal != "center" || style.Alignment.Vertical != "center" || !style.Alignment.WrapText {
			t.Errorf("%s!%s should be centered in both directions and wrap text: style=%#v err=%v", sheet, cell, style, err)
		}
	}
}

func TestUserWorkbookTemplateRoleDropdownMatchesScope(t *testing.T) {
	for _, test := range []struct {
		name      string
		actorRole Role
		scope     UserWorkbookScope
		roles     []string
		forbidden []string
	}{
		{name: "admin managed roles", actorRole: RoleAdmin, scope: UserWorkbookManaged, roles: []string{"Guru Kurikulum", "Admin", "Guru", "Siswa"}, forbidden: []string{"Kepala Sekolah", "Superadmin"}},
		{name: "superadmin managed roles", actorRole: RoleSuperadmin, scope: UserWorkbookManaged, roles: []string{"Guru", "Siswa"}, forbidden: []string{"Kepala Sekolah", "Guru Kurikulum", "Admin", "Superadmin"}},
		{name: "superadmin all roles", actorRole: RoleSuperadmin, scope: UserWorkbookAll, roles: []string{"Kepala Sekolah", "Guru Kurikulum", "Admin", "Guru", "Siswa"}, forbidden: []string{"Superadmin"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := NewService(nil).UserWorkbookTemplate(authz.Principal{Role: string(test.actorRole)}, test.scope)
			if err != nil {
				t.Fatalf("create %s template: %v", test.scope, err)
			}
			assertNoWorkbookAutoFilters(t, data)
			file := openSyntheticWorkbook(t, data)
			validations, err := file.GetDataValidations("Pengguna")
			if err != nil {
				t.Fatalf("read %s role validation: %v", test.scope, err)
			}
			if len(validations) != 2 {
				t.Fatalf("unexpected %s role validation: %#v", test.scope, validations)
			}
			var roleValidation, classValidation *excelize.DataValidation
			for index := range validations {
				switch validations[index].Sqref {
				case "E4:E203":
					roleValidation = validations[index]
				case "F4:F203":
					classValidation = validations[index]
				}
			}
			if roleValidation == nil || roleValidation.Type != "list" || classValidation == nil || classValidation.Type != "list" || classValidation.Formula1 != "=ClassOptions" {
				t.Fatalf("unexpected %s role/class validations: %#v", test.scope, validations)
			}
			formula := strings.ToLower(roleValidation.Formula1)
			for _, role := range test.roles {
				if !strings.Contains(formula, strings.ToLower(role)) {
					t.Errorf("%s dropdown is missing role %q: %q", test.scope, role, validations[0].Formula1)
				}
			}
			for _, role := range test.forbidden {
				if strings.Contains(formula, strings.ToLower(role)) {
					t.Errorf("%s dropdown must not contain role %q: %q", test.scope, role, validations[0].Formula1)
				}
			}
			guide, err := file.GetCellValue("Panduan", "B11")
			if err != nil {
				t.Fatalf("read %s role guidance: %v", test.scope, err)
			}
			for _, role := range test.roles {
				if !strings.Contains(strings.ToLower(guide), strings.ToLower(role)) {
					t.Errorf("%s guide is missing role %q: %q", test.scope, role, guide)
				}
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestUserWorkbookClassDropdownUsesSelectedYearOptions(t *testing.T) {
	data, err := userWorkbookTemplateForActorWithClasses(UserWorkbookManaged, string(RoleAdmin), "2026/2027", []UserWorkbookClassGroupOption{{
		ID: "synthetic-class-x-dkv-1", Name: "X DKV 1",
	}})
	if err != nil {
		t.Fatalf("create class-scoped workbook: %v", err)
	}
	file := openSyntheticWorkbook(t, data)
	defer file.Close()

	if got, err := file.GetCellValue("Panduan", "B2"); err != nil || !strings.Contains(got, "2026/2027") {
		t.Fatalf("guide should state the selected year, got %q err=%v", got, err)
	}
	if got, err := file.GetCellValue("Referensi Kelas", "A2"); err != nil || got != "X DKV 1" {
		t.Fatalf("class reference should contain the canonical label, got %q err=%v", got, err)
	}
	validations, err := file.GetDataValidations("Pengguna")
	if err != nil {
		t.Fatalf("read workbook validations: %v", err)
	}
	for _, validation := range validations {
		if validation.Sqref == "F4:F203" && validation.Formula1 == "=ClassOptions" {
			return
		}
	}
	t.Fatalf("Kelas column should use the year-scoped class dropdown: %#v", validations)
}

func TestWorkbookClassAssignmentsResolveOnlySelectedYearOptions(t *testing.T) {
	tests := []struct {
		name            string
		row             userImportRow
		classes         []UserWorkbookClassGroupOption
		hasAcademicYear bool
		wantID          string
		wantError       string
	}{
		{
			name:            "selected year label maps to stable class ID",
			row:             userImportRow{row: 4, className: "X DKV 1", roleValue: "student"},
			classes:         []UserWorkbookClassGroupOption{{ID: "synthetic-selected-year-class", Name: "X DKV 1"}},
			hasAcademicYear: true, wantID: "synthetic-selected-year-class",
		},
		{
			name:            "unknown class rejected per row",
			row:             userImportRow{row: 5, className: "X DKV 9", roleValue: "student"},
			hasAcademicYear: true, wantError: "tidak dikenal",
		},
		{
			name:            "ambiguous class rejected per row",
			row:             userImportRow{row: 6, className: "X DKV 1", roleValue: "student"},
			classes:         []UserWorkbookClassGroupOption{{ID: "synthetic-class-a", Name: "X DKV 1"}, {ID: "synthetic-class-b", Name: "X DKV 1"}},
			hasAcademicYear: true, wantError: "ambigu",
		},
		{
			name:      "class without selected year rejected per row",
			row:       userImportRow{row: 7, className: "X DKV 1", roleValue: "student"},
			classes:   []UserWorkbookClassGroupOption{{ID: "synthetic-class", Name: "X DKV 1"}},
			wantError: "tahun ajaran",
		},
		{
			name:            "nonstudent cannot be assigned a class",
			row:             userImportRow{row: 8, className: "X DKV 1", roleValue: "teacher"},
			classes:         []UserWorkbookClassGroupOption{{ID: "synthetic-class", Name: "X DKV 1"}},
			hasAcademicYear: true, wantError: "hanya boleh diisi",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rows := []userImportRow{test.row}
			rowErrors := validateWorkbookClassAssignments(rows, test.classes, test.hasAcademicYear)
			if rows[0].classGroupID != test.wantID {
				t.Fatalf("resolved class ID = %q, want %q", rows[0].classGroupID, test.wantID)
			}
			if test.wantError == "" {
				if len(rowErrors[0]) != 0 {
					t.Fatalf("unexpected class errors: %#v", rowErrors[0])
				}
				return
			}
			if len(rowErrors[0]) != 1 || !strings.Contains(strings.ToLower(rowErrors[0][0].Message), test.wantError) || rowErrors[0][0].Row != test.row.row || rowErrors[0][0].Field != "Kelas" {
				t.Fatalf("expected row-level Kelas error containing %q, got %#v", test.wantError, rowErrors[0])
			}
		})
	}
}

func TestUserWorkbookReportsTypedDuplicateAndForbiddenRoleRows(t *testing.T) {
	template, err := userWorkbookTemplate(UserWorkbookManaged)
	if err != nil {
		t.Fatal(err)
	}
	file := openSyntheticWorkbook(t, template)
	for cell, value := range map[string]any{
		"A4": "Guru Pertama Sintetis", "D4": "synthetic.duplicate", "E4": "teacher", "G4": "Synthetic-password-2026",
		"A5": "Akun Istimewa Sintetis", "D5": 20261234, "E5": "principal", "G5": "Synthetic-password-2026",
		"A6": "Guru Duplikat Sintetis", "D6": "SYNTHETIC.DUPLICATE", "E6": "teacher", "G6": "Synthetic-password-2026",
	} {
		if err := file.SetCellValue("Pengguna", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	rows, err := parseUserWorkbook(buffer.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !rowHasWorkbookFieldError(rows[1], "Username") {
		t.Fatal("numeric username cell should be rejected so leading zeroes remain safe")
	}
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	preview := validateUserImportRows(admin, UserWorkbookManaged, rows, map[string]struct{}{})
	if preview.Valid || preview.ValidRows != 0 {
		t.Fatalf("invalid workbook should not be importable: %#v", preview)
	}
	duplicateFound, forbiddenRoleFound := false, false
	for _, rowErr := range preview.Errors {
		if rowErr.Field == "Username" && strings.Contains(rowErr.Message, "duplikat") {
			duplicateFound = true
		}
		if rowErr.Row == 5 && rowErr.Field == "Peran" {
			forbiddenRoleFound = true
		}
	}
	if !duplicateFound || !forbiddenRoleFound {
		t.Fatalf("expected row-level duplicate and role errors, got %#v", preview.Errors)
	}
}

func TestStudentWorkbookKeepsLeadingZeroesAndRejectsLegacyIdentifierAsNIS(t *testing.T) {
	template, err := userWorkbookTemplate(UserWorkbookManaged)
	if err != nil {
		t.Fatal(err)
	}
	file := openSyntheticWorkbook(t, template)
	for cell, value := range map[string]any{
		"A4": "Siswa Uji Sintetis", "B4": "0001234567", "C4": "0123456789",
		"E4": "student", "F4": "X DKV 1", "G4": "Synthetic-password-2026",
	} {
		if err := file.SetCellValue("Pengguna", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	buffer, err := file.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	rows, err := parseUserWorkbook(buffer.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	classErrors := validateWorkbookClassAssignments(rows, []UserWorkbookClassGroupOption{{ID: "synthetic-x-dkv-1", Name: "X DKV 1"}}, true)
	if len(classErrors[0]) != 0 || rows[0].classGroupID != "synthetic-x-dkv-1" {
		t.Fatalf("student workbook class label should resolve to its stable class ID: rows=%#v errors=%#v", rows, classErrors)
	}
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	preview := validateUserImportRows(admin, UserWorkbookManaged, rows, map[string]struct{}{})
	if !preview.Valid || rows[0].nis != "0001234567" || rows[0].nisn != "0123456789" || preview.Rows[0].Identifier != "" {
		t.Fatalf("student workbook should preserve text identities and hide username: rows=%#v preview=%#v", rows, preview)
	}
	if preview.Rows[0].NIS != "0001234567" || preview.Rows[0].NISN != "0123456789" || preview.Rows[0].ClassName != "X DKV 1" {
		t.Fatalf("student preview lost leading zeroes: %#v", preview.Rows[0])
	}

	legacy := excelize.NewFile()
	if err := legacy.SetSheetName("Sheet1", "Pengguna"); err != nil {
		t.Fatal(err)
	}
	for column, value := range legacyUserImportHeaders {
		cell, _ := excelize.CoordinatesToCellName(column+1, 3)
		if err := legacy.SetCellValue("Pengguna", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	for cell, value := range map[string]any{
		"A4": "Siswa Lama Sintetis", "B4": "legacy.student", "C4": "student", "D4": "Synthetic-password-2026",
	} {
		if err := legacy.SetCellValue("Pengguna", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	legacyBuffer, err := legacy.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	_ = legacy.Close()
	legacyRows, err := parseUserWorkbook(legacyBuffer.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	legacyPreview := validateUserImportRows(admin, UserWorkbookManaged, legacyRows, map[string]struct{}{})
	if legacyPreview.Valid || legacyRows[0].nis != "" || legacyRows[0].identifier != "legacy.student" || legacyPreview.Rows[0].Identifier != "" {
		t.Fatalf("legacy username must not be converted to NIS: rows=%#v preview=%#v", legacyRows, legacyPreview)
	}
	foundExplicitMessage := false
	for _, rowErr := range legacyPreview.Errors {
		if rowErr.Field == "NIS" && strings.Contains(rowErr.Message, "tidak ditafsirkan sebagai NIS") {
			foundExplicitMessage = true
		}
	}
	if !foundExplicitMessage {
		t.Fatalf("legacy student should get an explicit template update error: %#v", legacyPreview.Errors)
	}
}

func TestStudentIdentityLengthAndSeparateDuplicateValidation(t *testing.T) {
	if got := studentIdentityErrors("12345678901", "12345678901", true); len(got) != 2 {
		t.Fatalf("both identities over ten characters should fail: %#v", got)
	}
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	rows := []userImportRow{
		{row: 4, fullName: "Siswa Satu", nis: "NIS-0001", nisn: "0000000001", roleValue: "student", temporaryPass: "Synthetic-password-2026"},
		{row: 5, fullName: "Siswa Dua", nis: "nis-0001", nisn: "0000000002", roleValue: "student", temporaryPass: "Synthetic-password-2026"},
	}
	preview := validateUserImportRows(admin, UserWorkbookManaged, rows, map[string]struct{}{})
	if preview.Valid || !hasWorkbookError(preview.Errors, "NIS", "duplikat") || hasWorkbookError(preview.Errors, "NISN", "duplikat") {
		t.Fatalf("NIS uniqueness should be independent from NISN uniqueness: %#v", preview.Errors)
	}
	rows[1].nis, rows[1].nisn = "NIS-0002", "0000000001"
	preview = validateUserImportRows(admin, UserWorkbookManaged, rows, map[string]struct{}{})
	if preview.Valid || !hasWorkbookError(preview.Errors, "NISN", "duplikat") || hasWorkbookError(preview.Errors, "NIS", "duplikat") {
		t.Fatalf("NISN uniqueness should be independent from NIS uniqueness: %#v", preview.Errors)
	}
}

func TestStudentIdentityResponsesAreScoped(t *testing.T) {
	user := User{ID: "synthetic-student", Identifier: "legacy.student", FullName: "Siswa Sintetis", Role: RoleStudent, NIS: stringPointer("001234"), NISN: stringPointer("0123456789")}
	shared, err := json.Marshal(ToResponse(user))
	if err != nil {
		t.Fatal(err)
	}
	if ToResponse(user).Identifier != "" || bytes.Contains(shared, []byte("001234")) || bytes.Contains(shared, []byte("0123456789")) {
		t.Fatalf("shared roster response exposed private student identifiers: %s", shared)
	}
	legacy := ToResponse(User{ID: "synthetic-legacy", Identifier: "legacy.student", Role: RoleStudent})
	if legacy.Identifier != "legacy.student" {
		t.Fatal("legacy student identifier should remain available until NIS is verified")
	}
	self, err := json.Marshal(ToSelfResponse(user))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(self, []byte("001234")) || !bytes.Contains(self, []byte("0123456789")) {
		t.Fatalf("student self response should include its own identities: %s", self)
	}
}

func hasWorkbookError(errors []UserImportRowError, field, fragment string) bool {
	for _, rowErr := range errors {
		if rowErr.Field == field && strings.Contains(strings.ToLower(rowErr.Message), strings.ToLower(fragment)) {
			return true
		}
	}
	return false
}

func stringPointer(value string) *string { return &value }

func TestUserWorkbookScopeDoesNotExpandRoleAssignment(t *testing.T) {
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	superadmin := authz.Principal{UserID: "synthetic-superadmin", Role: string(RoleSuperadmin)}
	for _, role := range []Role{RoleTeacher, RoleStudent, RoleAdmin, RoleCurriculum} {
		if !workbookRoleAllowed(admin, UserWorkbookManaged, role) {
			t.Errorf("admin managed scope should allow %s accounts", role)
		}
	}
	if workbookRoleAllowed(admin, UserWorkbookManaged, RolePrincipal) || workbookRoleAllowed(admin, UserWorkbookAll, RoleTeacher) {
		t.Fatal("admin import scope must not include principal or all-scope roles")
	}
	if workbookRoleAllowed(superadmin, UserWorkbookManaged, RoleAdmin) {
		t.Fatal("superadmin managed scope should remain limited to teacher and student accounts")
	}
	if !workbookRoleAllowed(superadmin, UserWorkbookAll, RolePrincipal) || workbookRoleAllowed(superadmin, UserWorkbookAll, RoleSuperadmin) {
		t.Fatal("superadmin workbook should follow existing create-role boundaries")
	}
}

func TestAdminManagedWorkbookAcceptsAdminAndCurriculumRoles(t *testing.T) {
	admin := authz.Principal{UserID: "synthetic-admin", Role: string(RoleAdmin)}
	rows := []userImportRow{
		{row: 4, fullName: "Admin Sintetis", identifier: "synthetic.admin", roleValue: "admin", temporaryPass: "Synthetic-password-2026"},
		{row: 5, fullName: "Kurikulum Sintetis", identifier: "synthetic.curriculum", roleValue: "guru kurikulum", temporaryPass: "Synthetic-password-2026"},
	}

	preview := validateUserImportRows(admin, UserWorkbookManaged, rows, map[string]struct{}{})
	if !preview.Valid || preview.ValidRows != 2 {
		t.Fatalf("admin and curriculum should be valid in an admin-managed import: %#v", preview)
	}
}

func openSyntheticWorkbook(t *testing.T, data []byte) *excelize.File {
	t.Helper()
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open synthetic workbook: %v", err)
	}
	return file
}

func zipEntry(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open XLSX archive: %v", err)
	}
	for _, file := range archive.File {
		if file.Name != name {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("read XLSX entry %s: %v", name, err)
		}
		contents, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read XLSX entry %s: %v %v", name, readErr, closeErr)
		}
		return contents
	}
	t.Fatalf("XLSX entry %s was not found", name)
	return nil
}

func assertNoWorkbookAutoFilters(t *testing.T, data []byte) {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open synthetic XLSX archive: %v", err)
	}
	for _, entry := range archive.File {
		if !strings.HasPrefix(entry.Name, "xl/") {
			continue
		}
		reader, err := entry.Open()
		if err != nil {
			t.Fatalf("read XLSX entry %s: %v", entry.Name, err)
		}
		contents, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read XLSX entry %s: %v %v", entry.Name, readErr, closeErr)
		}
		if strings.Contains(string(contents), "<autoFilter") || strings.Contains(entry.Name, "xl/tables/") {
			t.Fatalf("unexpected filter/table metadata in %s", entry.Name)
		}
	}
}
