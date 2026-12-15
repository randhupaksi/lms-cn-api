package database

import (
	"context"
	driver "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"lms-cn-api/internal/modules/users"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDemoRestartPreservesGovernance(t *testing.T) {
	if os.Getenv("GOVERNANCE_SEED_TEST") != "1" {
		t.Skip("requires explicit disposable local database")
	}
	dsn := os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	parsed, err := driver.ParseDSN(dsn)
	if err != nil || !(strings.HasPrefix(parsed.Addr, "127.0.0.1:") || strings.HasPrefix(parsed.Addr, "localhost:")) || !(strings.HasSuffix(parsed.DBName, "_test") || parsed.DBName == "lms_governance_demo") {
		t.Fatal("disposable local database required")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), TranslateError: true})
	if err != nil {
		t.Fatal("fixture unavailable")
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := RunMigrations(context.Background(), db, "../../migrations"); err != nil {
		t.Fatalf("apply test schema: %v", err)
	}
	tx := db.Begin()
	defer tx.Rollback()
	// The first seed stands in for an earlier development start.
	if err := SeedDemoData(context.Background(), tx, "Synthetic-demo-password"); err != nil {
		t.Fatalf("initial seed failed: %v", err)
	}
	assertDemoSeedLifecycle(t, tx)
	seedCountsBeforeRestart := demoSeedLifecycleCounts(t, tx)
	var beforeCount int64
	tx.Model(&users.User{}).Count(&beforeCount)
	hash, _ := bcrypt.GenerateFromPassword([]byte("Synthetic-restart-fixture"), bcrypt.MinCost)
	if err := tx.Model(&users.User{}).Where("id=?", seedID(1)).Updates(map[string]any{"identifier": "fixture.renamed.operator", "full_name": "Fictional Renamed Operator", "status": "inactive", "role": "teacher", "password_hash": string(hash), "must_change_password": true}).Error; err != nil {
		t.Fatal("account fixture failed")
	}
	legacyHash, _ := bcrypt.GenerateFromPassword([]byte("Synthetic-legacy-fixture"), bcrypt.MinCost)
	if err := tx.Model(&users.User{}).Where("id=?", seedID(2)).Updates(map[string]any{
		"identifier": "demo.guru.01", "full_name": "Guru Demo 01", "status": "inactive",
		"password_hash": string(legacyHash), "must_change_password": true,
	}).Error; err != nil {
		t.Fatal("legacy account fixture failed")
	}
	// Schedule requests have no API any more, but an approved record from an
	// earlier release must keep deciding that exam's demo schedule.
	var exam struct {
		ID       string
		AuthorID string
		StartsAt time.Time
		EndsAt   time.Time
	}
	if err := tx.Table("exams").Order("starts_at DESC").Take(&exam).Error; err != nil {
		t.Fatal("seeded exam required")
	}
	start := time.Now().UTC().AddDate(0, 0, 20).Truncate(time.Second)
	legacyID := seedID(900999)
	if err := tx.Table("governance_requests").Create(map[string]any{
		"id": legacyID, "exam_id": exam.ID, "requester_id": exam.AuthorID, "reason": "Synthetic legacy schedule record.",
		"proposed_starts_at": start, "proposed_ends_at": start.Add(2 * time.Hour),
		"original_starts_at": exam.StartsAt, "original_ends_at": exam.EndsAt,
		"status": "approved", "decided_at": time.Now().UTC(),
	}).Error; err != nil {
		t.Fatalf("legacy schedule fixture failed: %v", err)
	}
	placedStudentID := seedID(demoUnplacedStudentDefinition().suffix)
	placedClassID := seedID(101)
	if err := tx.Model(&users.User{}).Where("id = ? AND class_group_id IS NULL", placedStudentID).Update("class_group_id", placedClassID).Error; err != nil {
		t.Fatalf("admin placement fixture failed: %v", err)
	}
	if err := SeedDemoData(context.Background(), tx, "Synthetic-demo-password"); err != nil {
		t.Fatalf("restart seed failed: %v", err)
	}
	seedCountsAfterRestart := demoSeedLifecycleCounts(t, tx)
	for table, before := range seedCountsBeforeRestart {
		if after := seedCountsAfterRestart[table]; after != before {
			t.Errorf("restart duplicated rows in %s: before=%d after=%d", table, before, after)
		}
	}
	var schedule struct{ StartsAt time.Time }
	if err := tx.Table("exams").Where("id=?", exam.ID).Take(&schedule).Error; err != nil || !schedule.StartsAt.Equal(start) {
		t.Fatal("approved legacy schedule was reset")
	}
	var legacyCount int64
	if err := tx.Table("governance_requests").Where("id=? AND status='approved'", legacyID).Count(&legacyCount).Error; err != nil || legacyCount != 1 {
		t.Fatal("legacy schedule record was not preserved")
	}
	var account users.User
	if err := tx.First(&account, "id=?", seedID(1)).Error; err != nil {
		t.Fatal("account disappeared")
	}
	if account.Identifier != "fixture.renamed.operator" || account.Status != users.StatusInactive || account.Role != users.RoleTeacher || account.PasswordHash != string(hash) || !account.MustChangePassword {
		t.Fatal("governed account was reset")
	}
	var renamedAccount users.User
	if err := tx.First(&renamedAccount, "id=?", seedID(2)).Error; err != nil {
		t.Fatal("legacy seeded account disappeared")
	}
	if renamedAccount.Identifier != "guru.01" || renamedAccount.FullName != "Rina Maharani" || renamedAccount.Status != users.StatusInactive || renamedAccount.PasswordHash != string(legacyHash) || !renamedAccount.MustChangePassword {
		t.Fatal("legacy seed labels were not refreshed while account governance was preserved")
	}
	var afterCount int64
	tx.Model(&users.User{}).Count(&afterCount)
	if beforeCount != afterCount {
		t.Fatal("restart duplicated accounts")
	}
	var placedStudent users.User
	if err := tx.First(&placedStudent, "id = ?", placedStudentID).Error; err != nil {
		t.Fatal("unplaced demo student disappeared")
	}
	if placedStudent.ClassGroupID == nil || *placedStudent.ClassGroupID != placedClassID {
		t.Fatal("restart changed an administrator-assigned student placement")
	}
}

