package database

import (
	"fmt"
	"time"

	"gorm.io/gorm"
	"lms-cn-api/internal/modules/assignments"
	"lms-cn-api/internal/modules/learning"
	"lms-cn-api/internal/modules/materials"
	"lms-cn-api/internal/modules/practice"
)

func seedDemoLearningContent(tx *gorm.DB, dataset *demoDataset, now time.Time) error {
	for courseIndex := range dataset.courses {
		course := &dataset.courses[courseIndex]
		if err := seedDemoMaterials(tx, course, now); err != nil {
			return err
		}
		if err := seedDemoAssignments(tx, course, now); err != nil {
			return err
		}
		if err := seedDemoAnnouncements(tx, course, now); err != nil {
			return err
		}
		if err := seedDemoPractice(tx, course, now); err != nil {
			return err
		}
	}
	return nil
}

func seedDemoMaterials(tx *gorm.DB, course *demoCourse, now time.Time) error {
	materialsForCourse := demoMaterialsForSubject(course.subject.Name)
	course.materials = make([]materials.Material, 0, len(materialsForCourse))
	for index, definition := range materialsForCourse {
		id := 2000 + course.index*10 + index
		if course.index == 0 {
			id = 1000 + index
		}
		material := materials.Material{
			ID:          seedID(id),
			CourseID:    course.course.ID,
			AuthorID:    course.teachers[0].ID,
			Title:       definition.title,
			Description: definition.description,
			Content:     definition.content,
			Position:    uint(index + 1),
			Status:      definition.status,
		}
		if definition.status == materials.StatusPublished {
			publishedAt := now.AddDate(0, 0, -(16 - index*2))
			material.PublishedAt = &publishedAt
		}
		if err := seedRecord(tx, &material); err != nil {
			return fmt.Errorf("material %s: %w", material.Title, err)
		}
		course.materials = append(course.materials, material)

		if material.Status != materials.StatusPublished {
			continue
		}
		for _, student := range course.students {
			if !demoMaterialCompleted(course.index, student.classNumber, index) {
				continue
			}
			daysAgo := 1 + (course.index+student.classNumber*2+index*3)%13
			progress := materials.Progress{
				MaterialID:  material.ID,
				StudentID:   student.user.ID,
				CompletedAt: now.AddDate(0, 0, -daysAgo),
			}
			if err := seedRecord(tx, &progress); err != nil {
				return fmt.Errorf("material progress for %s: %w", material.Title, err)
			}
		}
	}
	return nil
}

type demoMaterialDefinition struct {
	title       string
	description string
	content     string
	status      string
}

func demoMaterialsForSubject(subject string) []demoMaterialDefinition {
	return []demoMaterialDefinition{
		{
			title:       "Konsep Dasar " + subject,
			description: "Tujuan pembelajaran, istilah kunci, dan gambaran materi.",
			content:     fmt.Sprintf("Materi ini memperkenalkan konsep inti %s. Mulailah dengan memahami istilah penting, hubungan antar konsep, lalu catat contoh yang paling dekat dengan kegiatan sehari-hari.", subject),
			status:      materials.StatusPublished,
		},
		{
			title:       "Contoh dan Pembahasan " + subject,
			description: "Contoh langkah demi langkah untuk menerapkan konsep.",
			content:     fmt.Sprintf("Gunakan contoh pada bagian ini untuk melihat bagaimana konsep %s diterapkan. Periksa setiap langkah, alasan pemilihannya, dan cara memeriksa kembali hasil akhir.", subject),
			status:      materials.StatusPublished,
		},
		{
			title:       "Latihan Mandiri " + subject,
			description: "Pertanyaan refleksi dan latihan sebelum asesmen.",
			content:     fmt.Sprintf("Coba kerjakan latihan %s secara mandiri. Jelaskan alasan di balik jawabanmu, tandai bagian yang belum dipahami, kemudian bandingkan dengan catatan pembelajaran.", subject),
			status:      materials.StatusPublished,
		},
		{
			title:       "Pengayaan " + subject,
			description: "Draf materi lanjutan yang sedang disiapkan pengajar.",
			content:     fmt.Sprintf("Catatan pengayaan %s ini masih disiapkan oleh pengajar dan belum tersedia untuk siswa.", subject),
			status:      materials.StatusDraft,
		},
	}
}

func demoMaterialCompleted(courseIndex, studentPosition, materialIndex int) bool {
	return (courseIndex+studentPosition+materialIndex)%4 != 0
}

