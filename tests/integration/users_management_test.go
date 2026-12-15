package integration_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"golang.org/x/crypto/bcrypt"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/database"
	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/pagination"
)

func TestUserManagementMutations(t *testing.T) {
	dsn, ok := os.LookupEnv("LMS_INTEGRATION_TEST_DSN")
	if !ok {
		t.Skip("requires an isolated local database")
	}
	parsed, err := mysqldriver.ParseDSN(dsn)
	if err != nil || parsed.Net != "tcp" || !strings.HasPrefix(parsed.Addr, "127.0.0.1:") || !strings.HasSuffix(parsed.DBName, "_test") {
		t.Fatal("requires a disposable loopback database ending in _test")
	}
	db, err := gorm.Open(gormmysql.Open(dsn), &gorm.Config{
		TranslateError: true,
		Logger:         logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal("cannot open isolated database")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal("cannot access isolated database pool")
	}
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := database.RunMigrations(ctx, db, "../../migrations"); err != nil {
		t.Fatalf("apply test schema: %v", err)
	}
	fixture := db.Begin()
	if fixture.Error != nil {
		t.Fatal("cannot start isolated fixture transaction")
	}
	defer fixture.Rollback()

	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("Synthetic-password-2026"), bcrypt.MinCost)
	if err != nil {
		t.Fatal("cannot prepare synthetic credential")
	}
	admin := users.User{ID: uuid.NewString(), Identifier: "synthetic.admin." + suffix, FullName: "Synthetic Admin", Role: users.RoleAdmin, Status: users.StatusActive, PasswordHash: string(passwordHash)}
	editableTeacher := users.User{ID: uuid.NewString(), Identifier: "synthetic.teacher." + suffix, FullName: "Synthetic Teacher", Role: users.RoleTeacher, Status: users.StatusActive, PasswordHash: string(passwordHash)}
	linkedTeacher := users.User{ID: uuid.NewString(), Identifier: "synthetic.linked.teacher." + suffix, FullName: "Synthetic Linked Teacher", Role: users.RoleTeacher, Status: users.StatusActive, PasswordHash: string(passwordHash)}
	linkedStudent := users.User{ID: uuid.NewString(), Identifier: "synthetic.linked.student." + suffix, FullName: "Synthetic Linked Student", Role: users.RoleStudent, Status: users.StatusActive, PasswordHash: string(passwordHash)}
	deletableStudent := users.User{ID: uuid.NewString(), Identifier: "synthetic.deletable.student." + suffix, FullName: "Synthetic Deletable Student", Role: users.RoleStudent, Status: users.StatusActive, PasswordHash: string(passwordHash)}
	duplicate := users.User{ID: uuid.NewString(), Identifier: "synthetic.duplicate." + suffix, FullName: "Synthetic Duplicate", Role: users.RoleStudent, Status: users.StatusActive, PasswordHash: string(passwordHash)}
	for _, account := range []*users.User{&admin, &editableTeacher, &linkedTeacher, &deletableStudent, &duplicate} {
		if err := fixture.Create(account).Error; err != nil {
			t.Fatalf("create synthetic account: %v", err)
		}
	}

	now := time.Now().UTC()
	year := academics.AcademicYear{ID: uuid.NewString(), Name: "Synthetic year " + suffix, Status: "active", StartsOn: now.AddDate(0, -1, 0), EndsOn: now.AddDate(0, 1, 0)}
	class := academics.ClassGroup{ID: uuid.NewString(), AcademicYearID: year.ID, Name: "Synthetic class " + suffix, GradeLevel: 12}
	subject := academics.Subject{ID: uuid.NewString(), Code: "S" + suffix, Name: "Synthetic subject " + suffix}
	course := academics.Course{ID: uuid.NewString(), AcademicYearID: year.ID, ClassGroupID: class.ID, SubjectID: subject.ID, Name: "Synthetic course " + suffix, Status: "active"}
	for _, model := range []any{&year, &class, &subject, &course} {
		if err := fixture.Create(model).Error; err != nil {
			t.Fatalf("create synthetic academic fixture: %v", err)
		}
	}
	linkedStudentClassID := class.ID
	linkedStudent.ClassGroupID = &linkedStudentClassID
	if err := fixture.Create(&linkedStudent).Error; err != nil {
		t.Fatalf("create synthetic placed student: %v", err)
	}
	if err := fixture.Create(&academics.CourseTeacher{CourseID: course.ID, TeacherID: linkedTeacher.ID, AssignedAt: now}).Error; err != nil {
		t.Fatalf("create synthetic teacher assignment: %v", err)
	}
	if err := fixture.Create(&academics.CourseStudent{CourseID: course.ID, StudentID: linkedStudent.ID, EnrolledAt: now}).Error; err != nil {
		t.Fatalf("create synthetic student enrollment: %v", err)
	}
	createSession := func(userID, seed string) string {
		t.Helper()
		id := uuid.NewString()
		tokenHash := strings.Repeat(seed, 5) + seed[:4]
		if err := fixture.Table("auth_sessions").Create(map[string]any{
			"id": id, "user_id": userID, "refresh_token_hash": tokenHash,
			"expires_at": now.Add(time.Hour), "last_used_at": now,
		}).Error; err != nil {
			t.Fatalf("create synthetic session: %v", err)
		}
		return id
	}

	editableSessionID := createSession(editableTeacher.ID, suffix)
	deleteSessionID := createSession(deletableStudent.ID, "abcdef123456")
	service := users.NewService(users.NewRepository(fixture))
	actor := authz.Principal{UserID: admin.ID, Role: string(admin.Role)}
	classFilteredStudents, classFilteredTotal, err := service.List(ctx, actor, pagination.Request{Page: 1, PerPage: 20}, "", string(users.RoleStudent), "", class.ID, true)
	if err != nil || classFilteredTotal != 1 || len(classFilteredStudents) != 1 {
		t.Fatalf("expected only the synthetic student enrolled in the selected class, got total=%d rows=%d err=%v", classFilteredTotal, len(classFilteredStudents), err)
	}
	if classFilteredStudents[0].ID != linkedStudent.ID || len(classFilteredStudents[0].ClassGroups) != 1 || classFilteredStudents[0].ClassGroups[0].ID != class.ID || classFilteredStudents[0].ClassGroups[0].Name != class.Name || classFilteredStudents[0].ClassGroups[0].AcademicYearName != year.Name {
		t.Fatalf("student class metadata did not match synthetic course enrollment: %+v", classFilteredStudents[0].ClassGroups)
	}

	studentIdentitySeed, err := strconv.ParseUint(suffix[:8], 16, 32)
	if err != nil {
		t.Fatalf("prepare synthetic student identity: %v", err)
	}
	studentNIS := fmt.Sprintf("%09d", studentIdentitySeed%1_000_000_000)
	studentNISN := fmt.Sprintf("%010d", studentIdentitySeed+1)
	updated, err := service.Update(ctx, actor, editableTeacher.ID, users.UpdateRequest{
		FullName:    "Synthetic Teacher Updated",
		Role:        users.RoleStudent,
		NIS:         &studentNIS,
		NISN:        &studentNISN,
		NewPassword: "Synthetic-new-password-2026",
	})
	if err != nil {
		t.Fatalf("update synthetic unlinked account: %v", err)
	}
	if updated.Role != users.RoleStudent || !updated.MustChangePassword {
		t.Fatalf("expected role and forced-password update, got role=%s must_change_password=%v", updated.Role, updated.MustChangePassword)
	}
	stored, err := users.NewRepository(fixture).FindByID(ctx, editableTeacher.ID)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(stored.PasswordHash), []byte("Synthetic-new-password-2026")) != nil {
		t.Fatal("new password was not stored as a valid hash")
	}
	var activeSessions int64
	if err := fixture.Table("auth_sessions").Where("id = ? AND revoked_at IS NULL", editableSessionID).Count(&activeSessions).Error; err != nil || activeSessions != 0 {
		t.Fatalf("role/password update did not revoke the synthetic session: count=%d err=%v", activeSessions, err)
	}

	_, err = service.Update(ctx, actor, linkedTeacher.ID, users.UpdateRequest{Role: users.RoleStudent})
	app, ok := apperror.As(err)
	if !ok || app.Code != "ACADEMIC_ROLE_LOCKED" || len(app.Fields["role"]) == 0 {
		t.Fatalf("expected field-level academic role lock, got %v", err)
	}
	unchanged, err := users.NewRepository(fixture).FindByID(ctx, linkedTeacher.ID)
	if err != nil || unchanged.Role != users.RoleTeacher {
		t.Fatal("linked account role changed despite the academic relation")
	}

	_, err = service.Update(ctx, actor, editableTeacher.ID, users.UpdateRequest{Identifier: duplicate.Identifier})
	app, ok = apperror.As(err)
	if !ok || app.Code != "IDENTIFIER_EXISTS" || len(app.Fields["identifier"]) == 0 {
		t.Fatalf("expected unique-username field error, got %v", err)
	}

	err = service.Delete(ctx, actor, linkedStudent.ID)
	app, ok = apperror.As(err)
	if !ok || app.Code != "USER_HAS_LINKED_RECORDS" {
		t.Fatalf("expected linked-account deletion refusal, got %v", err)
	}
	var enrollmentCount int64
	if err := fixture.Model(&academics.CourseStudent{}).Where("student_id = ?", linkedStudent.ID).Count(&enrollmentCount).Error; err != nil || enrollmentCount != 1 {
		t.Fatalf("blocked delete damaged academic history: enrollment count=%d err=%v", enrollmentCount, err)
	}

	if err := service.Delete(ctx, actor, deletableStudent.ID); err != nil {
		t.Fatalf("delete synthetic account without links: %v", err)
	}
	if _, err := users.NewRepository(fixture).FindByID(ctx, deletableStudent.ID); !errors.Is(err, users.ErrNotFound) {
		t.Fatalf("deleted synthetic user still exists: %v", err)
	}
	var deletedSessionCount int64
	if err := fixture.Table("auth_sessions").Where("id = ?", deleteSessionID).Count(&deletedSessionCount).Error; err != nil || deletedSessionCount != 0 {
		t.Fatalf("delete left a synthetic session behind: count=%d err=%v", deletedSessionCount, err)
	}
	var deleteAuditCount int64
	if err := fixture.Table("audit_logs").Where("entity_type = ? AND entity_id = ? AND action = ?", "user", deletableStudent.ID, "user.deleted").Count(&deleteAuditCount).Error; err != nil || deleteAuditCount != 1 {
		t.Fatalf("delete audit was not preserved: count=%d err=%v", deleteAuditCount, err)
	}
	if err := fixture.Rollback().Error; err != nil {
		t.Fatalf("rollback synthetic fixtures: %v", err)
	}
}

