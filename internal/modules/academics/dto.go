package academics

import (
	"time"

	"lms-cn-api/internal/modules/users"
)

type CreateAcademicYearRequest struct {
	Name     string `json:"name" binding:"required,max=80"`
	StartsOn string `json:"starts_on" binding:"required,datetime=2006-01-02"`
	EndsOn   string `json:"ends_on" binding:"required,datetime=2006-01-02"`
	Status   string `json:"status" binding:"required,oneof=active inactive"`
}

type UpdateAcademicYearRequest struct {
	Name     string `json:"name" binding:"required,max=80"`
	StartsOn string `json:"starts_on" binding:"required,datetime=2006-01-02"`
	EndsOn   string `json:"ends_on" binding:"required,datetime=2006-01-02"`
	Status   string `json:"status" binding:"required,oneof=active inactive"`
}

type CreateClassGroupRequest struct {
	AcademicYearID string `json:"academic_year_id" binding:"required"`
	GradeLevel     int    `json:"grade_level" binding:"required,min=1,max=12"`
	MajorID        string `json:"major_id" binding:"required"`
	ClassNumber    int    `json:"class_number" binding:"required,min=1,max=2147483647"`
}

type UpdateClassGroupRequest struct {
	GradeLevel  int    `json:"grade_level" binding:"required,min=1,max=12"`
	MajorID     string `json:"major_id" binding:"required"`
	ClassNumber int    `json:"class_number" binding:"required,min=1,max=2147483647"`
}

type ClassMajorResponse struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

type CreateClassMajorRequest struct {
	Code string `json:"code" binding:"required,max=16"`
	Name string `json:"name" binding:"required,min=2,max=120"`
}

type UpdateClassMajorRequest struct {
	Code     string `json:"code" binding:"required,max=16"`
	Name     string `json:"name" binding:"required,min=2,max=120"`
	IsActive *bool  `json:"is_active"`
}

type ClassGroupFormOptionsResponse struct {
	Majors       []ClassMajorResponse `json:"majors"`
	ClassNumbers []int                `json:"class_numbers"`
}

type AssignHomeroomTeacherRequest struct {
	TeacherID string `json:"teacher_id" binding:"required"`
}

type CreateSubjectRequest struct {
	Code string `json:"code" binding:"required,max=32"`
	Name string `json:"name" binding:"required,max=120"`
}

type UpdateSubjectRequest struct {
	Code     string `json:"code" binding:"required,max=32"`
	Name     string `json:"name" binding:"required,max=120"`
	IsActive *bool  `json:"is_active"`
}

type CreateCourseRequest struct {
	// AcademicYearID and Name remain optional for older clients. The server derives
	// both from the selected class and subject and rejects a mismatched year.
	AcademicYearID string `json:"academic_year_id"`
	ClassGroupID   string `json:"class_group_id" binding:"required"`
	SubjectID      string `json:"subject_id" binding:"required"`
	Name           string `json:"name"`
}

type UpdateCourseRequest struct {
	// Name is accepted for compatibility but ignored; Course names are derived.
	Name   string `json:"name"`
	Status string `json:"status" binding:"required,oneof=active archived"`
}

type AssignMembersRequest struct {
	UserIDs []string `json:"user_ids" binding:"required,min=1,dive,required"`
}

type UpdateMembersRequest struct {
	ExpectedUserIDs []string `json:"expected_user_ids"`
	AddUserIDs      []string `json:"add_user_ids"`
	RemoveUserIDs   []string `json:"remove_user_ids"`
}

type CourseMembersResponse struct {
	Teachers         []users.Response                `json:"teachers"`
	Students         []users.Response                `json:"students"`
	RosterSource     string                          `json:"roster_source"`
	RosterTransition *CourseRosterTransitionResponse `json:"roster_transition,omitempty"`
}

