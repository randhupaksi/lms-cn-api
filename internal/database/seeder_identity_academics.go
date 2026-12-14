package database

import (
	"errors"
	"fmt"
	"time"

	"lms-cn-api/internal/modules/academics"
	"lms-cn-api/internal/modules/users"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type demoUserDefinition struct {
	suffix           int
	identifier       string
	fullName         string
	role             users.Role
	previousIDs      []string
	previousFullName []string
}

func seedDemoUsers(tx *gorm.DB, localPassword string) (demoDataset, error) {
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(localPassword), bcrypt.DefaultCost)
	if err != nil {
		return demoDataset{}, fmt.Errorf("hash demo password: %w", err)
	}

	definitions := demoUserDefinitions()
	seededBySuffix := make(map[int]users.User, len(definitions))
	for _, definition := range definitions {
		seeded, seedErr := seedDemoUser(tx, definition, string(passwordHash))
		if seedErr != nil {
			return demoDataset{}, fmt.Errorf("seed account %d: %w", definition.suffix, seedErr)
		}
		seededBySuffix[definition.suffix] = seeded
	}

	dataset := demoDataset{
		admin:      seededBySuffix[1],
		superadmin: seededBySuffix[6],
		teachers:   make([]users.User, 0, 6),
		students:   make([]demoStudent, 0, len(demoStudentDefinitions())),
	}
	for _, suffix := range []int{2, 3, 4, 5, 8, 31} {
		dataset.teachers = append(dataset.teachers, seededBySuffix[suffix])
	}
	for index, definition := range demoStudentDefinitions() {
		classIndex, classNumber := demoStudentPlacement(index)
		dataset.students = append(dataset.students, demoStudent{
			user:        seededBySuffix[definition.suffix],
			classIndex:  classIndex,
			classNumber: classNumber,
		})
	}
	return dataset, nil
}

func demoUserDefinitions() []demoUserDefinition {
	definitions := []demoUserDefinition{
		{suffix: 1, identifier: "admin", fullName: "Admin Akademik Citra Negara", role: users.RoleAdmin, previousFullName: []string{"Admin Akademik Demo"}},
		{suffix: 2, identifier: "guru.01", fullName: "Rina Maharani", role: users.RoleTeacher, previousIDs: []string{"demo.guru.01", "teacher", "rina.maharani"}, previousFullName: []string{"Guru Demo 01"}},
		{suffix: 3, identifier: "guru.02", fullName: "Adi Pratama", role: users.RoleTeacher, previousIDs: []string{"demo.guru.02", "teacher.adi", "adi.pratama"}, previousFullName: []string{"Guru Demo 02"}},
		{suffix: 4, identifier: "guru.03", fullName: "Sari Wulandari", role: users.RoleTeacher, previousIDs: []string{"demo.guru.03", "sari.wulandari"}, previousFullName: []string{"Guru Demo 03"}},
		{suffix: 5, identifier: "guru.04", fullName: "Budi Santoso", role: users.RoleTeacher, previousIDs: []string{"demo.guru.04", "budi.santoso"}, previousFullName: []string{"Guru Demo 04"}},
		{suffix: 6, identifier: "superadmin.01", fullName: "Arif Wicaksana", role: users.RoleSuperadmin, previousIDs: []string{"demo.superadmin.01", "arif.wicaksana"}, previousFullName: []string{"Superadmin Demo 01"}},
		{suffix: 7, identifier: "admin.02", fullName: "Dewi Kusuma", role: users.RoleAdmin, previousIDs: []string{"demo.admin.02", "dewi.kusuma"}, previousFullName: []string{"Admin Demo 02"}},
		{suffix: 8, identifier: "guru.05", fullName: "Nanda Prasetyo", role: users.RoleTeacher, previousIDs: []string{"demo.guru.05", "nanda.prasetyo"}, previousFullName: []string{"Guru Demo 05"}},
		{suffix: 28, identifier: "kepala.sekolah", fullName: "Kepala Sekolah Citra Negara", role: users.RolePrincipal, previousFullName: []string{"Kepala Sekolah Demo"}},
		{suffix: 29, identifier: "kurikulum", fullName: "Petugas Kurikulum", role: users.RoleCurriculum, previousFullName: []string{"Petugas Kurikulum Demo"}},
		{suffix: 30, identifier: "superadmin", fullName: "Superadmin Citra Negara", role: users.RoleSuperadmin, previousFullName: []string{"Superadmin Demo 02"}},
		{suffix: 31, identifier: "guru.06", fullName: "Guru 06", role: users.RoleTeacher, previousIDs: []string{"demo.guru.06", "guru"}, previousFullName: []string{"Guru Demo 06"}},
	}
	return append(definitions, demoStudentDefinitions()...)
}

