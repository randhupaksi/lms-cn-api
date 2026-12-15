package database

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/internal/modules/users"
)

func TestSeededAccountLabelsOmitDemoMarker(t *testing.T) {
	for _, definition := range demoUserDefinitions() {
		if strings.Contains(strings.ToLower(definition.identifier), "demo") || strings.Contains(strings.ToLower(definition.fullName), "demo") {
			t.Errorf("account label contains the reserved marker: username=%q name=%q", definition.identifier, definition.fullName)
		}
	}
}

func TestStudentDefinitionsUseStableSyntheticIdentities(t *testing.T) {
	definitions := demoStudentDefinitions()
	if len(definitions) != 27 {
		t.Fatalf("expected 27 synthetic students, got %d", len(definitions))
	}
	seenSuffixes := make(map[int]struct{}, len(definitions))
	seenIdentifiers := make(map[string]struct{}, len(definitions))
	for index, definition := range definitions {
		if definition.role != users.RoleStudent {
			t.Fatalf("student %d has role %q", index, definition.role)
		}
		if definition.identifier != fmt.Sprintf("siswa.%02d", index+1) || definition.fullName != fmt.Sprintf("Siswa %02d", index+1) {
			t.Fatalf("student %d does not use the expected synthetic identity", index+1)
		}
		if _, exists := seenSuffixes[definition.suffix]; exists {
			t.Fatalf("duplicate seeded student suffix %d", definition.suffix)
		}
		if _, exists := seenIdentifiers[definition.identifier]; exists {
			t.Fatalf("duplicate seeded student identifier %q", definition.identifier)
		}
		seenSuffixes[definition.suffix] = struct{}{}
		seenIdentifiers[definition.identifier] = struct{}{}
	}
}

func TestUnplacedStudentIsStableAndExcludedFromClassPlacement(t *testing.T) {
	unplaced := demoUnplacedStudentDefinition()
	if unplaced.role != users.RoleStudent || unplaced.identifier != "siswa.belum-ditempatkan" || unplaced.fullName == "" {
		t.Fatalf("unexpected unplaced student definition: %#v", unplaced)
	}
	if unplaced.nis != "CN260028" || unplaced.nisn != "0260000028" || len(unplaced.nis) > 10 || len(unplaced.nisn) != 10 {
		t.Fatalf("unplaced student must keep distinct bounded synthetic identities: %#v", unplaced)
	}

	definitions := demoUserDefinitions()
	occurrences := 0
	for _, definition := range definitions {
		if definition.suffix == unplaced.suffix {
			occurrences++
		}
	}
	if occurrences != 1 {
		t.Fatalf("unplaced account suffix must appear once in seeded users, got %d", occurrences)
	}
	for _, definition := range demoStudentDefinitions() {
		if definition.suffix == unplaced.suffix {
			t.Fatal("unplaced account must not enter the placed learner roster")
		}
	}
}

func TestDemoAssignmentLifecycleUsesSupportedStatesAndMissingRows(t *testing.T) {
	seen := map[string]bool{}
	seenMissingSubmission := false
	for kind := 0; kind < 3; kind++ {
		for studentPosition := 0; studentPosition < 6; studentPosition++ {
			status := demoSubmissionStatus(kind, studentPosition)
			switch status {
			case "submitted", "graded", "returned":
				seen[status] = true
			case "":
				seenMissingSubmission = true
			default:
				t.Errorf("assignment kind %d produced unsupported submission status %q", kind, status)
			}
		}
	}
	for _, status := range []string{"submitted", "graded", "returned"} {
		if !seen[status] {
			t.Errorf("demo lifecycle is missing submission state %q", status)
		}
	}
	if !seenMissingSubmission {
		t.Fatal("students with no submission must remain absent instead of receiving a zero-score row")
	}
}