type CourseRosterTransitionResponse struct {
	NewlyEligible              []users.Response                   `json:"newly_eligible"`
	LegacyMembersWithoutAccess []CourseRosterLegacyMemberResponse `json:"legacy_members_without_access"`
}

type CourseRosterLegacyMemberResponse struct {
	Student users.Response `json:"student"`
	Reason  string         `json:"reason"`
}

type AcademicYearResponse struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	StartsOn time.Time `json:"starts_on"`
	EndsOn   time.Time `json:"ends_on"`
	Status   string    `json:"status"`
}

type ClassGroupResponse struct {
	ID                 string  `json:"id"`
	AcademicYearID     string  `json:"academic_year_id"`
	Name               string  `json:"name"`
	GradeLevel         int     `json:"grade_level"`
	MajorID            *string `json:"major_id,omitempty"`
	MajorCode          string  `json:"major_code,omitempty"`
	MajorName          string  `json:"major_name,omitempty"`
	ClassNumber        *int    `json:"class_number,omitempty"`
	AcademicYearName   string  `json:"academic_year_name,omitempty"`
	AcademicYearStatus string  `json:"academic_year_status,omitempty"`
}

type SubjectResponse struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	IsActive bool   `json:"is_active"`
}

type CourseResponse struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Status       string               `json:"status"`
	AcademicYear AcademicYearResponse `json:"academic_year"`
	ClassGroup   ClassGroupResponse   `json:"class_group"`
	Subject      SubjectResponse      `json:"subject"`
}

type AdministrativeStudentResponse struct {
	ID         string       `json:"id"`
	Identifier string       `json:"identifier"`
	FullName   string       `json:"full_name"`
	Status     users.Status `json:"status"`
}

type HomeroomTeacherResponse struct {
	ID         string       `json:"id"`
	Identifier string       `json:"identifier"`
	FullName   string       `json:"full_name"`
	Role       users.Role   `json:"role"`
	Status     users.Status `json:"status"`
}

type ClassGroupCourseResponse struct {
	Course   CourseResponse                  `json:"course"`
	Teachers []HomeroomTeacherResponse       `json:"teachers"`
	Students []AdministrativeStudentResponse `json:"students"`
}

type ClassGroupOverviewResponse struct {
	ClassGroup      ClassGroupResponse              `json:"class_group"`
	HomeroomTeacher *HomeroomTeacherResponse        `json:"homeroom_teacher"`
	Students        []AdministrativeStudentResponse `json:"students"`
	Courses         []ClassGroupCourseResponse      `json:"courses"`
}

type TeacherHomeroomClassResponse struct {
	ClassGroup ClassGroupResponse              `json:"class_group"`
	Students   []AdministrativeStudentResponse `json:"students"`
}

type TeacherHomeroomResponse struct {
	Classes []TeacherHomeroomClassResponse `json:"classes"`
}

type HomeroomAssignmentResponse struct {
	ClassGroupID string                   `json:"class_group_id"`
	Teacher      *HomeroomTeacherResponse `json:"teacher"`
}

func toAcademicYearResponse(value AcademicYear) AcademicYearResponse {
	return AcademicYearResponse{ID: value.ID, Name: value.Name, StartsOn: value.StartsOn, EndsOn: value.EndsOn, Status: value.Status}
}

func toClassMajorResponse(value ClassMajor) ClassMajorResponse {
	return ClassMajorResponse{ID: value.ID, Code: value.Code, Name: value.Name, IsActive: value.IsActive}
}

func toClassGroupResponse(value ClassGroup) ClassGroupResponse {
	name := value.Name
	majorCode, majorName := "", ""
	if value.MajorID != nil {
		majorCode, majorName = value.Major.Code, value.Major.Name
		if value.ClassNumber != nil && majorCode != "" {
			if canonical, err := FormatClassGroupName(value.GradeLevel, majorCode, *value.ClassNumber); err == nil {
				name = canonical
			}
		}
	}
	return ClassGroupResponse{
		ID: value.ID, AcademicYearID: value.AcademicYearID, Name: name,
		GradeLevel: value.GradeLevel, MajorID: value.MajorID,
		MajorCode: majorCode, MajorName: majorName, ClassNumber: value.ClassNumber,
		AcademicYearName:   value.AcademicYear.Name,
		AcademicYearStatus: value.AcademicYear.Status,
	}
}