// The template dropdown offers Indonesian role labels, so an import must store
// the canonical role each label stands for.
func TestUserWorkbookImportStoresCanonicalRoles(t *testing.T) {
	dsn, ok := os.LookupEnv("LMS_INTEGRATION_TEST_DSN")
	if !ok {
		t.Skip("requires an isolated local database")
	}
	parsed, err := mysqldriver.ParseDSN(dsn)
	if err != nil || parsed.Net != "tcp" || !strings.HasPrefix(parsed.Addr, "127.0.0.1:") || !strings.HasSuffix(parsed.DBName, "_test") {
		t.Fatal("requires a disposable loopback database ending in _test")
	}
	db, err := gorm.Open(gormmysql.Open(dsn), &gorm.Config{
		TranslateError: true,
		Logger:         logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal("cannot open isolated database")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal("cannot access isolated database pool")
	}
	defer pool.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := database.RunMigrations(ctx, db, "../../migrations"); err != nil {
		t.Fatalf("apply test schema: %v", err)
	}
	fixture := db.Begin()
	if fixture.Error != nil {
		t.Fatal("cannot start isolated fixture transaction")
	}
	defer fixture.Rollback()

	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	superadmin := users.User{ID: uuid.NewString(), Identifier: "synthetic.owner." + suffix, FullName: "Synthetic Owner", Role: users.RoleSuperadmin, Status: users.StatusActive, PasswordHash: "fixture-cannot-log-in"}
	if err := fixture.Create(&superadmin).Error; err != nil {
		t.Fatalf("create synthetic importer: %v", err)
	}
	service := users.NewService(users.NewRepository(fixture))
	actor := authz.Principal{UserID: superadmin.ID, Role: string(superadmin.Role)}

	imports := []struct {
		scope  users.UserWorkbookScope
		labels map[string]users.Role
	}{
		{users.UserWorkbookManaged, map[string]users.Role{"Guru": users.RoleTeacher, "Siswa": users.RoleStudent}},
		{users.UserWorkbookAll, map[string]users.Role{"Kepala Sekolah": users.RolePrincipal, "Guru Kurikulum": users.RoleCurriculum, "Admin": users.RoleAdmin}},
	}
	for _, test := range imports {
		template, err := service.UserWorkbookTemplate(actor, test.scope)
		if err != nil {
			t.Fatalf("%s: create template: %v", test.scope, err)
		}
		workbook, err := excelize.OpenReader(bytes.NewReader(template))
		if err != nil {
			t.Fatalf("%s: open template: %v", test.scope, err)
		}
		type expectedAccount struct {
			field string
			value string
			role  users.Role
		}
		expected := make([]expectedAccount, 0, len(test.labels))
		row := 4
		for label, role := range test.labels {
			values := []any{"Akun Impor Sintetis", "", "", "", label, "", "Synthetic-password-2026"}
			if role == users.RoleStudent {
				numericSuffix, err := strconv.ParseUint(suffix[:9], 16, 64)
				if err != nil {
					t.Fatalf("parse synthetic identity suffix: %v", err)
				}
				numericID := fmt.Sprintf("%09d", numericSuffix%1_000_000_000)
				nis := "N" + numericID
				values[1] = nis
				values[2] = "0" + numericID
				expected = append(expected, expectedAccount{field: "nis", value: nis, role: role})
			} else {
				identifier := fmt.Sprintf("synthetic.%s.%s", role, suffix)
				values[3] = identifier
				expected = append(expected, expectedAccount{field: "identifier", value: identifier, role: role})
			}
			if err := workbook.SetSheetRow("Pengguna", fmt.Sprintf("A%d", row), &values); err != nil {
				t.Fatalf("%s: write row: %v", test.scope, err)
			}
			row++
		}
		data, err := workbook.WriteToBuffer()
		if err != nil {
			t.Fatalf("%s: serialize workbook: %v", test.scope, err)
		}
		if err := workbook.Close(); err != nil {
			t.Fatalf("%s: close workbook: %v", test.scope, err)
		}

		summary, err := service.ImportUserWorkbook(ctx, actor, test.scope, data.Bytes())
		if err != nil {
			t.Fatalf("%s: import template labels: %v", test.scope, err)
		}
		if summary.Imported != len(expected) {
			t.Fatalf("%s: imported %d accounts, want %d", test.scope, summary.Imported, len(expected))
		}
		for _, want := range expected {
			var stored users.User
			if err := fixture.First(&stored, want.field+" = ?", want.value).Error; err != nil {
				t.Fatalf("%s: read imported %s account: %v", test.scope, want.role, err)
			}
			if stored.Role != want.role || !stored.MustChangePassword {
				t.Fatalf("%s: stored role=%q must_change_password=%v, want %q and true", test.scope, stored.Role, stored.MustChangePassword, want.role)
			}
		}
	}
}