func demoStudentDefinitions() []demoUserDefinition {
	previous := map[int][]string{
		10: {"student", "nadia.lestari", "randhu.paksi"},
		11: {"student.andi", "andi.saputra"},
		12: {"student.salsa", "salsa.nuraini"},
		13: {"student.bagas", "bagas.ramadhan"},
		14: {"student.dimas", "dimas.kurniawan"},
		15: {"zahra.aisyah"}, 16: {"raka.pratama"}, 17: {"putri.anggraini"},
		18: {"fajar.hidayat"}, 19: {"intan.permatasari"}, 20: {"reza.maulana"},
		21: {"citra.lestari"}, 22: {"dewi.anggraini"}, 23: {"farhan.akbar"},
		24: {"maya.safitri"}, 25: {"ilham.fauzi"}, 26: {"nabila.putri"},
		27: {"yusuf.ramadhan"}, 32: {"siswa"}, 9: {"alya.ramadhani"},
	}
	definitions := make([]demoUserDefinition, 0, 27)
	for index := 1; index <= 27; index++ {
		suffix := 9 + index
		if index == 19 {
			suffix = 32
		} else if index == 20 {
			suffix = 9
		} else if index >= 21 {
			suffix = 19 + index
		}
		definitions = append(definitions, demoUserDefinition{
			suffix: suffix, identifier: fmt.Sprintf("siswa.%02d", index),
			fullName: fmt.Sprintf("Siswa %02d", index), role: users.RoleStudent,
			previousIDs:      append([]string{fmt.Sprintf("demo.siswa.%02d", index)}, previous[suffix]...),
			previousFullName: []string{fmt.Sprintf("Siswa Demo %02d", index)},
		})
	}
	return definitions
}

func seedDemoUser(tx *gorm.DB, definition demoUserDefinition, passwordHash string) (users.User, error) {
	id := seedID(definition.suffix)
	var existing users.User
	err := tx.First(&existing, "id = ?", id).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return users.User{}, err
	}
	if err == nil {
		// Preserve account governance and changed credentials across development restarts.
		legacyIdentifier := false
		for _, previousID := range definition.previousIDs {
			legacyIdentifier = legacyIdentifier || existing.Identifier == previousID
		}
		legacyName := false
		for _, previousName := range definition.previousFullName {
			legacyName = legacyName || existing.FullName == previousName
		}
		if !legacyIdentifier && !legacyName {
			return existing, nil
		}
		updates := make(map[string]any, 2)
		if legacyIdentifier && existing.Identifier != definition.identifier {
			var conflicting users.User
			conflictErr := tx.Where("identifier = ? AND id <> ?", definition.identifier, id).First(&conflicting).Error
			if conflictErr == nil {
				return users.User{}, fmt.Errorf("seed login identifier %q is already in use", definition.identifier)
			}
			if !errors.Is(conflictErr, gorm.ErrRecordNotFound) {
				return users.User{}, conflictErr
			}
			updates["identifier"] = definition.identifier
		}
		if legacyName {
			updates["full_name"] = definition.fullName
		}
		if len(updates) > 0 {
			if updateErr := tx.Model(&existing).Updates(updates).Error; updateErr != nil {
				return users.User{}, updateErr
			}
		}
		if legacyIdentifier {
			existing.Identifier = definition.identifier
		}
		if legacyName {
			existing.FullName = definition.fullName
		}
		return existing, nil
	}

	var conflicting users.User
	conflictErr := tx.Where("identifier = ?", definition.identifier).First(&conflicting).Error
	if conflictErr == nil {
		return users.User{}, fmt.Errorf("seed login identifier %q is already in use", definition.identifier)
	}
	if !errors.Is(conflictErr, gorm.ErrRecordNotFound) {
		return users.User{}, conflictErr
	}

	seeded := users.User{
		ID:                 id,
		Identifier:         definition.identifier,
		FullName:           definition.fullName,
		Role:               definition.role,
		Status:             users.StatusActive,
		PasswordHash:       passwordHash,
		MustChangePassword: false,
	}
	if createErr := tx.Create(&seeded).Error; createErr != nil {
		return users.User{}, createErr
	}
	return seeded, nil
}