func toSubjectResponse(value Subject) SubjectResponse {
	return SubjectResponse{ID: value.ID, Code: value.Code, Name: value.Name, IsActive: value.IsActive}
}

func toCourseResponse(value Course) CourseResponse {
	classGroup := toClassGroupResponse(value.ClassGroup)
	if classGroup.AcademicYearStatus == "" {
		classGroup.AcademicYearStatus = value.AcademicYear.Status
	}
	name := canonicalCourseTitle(value.Subject.Name, value.ClassGroup.Name)
	if name == "" {
		name = value.Name
	}
	return CourseResponse{
		ID: value.ID, Name: name, Status: value.Status,
		AcademicYear: toAcademicYearResponse(value.AcademicYear),
		ClassGroup:   classGroup, Subject: toSubjectResponse(value.Subject),
	}
}

func toAdministrativeStudentResponse(value users.User) AdministrativeStudentResponse {
	return AdministrativeStudentResponse{
		ID: value.ID, Identifier: value.Identifier, FullName: value.FullName, Status: value.Status,
	}
}

func toHomeroomTeacherResponse(value users.User) HomeroomTeacherResponse {
	return HomeroomTeacherResponse{
		ID: value.ID, Identifier: value.Identifier, FullName: value.FullName,
		Role: value.Role, Status: value.Status,
	}
}

func toClassGroupOverviewResponse(data classGroupOverviewData) ClassGroupOverviewResponse {
	result := ClassGroupOverviewResponse{
		ClassGroup: toClassGroupResponse(data.ClassGroup),
		Students:   make([]AdministrativeStudentResponse, 0, len(data.Students)),
		Courses:    make([]ClassGroupCourseResponse, 0, len(data.Courses)),
	}
	if data.HomeroomTeacher != nil {
		teacher := toHomeroomTeacherResponse(*data.HomeroomTeacher)
		result.HomeroomTeacher = &teacher
	}
	for _, student := range data.Students {
		result.Students = append(result.Students, toAdministrativeStudentResponse(student))
	}
	for _, course := range data.Courses {
		courseResult := ClassGroupCourseResponse{
			Course:   toCourseResponse(course),
			Teachers: make([]HomeroomTeacherResponse, 0, len(data.CourseTeachers[course.ID])),
			Students: make([]AdministrativeStudentResponse, 0, len(data.CourseStudents[course.ID])),
		}
		for _, teacher := range data.CourseTeachers[course.ID] {
			courseResult.Teachers = append(courseResult.Teachers, toHomeroomTeacherResponse(teacher))
		}
		for _, student := range data.CourseStudents[course.ID] {
			courseResult.Students = append(courseResult.Students, toAdministrativeStudentResponse(student))
		}
		result.Courses = append(result.Courses, courseResult)
	}
	return result
}

func toTeacherHomeroomResponse(data teacherHomeroomData) TeacherHomeroomResponse {
	result := TeacherHomeroomResponse{Classes: make([]TeacherHomeroomClassResponse, 0, len(data.Classes))}
	for _, classGroup := range data.Classes {
		classResult := TeacherHomeroomClassResponse{
			ClassGroup: toClassGroupResponse(classGroup),
			Students:   make([]AdministrativeStudentResponse, 0, len(data.Students[classGroup.ID])),
		}
		for _, student := range data.Students[classGroup.ID] {
			classResult.Students = append(classResult.Students, toAdministrativeStudentResponse(student))
		}
		result.Classes = append(result.Classes, classResult)
	}
	return result
}