func TestDemoExamLifecycleDatesMatchPublicationStates(t *testing.T) {
	now := time.Date(2026, time.December, 15, 10, 0, 0, 0, time.UTC)
	activeStart, activeEnd, activeStatus, activePublished := demoExamSchedule(0, demoExamActive, now)
	if activeStatus != "published" || !activeStart.Before(now) || !activeEnd.After(now) || activePublished == nil {
		t.Fatal("active exam should be published and currently open")
	}

	historicalStart, historicalEnd, historicalStatus, historicalPublished := demoExamSchedule(0, demoExamHistorical, now)
	if historicalStatus != "closed" || !historicalEnd.After(historicalStart) || historicalPublished == nil || !historicalPublished.After(historicalEnd) {
		t.Fatal("historical exam should close before its publication timestamp")
	}

	upcomingStart, upcomingEnd, upcomingStatus, upcomingPublished := demoExamSchedule(0, demoExamUpcoming, now)
	if upcomingStatus != "published" || !upcomingStart.After(now) || !upcomingEnd.After(upcomingStart) || upcomingPublished == nil || !upcomingPublished.Before(upcomingStart) {
		t.Fatal("upcoming exam should be published before its future start time")
	}

	draftStart, draftEnd, draftStatus, draftPublished := demoExamSchedule(0, demoExamDraft, now)
	if draftStatus != "draft" || !draftStart.After(now) || !draftEnd.After(draftStart) || draftPublished != nil {
		t.Fatal("draft exam should remain unpublished and scheduled in the future")
	}
}

func TestClassesRepresentSixProgramsWithoutUnverifiedHotelGrades(t *testing.T) {
	classes := demoClassGroups(seedID(100))
	if len(classes) != 9 {
		t.Fatalf("expected nine example class groups, got %d", len(classes))
	}
	programs := map[string]bool{"PPLG": false, "TJKT": false, "DKV": false, "PM": false, "MPLB": false, "PH": false}
	majorByID := make(map[string]string, len(demoClassMajorDefinitions()))
	for _, major := range demoClassMajorDefinitions() {
		majorByID[major.ID] = major.Code
	}
	for _, classGroup := range classes {
		if strings.Contains(strings.ToLower(classGroup.Name), "demo") {
			t.Errorf("class label contains the reserved marker: %q", classGroup.Name)
		}
		if classGroup.MajorID == nil || classGroup.ClassNumber == nil || *classGroup.ClassNumber < 1 {
			t.Errorf("seeded class %q is missing its structured attributes", classGroup.Name)
		}
		fields := strings.Fields(classGroup.Name)
		if len(fields) < 3 {
			t.Fatalf("unexpected class label %q", classGroup.Name)
		}
		program, grade := fields[1], fields[0]
		if _, exists := programs[program]; exists {
			programs[program] = true
		}
		if program == "PH" && grade != "X" {
			t.Errorf("hotel program example must remain in grade X until upper-grade classes are verified: %q", classGroup.Name)
		}
		if classGroup.MajorID != nil && classGroup.ClassNumber != nil {
			canonical, err := academics.FormatClassGroupName(classGroup.GradeLevel, majorByID[*classGroup.MajorID], *classGroup.ClassNumber)
			if err != nil || canonical != classGroup.Name {
				t.Errorf("seeded class name %q does not match its canonical attributes", classGroup.Name)
			}
		}
	}
	for _, subject := range demoSubjectDefinitions() {
		if strings.Contains(strings.ToLower(subject.Name), "demo") {
			t.Errorf("subject label contains the reserved marker: %q", subject.Name)
		}
	}
	for program, found := range programs {
		if !found {
			t.Errorf("missing example class for program %s", program)
		}
	}
}

func TestDemoClassesUsePersistedMajorIDs(t *testing.T) {
	majorDefinitions := demoClassMajorDefinitions()
	persistedPPLGID := seedLegacyID(120)
	for index := range majorDefinitions {
		if majorDefinitions[index].Code == "PPLG" {
			majorDefinitions[index].ID = persistedPPLGID
		}
	}

	for _, classGroup := range demoClassGroupsWithMajors(seedID(100), majorDefinitions) {
		if strings.Contains(classGroup.Name, "PPLG") && (classGroup.MajorID == nil || *classGroup.MajorID != persistedPPLGID) {
			t.Errorf("class %q should reference the persisted PPLG ID %q, got %#v", classGroup.Name, persistedPPLGID, classGroup.MajorID)
		}
	}
}