func seedDemoAcademics(tx *gorm.DB, dataset *demoDataset, now time.Time) error {
	schoolNow := now.Add(7 * time.Hour)
	startYear := schoolNow.Year()
	if schoolNow.Month() < time.July {
		startYear--
	}
	dataset.year = academics.AcademicYear{
		ID:       seedID(100),
		Name:     fmt.Sprintf("%d/%d", startYear, startYear+1),
		StartsOn: date(startYear, time.July, 1),
		EndsOn:   date(startYear+1, time.June, 30),
		Status:   "active",
	}
	if err := seedRecord(tx, &dataset.year); err != nil {
		return fmt.Errorf("academic year: %w", err)
	}

	dataset.classes = demoClassGroups(dataset.year.ID)
	for index := range dataset.classes {
		if err := seedRecord(tx, &dataset.classes[index]); err != nil {
			return fmt.Errorf("class group %s: %w", dataset.classes[index].Name, err)
		}
	}
	for index := range dataset.students {
		student := &dataset.students[index]
		if student.user.ClassGroupID != nil {
			continue
		}
		classGroupID := dataset.classes[student.classIndex].ID
		if err := tx.Model(&users.User{}).Where("id = ? AND class_group_id IS NULL", student.user.ID).Update("class_group_id", classGroupID).Error; err != nil {
			return fmt.Errorf("place student %s: %w", student.user.Identifier, err)
		}
		student.user.ClassGroupID = &classGroupID
	}

	dataset.subjects = demoSubjectDefinitions()
	for index := range dataset.subjects {
		if err := seedRecord(tx, &dataset.subjects[index]); err != nil {
			return fmt.Errorf("subject %s: %w", dataset.subjects[index].Code, err)
		}
	}

	type courseDefinition struct {
		id             int
		classIndex     int
		subjectIndex   int
		teacherIndexes []int
	}
	courseDefinitions := []courseDefinition{
		{id: 120, classIndex: 0, subjectIndex: 0, teacherIndexes: []int{0, 1}},
		{id: 121, classIndex: 0, subjectIndex: 1, teacherIndexes: []int{0}},
		{id: 123, classIndex: 0, subjectIndex: 2, teacherIndexes: []int{2}},
		{id: 122, classIndex: 1, subjectIndex: 2, teacherIndexes: []int{1}},
		{id: 124, classIndex: 1, subjectIndex: 0, teacherIndexes: []int{2}},
		{id: 125, classIndex: 1, subjectIndex: 3, teacherIndexes: []int{1, 3}},
		{id: 126, classIndex: 2, subjectIndex: 0, teacherIndexes: []int{3}},
		{id: 127, classIndex: 2, subjectIndex: 3, teacherIndexes: []int{3}},
		{id: 128, classIndex: 2, subjectIndex: 4, teacherIndexes: []int{0}},
		{id: 129, classIndex: 3, subjectIndex: 0, teacherIndexes: []int{0, 1}},
		{id: 130, classIndex: 4, subjectIndex: 5, teacherIndexes: []int{3}},
		{id: 131, classIndex: 5, subjectIndex: 6, teacherIndexes: []int{2}},
		{id: 132, classIndex: 6, subjectIndex: 7, teacherIndexes: []int{4}},
		{id: 133, classIndex: 7, subjectIndex: 8, teacherIndexes: []int{5}},
		{id: 134, classIndex: 8, subjectIndex: 9, teacherIndexes: []int{0}},
	}
	dataset.courses = make([]demoCourse, 0, len(courseDefinitions))
	for index, definition := range courseDefinitions {
		classGroup := dataset.classes[definition.classIndex]
		subject := dataset.subjects[definition.subjectIndex]
		course := academics.Course{
			ID:             seedID(definition.id),
			AcademicYearID: dataset.year.ID,
			ClassGroupID:   classGroup.ID,
			SubjectID:      subject.ID,
			Name:           fmt.Sprintf("%s · %s", subject.Name, classGroup.Name),
			Status:         "active",
		}
		if err := seedRecord(tx, &course); err != nil {
			return fmt.Errorf("course %s: %w", course.Name, err)
		}
		seededCourse := demoCourse{index: index, class: classGroup, subject: subject, course: course}
		for _, teacherIndex := range definition.teacherIndexes {
			teacher := dataset.teachers[teacherIndex]
			seededCourse.teachers = append(seededCourse.teachers, teacher)
			membership := academics.CourseTeacher{CourseID: course.ID, TeacherID: teacher.ID, AssignedAt: now.AddDate(0, 0, -30)}
			if err := seedRecord(tx, &membership); err != nil {
				return fmt.Errorf("teacher membership in %s: %w", course.Name, err)
			}
		}
		for _, student := range dataset.students {
			if student.classIndex != definition.classIndex || student.user.Status != users.StatusActive || student.user.Role != users.RoleStudent || student.user.ClassGroupID == nil || *student.user.ClassGroupID != classGroup.ID {
				continue
			}
			seededCourse.students = append(seededCourse.students, student)
		}
		dataset.courses = append(dataset.courses, seededCourse)
	}
	return nil
}