func seedDemoAssignments(tx *gorm.DB, course *demoCourse, now time.Time) error {
	definitions := []struct {
		title     string
		brief     string
		status    string
		dueAt     time.Time
		published *time.Time
	}{
		{
			title:     "Proyek Penerapan " + course.subject.Name,
			brief:     fmt.Sprintf("Susun sebuah hasil kerja singkat yang menerapkan konsep %s. Sertakan tujuan, langkah yang dilakukan, dan alasan pemilihan pendekatan.", course.subject.Name),
			status:    assignments.StatusPublished,
			dueAt:     now.AddDate(0, 0, 7),
			published: timePointer(now.AddDate(0, 0, -14)),
		},
		{
			title:     "Refleksi Pembelajaran " + course.subject.Name,
			brief:     fmt.Sprintf("Tuliskan rangkuman konsep %s yang sudah dikuasai dan satu hal yang ingin kamu pelajari lebih lanjut.", course.subject.Name),
			status:    assignments.StatusClosed,
			dueAt:     now.AddDate(0, 0, -7),
			published: timePointer(now.AddDate(0, 0, -20)),
		},
		{
			title:     "Tugas Penguatan " + course.subject.Name,
			brief:     fmt.Sprintf("Jawab pertanyaan penguatan %s dengan menyertakan proses berpikir dan contoh pendukung.", course.subject.Name),
			status:    assignments.StatusPublished,
			dueAt:     now.AddDate(0, 0, -3),
			published: timePointer(now.AddDate(0, 0, -12)),
		},
		{
			title:  "Rencana Presentasi " + course.subject.Name,
			brief:  fmt.Sprintf("Draf arahan presentasi untuk membagikan temuan belajar terkait %s.", course.subject.Name),
			status: assignments.StatusDraft,
			dueAt:  now.AddDate(0, 0, 14),
		},
	}

	course.assignments = make([]assignments.Assignment, 0, len(definitions))
	for index, definition := range definitions {
		id := 1100 + course.index*10 + index
		assignment := assignments.Assignment{
			ID:           seedID(id),
			CourseID:     course.course.ID,
			AuthorID:     course.teachers[0].ID,
			Title:        definition.title,
			Instructions: definition.brief,
			DueAt:        definition.dueAt,
			MaxScore:     100,
			Status:       definition.status,
			PublishedAt:  definition.published,
		}
		if err := seedRecord(tx, &assignment); err != nil {
			return fmt.Errorf("assignment %s: %w", assignment.Title, err)
		}
		course.assignments = append(course.assignments, assignment)
		if index == 3 {
			continue
		}
		if err := seedAssignmentSubmissions(tx, *course, assignment, index, now); err != nil {
			return err
		}
	}
	return nil
}

func seedDemoAnnouncements(tx *gorm.DB, course *demoCourse, now time.Time) error {
	if len(course.teachers) == 0 {
		return nil
	}
	definitions := []struct {
		suffix   int
		title    string
		body     string
		priority string
		status   string
	}{
		{
			suffix:   45000 + course.index*10,
			title:    "Panduan belajar " + course.subject.Name,
			body:     "Mulai dari materi yang sudah dipublikasikan, selesaikan latihan sesuai urutan, lalu gunakan ruang diskusi kelas untuk menanyakan bagian yang belum jelas.",
			priority: "normal",
			status:   learning.AnnouncementPublished,
		},
	}
	if course.index == 0 {
		definitions = append(definitions, struct {
			suffix   int
			title    string
			body     string
			priority string
			status   string
		}{
			suffix:   45001,
			title:    "Pengingat persiapan kuis",
			body:     "Tinjau kembali materi konsep dasar sebelum mencoba kuis latihan. Pengumuman ini masih berupa draf dan belum terlihat oleh siswa.",
			priority: "important",
			status:   learning.AnnouncementDraft,
		})
	}
	for _, definition := range definitions {
		announcement := learning.Announcement{
			ID: seedID(definition.suffix), CourseID: course.course.ID, AuthorID: course.teachers[0].ID,
			Title: definition.title, Body: definition.body, Priority: definition.priority, Status: definition.status,
		}
		if definition.status == learning.AnnouncementPublished {
			publishedAt := now.AddDate(0, 0, -2-course.index%5)
			announcement.PublishedAt = &publishedAt
		}
		if err := seedRecord(tx, &announcement); err != nil {
			return fmt.Errorf("announcement for %s: %w", course.course.Name, err)
		}
	}
	return nil
}

