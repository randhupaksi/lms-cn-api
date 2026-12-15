package academics

import (
	"fmt"
	"strings"
	"time"
)

type AcademicYear struct {
	ID        string `gorm:"type:char(36);primaryKey"`
	Name      string `gorm:"size:80;uniqueIndex;not null"`
	StartsOn  time.Time
	EndsOn    time.Time
	Status    string `gorm:"size:20;not null"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

type ClassGroup struct {
	ID                string `gorm:"type:char(36);primaryKey"`
	AcademicYearID    string `gorm:"type:char(36);not null"`
	Name              string `gorm:"size:80;not null"`
	GradeLevel        int
	MajorID           *string `gorm:"type:char(36);index"`
	ClassNumber       *int
	HomeroomTeacherID *string `gorm:"type:char(36);index"`
	AcademicYear      AcademicYear
	Major             ClassMajor `gorm:"foreignKey:MajorID"`
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type ClassMajor struct {
	ID        string `gorm:"type:char(36);primaryKey"`
	Code      string `gorm:"size:16;uniqueIndex;not null"`
	Name      string `gorm:"size:120;not null"`
	IsActive  bool   `gorm:"not null;default:true"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FormatClassGroupName is the single label formatter used whenever a class is
// created or edited from its structured attributes.
func FormatClassGroupName(gradeLevel int, majorCode string, classNumber int) (string, error) {
	grades := [...]string{"", "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X", "XI", "XII"}
	if gradeLevel < 1 || gradeLevel >= len(grades) {
		return "", fmt.Errorf("tingkat kelas harus berada pada rentang I–XII")
	}
	majorCode = strings.TrimSpace(majorCode)
	if majorCode == "" {
		return "", fmt.Errorf("kode jurusan wajib dipilih")
	}
	if classNumber < 1 {
		return "", fmt.Errorf("nomor rombel harus berupa bilangan positif")
	}
	return fmt.Sprintf("%s %s %d", grades[gradeLevel], majorCode, classNumber), nil
}

type Subject struct {
	ID        string `gorm:"type:char(36);primaryKey"`
	Code      string `gorm:"size:32;uniqueIndex;not null"`
	Name      string `gorm:"size:120;uniqueIndex;not null"`
	IsActive  bool   `gorm:"not null;default:true"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Course struct {
	ID             string `gorm:"type:char(36);primaryKey"`
	AcademicYearID string `gorm:"type:char(36);not null"`
	ClassGroupID   string `gorm:"type:char(36);not null"`
	SubjectID      string `gorm:"type:char(36);not null"`
	Name           string `gorm:"size:255;not null"`
	Status         string `gorm:"size:20;not null"`
	AcademicYear   AcademicYear
	ClassGroup     ClassGroup
	Subject        Subject
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func canonicalCourseTitle(subjectName, classGroupName string) string {
	subjectName = strings.TrimSpace(subjectName)
	classGroupName = strings.TrimSpace(classGroupName)
	if subjectName == "" || classGroupName == "" {
		return ""
	}
	return subjectName + " · " + classGroupName
}

type CourseTeacher struct {
	CourseID   string `gorm:"type:char(36);primaryKey"`
	TeacherID  string `gorm:"type:char(36);primaryKey"`
	AssignedAt time.Time
}

type CourseStudent struct {
	CourseID   string `gorm:"type:char(36);primaryKey"`
	StudentID  string `gorm:"type:char(36);primaryKey"`
	EnrolledAt time.Time
}