func TestStudentPlacementsFillAllSeededClassGroups(t *testing.T) {
	counts := make(map[int]int)
	for index := range demoStudentDefinitions() {
		classIndex, classNumber := demoStudentPlacement(index)
		if classIndex < 0 || classIndex >= len(demoClassGroups(seedID(100))) {
			t.Fatalf("student %d maps outside seeded classes: %d", index+1, classIndex)
		}
		if classNumber < 0 || classNumber > 4 {
			t.Fatalf("student %d has unexpected position %d in class", index+1, classNumber)
		}
		counts[classIndex]++
	}
	if len(counts) != 9 {
		t.Fatalf("expected placements across nine classes, got %d", len(counts))
	}
	if counts[0] != 5 || counts[1] != 2 || counts[2] != 2 {
		t.Fatalf("legacy class placements changed from their existing demo grouping: %v", counts)
	}
	for classIndex := 0; classIndex < 9; classIndex++ {
		if counts[classIndex] == 0 {
			t.Errorf("class %d has no synthetic demo students", classIndex)
		}
		if classIndex >= 3 && counts[classIndex] != 3 {
			t.Errorf("new program class %d should have three synthetic students, got %d", classIndex, counts[classIndex])
		}
	}
}

func TestScheduleSlotsAreValidAndDoNotOverlapPerAssignedTeacher(t *testing.T) {
	teacherIndexes := [][]int{{0, 1}, {0}, {2}, {1}, {2}, {1, 3}, {3}, {3}, {0}, {0, 1}, {3}, {2}, {4}, {5}, {0}}
	type interval struct{ start, end time.Duration }
	byTeacherAndDay := make(map[[2]int][]interval)
	for courseIndex, teachers := range teacherIndexes {
		weekday, startText, endText := demoScheduleSlot(courseIndex)
		startTime, startErr := time.Parse("15:04:05", startText)
		endTime, endErr := time.Parse("15:04:05", endText)
		if weekday < 1 || weekday > 5 || startErr != nil || endErr != nil || !endTime.After(startTime) {
			t.Fatalf("Course %d has invalid synthetic slot %d %s-%s", courseIndex, weekday, startText, endText)
		}
		for _, teacherIndex := range teachers[:1] {
			key := [2]int{teacherIndex, weekday}
			candidate := interval{start: time.Duration(startTime.Hour())*time.Hour + time.Duration(startTime.Minute())*time.Minute, end: time.Duration(endTime.Hour())*time.Hour + time.Duration(endTime.Minute())*time.Minute}
			for _, existing := range byTeacherAndDay[key] {
				if candidate.start < existing.end && existing.start < candidate.end {
					t.Fatalf("synthetic schedule conflict for teacher %d on weekday %d", teacherIndex, weekday)
				}
			}
			byTeacherAndDay[key] = append(byTeacherAndDay[key], candidate)
		}
	}
	if weekday, _, _ := demoScheduleSlot(len(teacherIndexes)); weekday != 0 {
		t.Fatal("an undefined course index should not receive a guessed schedule")
	}
}

func TestQuestionBanksCoverSeededPrograms(t *testing.T) {
	for _, code := range []string{"PWEB", "MTK", "BIN", "BD", "BING", "JAR", "DKV", "PM", "MPLB", "PH"} {
		questions := demoQuestionsForSubject(code)
		if len(questions) < 2 {
			t.Errorf("subject %s has too few demo questions", code)
		}
		for index, question := range questions {
			if strings.TrimSpace(question.stem) == "" || len(question.options) < 2 || question.correct < 0 || question.correct >= len(question.options) {
				t.Errorf("subject %s question %d is incomplete", code, index+1)
			}
		}
	}
}

func TestNextISOWeekdayUsesSchoolTimezoneAndMovesForward(t *testing.T) {
	from := date(2026, 12, 14) // Monday in UTC; Jakarta is also Monday.
	nextMonday := nextISOWeekday(from, 1)
	if nextMonday.In(demoSchoolTimezone).Weekday().String() != "Monday" {
		t.Fatalf("expected Monday, got %s", nextMonday.In(demoSchoolTimezone).Weekday())
	}
	if nextMonday.In(demoSchoolTimezone).Day() != 21 {
		t.Fatalf("expected next Monday the 21st, got %s", nextMonday.In(demoSchoolTimezone).Format(time.DateOnly))
	}
	if nextISOWeekday(from, 7).In(demoSchoolTimezone).Weekday().String() != "Sunday" {
		t.Fatal("ISO weekday 7 should be Sunday")
	}
}