func seedDemoPractice(tx *gorm.DB, course *demoCourse, now time.Time) error {
	if len(course.teachers) == 0 || len(course.questions) == 0 {
		return nil
	}
	definitions := []struct {
		suffix int
		status string
	}{
		{suffix: 40000 + course.index*10, status: practice.StatusPublished},
	}
	if course.index == 0 {
		definitions = append(definitions, struct {
			suffix int
			status string
		}{suffix: 40001, status: practice.StatusDraft})
	}
	for definitionIndex, definition := range definitions {
		quiz := practice.Quiz{
			ID: seedID(definition.suffix), CourseID: course.course.ID, AuthorID: course.teachers[0].ID,
			Title:        "Kuis pemahaman " + course.subject.Name,
			Instructions: "Pilih jawaban terbaik untuk setiap pertanyaan. Kuis ini merupakan materi latihan contoh.",
			Position:     uint(definitionIndex + 1), MaxAttempts: 3, Status: definition.status,
		}
		if len(course.materials) > 0 && course.materials[0].Status == materials.StatusPublished {
			materialID := course.materials[0].ID
			quiz.MaterialID = &materialID
		}
		if definition.status == practice.StatusPublished {
			publishedAt := now.AddDate(0, 0, -5-course.index%4)
			quiz.PublishedAt = &publishedAt
		}
		if err := seedRecord(tx, &quiz); err != nil {
			return fmt.Errorf("practice quiz for %s: %w", course.course.Name, err)
		}
		course.quiz = quiz
		course.quizQuestions = make([]practice.QuizQuestion, 0, 2)
		for questionIndex := 0; questionIndex < min(2, len(course.questions)); questionIndex++ {
			source := course.questions[questionIndex]
			question := practice.QuizQuestion{
				ID:     seedID(41000 + course.index*100 + definitionIndex*10 + questionIndex),
				QuizID: quiz.ID, CourseID: quiz.CourseID, Prompt: source.Stem,
				Explanation: "Periksa kembali alasan di balik pilihanmu dan hubungkan dengan konsep pada materi.",
				Points:      50, Position: uint(questionIndex + 1),
			}
			if err := seedRecord(tx, &question); err != nil {
				return fmt.Errorf("practice question for %s: %w", quiz.Title, err)
			}
			question.Options = make([]practice.QuizOption, 0, len(source.Options))
			for optionIndex, sourceOption := range source.Options {
				option := practice.QuizOption{
					ID:         seedID(42000 + course.index*1000 + definitionIndex*100 + questionIndex*10 + optionIndex),
					QuestionID: question.ID, Content: sourceOption.Content, IsCorrect: sourceOption.IsCorrect,
					Position: uint(optionIndex + 1),
				}
				if err := seedRecord(tx, &option); err != nil {
					return fmt.Errorf("practice option for %s: %w", quiz.Title, err)
				}
				question.Options = append(question.Options, option)
			}
			course.quizQuestions = append(course.quizQuestions, question)
		}
		if definition.status == practice.StatusPublished {
			if err := seedDemoPracticeAttempt(tx, course, quiz, course.quizQuestions, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func seedDemoPracticeAttempt(tx *gorm.DB, course *demoCourse, quiz practice.Quiz, questions []practice.QuizQuestion, now time.Time) error {
	if len(course.students) == 0 || len(questions) == 0 {
		return nil
	}
	student := course.students[0]
	startedAt := now.AddDate(0, 0, -1-course.index%6).Add(-35 * time.Minute)
	submittedAt := startedAt.Add(24 * time.Minute)
	attempt := practice.Attempt{
		ID: seedID(43000 + course.index), QuizID: quiz.ID, CourseID: quiz.CourseID,
		StudentID: student.user.ID, AttemptNumber: 1, Status: practice.AttemptSubmitted,
		MaxScore: 100, StartedAt: startedAt, SubmittedAt: &submittedAt,
	}
	correctCount := 1 + course.index%len(questions)
	score := float64(correctCount * 50)
	attempt.Score = &score
	if err := seedRecord(tx, &attempt); err != nil {
		return fmt.Errorf("practice attempt for %s: %w", quiz.Title, err)
	}
	for questionIndex, question := range questions {
		var selected *practice.QuizOption
		wantCorrect := questionIndex < correctCount
		for optionIndex := range question.Options {
			if question.Options[optionIndex].IsCorrect == wantCorrect {
				selected = &question.Options[optionIndex]
				break
			}
		}
		if selected == nil && len(question.Options) > 0 {
			selected = &question.Options[0]
		}
		if selected == nil {
			return fmt.Errorf("practice quiz %s has a question without options", quiz.Title)
		}
		points := 0.0
		if selected.IsCorrect {
			points = question.Points
		}
		answer := practice.Answer{
			ID: seedID(44000 + course.index*100 + questionIndex), AttemptID: attempt.ID,
			QuestionID: question.ID, SelectedOptionID: &selected.ID,
			IsCorrect: selected.IsCorrect, PointsEarned: points, CreatedAt: submittedAt,
		}
		if err := seedRecord(tx, &answer); err != nil {
			return fmt.Errorf("practice answer for %s: %w", quiz.Title, err)
		}
	}
	return nil
}

func seedAssignmentSubmissions(tx *gorm.DB, course demoCourse, assignment assignments.Assignment, assignmentKind int, now time.Time) error {
	for _, student := range course.students {
		status := demoSubmissionStatus(assignmentKind, student.classNumber)
		if status == "" {
			continue
		}
		submittedAt := demoSubmissionTime(course.index, assignmentKind, student.classNumber, now)
		graderID := course.teachers[0].ID
		score := 58 + float64((student.classNumber*7+course.index*11+assignmentKind*5)%41)
		var scoreValue *float64
		var gradedAt *time.Time
		var gradedBy *string
		feedback := ""
		if status == "graded" || status == "returned" {
			scoreValue = pointer(score)
			gradeTime := submittedAt.Add(time.Duration(2+student.classNumber%5) * time.Hour)
			gradedAt = &gradeTime
			gradedBy = stringPointer(graderID)
			feedback = "Contoh dan alasan sudah tersusun baik. Periksa kembali ketelitian langkah sebelum mengumpulkan tugas berikutnya."
		}
		id := demoSubmissionIDSuffix(course.index, assignmentKind, student.classNumber)
		submission := assignments.Submission{
			ID:           seedID(id),
			AssignmentID: assignment.ID,
			StudentID:    student.user.ID,
			Content:      demoSubmissionContent(course.subject.Name, assignmentKind, student.user.FullName),
			Status:       status,
			Score:        scoreValue,
			Feedback:     feedback,
			SubmittedAt:  submittedAt,
			GradedAt:     gradedAt,
			GradedBy:     gradedBy,
		}
		if err := seedRecord(tx, &submission); err != nil {
			return fmt.Errorf("submission for %s: %w", assignment.Title, err)
		}
	}
	return nil
}

func demoSubmissionIDSuffix(courseIndex, assignmentKind, studentPosition int) int {
	if courseIndex == 0 && assignmentKind == 0 && studentPosition == 0 {
		return 1120
	}
	if courseIndex == 0 && assignmentKind == 1 && studentPosition == 1 {
		return 1121
	}
	return 12000 + courseIndex*100 + assignmentKind*10 + studentPosition
}

func demoSubmissionStatus(kind, studentPosition int) string {
	statuses := [][]string{
		{"submitted", "graded", "returned", "", "submitted", ""},
		{"graded", "graded", "returned", "", "graded", ""},
		{"submitted", "", "graded", "", "returned", ""},
	}
	return statuses[kind][studentPosition%6]
}

func demoSubmissionTime(courseIndex, assignmentKind, studentPosition int, now time.Time) time.Time {
	daysAgo := 1 + (courseIndex+studentPosition*2)%12
	if assignmentKind == 1 {
		daysAgo = 8 + (courseIndex+studentPosition)%8
	}
	if assignmentKind == 2 {
		daysAgo = 4 + (courseIndex+studentPosition)%8
	}
	return now.AddDate(0, 0, -daysAgo).Add(time.Duration((studentPosition+courseIndex)%8) * time.Hour)
}

func demoSubmissionContent(subject string, kind int, studentName string) string {
	work := []string{
		fmt.Sprintf("Saya menyusun contoh penerapan %s, menjelaskan tujuan tiap langkah, lalu memeriksa kembali hasilnya dengan kriteria yang diberikan.", subject),
		fmt.Sprintf("Bagian %s yang paling saya pahami adalah hubungan antara konsep dan contoh. Saya akan berlatih lagi pada langkah yang masih perlu ketelitian.", subject),
		fmt.Sprintf("Saya membandingkan dua cara menyelesaikan latihan %s dan menuliskan alasan mengapa cara yang dipilih lebih sesuai.", subject),
	}
	return fmt.Sprintf("Catatan belajar %s: %s", studentName, work[kind])
}