func demoSubjectDefinitions() []academics.Subject {
	return []academics.Subject{
		{ID: seedID(110), Code: "PWEB", Name: "Pemrograman Web"},
		{ID: seedID(111), Code: "MTK", Name: "Matematika Terapan"},
		{ID: seedID(112), Code: "BIN", Name: "Bahasa Indonesia"},
		{ID: seedID(113), Code: "BD", Name: "Basis Data"},
		{ID: seedID(114), Code: "BING", Name: "Bahasa Inggris"},
		{ID: seedID(115), Code: "JAR", Name: "Dasar Jaringan Digital"},
		{ID: seedID(116), Code: "DKV", Name: "Desain Visual Digital"},
		{ID: seedID(117), Code: "PM", Name: "Pemasaran Digital"},
		{ID: seedID(118), Code: "MPLB", Name: "Administrasi Bisnis"},
		{ID: seedID(119), Code: "PH", Name: "Layanan Perhotelan"},
	}
}

func demoClassGroups(academicYearID string) []academics.ClassGroup {
	return []academics.ClassGroup{
		{ID: seedID(101), AcademicYearID: academicYearID, Name: "XII PPLG 1", GradeLevel: 12},
		{ID: seedID(102), AcademicYearID: academicYearID, Name: "XII PPLG 2", GradeLevel: 12},
		{ID: seedID(103), AcademicYearID: academicYearID, Name: "XI PPLG 1", GradeLevel: 11},
		{ID: seedID(104), AcademicYearID: academicYearID, Name: "X PPLG 1", GradeLevel: 10},
		{ID: seedID(105), AcademicYearID: academicYearID, Name: "X TJKT 1", GradeLevel: 10},
		{ID: seedID(106), AcademicYearID: academicYearID, Name: "X DKV 1", GradeLevel: 10},
		{ID: seedID(107), AcademicYearID: academicYearID, Name: "X PM 1", GradeLevel: 10},
		{ID: seedID(108), AcademicYearID: academicYearID, Name: "X MPLB 1", GradeLevel: 10},
		{ID: seedID(109), AcademicYearID: academicYearID, Name: "X PH 1", GradeLevel: 10},
	}
}

func demoStudentPlacement(index int) (classIndex, classNumber int) {
	switch {
	case index < 5:
		return 0, index
	case index < 7:
		return 1, index - 5
	case index < 9:
		return 2, index - 7
	default:
		return 3 + (index-9)/3, (index - 9) % 3
	}
}