func assertDemoSeedLifecycle(t *testing.T, tx *gorm.DB) {
	t.Helper()
	unplacedID := seedID(demoUnplacedStudentDefinition().suffix)
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM users WHERE id = ? AND role = 'student' AND class_group_id IS NULL", unplacedID); count != 1 {
		t.Fatalf("expected one synthetic student without a class placement, got %d", count)
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM course_teachers WHERE course_id = ?", seedID(120)); count == 0 {
		t.Fatal("complete demo Course path must retain an assigned teacher")
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM users WHERE role = 'student' AND status = 'active' AND class_group_id = ?", seedID(101)); count == 0 {
		t.Fatal("complete demo Course path must retain an active placed student")
	}

	assignmentID := seedID(1100)
	for _, status := range []string{"submitted", "graded", "returned"} {
		if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM assignment_submissions WHERE assignment_id = ? AND status = ?", assignmentID, status); count == 0 {
			t.Errorf("demo assignment is missing %s submissions", status)
		}
	}
	rosterCount := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM users WHERE role = 'student' AND status = 'active' AND class_group_id = ?", seedID(101))
	submissionCount := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM assignment_submissions WHERE assignment_id = ?", assignmentID)
	if rosterCount <= submissionCount {
		t.Fatal("demo assignment should leave at least one learner without a submission row")
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM assignment_submissions WHERE assignment_id = ? AND status = 'submitted' AND score IS NULL AND graded_at IS NULL AND graded_by IS NULL", assignmentID); count == 0 {
		t.Fatal("submitted assignment work must remain ungraded rather than appear as a zero score")
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM assignment_submissions WHERE assignment_id = ? AND status IN ('graded', 'returned') AND score IS NOT NULL AND graded_at IS NOT NULL AND graded_by IS NOT NULL", assignmentID); count == 0 {
		t.Fatal("graded or returned work must include a real synthetic grade and grader")
	}

	practiceAttemptID := seedID(43000)
	if seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM practice_quiz_answers WHERE attempt_id = ? AND is_correct = 1", practiceAttemptID) == 0 || seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM practice_quiz_answers WHERE attempt_id = ? AND is_correct = 0", practiceAttemptID) == 0 {
		t.Fatal("practice quiz demo attempt must contain both correct and incorrect answers")
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM users u WHERE u.role = 'student' AND u.status = 'active' AND u.class_group_id = ? AND NOT EXISTS (SELECT 1 FROM practice_quiz_attempts qa WHERE qa.student_id = u.id AND qa.quiz_id = ?)", seedID(101), seedID(400)); count == 0 {
		t.Fatal("practice quiz should include learners who have not started")
	}

	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM attempts WHERE id = ? AND status = 'in_progress' AND submitted_at IS NULL", seedID(700)); count != 1 {
		t.Fatal("active exam should include one valid in-progress attempt")
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM attempts WHERE id = ? AND status = 'submitted'", seedID(740)); count != 1 {
		t.Fatal("active exam should include a submitted attempt awaiting result")
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM results WHERE id = ? AND status = 'draft' AND published_at IS NULL", seedID(940)); count != 1 {
		t.Fatal("pending exam result must remain an unpublished draft")
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM results WHERE exam_id = ? AND status = 'published' AND published_at IS NOT NULL", seedID(301)); count == 0 {
		t.Fatal("historical exam should retain published results")
	}
	if count := seedLifecycleCount(t, tx, "SELECT COUNT(*) FROM exam_participants p LEFT JOIN attempts a ON a.exam_id = p.exam_id AND a.student_id = p.student_id WHERE p.exam_id = ? AND a.id IS NULL", seedID(300)); count == 0 {
		t.Fatal("active exam should include participants who have not started")
	}
}

func demoSeedLifecycleCounts(t *testing.T, tx *gorm.DB) map[string]int64 {
	t.Helper()
	counts := make(map[string]int64)
	for _, table := range []string{
		"users", "academic_years", "class_majors", "class_groups", "subjects", "courses", "course_teachers",
		"assignments", "assignment_submissions", "practice_quizzes", "practice_quiz_questions", "practice_quiz_options",
		"practice_quiz_attempts", "practice_quiz_answers", "exams", "exam_questions", "exam_question_options",
		"exam_participants", "attempts", "attempt_answers", "attempt_events", "results",
	} {
		var count int64
		if err := tx.Table(table).Count(&count).Error; err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		counts[table] = count
	}
	return counts
}

func seedLifecycleCount(t *testing.T, tx *gorm.DB, query string, args ...any) int64 {
	t.Helper()
	var count int64
	if err := tx.Raw(query, args...).Scan(&count).Error; err != nil {
		t.Fatalf("read seeded lifecycle state: %v", err)
	}
	return count
}
