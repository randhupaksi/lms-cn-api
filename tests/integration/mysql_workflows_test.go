package integration_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"github.com/google/uuid"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/config"
	"lms-cn-api/internal/database"
	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/internal/modules/assignments"
	"lms-cn-api/internal/modules/attempts"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/modules/exams"
	"lms-cn-api/internal/modules/grading"
	"lms-cn-api/internal/modules/materials"
	"lms-cn-api/internal/modules/questions"
	"lms-cn-api/internal/modules/results"
	"lms-cn-api/internal/modules/schedules"
	"lms-cn-api/internal/modules/users"
	"lms-cn-api/internal/router"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/recordid"

	"golang.org/x/crypto/bcrypt"
)

func TestMySQLSchoolWorkflows(t *testing.T) {
	dsn, ok := os.LookupEnv("LMS_INTEGRATION_TEST_DSN")
	if !ok {
		t.Skip("requires an isolated local database")
	}
	parsed, err := driver.ParseDSN(dsn)
	if err != nil || parsed.Net != "tcp" || !strings.HasPrefix(parsed.Addr, "127.0.0.1:") || !strings.HasSuffix(parsed.DBName, "_test") {
		t.Fatal("requires a disposable loopback database ending in _test")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{TranslateError: true, Logger: logger.Default.LogMode(logger.Silent)})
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
	migrations := filepath.Join("..", "..", "migrations")
	var baselineYearID string
	var legacyFixture *legacyRecordFixture
	if !db.Migrator().HasTable("schema_migrations") {
		priorMigrations, err := copyPriorMigrations(t, migrations)
		if err != nil {
			t.Fatalf("prepare prior migration set: %v", err)
		}
		if err := database.RunMigrations(ctx, db, priorMigrations); err != nil {
			t.Fatalf("apply schema through migration 000008: %v", err)
		}
		baselineYearID = uuid.NewString()
		baselineYear := academics.AcademicYear{
			ID: baselineYearID, Name: "Prior schema fixture", Status: "active",
			StartsOn: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC),
			EndsOn:   time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC),
		}
		if err := db.WithContext(ctx).Create(&baselineYear).Error; err != nil {
			t.Fatalf("create record on prior schema: %v", err)
		}
		legacyFixture, err = insertLegacyRecordFixture(ctx, db, baselineYearID)
		if err != nil {
			t.Fatalf("create linked legacy record fixture: %v", err)
		}
	}
	migrated := make(chan error, 2)
	begin := make(chan struct{})
	for range 2 {
		go func() {
			<-begin
			migrated <- database.RunMigrations(ctx, db, migrations)
		}()
	}
	close(begin)
	for range 2 {
		if err := <-migrated; err != nil {
			t.Errorf("concurrent migration: %v", err)
		}
	}
	if t.Failed() {
		return
	}
	if baselineYearID != "" {
		if !db.Migrator().HasTable(&materials.Attachment{}) {
			t.Fatal("migration 000009 did not create the material attachment table")
		}
		compactYearID, err := recordid.FromUUID(baselineYearID)
		if err != nil {
			t.Fatal(err)
		}
		var preserved academics.AcademicYear
		if err := db.WithContext(ctx).First(&preserved, "id = ?", compactYearID).Error; err != nil {
			t.Fatalf("record ID cutover did not preserve academic data: %v", err)
		}
		if preserved.ID != compactYearID || len(preserved.ID) != recordid.EncodedLength {
			t.Fatalf("academic year ID was not compacted: %q", preserved.ID)
		}
		if err := assertLegacyFixtureCompacted(ctx, db, legacyFixture); err != nil {
			t.Fatalf("record ID cutover did not preserve linked legacy records: %v", err)
		}
	}
	if err := database.RunMigrations(ctx, db, migrations); err != nil {
		t.Fatalf("repeat migrations: %v", err)
	}
	t.Run("derived Course titles follow relations", func(t *testing.T) {
		verifyDerivedCourseTitlesFollowRelations(t, db, ctx)
	})

	now := time.Now().UTC().Truncate(time.Second)
	unique := uuid.NewString()[:12]
	const studentPassword = "Synthetic-workflow-only-2026"
	studentHash, err := bcrypt.GenerateFromPassword([]byte(studentPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal("cannot hash disposable student password")
	}
	teacher := users.User{ID: recordid.New(), Identifier: "teacher." + unique, FullName: "Synthetic Teacher", Role: users.RoleTeacher, Status: users.StatusActive, PasswordHash: string(studentHash)}
	curriculum := users.User{ID: recordid.New(), Identifier: "curriculum." + unique, FullName: "Synthetic Curriculum Coordinator", Role: users.RoleCurriculum, Status: users.StatusActive, PasswordHash: string(studentHash)}
	admin := users.User{ID: recordid.New(), Identifier: "admin." + unique, FullName: "Synthetic Admin", Role: users.RoleAdmin, Status: users.StatusActive, PasswordHash: string(studentHash)}
	principal := users.User{ID: recordid.New(), Identifier: "principal." + unique, FullName: "Synthetic Principal", Role: users.RolePrincipal, Status: users.StatusActive, PasswordHash: string(studentHash)}
	superadmin := users.User{ID: recordid.New(), Identifier: "superadmin." + unique, FullName: "Synthetic Superadmin", Role: users.RoleSuperadmin, Status: users.StatusActive, PasswordHash: string(studentHash)}
	// Keep the fixture year open beyond the schedule workflow's rolling future dates.
	year := academics.AcademicYear{ID: recordid.New(), Name: "Year " + unique, Status: "active", StartsOn: now.AddDate(0, -1, 0), EndsOn: now.AddDate(0, 2, 0)}
	class := academics.ClassGroup{ID: recordid.New(), AcademicYearID: year.ID, Name: "Synthetic Class", GradeLevel: 12}
	otherYear := academics.AcademicYear{ID: recordid.New(), Name: "Other Year " + unique, Status: "active", StartsOn: now.AddDate(-1, 0, 0), EndsOn: now.AddDate(0, -1, 0)}
	otherClass := academics.ClassGroup{ID: recordid.New(), AcademicYearID: otherYear.ID, Name: "Synthetic Other Class", GradeLevel: 11}
	studentClassID, otherClassID := class.ID, otherClass.ID
	student := users.User{ID: recordid.New(), Identifier: "student." + unique, FullName: "Synthetic Student", Role: users.RoleStudent, Status: users.StatusActive, PasswordHash: string(studentHash), ClassGroupID: &studentClassID}
	lateStudent := users.User{ID: recordid.New(), Identifier: "late." + unique, FullName: "Synthetic Late Student", Role: users.RoleStudent, Status: users.StatusActive, PasswordHash: string(studentHash), ClassGroupID: &studentClassID}
	movedStudent := users.User{ID: recordid.New(), Identifier: "moved." + unique, FullName: "Synthetic Moved Student", Role: users.RoleStudent, Status: users.StatusActive, PasswordHash: string(studentHash), ClassGroupID: &otherClassID}
	inactiveStudent := users.User{ID: recordid.New(), Identifier: "inactive." + unique, FullName: "Synthetic Inactive Student", Role: users.RoleStudent, Status: users.StatusInactive, PasswordHash: string(studentHash), ClassGroupID: &studentClassID}
	outsider := users.User{ID: recordid.New(), Identifier: "outsider." + unique, FullName: "Synthetic Unenrolled Student", Role: users.RoleStudent, Status: users.StatusActive, PasswordHash: "fixture-cannot-log-in"}
	subject := academics.Subject{ID: recordid.New(), Code: unique, Name: "Subject " + unique, IsActive: true}
	course := academics.Course{ID: recordid.New(), AcademicYearID: year.ID, ClassGroupID: class.ID, SubjectID: subject.ID, Name: "Synthetic Course", Status: "active"}
	otherCourse := academics.Course{ID: recordid.New(), AcademicYearID: otherYear.ID, ClassGroupID: otherClass.ID, SubjectID: subject.ID, Name: "Synthetic Other-Year Course", Status: "active"}
	create := func(model any) {
		t.Helper()
		if err := db.WithContext(ctx).Create(model).Error; err != nil {
			t.Fatalf("create synthetic %T: %v", model, err)
		}
	}
	for _, model := range []any{&year, &class, &otherYear, &otherClass, &teacher, &curriculum, &admin, &principal, &superadmin, &student, &lateStudent, &movedStudent, &inactiveStudent, &outsider, &subject, &course, &otherCourse} {
		create(model)
	}
	create(&academics.CourseTeacher{CourseID: course.ID, TeacherID: teacher.ID, AssignedAt: now})
	create(&academics.CourseTeacher{CourseID: course.ID, TeacherID: curriculum.ID, AssignedAt: now})
	create(&academics.CourseStudent{CourseID: course.ID, StudentID: student.ID, EnrolledAt: now})
	create(&academics.CourseStudent{CourseID: course.ID, StudentID: movedStudent.ID, EnrolledAt: now})
	create(&academics.CourseStudent{CourseID: course.ID, StudentID: inactiveStudent.ID, EnrolledAt: now})
	studentActor := authz.Principal{UserID: student.ID, Role: string(student.Role)}
	teacherActor := authz.Principal{UserID: teacher.ID, Role: string(teacher.Role)}
	curriculumActor := authz.Principal{UserID: curriculum.ID, Role: string(curriculum.Role)}
	outsiderActor := authz.Principal{UserID: outsider.ID, Role: string(outsider.Role)}
	unassignedTeacherActor := authz.Principal{UserID: recordid.New(), Role: string(users.RoleTeacher)}
	unassignedCurriculumActor := authz.Principal{UserID: recordid.New(), Role: string(users.RoleCurriculum)}
	adminActor := authz.Principal{UserID: admin.ID, Role: string(admin.Role)}
	principalActor := authz.Principal{UserID: principal.ID, Role: string(principal.Role)}
	superadminActor := authz.Principal{UserID: superadmin.ID, Role: string(superadmin.Role)}
	auditService := audit.NewService(db)
	courseAccess := academics.NewService(academics.NewRepository(db), auditService)
	t.Run("class-derived Course roster", func(t *testing.T) {
		repository := academics.NewRepository(db)
		for name, fixture := range map[string]struct {
			studentID string
			allowed   bool
		}{
			"existing placed student":                   {student.ID, true},
			"student assigned after Course creation":    {lateStudent.ID, true},
			"legacy roster outside this class and year": {movedStudent.ID, false},
			"inactive account":                          {inactiveStudent.ID, false},
			"unplaced account":                          {outsider.ID, false},
		} {
			allowed, err := repository.IsStudentEnrolled(ctx, course.ID, fixture.studentID)
			if err != nil || allowed != fixture.allowed {
				t.Errorf("%s access = %t, err=%v; want %t", name, allowed, err, fixture.allowed)
			}
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, otherCourse.ID, movedStudent.ID); err != nil || !allowed {
			t.Fatalf("student in the other class/year should access its matching Course: allowed=%t err=%v", allowed, err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, otherCourse.ID, student.ID); err != nil || allowed {
			t.Fatalf("student in the current class/year crossed into another Course: allowed=%t err=%v", allowed, err)
		}
		_, currentStudents, err := repository.CourseMembers(ctx, course.ID)
		if err != nil || len(currentStudents) != 2 {
			t.Fatalf("expected two current students from the class roster, got %d: %v", len(currentStudents), err)
		}
		newlyEligible, legacyOnly, err := repository.CourseRosterTransition(ctx, course.ID)
		if err != nil || len(newlyEligible) != 1 || newlyEligible[0].ID != lateStudent.ID || len(legacyOnly) != 2 {
			t.Fatalf("unexpected read-only legacy roster preview: new=%#v legacy=%#v err=%v", newlyEligible, legacyOnly, err)
		}
		courses, _, err := repository.ListCourses(ctx, string(users.RoleStudent), lateStudent.ID, pagination.Request{Page: 1, PerPage: 20}, academics.CourseListFilter{})
		if err != nil || len(courses) != 1 || courses[0].ID != course.ID {
			t.Fatalf("newly placed student could not list the Course: courses=%#v err=%v", courses, err)
		}
		filteredCourses, filteredTotal, err := repository.ListCourses(ctx, string(users.RoleAdmin), admin.ID, pagination.Request{Page: 1, PerPage: 20}, academics.CourseListFilter{
			AcademicYearID: year.ID,
			ClassGroupID:   class.ID,
			Status:         "active",
		})
		if err != nil || filteredTotal != 1 || len(filteredCourses) != 1 || filteredCourses[0].ID != course.ID {
			t.Fatalf("Course list filters should match the selected year and class before pagination: total=%d courses=%#v err=%v", filteredTotal, filteredCourses, err)
		}
		filteredCourses, filteredTotal, err = repository.ListCourses(ctx, string(users.RoleAdmin), admin.ID, pagination.Request{Page: 1, PerPage: 20}, academics.CourseListFilter{
			AcademicYearID: year.ID,
			ClassGroupID:   otherClass.ID,
		})
		if err != nil || filteredTotal != 0 || len(filteredCourses) != 0 {
			t.Fatalf("Course list filters should not cross academic year/class boundaries: total=%d courses=%#v err=%v", filteredTotal, filteredCourses, err)
		}
		beforeLegacyRows := int64(0)
		if err := db.Model(&academics.CourseStudent{}).Where("course_id = ?", course.ID).Count(&beforeLegacyRows).Error; err != nil {
			t.Fatal(err)
		}
		if err := repository.ReplaceStudents(ctx, course.ID, []string{student.ID}); !errors.Is(err, academics.ErrStudentRosterDerived) {
			t.Fatalf("manual student membership replacement should be rejected, got %v", err)
		}
		afterLegacyRows := int64(0)
		if err := db.Model(&academics.CourseStudent{}).Where("course_id = ?", course.ID).Count(&afterLegacyRows).Error; err != nil || afterLegacyRows != beforeLegacyRows {
			t.Fatalf("legacy membership history changed: before=%d after=%d err=%v", beforeLegacyRows, afterLegacyRows, err)
		}

		draftExam := exams.Exam{ID: recordid.New(), CourseID: course.ID, AuthorID: teacher.ID, Title: "Synthetic draft roster", Status: exams.StatusDraft, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), DurationMinutes: 30, MaxAttempts: 1, ResultPolicy: "after_publish"}
		create(&draftExam)
		examRepository := exams.NewRepository(db)
		if err := examRepository.ReplaceParticipants(ctx, draftExam, []string{student.ID, lateStudent.ID}); err != nil {
			t.Fatalf("draft exam should accept current class roster candidates: %v", err)
		}
		if err := examRepository.ReplaceParticipants(ctx, draftExam, []string{movedStudent.ID}); !errors.Is(err, exams.ErrInvalidSelection) {
			t.Fatalf("draft exam accepted a student from another class/year: %v", err)
		}

		publishedExam := exams.Exam{ID: recordid.New(), CourseID: course.ID, AuthorID: teacher.ID, Title: "Synthetic published snapshot", Status: exams.StatusPublished, StartsAt: now.Add(time.Hour), EndsAt: now.Add(2 * time.Hour), DurationMinutes: 30, MaxAttempts: 1, ResultPolicy: "after_publish"}
		create(&publishedExam)
		create(&exams.Participant{ExamID: publishedExam.ID, StudentID: lateStudent.ID, AssignedAt: now})
		userService := users.NewService(users.NewRepository(db))
		if _, err := userService.Update(ctx, adminActor, inactiveStudent.ID, users.UpdateRequest{Status: users.StatusActive}); err != nil {
			t.Fatalf("reactivate synthetic student: %v", err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, course.ID, inactiveStudent.ID); err != nil || !allowed {
			t.Fatalf("reactivated student in the matching class did not regain access: allowed=%t err=%v", allowed, err)
		}
		if _, err := userService.Update(ctx, adminActor, lateStudent.ID, users.UpdateRequest{Status: users.StatusInactive}); err != nil {
			t.Fatalf("deactivate synthetic student: %v", err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, course.ID, lateStudent.ID); err != nil || allowed {
			t.Fatalf("inactive student retained Course access: allowed=%t err=%v", allowed, err)
		}
		if _, err := userService.Update(ctx, adminActor, lateStudent.ID, users.UpdateRequest{Status: users.StatusActive}); err != nil {
			t.Fatalf("reactivate synthetic student: %v", err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, course.ID, lateStudent.ID); err != nil || !allowed {
			t.Fatalf("reactivated student did not regain access through their class placement: allowed=%t err=%v", allowed, err)
		}
		if _, err := userService.Update(ctx, adminActor, lateStudent.ID, users.UpdateRequest{ClassGroupID: &otherClass.ID}); err != nil {
			t.Fatalf("move synthetic student to another class/year: %v", err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, course.ID, lateStudent.ID); err != nil || allowed {
			t.Fatalf("student retained access after class/year change: allowed=%t err=%v", allowed, err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, otherCourse.ID, lateStudent.ID); err != nil || !allowed {
			t.Fatalf("student's new class/year did not grant its matching Course: allowed=%t err=%v", allowed, err)
		}
		var frozenParticipants int64
		if err := db.Model(&exams.Participant{}).Where("exam_id = ? AND student_id = ?", publishedExam.ID, lateStudent.ID).Count(&frozenParticipants).Error; err != nil || frozenParticipants != 1 {
			t.Fatalf("published exam audience changed with the Course roster: count=%d err=%v", frozenParticipants, err)
		}
		if err := examRepository.ReplaceParticipants(ctx, publishedExam, []string{student.ID}); !errors.Is(err, exams.ErrExamLocked) {
			t.Fatalf("published exam participant list was mutable: %v", err)
		}
		if _, err := userService.Update(ctx, adminActor, movedStudent.ID, users.UpdateRequest{ClassGroupID: &class.ID}); err != nil {
			t.Fatalf("place legacy student into the matching class: %v", err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, course.ID, movedStudent.ID); err != nil || !allowed {
			t.Fatalf("corrected class placement did not grant Course access: allowed=%t err=%v", allowed, err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, otherCourse.ID, movedStudent.ID); err != nil || allowed {
			t.Fatalf("corrected class placement left access in the prior class/year: allowed=%t err=%v", allowed, err)
		}
		var retainedLegacyRow int64
		if err := db.Model(&academics.CourseStudent{}).Where("course_id = ? AND student_id = ?", course.ID, movedStudent.ID).Count(&retainedLegacyRow).Error; err != nil || retainedLegacyRow != 1 {
			t.Fatalf("class move removed legacy Course history: count=%d err=%v", retainedLegacyRow, err)
		}
		if err := db.Model(&academics.AcademicYear{}).Where("id = ?", otherYear.ID).Update("status", "inactive").Error; err != nil {
			t.Fatalf("deactivate synthetic year: %v", err)
		}
		if allowed, err := repository.IsStudentEnrolled(ctx, otherCourse.ID, lateStudent.ID); err != nil || allowed {
			t.Fatalf("inactive academic year retained Course access: allowed=%t err=%v", allowed, err)
		}
		if _, err := userService.Update(ctx, adminActor, student.ID, users.UpdateRequest{ClassGroupID: &otherClass.ID}); err == nil {
			t.Fatal("new class placement in an inactive academic year was accepted")
		}
	})
	t.Run("authenticated HTTP", func(t *testing.T) {
		engine, err := router.New(&config.Config{
			APIPrefix: "/api/v1", AppName: "Synthetic fixture",
			JWTSecret: uuid.NewString(), AllowedOrigins: []string{"https://synthetic.example"},
			AccessTokenTTL: time.Minute, RefreshTokenTTL: time.Hour,
			LoginRateLimit: 10, LoginRateWindow: time.Minute,
			LoginAccountRateLimit: 10, LoginAccountRateWindow: time.Minute,
		}, db)
		if err != nil {
			t.Fatal(err)
		}
		verifyRoleRouteMatrix(t, ctx, engine, studentPassword, []roleAccount{
			{identifier: superadmin.Identifier, role: string(superadmin.Role)},
			{identifier: principal.Identifier, role: string(principal.Role)},
			{identifier: curriculum.Identifier, role: string(curriculum.Role)},
			{identifier: admin.Identifier, role: string(admin.Role)},
			{identifier: teacher.Identifier, role: string(teacher.Role)},
			{identifier: student.Identifier, role: string(student.Role)},
		})
		verifyAuthenticatedHTTP(t, ctx, engine, student.Identifier, studentPassword)
	})
	t.Run("materials", func(t *testing.T) {
		verifyMaterialFlow(t, ctx, materials.NewService(materials.NewRepository(db), courseAccess, auditService), course.ID, teacherActor, studentActor, outsiderActor)
	})
	t.Run("assignments", func(t *testing.T) {
		verifyAssignmentFlow(t, ctx, assignments.NewService(assignments.NewRepository(db), courseAccess, auditService), course.ID, teacherActor, studentActor, outsiderActor)
	})
	t.Run("teaching schedules", func(t *testing.T) {
		location, _ := time.LoadLocation("Asia/Jakarta")
		localNow := time.Now().In(location)
		monday := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, location).AddDate(0, 0, 1)
		for monday.Weekday() != time.Monday {
			monday = monday.AddDate(0, 0, 1)
		}
		date := func(value time.Time) string { return value.Format("2006-01-02") }
		adminSchedules := schedules.NewService(schedules.NewRepository(db), auditService)
		teacherTwo := users.User{ID: recordid.New(), Identifier: "teacher.schedule." + unique, FullName: "Synthetic Substitute Teacher", Role: users.RoleTeacher, Status: users.StatusActive, PasswordHash: string(studentHash)}
		unassigned := users.User{ID: recordid.New(), Identifier: "teacher.unassigned." + unique, FullName: "Synthetic Unassigned Teacher", Role: users.RoleTeacher, Status: users.StatusActive, PasswordHash: string(studentHash)}
		classTwo := academics.ClassGroup{ID: recordid.New(), AcademicYearID: year.ID, Name: "Synthetic Class Two", GradeLevel: 12}
		subjectTwo := academics.Subject{ID: recordid.New(), Code: "S2" + unique[:8], Name: "Synthetic Subject Two", IsActive: true}
		subjectThree := academics.Subject{ID: recordid.New(), Code: "S3" + unique[:8], Name: "Synthetic Subject Three", IsActive: true}
		courseTwo := academics.Course{ID: recordid.New(), AcademicYearID: year.ID, ClassGroupID: classTwo.ID, SubjectID: subjectTwo.ID, Name: "Synthetic Teacher Conflict Course", Status: "active"}
		courseThree := academics.Course{ID: recordid.New(), AcademicYearID: year.ID, ClassGroupID: class.ID, SubjectID: subjectThree.ID, Name: "Synthetic Class Conflict Course", Status: "active"}
		for _, model := range []any{&teacherTwo, &unassigned, &classTwo, &subjectTwo, &subjectThree, &courseTwo, &courseThree} {
			create(model)
		}
		create(&academics.CourseTeacher{CourseID: courseTwo.ID, TeacherID: teacher.ID, AssignedAt: now})
		create(&academics.CourseTeacher{CourseID: courseThree.ID, TeacherID: teacherTwo.ID, AssignedAt: now})
		adminActor := authz.Principal{UserID: admin.ID, Role: string(admin.Role)}
		scheduleCourses, err := adminSchedules.ListCourseOptions(ctx, adminActor)
		foundScheduleCourse := false
		for _, option := range scheduleCourses {
			if option.ID == course.ID && option.Subject.ID == subject.ID && option.AcademicYear.ID == year.ID && option.ClassGroup.ID == class.ID {
				foundScheduleCourse = true
			}
		}
		if err != nil || !foundScheduleCourse {
			t.Fatalf("schedule manager should be able to select the existing course context: found=%t error=%v", foundScheduleCourse, err)
		}
		assignedTeachers, err := adminSchedules.ListCourseTeachers(ctx, adminActor, course.ID)
		if err != nil || len(assignedTeachers) != 1 || assignedTeachers[0].ID != teacher.ID {
			t.Fatalf("manager course-teacher selector should return the assigned active teacher: teachers=%#v error=%v", assignedTeachers, err)
		}
		baseRequest := schedules.SavePlanRequest{CourseID: course.ID, TeacherID: teacher.ID, EffectiveFrom: date(monday), Slots: []schedules.SlotInput{{Weekday: 1, StartsAt: "07:00", EndsAt: "08:30"}, {Weekday: 1, StartsAt: "08:30", EndsAt: "09:00"}}}
		plan, err := adminSchedules.SavePlan(ctx, adminActor, baseRequest, "")
		if err != nil {
			t.Fatalf("save Monday 07:00–08:30 and adjacent slot: %v", err)
		}
		duplicateTeacher := schedules.SavePlanRequest{CourseID: courseTwo.ID, TeacherID: teacher.ID, EffectiveFrom: date(monday), Slots: []schedules.SlotInput{{Weekday: 1, StartsAt: "08:00", EndsAt: "08:15"}}}
		if _, err := adminSchedules.SavePlan(ctx, adminActor, duplicateTeacher, ""); err == nil {
			t.Fatal("overlapping slot for the same teacher was accepted")
		}
		duplicateClass := schedules.SavePlanRequest{CourseID: courseThree.ID, TeacherID: teacherTwo.ID, EffectiveFrom: date(monday), Slots: []schedules.SlotInput{{Weekday: 1, StartsAt: "08:00", EndsAt: "08:15"}}}
		if _, err := adminSchedules.SavePlan(ctx, adminActor, duplicateClass, ""); err == nil {
			t.Fatal("overlapping slot for the same class was accepted")
		}
		outsideYear := baseRequest
		outsideYear.EffectiveFrom = date(year.EndsOn.AddDate(0, 0, 2))
		if _, err := adminSchedules.SavePlan(ctx, adminActor, outsideYear, ""); err == nil {
			t.Fatal("schedule outside the academic year was accepted")
		}
		unassignedRequest := baseRequest
		unassignedRequest.TeacherID = teacherTwo.ID
		if _, err := adminSchedules.SavePlan(ctx, adminActor, unassignedRequest, ""); err == nil {
			t.Fatal("teacher without membership in the selected course was assigned")
		}
		slotOne, slotTwo := plan.Slots[0].ID, plan.Slots[1].ID
		if _, err := adminSchedules.SavePlan(ctx, adminActor, schedules.SavePlanRequest{CourseID: courseTwo.ID, TeacherID: teacher.ID, EffectiveFrom: date(monday), Slots: []schedules.SlotInput{{Weekday: 2, StartsAt: "09:30", EndsAt: "10:30"}}}, ""); err != nil {
			t.Fatalf("add synthetic Tuesday teacher-conflict slot: %v", err)
		}
		if _, err := adminSchedules.SavePlan(ctx, adminActor, schedules.SavePlanRequest{CourseID: courseThree.ID, TeacherID: teacherTwo.ID, EffectiveFrom: date(monday), Slots: []schedules.SlotInput{{Weekday: 2, StartsAt: "11:00", EndsAt: "12:00"}}}, ""); err != nil {
			t.Fatalf("add synthetic Tuesday class-conflict slot: %v", err)
		}
		cancelDate := monday
		moveDate := monday.AddDate(0, 0, 7)
		substituteDate := monday.AddDate(0, 0, 14)
		holidayDate := monday.AddDate(0, 0, 21)
		if _, err := adminSchedules.CreateHoliday(ctx, adminActor, schedules.CreateHolidayRequest{Name: "Synthetic school holiday", StartsOn: date(holidayDate), EndsOn: date(holidayDate)}); err != nil {
			t.Fatalf("create synthetic holiday: %v", err)
		}
		if _, err := adminSchedules.SaveOverride(ctx, adminActor, schedules.SaveOverrideRequest{SlotID: slotOne, OriginalDate: date(holidayDate), OverrideType: "cancelled", Reason: "Synthetic holiday conflict"}); err == nil {
			t.Fatal("one-off schedule change on an active school holiday was accepted")
		}
		cancelled, err := adminSchedules.SaveOverride(ctx, adminActor, schedules.SaveOverrideRequest{SlotID: slotOne, OriginalDate: date(cancelDate), OverrideType: "cancelled", Reason: "Synthetic school activity"})
		if err != nil {
			t.Fatalf("cancel one occurrence: %v", err)
		}
		for _, conflict := range []struct {
			name  string
			start string
			end   string
		}{{name: "teacher", start: "09:45", end: "10:15"}, {name: "class", start: "11:15", end: "11:45"}} {
			_, err := adminSchedules.SaveOverride(ctx, adminActor, schedules.SaveOverrideRequest{SlotID: slotOne, OriginalDate: date(moveDate), OverrideType: "rescheduled", ReplacementDate: date(moveDate.AddDate(0, 0, 1)), ReplacementStartsAt: conflict.start, ReplacementEndsAt: conflict.end, Reason: "Synthetic conflict check"})
			if err == nil {
				t.Fatalf("one-off replacement overlapping the %s schedule was accepted", conflict.name)
			}
		}
		rescheduled, err := adminSchedules.SaveOverride(ctx, adminActor, schedules.SaveOverrideRequest{SlotID: slotOne, OriginalDate: date(moveDate), OverrideType: "rescheduled", ReplacementDate: date(moveDate.AddDate(0, 0, 1)), ReplacementStartsAt: "12:00", ReplacementEndsAt: "13:00", Reason: "Synthetic teacher training"})
		if err != nil {
			t.Fatalf("move one occurrence: %v", err)
		}
		substitute, err := adminSchedules.SaveOverride(ctx, adminActor, schedules.SaveOverrideRequest{SlotID: slotTwo, OriginalDate: date(substituteDate), OverrideType: "substitute", SubstituteTeacherID: teacherTwo.ID, Reason: "Synthetic substitute"})
		if err != nil {
			t.Fatalf("assign a substitute for one occurrence: %v", err)
		}
		teacherSchedule := schedules.NewService(schedules.NewRepository(db), auditService)
		primaryActor := authz.Principal{UserID: teacher.ID, Role: string(users.RoleTeacher)}
		substituteActor := authz.Principal{UserID: teacherTwo.ID, Role: string(users.RoleTeacher)}
		unassignedActor := authz.Principal{UserID: unassigned.ID, Role: string(users.RoleTeacher)}
		from, until := date(monday), date(holidayDate)
		primaryEvents, err := teacherSchedule.TeacherOccurrences(ctx, primaryActor, from, until)
		if err != nil {
			t.Fatalf("read assigned teacher schedule: %v", err)
		}
		foundCancel, foundMove, foundHoliday := false, false, false
		holidayCount := 0
		for _, event := range primaryEvents {
			if event.Date == date(cancelDate) && event.StartsAt == "07:00" {
				foundCancel = true
			}
			if event.Kind == "rescheduled" && event.Date == date(moveDate.AddDate(0, 0, 1)) && event.StartsAt == "12:00" {
				foundMove = true
			}
			if event.Kind == "holiday" && event.Date == date(holidayDate) {
				foundHoliday = true
			}
			if event.Kind == "holiday" && event.Date == date(holidayDate) {
				holidayCount++
			}
		}
		if foundCancel {
			t.Fatal("cancelled occurrence remained visible to the original teacher")
		}
		if !foundMove {
			t.Fatal("rescheduled occurrence was not visible at the replacement time")
		}
		if !foundHoliday || holidayCount != 1 {
			t.Fatalf("holiday should replace the day schedule once, found=%t count=%d", foundHoliday, holidayCount)
		}
		substituteEvents, err := teacherSchedule.TeacherOccurrences(ctx, substituteActor, date(substituteDate), date(substituteDate))
		if err != nil {
			t.Fatalf("read substitute occurrence: %v", err)
		}
		if len(substituteEvents) != 1 || !substituteEvents[0].IsSubstitute {
			t.Fatalf("substitute should see only one assigned occurrence, got %#v", substituteEvents)
		}
		var membershipCount int64
		if err := db.Model(&academics.CourseTeacher{}).Where("course_id = ? AND teacher_id = ?", course.ID, teacherTwo.ID).Count(&membershipCount).Error; err != nil || membershipCount != 0 {
			t.Fatalf("substitute gained course membership: count=%d error=%v", membershipCount, err)
		}
		unassignedEvents, err := teacherSchedule.TeacherOccurrences(ctx, unassignedActor, from, until)
		if err != nil || len(unassignedEvents) != 0 {
			t.Fatalf("unassigned teacher should not see scheduled meetings: events=%d error=%v", len(unassignedEvents), err)
		}
		history, err := adminSchedules.OverrideHistory(ctx, adminActor, rescheduled.ID)
		if err != nil || len(history) != 1 {
			t.Fatalf("expected one initial history event, got %d error=%v", len(history), err)
		}
		if err := adminSchedules.SetOverrideStatus(ctx, adminActor, cancelled.ID, "cancelled"); err != nil {
			t.Fatalf("cancel exception record: %v", err)
		}
		history, err = adminSchedules.OverrideHistory(ctx, adminActor, cancelled.ID)
		if err != nil || len(history) != 2 {
			t.Fatalf("override cancellation history was not preserved: events=%d error=%v", len(history), err)
		}
		var stillEnrolled int64
		if err := db.Model(&academics.CourseStudent{}).Where("course_id = ? AND student_id = ?", course.ID, student.ID).Count(&stillEnrolled).Error; err != nil || stillEnrolled != 1 {
			t.Fatalf("schedule mutation altered existing enrollment: count=%d error=%v", stillEnrolled, err)
		}
		academicService := academics.NewService(academics.NewRepository(db), auditService)
		inactive := false
		if _, err := academicService.UpdateSubject(ctx, adminActor, subject.ID, academics.UpdateSubjectRequest{Code: subject.Code, Name: subject.Name, IsActive: &inactive}); err != nil {
			t.Fatalf("deactivate synthetic subject: %v", err)
		}
		futureScheduleDate := monday.AddDate(0, 0, 28)
		futureScheduleDateText := date(futureScheduleDate)
		yearStartsOnText, yearEndsOnText := date(year.StartsOn), date(year.EndsOn)
		if futureScheduleDateText < yearStartsOnText || futureScheduleDateText > yearEndsOnText {
			t.Fatalf("schedule preservation date %s must be within fixture academic year %s..%s", futureScheduleDateText, yearStartsOnText, yearEndsOnText)
		}
		if _, err := adminSchedules.SavePlan(ctx, adminActor, schedules.SavePlanRequest{CourseID: course.ID, TeacherID: teacher.ID, EffectiveFrom: futureScheduleDateText, Slots: []schedules.SlotInput{{Weekday: 1, StartsAt: "13:00", EndsAt: "14:00"}}}, ""); err == nil {
			t.Fatal("a new weekly plan was accepted for an inactive subject")
		}
		afterSubjectDeactivation, err := teacherSchedule.TeacherOccurrences(ctx, primaryActor, futureScheduleDateText, futureScheduleDateText)
		if err != nil || len(afterSubjectDeactivation) != 2 {
			t.Fatalf("deactivating a subject should preserve existing active weekly slots on %s within academic year %s..%s: occurrences=%d error=%v", futureScheduleDateText, yearStartsOnText, yearEndsOnText, len(afterSubjectDeactivation), err)
		}
		active := true
		if _, err := academicService.UpdateSubject(ctx, adminActor, subject.ID, academics.UpdateSubjectRequest{Code: subject.Code, Name: subject.Name, IsActive: &active}); err != nil {
			t.Fatalf("restore synthetic subject status: %v", err)
		}
		_ = substitute
	})

	createExam := func(title string) string {
		exam := exams.Exam{ID: recordid.New(), CourseID: course.ID, AuthorID: teacher.ID, Title: title, Status: exams.StatusPublished, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), DurationMinutes: 30, MaxAttempts: 1, ResultPolicy: "after_publish"}
		create(&exam)
		create(&exams.Participant{ExamID: exam.ID, StudentID: student.ID, AssignedAt: now})
		return exam.ID
	}
	repo := attempts.NewRepository(db)
	type result struct {
		id  string
		err error
	}
	examID := createExam("Synthetic concurrency exam")
	secondExamID := createExam("Synthetic key conflict exam")
	t.Run("role and course ownership matrix", func(t *testing.T) {
		verifyRoleAndCourseOwnershipMatrix(t, ctx, courseAccess, course.ID, examID, teacherActor, curriculumActor, studentActor, outsiderActor, unassignedTeacherActor, unassignedCurriculumActor, adminActor, principalActor, superadminActor, auditService, db)
	})
	source := questions.Question{ID: recordid.New(), CourseID: course.ID, AuthorID: teacher.ID, Type: questions.TypeSingleChoice, Stem: "Synthetic question", DefaultPoints: 1, Status: "active", Version: 1}
	create(&source)
	sourceOption := questions.Option{ID: recordid.New(), QuestionID: source.ID, Content: "Synthetic option", IsCorrect: true, Position: 1}
	create(&sourceOption)
	question := exams.ExamQuestion{ID: recordid.New(), ExamID: examID, SourceQuestionID: source.ID, SourceVersion: source.Version, Type: source.Type, Stem: source.Stem, Position: 1, Points: 1}
	create(&question)
	option := exams.ExamQuestionOption{ID: recordid.New(), ExamQuestionID: question.ID, SourceOptionID: sourceOption.ID, Content: sourceOption.Content, IsCorrect: true, Position: 1}
	create(&option)
	const callers = 16
	ready := make(chan struct{}, callers)
	start := make(chan struct{})
	startResults := make(chan result, callers)
	for i := range callers {
		go func() {
			ready <- struct{}{}
			<-start
			attempt, _, err := repo.Start(ctx, examID, student.ID, fmt.Sprintf("fixture-key-%d", i%2), now)
			startResults <- result{attempt.ID, err}
		}()
	}
	for range callers {
		<-ready
	}
	close(start)
	var id string
	for range callers {
		got := <-startResults
		if got.err != nil || got.id == "" {
			t.Errorf("start returned id=%q, error=%v", got.id, got.err)
		} else if id == "" {
			id = got.id
		} else if id != got.id {
			t.Errorf("start returned a different attempt: %q", got.id)
		}
	}
	if t.Failed() {
		return
	}
	var stored attempts.Attempt
	if err := db.WithContext(ctx).First(&stored, "id = ?", id).Error; err != nil {
		t.Fatalf("read stored attempt: %v", err)
	}
	var events int64
	if err := db.WithContext(ctx).Model(&attempts.Event{}).Where("attempt_id = ? AND event_type = ?", id, "attempt.started").Count(&events).Error; err != nil || events != 1 {
		t.Fatalf("expected one start event, got %d, error=%v", events, err)
	}
	if _, _, err := repo.Start(ctx, secondExamID, student.ID, stored.StartIdempotencyKey, now); !errors.Is(err, attempts.ErrIdempotencyConflict) {
		t.Fatalf("expected key conflict across exams, got %v", err)
	}

	service := attempts.NewService(repo, grading.DefaultCalculator{})
	answer := attempts.SaveAnswerRequest{ExamQuestionID: question.ID, SelectedOptionID: option.ID}
	saved, err := service.SaveAnswer(ctx, studentActor, id, "fixture-answer", answer)
	if err != nil || saved.Revision != 1 || saved.SelectedOptionID != option.ID {
		t.Fatalf("save answer: revision=%d, error=%v", saved.Revision, err)
	}
	retry, err := service.SaveAnswer(ctx, studentActor, id, "fixture-answer", answer)
	if err != nil || retry.Revision != saved.Revision {
		t.Fatalf("retry answer: revision=%d, error=%v", retry.Revision, err)
	}
	resumed, err := service.Resume(ctx, studentActor, id)
	if err != nil || len(resumed.Answers) != 1 || len(resumed.Questions) != 1 || resumed.Answers[0].SelectedOptionID != option.ID {
		t.Fatalf("resume attempt: answers=%d, questions=%d, error=%v", len(resumed.Answers), len(resumed.Questions), err)
	}
	reopened, err := service.Start(ctx, studentActor, examID, stored.StartIdempotencyKey)
	if err != nil || reopened.AttemptID != id || len(reopened.Answers) != 1 || len(reopened.Questions) != 1 {
		t.Fatalf("start retry did not hydrate saved answers: %v", err)
	}
	receipt, err := service.Submit(ctx, studentActor, id, "fixture-submit")
	if err != nil || receipt.Status != attempts.StatusSubmitted || receipt.Receipt == nil {
		t.Fatalf("submit attempt: status=%q, error=%v", receipt.Status, err)
	}
	repeated, err := service.Submit(ctx, studentActor, id, "fixture-submit")
	if err != nil || repeated.Receipt == nil || *repeated.Receipt != *receipt.Receipt {
		t.Fatalf("submit retry did not return the same receipt: %v", err)
	}
	var resultRow results.Result
	err = db.WithContext(ctx).First(&resultRow, "attempt_id = ?", id).Error
	if err != nil || resultRow.Status != "draft" || resultRow.PublishedAt != nil || resultRow.Score != 1 || resultRow.MaxScore != 1 {
		t.Fatalf("result was not graded as an unpublished draft: %v", err)
	}
	resultService := results.NewService(results.NewRepository(db), courseAccess, auditService)
	studentResultContains := func(actor authz.Principal) (bool, error) {
		items, _, err := resultService.ListStudent(ctx, actor, pagination.Request{Page: 1, PerPage: 100})
		if err != nil {
			return false, err
		}
		for _, item := range items {
			if item.ID == resultRow.ID {
				return true, nil
			}
		}
		return false, nil
	}
	visible, err := studentResultContains(studentActor)
	if err != nil {
		t.Fatalf("list unpublished student result: %v", err)
	}
	if visible {
		t.Fatal("a draft result should be invisible to the student")
	}
	published, err := resultService.PublishByExam(ctx, teacherActor, examID)
	if err != nil || published != 1 {
		t.Fatalf("publish result: published=%d, error=%v", published, err)
	}
	visible, err = studentResultContains(studentActor)
	if err != nil || !visible {
		t.Fatalf("the owning student could not read the published result: %v", err)
	}
	visible, err = studentResultContains(outsiderActor)
	if err != nil || visible {
		t.Fatalf("a published result should be private to its student: %v", err)
	}
	t.Run("compact record IDs restore and replay", func(t *testing.T) {
		if baselineYearID == "" {
			// The disposable DB may already be migrated by an earlier local run.
			// Expand an existing fixture ID so the recovery rehearsal still runs.
			expandedYearID, err := recordid.Expand(year.ID)
			if err != nil {
				t.Fatalf("prepare an existing fixture ID for restoration: %v", err)
			}
			baselineYearID = expandedYearID
		}
		if err := database.RestoreCompactRecordIDs(ctx, db); err != nil {
			t.Fatalf("restore isolated compact IDs: %v", err)
		}
		var restored academics.AcademicYear
		if err := db.WithContext(ctx).First(&restored, "id = ?", baselineYearID).Error; err != nil {
			t.Fatalf("restored legacy year ID is unavailable: %v", err)
		}
		if err := database.RunMigrations(ctx, db, migrations); err != nil {
			t.Fatalf("reapply compact record ID migration: %v", err)
		}
		compactYearID, err := recordid.FromUUID(baselineYearID)
		if err != nil {
			t.Fatal(err)
		}
		var compacted academics.AcademicYear
		if err := db.WithContext(ctx).First(&compacted, "id = ?", compactYearID).Error; err != nil || compacted.ID != compactYearID {
			t.Fatalf("replayed compact migration did not restore the short ID: %v", err)
		}
	})
}

type legacyRecordFixture struct {
	userID, teacherID, sessionID, yearID, classID, subjectID, courseID string
	questionID, optionID, examID, examQuestionID, examOptionID         string
	attemptID, answerID, receiptID                                     string
}

func insertLegacyRecordFixture(ctx context.Context, db *gorm.DB, yearID string) (*legacyRecordFixture, error) {
	newLegacyID := func() string { return uuid.NewString() }
	fixture := &legacyRecordFixture{
		userID: newLegacyID(), teacherID: newLegacyID(), sessionID: newLegacyID(), yearID: yearID,
		classID: newLegacyID(), subjectID: newLegacyID(), courseID: newLegacyID(),
		questionID: newLegacyID(), optionID: newLegacyID(), examID: newLegacyID(),
		examQuestionID: newLegacyID(), examOptionID: newLegacyID(), attemptID: newLegacyID(),
		answerID: newLegacyID(), receiptID: newLegacyID(),
	}
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	now := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
	queries := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO users (id, identifier, full_name, role, status, password_hash) VALUES (?, ?, ?, 'teacher', 'active', 'fixture')`, []any{fixture.teacherID, "legacy.teacher." + suffix, "Legacy Teacher"}},
		{`INSERT INTO users (id, identifier, full_name, role, status, password_hash) VALUES (?, ?, ?, 'student', 'active', 'fixture')`, []any{fixture.userID, "legacy.student." + suffix, "Legacy Student"}},
		{`INSERT INTO auth_sessions (id, user_id, refresh_token_hash, expires_at, last_used_at) VALUES (?, ?, ?, ?, ?)`, []any{fixture.sessionID, fixture.userID, strings.Repeat("a", 64), now.Add(time.Hour), now}},
		{`INSERT INTO class_groups (id, academic_year_id, name, grade_level) VALUES (?, ?, ?, 12)`, []any{fixture.classID, fixture.yearID, "Legacy class " + suffix}},
		{`INSERT INTO subjects (id, code, name) VALUES (?, ?, ?)`, []any{fixture.subjectID, "LEG" + suffix, "Legacy subject " + suffix}},
		{`INSERT INTO courses (id, academic_year_id, class_group_id, subject_id, name, status) VALUES (?, ?, ?, ?, ?, 'active')`, []any{fixture.courseID, fixture.yearID, fixture.classID, fixture.subjectID, "Legacy course " + suffix}},
		{`INSERT INTO course_teachers (course_id, teacher_id) VALUES (?, ?)`, []any{fixture.courseID, fixture.teacherID}},
		{`INSERT INTO course_students (course_id, student_id) VALUES (?, ?)`, []any{fixture.courseID, fixture.userID}},
		{`INSERT INTO questions (id, course_id, author_id, stem) VALUES (?, ?, ?, 'Legacy question')`, []any{fixture.questionID, fixture.courseID, fixture.teacherID}},
		{`INSERT INTO question_options (id, question_id, content, is_correct, position) VALUES (?, ?, 'Legacy option', TRUE, 1)`, []any{fixture.optionID, fixture.questionID}},
		{`INSERT INTO exams (id, course_id, author_id, title, status, starts_at, ends_at, duration_minutes) VALUES (?, ?, ?, 'Legacy exam', 'published', ?, ?, 30)`, []any{fixture.examID, fixture.courseID, fixture.teacherID, now, now.Add(time.Hour)}},
		{`INSERT INTO exam_participants (exam_id, student_id) VALUES (?, ?)`, []any{fixture.examID, fixture.userID}},
		{`INSERT INTO exam_questions (id, exam_id, source_question_id, source_version, type, stem, position, points) VALUES (?, ?, ?, 1, 'single_choice', 'Legacy question', 1, 1)`, []any{fixture.examQuestionID, fixture.examID, fixture.questionID}},
		{`INSERT INTO exam_question_options (id, exam_question_id, source_option_id, content, is_correct, position) VALUES (?, ?, ?, 'Legacy option', TRUE, 1)`, []any{fixture.examOptionID, fixture.examQuestionID, fixture.optionID}},
		{`INSERT INTO attempts (id, exam_id, student_id, status, start_idempotency_key, started_at, deadline_at, submission_receipt) VALUES (?, ?, ?, 'submitted', ?, ?, ?, ?)`, []any{fixture.attemptID, fixture.examID, fixture.userID, "legacy-start-" + suffix, now, now.Add(time.Hour), fixture.receiptID}},
		{`INSERT INTO attempt_answers (id, attempt_id, exam_question_id, selected_option_id, saved_at) VALUES (?, ?, ?, ?, ?)`, []any{fixture.answerID, fixture.attemptID, fixture.examQuestionID, fixture.examOptionID, now}},
		{`INSERT INTO attempt_answer_save_requests (attempt_id, idempotency_key, exam_question_id, selected_option_id, answer_id, revision, saved_at, created_at) VALUES (?, ?, ?, ?, ?, 1, ?, ?)`, []any{fixture.attemptID, "legacy-answer-" + suffix, fixture.examQuestionID, fixture.examOptionID, fixture.answerID, now, now}},
		{`INSERT INTO attempt_events (id, attempt_id, actor_id, event_type, metadata, created_at) VALUES (?, ?, ?, 'attempt.started', ?, ?)`, []any{newLegacyID(), fixture.attemptID, fixture.userID, fmt.Sprintf(`{"attempt_id":%q,"actor_id":%q,"session_id":%q}`, fixture.attemptID, fixture.userID, fixture.sessionID), now}},
		{`INSERT INTO results (id, attempt_id, exam_id, student_id, status, score, max_score, graded_at) VALUES (?, ?, ?, ?, 'draft', 1, 1, ?)`, []any{newLegacyID(), fixture.attemptID, fixture.examID, fixture.userID, now}},
		{`INSERT INTO audit_logs (id, actor_id, action, entity_type, entity_id, metadata, created_at) VALUES (?, ?, 'legacy.created', 'attempt', ?, ?, ?)`, []any{newLegacyID(), fixture.teacherID, fixture.attemptID, fmt.Sprintf(`{"attempt_id":%q,"actor_id":%q}`, fixture.attemptID, fixture.teacherID), now}},
	}
	for _, item := range queries {
		if err := db.WithContext(ctx).Exec(item.query, item.args...).Error; err != nil {
			return nil, err
		}
	}
	return fixture, nil
}

func assertLegacyFixtureCompacted(ctx context.Context, db *gorm.DB, fixture *legacyRecordFixture) error {
	if fixture == nil {
		return errors.New("legacy fixture was not created")
	}
	compact := func(value string) string {
		result, err := recordid.FromUUID(value)
		if err != nil {
			return "!invalid!"
		}
		return result
	}
	var values struct {
		CourseID, TeacherID, StudentID, SessionID string
	}
	if err := db.WithContext(ctx).Raw(`SELECT ct.course_id, ct.teacher_id, cs.student_id, s.id AS session_id
		FROM course_teachers ct JOIN course_students cs ON cs.course_id = ct.course_id
		JOIN auth_sessions s ON s.user_id = cs.student_id WHERE s.id = ?`, fixture.sessionID).Scan(&values).Error; err != nil {
		return err
	}
	if values.CourseID != compact(fixture.courseID) || values.TeacherID != compact(fixture.teacherID) || values.StudentID != compact(fixture.userID) || values.SessionID != fixture.sessionID {
		return fmt.Errorf("course, roster, or opaque session IDs changed unexpectedly: %#v", values)
	}
	var attempt struct {
		ID, ExamID, StudentID, Receipt string
	}
	if err := db.WithContext(ctx).Raw(`SELECT id, exam_id, student_id, submission_receipt AS receipt FROM attempts WHERE id = ?`, compact(fixture.attemptID)).Scan(&attempt).Error; err != nil {
		return err
	}
	if attempt.ID != compact(fixture.attemptID) || attempt.ExamID != compact(fixture.examID) || attempt.StudentID != compact(fixture.userID) || attempt.Receipt != fixture.receiptID {
		return fmt.Errorf("attempt references or opaque receipt changed unexpectedly: %#v", attempt)
	}
	var answer struct {
		ID, ExamQuestionID, SelectedOptionID string
	}
	if err := db.WithContext(ctx).Raw(`SELECT id, exam_question_id, selected_option_id FROM attempt_answers WHERE id = ?`, compact(fixture.answerID)).Scan(&answer).Error; err != nil {
		return err
	}
	if answer.ID != compact(fixture.answerID) || answer.ExamQuestionID != compact(fixture.examQuestionID) || answer.SelectedOptionID != compact(fixture.examOptionID) {
		return fmt.Errorf("answer references were not compacted: %#v", answer)
	}
	var savedOption string
	if err := db.WithContext(ctx).Raw(`SELECT selected_option_id FROM attempt_answer_save_requests WHERE attempt_id = ?`, compact(fixture.attemptID)).Scan(&savedOption).Error; err != nil {
		return err
	}
	if savedOption != compact(fixture.examOptionID) {
		return fmt.Errorf("unconstrained answer-save reference was not compacted: %q", savedOption)
	}
	var metadataValue string
	if err := db.WithContext(ctx).Raw(`SELECT JSON_UNQUOTE(JSON_EXTRACT(metadata, '$.attempt_id')) FROM audit_logs WHERE entity_id = ?`, compact(fixture.attemptID)).Scan(&metadataValue).Error; err != nil {
		return err
	}
	if metadataValue != compact(fixture.attemptID) {
		return fmt.Errorf("historical audit metadata was not compacted: %q", metadataValue)
	}
	return nil
}

func copyPriorMigrations(t *testing.T, source string) (string, error) {
	t.Helper()
	entries, err := os.ReadDir(source)
	if err != nil {
		return "", err
	}
	directory := t.TempDir()
	for _, entry := range entries {
		name := entry.Name()
		version, _, hasVersion := strings.Cut(name, "_")
		if entry.IsDir() || !hasVersion || !strings.HasSuffix(name, ".up.sql") || version >= "000009" {
			continue
		}
		content, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(directory, name), content, 0o600); err != nil {
			return "", err
		}
	}
	return directory, nil
}

func verifyRoleAndCourseOwnershipMatrix(
	t *testing.T,
	ctx context.Context,
	courseAccess *academics.Service,
	courseID string,
	examID string,
	teacher, curriculum, student, outsider, unassignedTeacher, unassignedCurriculum, admin, principal, superadmin authz.Principal,
	auditRecorder audit.Recorder,
	db *gorm.DB,
) {
	t.Helper()
	managerCases := []struct {
		name    string
		actor   authz.Principal
		allowed bool
	}{
		{name: "superadmin", actor: superadmin, allowed: true},
		{name: "principal", actor: principal, allowed: true},
		{name: "admin", actor: admin, allowed: true},
		{name: "assigned teacher", actor: teacher, allowed: true},
		{name: "assigned curriculum", actor: curriculum, allowed: true},
		{name: "enrolled student", actor: student},
		{name: "unenrolled student", actor: outsider},
		{name: "unassigned teacher", actor: unassignedTeacher},
		{name: "unassigned curriculum", actor: unassignedCurriculum},
	}
	for _, testCase := range managerCases {
		t.Run("course manager/"+testCase.name, func(t *testing.T) {
			err := courseAccess.RequireCourseManager(ctx, testCase.actor, courseID)
			if (err == nil) != testCase.allowed {
				t.Fatalf("manager access allowed=%v, error=%v", testCase.allowed, err)
			}
		})
	}
	if err := courseAccess.RequireCourseManager(ctx, teacher, recordid.New()); err == nil {
		t.Fatal("a teacher assigned to another course received manager access")
	}
	if err := courseAccess.RequireCourseManager(ctx, curriculum, recordid.New()); err == nil {
		t.Fatal("a curriculum coordinator assigned to another course received manager access")
	}
	studentCases := []struct {
		name    string
		actor   authz.Principal
		allowed bool
	}{
		{name: "superadmin", actor: superadmin},
		{name: "principal", actor: principal},
		{name: "admin", actor: admin},
		{name: "assigned teacher", actor: teacher},
		{name: "assigned curriculum", actor: curriculum},
		{name: "enrolled student", actor: student, allowed: true},
		{name: "unenrolled student", actor: outsider},
		{name: "unassigned teacher", actor: unassignedTeacher},
		{name: "unassigned curriculum", actor: unassignedCurriculum},
	}
	for _, testCase := range studentCases {
		t.Run("course student/"+testCase.name, func(t *testing.T) {
			err := courseAccess.RequireCourseStudent(ctx, testCase.actor, courseID)
			if (err == nil) != testCase.allowed {
				t.Fatalf("student access allowed=%v, error=%v", testCase.allowed, err)
			}
		})
	}

	questionService := questions.NewService(questions.NewRepository(db), courseAccess, auditRecorder)
	examService := exams.NewService(exams.NewRepository(db), courseAccess, auditRecorder)
	materialService := materials.NewService(materials.NewRepository(db), courseAccess, auditRecorder)
	assignmentService := assignments.NewService(assignments.NewRepository(db), courseAccess, auditRecorder)
	resultService := results.NewService(results.NewRepository(db), courseAccess, auditRecorder)
	deniedActors := []struct {
		name  string
		actor authz.Principal
	}{
		{name: "enrolled student", actor: student},
		{name: "unenrolled student", actor: outsider},
		{name: "admin", actor: admin},
		{name: "principal", actor: principal},
		{name: "superadmin", actor: superadmin},
		{name: "unassigned teacher", actor: unassignedTeacher},
		{name: "unassigned curriculum", actor: unassignedCurriculum},
	}
	for _, testCase := range deniedActors {
		t.Run("authoring denied/"+testCase.name, func(t *testing.T) {
			assertForbidden := func(operation string, err error) {
				t.Helper()
				appErr, ok := apperror.As(err)
				if !ok || appErr.Status != http.StatusForbidden {
					t.Fatalf("%s should be forbidden, got %v", operation, err)
				}
			}
			_, err := questionService.Create(ctx, testCase.actor, questions.WriteRequest{CourseID: courseID})
			assertForbidden("question authoring", err)
			_, err = examService.Create(ctx, testCase.actor, exams.WriteRequest{CourseID: courseID})
			assertForbidden("exam authoring", err)
			_, err = materialService.Create(ctx, testCase.actor, materials.WriteRequest{CourseID: courseID})
			assertForbidden("material authoring", err)
			_, err = assignmentService.Create(ctx, testCase.actor, assignments.WriteRequest{CourseID: courseID, DueAt: time.Now().UTC().Add(time.Hour)})
			assertForbidden("assignment authoring", err)
			_, err = resultService.PublishByExam(ctx, testCase.actor, examID)
			assertForbidden("result publication", err)
		})
	}
}

func verifyMaterialFlow(t *testing.T, ctx context.Context, service *materials.Service, courseID string, teacher, student, outsider authz.Principal) {
	t.Helper()
	material, err := service.Create(ctx, teacher, materials.WriteRequest{CourseID: courseID, Title: "Synthetic Material", Content: "Synthetic content", Position: 1})
	if err != nil {
		t.Fatal(err)
	}
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	attachment, err := service.UploadAttachment(ctx, teacher, material.ID, "synthetic.png", imageData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := service.UploadAttachment(ctx, teacher, material.ID, "repeated.png", imageData.Bytes())
	if err != nil || repeated.ID != attachment.ID {
		t.Fatalf("duplicate upload did not return the same attachment: %v", err)
	}
	if _, err := service.GetAttachment(ctx, student, material.ID, attachment.ID); err == nil {
		t.Fatal("draft attachment should be invisible to the enrolled student")
	}
	if err := service.Publish(ctx, teacher, material.ID); err != nil {
		t.Fatal(err)
	}
	file, err := service.GetAttachment(ctx, student, material.ID, attachment.ID)
	if err != nil || !bytes.Equal(file.FileData, imageData.Bytes()) {
		t.Fatalf("student attachment download did not return the stored bytes: %v", err)
	}
	if _, err := service.GetAttachment(ctx, outsider, material.ID, attachment.ID); err == nil {
		t.Fatal("a student outside the course should not receive the attachment")
	}
	if err := service.Complete(ctx, student, material.ID); err != nil {
		t.Fatal(err)
	}
	items, _, err := service.ListPaged(ctx, student, courseID, pagination.Request{Page: 1, PerPage: 20}, materials.ListFilter{})
	if err != nil || len(items) != 1 || items[0].CompletedAt == nil || len(items[0].Attachments) != 1 {
		t.Fatalf("expected completed material with attachment metadata: %v", err)
	}
}

func float64Pointer(value float64) *float64 {
	return &value
}

func verifyAssignmentFlow(t *testing.T, ctx context.Context, service *assignments.Service, courseID string, teacher, student, outsider authz.Principal) {
	t.Helper()
	assignment, err := service.Create(ctx, teacher, assignments.WriteRequest{CourseID: courseID, Title: "Synthetic Assignment", Instructions: "Synthetic instructions", DueAt: time.Now().UTC().Add(time.Hour), MaxScore: 10})
	if err != nil {
		t.Fatal(err)
	}
	submission := assignments.SubmitRequest{Content: "Synthetic submission"}
	if err := service.Submit(ctx, student, assignment.ID, submission); err == nil {
		t.Fatal("draft assignment should not accept submissions")
	}
	if err := service.Publish(ctx, teacher, assignment.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.Submit(ctx, outsider, assignment.ID, submission); err == nil {
		t.Fatal("assignment should not accept submissions from outside the course")
	}
	if err := service.Submit(ctx, student, assignment.ID, assignments.SubmitRequest{Content: "   "}); err == nil {
		t.Fatal("submission should reject whitespace-only content")
	}
	if err := service.Submit(ctx, student, assignment.ID, assignments.SubmitRequest{Content: "Unsafe attachment", AttachmentURL: "javascript:alert(1)"}); err == nil {
		t.Fatal("submission should reject a non-HTTP attachment URL")
	}
	if err := service.Submit(ctx, student, assignment.ID, submission); err != nil {
		t.Fatal(err)
	}
	submissions, err := service.ListSubmissions(ctx, teacher, assignment.ID)
	if err != nil || len(submissions) != 1 {
		t.Fatalf("expected one teacher-visible submission: %v", err)
	}
	if err := service.ReturnSubmission(ctx, outsider, submissions[0].ID, assignments.ReturnRequest{Feedback: "Revise bagian kesimpulan"}); err == nil {
		t.Fatal("teacher outside the course should not return a submission")
	}
	if err := service.ReturnSubmission(ctx, teacher, submissions[0].ID, assignments.ReturnRequest{Feedback: "   "}); err == nil {
		t.Fatal("returning a submission should require actionable feedback")
	}
	if err := service.ReturnSubmission(ctx, teacher, submissions[0].ID, assignments.ReturnRequest{Feedback: "Revise bagian kesimpulan"}); err != nil {
		t.Fatal(err)
	}
	items, _, err := service.ListPaged(ctx, student, courseID, pagination.Request{Page: 1, PerPage: 20}, assignments.ListFilter{})
	if err != nil || len(items) != 1 || items[0].Submission == nil || items[0].Submission.Status != "returned" || items[0].Submission.Feedback != "Revise bagian kesimpulan" {
		t.Fatalf("expected student-visible returned submission with feedback: %v", err)
	}
	if err := service.Grade(ctx, teacher, submissions[0].ID, assignments.GradeRequest{Score: float64Pointer(8), Feedback: "Premature grade"}); err == nil {
		t.Fatal("returned submission should wait for the student's revision before grading")
	}
	resubmission := assignments.SubmitRequest{Content: "Revised synthetic submission", AttachmentURL: "https://example.test/work.pdf"}
	if err := service.Submit(ctx, student, assignment.ID, resubmission); err != nil {
		t.Fatalf("student should be able to resubmit a returned assignment: %v", err)
	}
	if err := service.Submit(ctx, student, assignment.ID, resubmission); err != nil {
		t.Fatalf("same-payload retry should be idempotent: %v", err)
	}
	items, _, err = service.ListPaged(ctx, student, courseID, pagination.Request{Page: 1, PerPage: 20}, assignments.ListFilter{})
	if err != nil || len(items) != 1 || items[0].Submission == nil || items[0].Submission.Status != "submitted" || items[0].Submission.Content != resubmission.Content || items[0].Submission.Feedback != "" || items[0].Submission.Score != nil {
		t.Fatalf("expected revised submission without stale feedback or score: %v", err)
	}
	submissions, err = service.ListSubmissions(ctx, teacher, assignment.ID)
	if err != nil || len(submissions) != 1 {
		t.Fatalf("expected one revised teacher-visible submission: %v", err)
	}
	if err := service.Grade(ctx, teacher, submissions[0].ID, assignments.GradeRequest{Score: float64Pointer(8), Feedback: "Synthetic feedback"}); err != nil {
		t.Fatal(err)
	}
	if err := service.Submit(ctx, student, assignment.ID, assignments.SubmitRequest{Content: "Overwritten after grading"}); err == nil {
		t.Fatal("student should not overwrite a graded submission")
	}
	items, _, err = service.ListPaged(ctx, student, courseID, pagination.Request{Page: 1, PerPage: 20}, assignments.ListFilter{})
	if err != nil || len(items) != 1 || items[0].Submission == nil || items[0].Submission.Score == nil || *items[0].Submission.Score != 8 || items[0].Submission.Content != resubmission.Content {
		t.Fatalf("expected graded content and score to be preserved: %v", err)
	}
}
