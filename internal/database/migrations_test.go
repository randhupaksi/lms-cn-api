package database

import (
	"os"
	"strings"
	"testing"
)

func TestSchoolRoleConstraintDialect(t *testing.T) {
	statement := "ALTER TABLE users DROP CHECK chk_users_role"
	if migrationForEngine(statement, "8.0.40") != statement {
		t.Fatal("MySQL statement changed")
	}
	if migrationForEngine(statement, "10.4.32-MariaDB") != "ALTER TABLE users DROP CONSTRAINT chk_users_role" {
		t.Fatal("MariaDB constraint syntax not adapted")
	}
}

func TestSplitMigrationStatements(t *testing.T) {
	statements := splitMigrationStatements("CREATE TABLE users (id CHAR(36));\n\nALTER TABLE users ADD COLUMN status VARCHAR(20);")
	if len(statements) != 2 {
		t.Fatalf("expected two statements, got %d", len(statements))
	}
	if statements[0] != "CREATE TABLE users (id CHAR(36))" {
		t.Fatalf("unexpected first statement: %q", statements[0])
	}
}

func TestStudentIdentityMigrationIsAdditiveWithSeparateUniqueIndexes(t *testing.T) {
	up, err := os.ReadFile("../../migrations/000018_student_identity.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(up))
	for _, fragment := range []string{
		"add column nis varchar(10) null",
		"add column nisn varchar(10) null",
		"unique key uq_users_nis (nis)",
		"unique key uq_users_nisn (nisn)",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("migration is missing %q", fragment)
		}
	}
	for _, forbidden := range []string{"update users", "drop column", "drop table", "users.id", "references users"} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("additive student identity migration must not contain %q", forbidden)
		}
	}
	down, err := os.ReadFile("../../migrations/000018_student_identity.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(down)), "drop column") {
		t.Fatal("down migration must retain verified student identity values")
	}
}

func TestStructuredClassGroupMigrationKeepsIDsAndOnlyMapsClearLabels(t *testing.T) {
	up, err := os.ReadFile("../../migrations/000019_structured_class_groups.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(up))
	for _, fragment := range []string{
		"create table class_majors",
		"add column major_id char(36) null",
		"add column class_number int unsigned null",
		"unique key uq_class_groups_year_structure (academic_year_id, grade_level, major_id, class_number)",
		"foreign key (major_id) references class_majors (id)",
		"name) regexp",
		"having count(*) > 1",
		"duplicate_labels.academic_year_id is null",
		"cg.grade_level = 10",
		"cg.grade_level = 11",
		"cg.grade_level = 12",
	} {
		if !strings.Contains(sql, fragment) {
			t.Errorf("class structure migration is missing %q", fragment)
		}
	}
	for _, forbidden := range []string{"drop table class_groups", "drop column id", "set cg.id", "delete from class_groups"} {
		if strings.Contains(sql, forbidden) {
			t.Errorf("class migration must preserve existing class rows and IDs; found %q", forbidden)
		}
	}
	down, err := os.ReadFile("../../migrations/000019_structured_class_groups.down.sql")
	if err != nil {
		t.Fatal(err)
	}
	downSQL := strings.ToLower(string(down))
	if strings.Contains(downSQL, "drop table class_groups") || strings.Contains(downSQL, "drop column id") {
		t.Fatal("class migration rollback must preserve existing class rows and IDs")
	}
}

func TestDemoStudentsHaveDistinctBoundedNISAndTenDigitNISN(t *testing.T) {
	nises, nisns := map[string]bool{}, map[string]bool{}
	definitions := demoStudentDefinitions()
	if len(definitions) == 0 {
		t.Fatal("expected synthetic student definitions")
	}
	leadingZeroNISN := false
	for _, definition := range definitions {
		if definition.role != "student" || len(definition.nis) == 0 || len(definition.nis) > 10 {
			t.Errorf("invalid synthetic student NIS/role: %#v", definition)
		}
		if len(definition.nisn) != 10 || definition.nis == definition.nisn {
			t.Errorf("invalid synthetic student NISN: %#v", definition)
		}
		if definition.nisn[0] == '0' {
			leadingZeroNISN = true
		}
		if nises[definition.nis] || nisns[definition.nisn] {
			t.Errorf("synthetic identities must be unique per field: %#v", definition)
		}
		nises[definition.nis], nisns[definition.nisn] = true, true
	}
	if !leadingZeroNISN {
		t.Fatal("synthetic NISN examples should demonstrate a leading zero")
	}
}
