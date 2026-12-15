package integration_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/modules/exams"
	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/recordid"
)

type noopAuditRecorder struct{}

func (noopAuditRecorder) Record(context.Context, audit.Record) error { return nil }

func verifyDerivedCourseTitlesFollowRelations(t *testing.T, db *gorm.DB, ctx context.Context) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	suffix := strings.ToUpper(uuid.NewString()[:8])
	year := academics.AcademicYear{
		ID: recordid.New(), Name: "Course title year " + suffix, Status: "active",
		StartsOn: now.AddDate(0, -1, 0), EndsOn: now.AddDate(0, 1, 0),
	}
	major := academics.ClassMajor{ID: recordid.New(), Code: "CT" + suffix, Name: "Synthetic course title major", IsActive: true}
	majorID, classNumber := major.ID, 1
	className, err := academics.FormatClassGroupName(11, major.Code, classNumber)
	if err != nil {
		t.Fatal(err)
	}
	class := academics.ClassGroup{
		ID: recordid.New(), AcademicYearID: year.ID, Name: className, GradeLevel: 11,
		MajorID: &majorID, ClassNumber: &classNumber,
	}
	subject := academics.Subject{
		ID: recordid.New(), Code: "CT" + suffix, Name: "Course title subject " + suffix, IsActive: true,
	}
	author := users.User{
		ID: recordid.New(), Identifier: "course-title-" + strings.ToLower(suffix),
		FullName: "Synthetic Course Title Author", Role: users.RoleAdmin,
		Status: users.StatusActive, PasswordHash: "synthetic-test-only",
	}
	courseID := ""
	examID := recordid.New()
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		if examID != "" {
			_ = db.WithContext(cleanupCtx).Exec("DELETE FROM exams WHERE id = ?", examID).Error
		}
		if courseID != "" {
			_ = db.WithContext(cleanupCtx).Exec("DELETE FROM courses WHERE id = ?", courseID).Error
		}
		_ = db.WithContext(cleanupCtx).Exec("DELETE FROM subjects WHERE id = ?", subject.ID).Error
		_ = db.WithContext(cleanupCtx).Exec("DELETE FROM class_groups WHERE id = ?", class.ID).Error
		_ = db.WithContext(cleanupCtx).Exec("DELETE FROM class_majors WHERE id = ?", major.ID).Error
		_ = db.WithContext(cleanupCtx).Exec("DELETE FROM academic_years WHERE id = ?", year.ID).Error
		_ = db.WithContext(cleanupCtx).Exec("DELETE FROM users WHERE id = ?", author.ID).Error
	})

	for _, value := range []any{&year, &major, &class, &subject, &author} {
		if err := db.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("create synthetic Course title fixture: %v", err)
		}
	}
	actor := authz.Principal{UserID: author.ID, Role: string(users.RoleAdmin)}
	service := academics.NewService(academics.NewRepository(db), noopAuditRecorder{})
	request := academics.CreateCourseRequest{ClassGroupID: class.ID, SubjectID: subject.ID}
	created, err := service.CreateCourse(ctx, actor, request)
	if err != nil {
		t.Fatalf("create Course without manual name or year: %v", err)
	}
	courseID = created.ID
	wantTitle := subject.Name + " · " + class.Name
	if created.Name != wantTitle || created.AcademicYear.ID != year.ID {
		t.Fatalf("derived Course = (%q, year %q), want (%q, year %q)", created.Name, created.AcademicYear.ID, wantTitle, year.ID)
	}
	if _, err := service.CreateCourse(ctx, actor, request); err == nil {
		t.Fatal("duplicate year/class/subject Course unexpectedly succeeded")
	} else if appErr, ok := apperror.As(err); !ok || appErr.Status != http.StatusConflict {
		t.Fatalf("duplicate Course error = %#v, want conflict", err)
	}

	publishedAt := now
	historicalExam := exams.Exam{
		ID: examID, CourseID: courseID, AuthorID: author.ID,
		Title:  "Published title-history fixture " + suffix,
		Status: exams.StatusPublished, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour),
		DurationMinutes: 30, MaxAttempts: 1, ResultPolicy: "after_publish", PublishedAt: &publishedAt,
	}
	if err := db.WithContext(ctx).Create(&historicalExam).Error; err != nil {
		t.Fatalf("create published exam reference: %v", err)
	}

	classNumber = 2
	renamedClass, err := service.UpdateClassGroup(ctx, actor, class.ID, academics.UpdateClassGroupRequest{
		GradeLevel: 12, MajorID: major.ID, ClassNumber: classNumber,
	})
	if err != nil {
		t.Fatalf("rename Course class: %v", err)
	}
	class.Name = renamedClass.Name
	subject.Name = "Renamed Course title subject " + suffix
	if _, err := service.UpdateSubject(ctx, actor, subject.ID, academics.UpdateSubjectRequest{Code: subject.Code, Name: subject.Name}); err != nil {
		t.Fatalf("rename Course subject: %v", err)
	}
	updated, err := academics.NewRepository(db).FindCourse(ctx, courseID)
	if err != nil {
		t.Fatalf("reload renamed Course: %v", err)
	}
	wantTitle = subject.Name + " · " + class.Name
	if updated.ID != courseID || updated.Name != wantTitle {
		t.Fatalf("renamed Course = (%q, %q), want unchanged ID %q and title %q", updated.ID, updated.Name, courseID, wantTitle)
	}
	var preservedExam exams.Exam
	if err := db.WithContext(ctx).First(&preservedExam, "id = ?", examID).Error; err != nil {
		t.Fatalf("published exam reference was lost: %v", err)
	}
	if preservedExam.CourseID != courseID || preservedExam.Status != exams.StatusPublished {
		t.Fatalf("published exam changed after Course rename: course=%q status=%q", preservedExam.CourseID, preservedExam.Status)
	}
}
