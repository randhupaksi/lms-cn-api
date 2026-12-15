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
	nis              string
	nisn             string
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
	definitions = append(definitions, demoStudentDefinitions()...)
	return append(definitions, demoUnplacedStudentDefinition())
}

func demoUnplacedStudentDefinition() demoUserDefinition {
	return demoUserDefinition{
		suffix: 37, identifier: "siswa.belum-ditempatkan",
		nis: "CN260028", nisn: "0260000028",
		fullName: "Alya Prameswari", role: users.RoleStudent,
	}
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
			nis: fmt.Sprintf("CN26%04d", index), nisn: fmt.Sprintf("026000%04d", index),
			fullName: fmt.Sprintf("Siswa %02d", index), role: users.RoleStudent,
			previousIDs:      append([]string{fmt.Sprintf("demo.siswa.%02d", index), fmt.Sprintf("siswa.%02d", index)}, previous[suffix]...),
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
		canonicalIdentity := existing.Identifier == definition.identifier && existing.FullName == definition.fullName
		if !legacyIdentifier && !legacyName && !canonicalIdentity {
			return existing, nil
		}
		updates := make(map[string]any, 4)
		if definition.role == users.RoleStudent && existing.Role == users.RoleStudent {
			if existing.NIS == nil || *existing.NIS == "" {
				if definition.nis != "" {
					updates["nis"] = definition.nis
				}
			}
			if existing.NISN == nil || *existing.NISN == "" {
				if definition.nisn != "" {
					updates["nisn"] = definition.nisn
				}
			}
		}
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
		if next, ok := updates["identifier"].(string); ok {
			existing.Identifier = next
		}
		if next, ok := updates["nis"].(string); ok {
			existing.NIS = &next
		}
		if next, ok := updates["nisn"].(string); ok {
			existing.NISN = &next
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
	if definition.role == users.RoleStudent {
		nis, nisn := definition.nis, definition.nisn
		seeded.NIS, seeded.NISN = &nis, &nisn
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
	majors, err := seedDemoClassMajors(tx)
	if err != nil {
		return err
	}

	dataset.classes = demoClassGroupsWithMajors(dataset.year.ID, majors)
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
	return demoClassGroupsWithMajors(academicYearID, demoClassMajorDefinitions())
}

func demoClassGroupsWithMajors(academicYearID string, majorDefinitions []academics.ClassMajor) []academics.ClassGroup {
	majors := make(map[string]academics.ClassMajor, len(majorDefinitions))
	for _, major := range majorDefinitions {
		majors[major.Code] = major
	}
	type definition struct {
		id, grade int
		major     string
		number    int
	}
	definitions := []definition{
		{101, 12, "PPLG", 1}, {102, 12, "PPLG", 2}, {103, 11, "PPLG", 1},
		{104, 10, "PPLG", 1}, {105, 10, "TJKT", 1}, {106, 10, "DKV", 1},
		{107, 10, "PM", 1}, {108, 10, "MPLB", 1}, {109, 10, "PH", 1},
	}
	classes := make([]academics.ClassGroup, 0, len(definitions))
	for _, item := range definitions {
		major, ok := majors[item.major]
		if !ok {
			panic("missing demo class major definition")
		}
		majorID, number := major.ID, item.number
		name, err := academics.FormatClassGroupName(item.grade, major.Code, number)
		if err != nil {
			panic("invalid demo class structure")
		}
		classes = append(classes, academics.ClassGroup{
			ID: seedID(item.id), AcademicYearID: academicYearID, Name: name,
			GradeLevel: item.grade, MajorID: &majorID, ClassNumber: &number,
		})
	}
	return classes
}

func seedDemoClassMajors(tx *gorm.DB) ([]academics.ClassMajor, error) {
	// Resolve by code: migrations may store legacy UUIDs while seedID returns
	// compact record IDs, so demo classes must use the persisted foreign key.
	definitions := demoClassMajorDefinitions()
	majors := make([]academics.ClassMajor, 0, len(definitions))
	for _, definition := range definitions {
		var existing academics.ClassMajor
		err := tx.Where("code = ?", definition.Code).First(&existing).Error
		if err == nil {
			majors = append(majors, existing)
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("read class major %s: %w", definition.Code, err)
		}

		var idOwner academics.ClassMajor
		err = tx.First(&idOwner, "id = ?", definition.ID).Error
		if err == nil {
			if idOwner.Code != definition.Code {
				return nil, fmt.Errorf("demo class major ID %s is already used by %s", definition.ID, idOwner.Code)
			}
			majors = append(majors, idOwner)
			continue
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("check class major ID %s: %w", definition.ID, err)
		}
		if err := tx.Create(&definition).Error; err != nil {
			return nil, fmt.Errorf("create class major %s: %w", definition.Code, err)
		}
		majors = append(majors, definition)
	}
	return majors, nil
}

func demoClassMajorDefinitions() []academics.ClassMajor {
	return []academics.ClassMajor{
		{ID: seedID(120), Code: "PPLG", Name: "Pengembangan Perangkat Lunak dan Gim", IsActive: true},
		{ID: seedID(121), Code: "TJKT", Name: "Teknik Jaringan Komputer dan Telekomunikasi", IsActive: true},
		{ID: seedID(122), Code: "DKV", Name: "Desain Komunikasi Visual", IsActive: true},
		{ID: seedID(123), Code: "PM", Name: "Pemasaran", IsActive: true},
		{ID: seedID(124), Code: "MPLB", Name: "Manajemen Perkantoran dan Layanan Bisnis", IsActive: true},
		{ID: seedID(125), Code: "PH", Name: "Perhotelan", IsActive: true},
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
