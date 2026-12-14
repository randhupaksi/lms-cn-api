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
	if err := SeedDemoData(context.Background(), tx, "Synthetic-demo-password"); err != nil {
		t.Fatalf("restart seed failed: %v", err)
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
}
