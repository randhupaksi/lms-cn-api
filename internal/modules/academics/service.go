package academics

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/modules/audit"
	"lms-cn-api/internal/modules/users"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/recordid"

	"gorm.io/gorm"
)

type Service struct {
	repository *Repository
	audit      audit.Recorder
}

func NewService(repository *Repository, auditRecorder audit.Recorder) *Service {
	return &Service{repository: repository, audit: auditRecorder}
}

func requireAcademicManager(actor authz.Principal) error {
	return actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin))
}

func mapMutationError(err error, conflictMessage string) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusNotFound, "ACADEMIC_NOT_FOUND", "Data akademik tidak ditemukan")
	}
	return mapWriteError(err, conflictMessage)
}

func mapDeleteError(err error, kind string) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusNotFound, "ACADEMIC_NOT_FOUND", "Data akademik tidak ditemukan")
	}
	if errors.Is(err, ErrHasDependencies) {
		messages := map[string]string{
			"academic_year": "Tahun ajaran masih memiliki kelas atau course dan tidak dapat dihapus. Nonaktifkan tahun ajaran jika masih perlu disimpan.",
			"class_group":   "Kelas masih memiliki course, siswa yang ditetapkan langsung, atau wali kelas dan tidak dapat dihapus.",
			"class_major":   "Jurusan masih digunakan oleh kelas dan tidak dapat dihapus. Nonaktifkan jurusan jika masih perlu menyimpan kelas atau riwayatnya.",
			"subject":       "Mata pelajaran masih digunakan oleh course dan tidak dapat dihapus.",
			"course":        "Course masih memiliki anggota, soal atau ujian, materi, tugas, kuis, pengumuman, atau riwayat. Arsipkan course jika datanya masih diperlukan.",
		}
		return apperror.New(http.StatusConflict, "ACADEMIC_DELETE_BLOCKED", messages[kind])
	}
	return apperror.Wrap(http.StatusInternalServerError, "ACADEMIC_DELETE_FAILED", "Data akademik belum dapat dihapus", err)
}

func (s *Service) CreateAcademicYear(ctx context.Context, actor authz.Principal, request CreateAcademicYearRequest) (AcademicYearResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return AcademicYearResponse{}, err
	}
	startsOn, _ := time.Parse("2006-01-02", request.StartsOn)
	endsOn, _ := time.Parse("2006-01-02", request.EndsOn)
	if endsOn.Before(startsOn) {
		return AcademicYearResponse{}, apperror.New(http.StatusUnprocessableEntity, "INVALID_ACADEMIC_DATES", "Tanggal akhir harus setelah tanggal mulai")
	}
	value := AcademicYear{ID: recordid.New(), Name: strings.TrimSpace(request.Name), StartsOn: startsOn, EndsOn: endsOn, Status: request.Status}
	if err := s.repository.CreateAcademicYear(ctx, &value); err != nil {
		return AcademicYearResponse{}, mapWriteError(err, "Tahun ajaran sudah tersedia")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "academic_year.created", EntityType: "academic_year", EntityID: value.ID})
	return toAcademicYearResponse(value), nil
}

func (s *Service) UpdateAcademicYear(ctx context.Context, actor authz.Principal, id string, request UpdateAcademicYearRequest) (AcademicYearResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return AcademicYearResponse{}, err
	}
	startsOn, _ := time.Parse("2006-01-02", request.StartsOn)
	endsOn, _ := time.Parse("2006-01-02", request.EndsOn)
	if strings.TrimSpace(request.Name) == "" || endsOn.Before(startsOn) {
		return AcademicYearResponse{}, apperror.New(http.StatusUnprocessableEntity, "INVALID_ACADEMIC_DATES", "Nama dan rentang tanggal tahun ajaran harus valid")
	}
	value := AcademicYear{Name: strings.TrimSpace(request.Name), StartsOn: startsOn, EndsOn: endsOn, Status: request.Status}
	updated, err := s.repository.UpdateAcademicYear(ctx, id, value)
	if err != nil {
		return AcademicYearResponse{}, mapMutationError(err, "Tahun ajaran sudah tersedia")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "academic_year.updated", EntityType: "academic_year", EntityID: id})
	return toAcademicYearResponse(updated), nil
}

func (s *Service) DeleteAcademicYear(ctx context.Context, actor authz.Principal, id string) error {
	if err := requireAcademicManager(actor); err != nil {
		return err
	}
	if err := s.repository.DeleteAcademicYear(ctx, id); err != nil {
		return mapDeleteError(err, "academic_year")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "academic_year.deleted", EntityType: "academic_year", EntityID: id})
	return nil
}

func (s *Service) ListAcademicYears(ctx context.Context, actor authz.Principal) ([]AcademicYearResponse, error) {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin), string(users.RoleTeacher)); err != nil {
		return nil, err
	}
	values, err := s.repository.ListAcademicYears(ctx)
	if err != nil {
		return nil, internalReadError(err)
	}
	result := make([]AcademicYearResponse, len(values))
	for i, value := range values {
		result[i] = toAcademicYearResponse(value)
	}
	return result, nil
}

func (s *Service) CreateClassGroup(ctx context.Context, actor authz.Principal, request CreateClassGroupRequest) (ClassGroupResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return ClassGroupResponse{}, err
	}
	yearID, err := recordid.Normalize(strings.TrimSpace(request.AcademicYearID))
	if err != nil {
		return ClassGroupResponse{}, invalidClassGroupFields(map[string]string{"academic_year_id": "Pilih tahun ajaran yang valid."})
	}
	year, err := s.repository.FindAcademicYear(ctx, yearID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ClassGroupResponse{}, invalidClassGroupFields(map[string]string{"academic_year_id": "Tahun ajaran tidak ditemukan."})
		}
		return ClassGroupResponse{}, internalReadError(err)
	}
	major, majorID, classNumber, err := s.classGroupAttributes(ctx, request.GradeLevel, request.MajorID, request.ClassNumber, false)
	if err != nil {
		return ClassGroupResponse{}, err
	}
	name, _ := FormatClassGroupName(request.GradeLevel, major.Code, classNumber)
	value := ClassGroup{
		ID: recordid.New(), AcademicYearID: yearID, AcademicYear: year,
		Name: name, GradeLevel: request.GradeLevel, MajorID: &majorID,
		ClassNumber: &classNumber, Major: major,
	}
	if err := s.repository.CreateClassGroup(ctx, &value); err != nil {
		if errors.Is(err, ErrClassMajorInactive) {
			return ClassGroupResponse{}, invalidClassGroupFields(map[string]string{"major_id": "Jurusan sudah dinonaktifkan. Pilih jurusan yang masih aktif."})
		}
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return ClassGroupResponse{}, duplicateClassGroupError()
		}
		return ClassGroupResponse{}, mapWriteError(err, "Kombinasi kelas sudah digunakan pada tahun ajaran ini.")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "class_group.created", EntityType: "class_group", EntityID: value.ID})
	return toClassGroupResponse(value), nil
}

func (s *Service) UpdateClassGroup(ctx context.Context, actor authz.Principal, id string, request UpdateClassGroupRequest) (ClassGroupResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return ClassGroupResponse{}, err
	}
	existingMajorID, err := s.repository.ClassGroupMajorID(ctx, id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ClassGroupResponse{}, apperror.New(http.StatusNotFound, "ACADEMIC_NOT_FOUND", "Data akademik tidak ditemukan")
		}
		return ClassGroupResponse{}, internalReadError(err)
	}
	allowInactiveMajor := existingMajorID != "" && recordid.Equivalent(existingMajorID, request.MajorID)
	major, majorID, classNumber, err := s.classGroupAttributes(ctx, request.GradeLevel, request.MajorID, request.ClassNumber, allowInactiveMajor)
	if err != nil {
		return ClassGroupResponse{}, err
	}
	name, _ := FormatClassGroupName(request.GradeLevel, major.Code, classNumber)
	value := ClassGroup{
		Name: name, GradeLevel: request.GradeLevel, MajorID: &majorID,
		ClassNumber: &classNumber, Major: major,
	}
	updated, err := s.repository.UpdateClassGroup(ctx, id, value)
	if err != nil {
		if errors.Is(err, ErrClassMajorInactive) {
			return ClassGroupResponse{}, invalidClassGroupFields(map[string]string{"major_id": "Jurusan sudah dinonaktifkan. Pilih jurusan aktif untuk mengganti jurusan kelas."})
		}
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return ClassGroupResponse{}, duplicateClassGroupError()
		}
		return ClassGroupResponse{}, mapMutationError(err, "Kelas dengan nama tersebut sudah tersedia")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "class_group.updated", EntityType: "class_group", EntityID: id})
	return toClassGroupResponse(updated), nil
}

func (s *Service) classGroupAttributes(ctx context.Context, gradeLevel int, rawMajorID string, classNumber int, allowInactiveMajor bool) (ClassMajor, string, int, error) {
	if gradeLevel < 1 || gradeLevel > 12 {
		return ClassMajor{}, "", 0, invalidClassGroupFields(map[string]string{"grade_level": "Pilih tingkat kelas I sampai XII."})
	}
	if classNumber < 1 || int64(classNumber) > 2147483647 {
		return ClassMajor{}, "", 0, invalidClassGroupFields(map[string]string{"class_number": "Nomor rombel harus berupa bilangan positif."})
	}
	majorID, err := recordid.Normalize(strings.TrimSpace(rawMajorID))
	if err != nil {
		return ClassMajor{}, "", 0, invalidClassGroupFields(map[string]string{"major_id": "Pilih jurusan yang valid."})
	}
	var major ClassMajor
	if allowInactiveMajor {
		major, err = s.repository.FindClassMajorRecord(ctx, majorID)
	} else {
		major, err = s.repository.FindClassMajor(ctx, majorID)
	}
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ClassMajor{}, "", 0, invalidClassGroupFields(map[string]string{"major_id": "Jurusan tidak ditemukan atau sudah dinonaktifkan."})
		}
		return ClassMajor{}, "", 0, internalReadError(err)
	}
	if !major.IsActive && !allowInactiveMajor {
		return ClassMajor{}, "", 0, invalidClassGroupFields(map[string]string{"major_id": "Jurusan sudah dinonaktifkan. Pilih jurusan yang masih aktif."})
	}
	return major, major.ID, classNumber, nil
}

func invalidClassGroupFields(fields map[string]string) error {
	fieldErrors := make(map[string][]string, len(fields))
	for field, message := range fields {
		fieldErrors[field] = []string{message}
	}
	return apperror.WithFields(http.StatusUnprocessableEntity, "INVALID_CLASS_GROUP", "Periksa tingkat, jurusan, dan nomor rombel.", fieldErrors)
}

func duplicateClassGroupError() error {
	return apperror.WithFields(http.StatusConflict, "CLASS_GROUP_COMBINATION_EXISTS", "Kombinasi kelas tersebut sudah digunakan pada tahun ajaran ini.", map[string][]string{
		"class_number": {"Tingkat, jurusan, dan nomor rombel sudah dipakai pada tahun ajaran ini."},
	})
}

func (s *Service) DeleteClassGroup(ctx context.Context, actor authz.Principal, id string) error {
	if err := requireAcademicManager(actor); err != nil {
		return err
	}
	if err := s.repository.DeleteClassGroup(ctx, id); err != nil {
		return mapDeleteError(err, "class_group")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "class_group.deleted", EntityType: "class_group", EntityID: id})
	return nil
}

func (s *Service) ListClassGroups(ctx context.Context, actor authz.Principal, yearID string) ([]ClassGroupResponse, error) {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin), string(users.RoleTeacher)); err != nil {
		return nil, err
	}
	values, err := s.repository.ListClassGroups(ctx, yearID)
	if err != nil {
		return nil, internalReadError(err)
	}
	result := make([]ClassGroupResponse, len(values))
	for i, value := range values {
		result[i] = toClassGroupResponse(value)
	}
	return result, nil
}

func (s *Service) ClassGroupFormOptions(ctx context.Context, actor authz.Principal, academicYearID string) (ClassGroupFormOptionsResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return ClassGroupFormOptionsResponse{}, err
	}
	if academicYearID != "" {
		yearID, err := recordid.Normalize(strings.TrimSpace(academicYearID))
		if err != nil {
			return ClassGroupFormOptionsResponse{}, invalidClassGroupFields(map[string]string{"academic_year_id": "Pilih tahun ajaran yang valid."})
		}
		if _, err := s.repository.FindAcademicYear(ctx, yearID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return ClassGroupFormOptionsResponse{}, invalidClassGroupFields(map[string]string{"academic_year_id": "Tahun ajaran tidak ditemukan."})
			}
			return ClassGroupFormOptionsResponse{}, internalReadError(err)
		}
		academicYearID = yearID
	}
	majors, numbers, err := s.repository.ClassGroupFormOptions(ctx, academicYearID)
	if err != nil {
		return ClassGroupFormOptionsResponse{}, internalReadError(err)
	}
	result := ClassGroupFormOptionsResponse{Majors: make([]ClassMajorResponse, 0, len(majors)), ClassNumbers: numbers}
	for _, major := range majors {
		result.Majors = append(result.Majors, toClassMajorResponse(major))
	}
	return result, nil
}

func (s *Service) ClassGroupOverview(ctx context.Context, actor authz.Principal, classGroupID string) (ClassGroupOverviewResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return ClassGroupOverviewResponse{}, err
	}
	data, err := s.repository.FindClassGroupOverview(ctx, classGroupID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return ClassGroupOverviewResponse{}, apperror.New(http.StatusNotFound, "ACADEMIC_NOT_FOUND", "Data akademik tidak ditemukan")
		}
		return ClassGroupOverviewResponse{}, internalReadError(err)
	}

	return toClassGroupOverviewResponse(data), nil
}

func validateHomeroomTeacherID(raw string) (string, error) {
	parsed, err := recordid.Normalize(strings.TrimSpace(raw))
	if err != nil {
		return "", apperror.New(http.StatusUnprocessableEntity, "HOMEROOM_TEACHER_INVALID", "Pilih guru aktif yang valid untuk menjadi wali kelas")
	}
	return parsed, nil
}

func mapHomeroomAssignmentError(err error) error {
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusNotFound, "ACADEMIC_NOT_FOUND", "Data akademik tidak ditemukan")
	}
	if errors.Is(err, ErrInvalidHomeroomTeacher) {
		return apperror.New(http.StatusUnprocessableEntity, "HOMEROOM_TEACHER_INVALID", "Pilih guru aktif yang valid untuk menjadi wali kelas")
	}
	return apperror.Wrap(http.StatusInternalServerError, "HOMEROOM_ASSIGNMENT_FAILED", "Penetapan wali kelas belum dapat disimpan", err)
}

func (s *Service) SetHomeroomTeacher(ctx context.Context, actor authz.Principal, classGroupID, teacherID string) (HomeroomAssignmentResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return HomeroomAssignmentResponse{}, err
	}
	validatedTeacherID, err := validateHomeroomTeacherID(teacherID)
	if err != nil {
		return HomeroomAssignmentResponse{}, err
	}
	teacher, changed, err := s.repository.SetHomeroomTeacher(ctx, classGroupID, validatedTeacherID)
	if err != nil {
		return HomeroomAssignmentResponse{}, mapHomeroomAssignmentError(err)
	}
	if changed {
		audit.RecordBestEffort(ctx, s.audit, audit.Record{
			ActorID: actor.UserID, Action: "class_group.homeroom_assigned", EntityType: "class_group", EntityID: classGroupID,
			Metadata: map[string]any{"teacher_id": validatedTeacherID},
		})
	}
	responseTeacher := toHomeroomTeacherResponse(teacher)
	return HomeroomAssignmentResponse{ClassGroupID: classGroupID, Teacher: &responseTeacher}, nil
}

func (s *Service) UnassignHomeroomTeacher(ctx context.Context, actor authz.Principal, classGroupID string) error {
	if err := requireAcademicManager(actor); err != nil {
		return err
	}
	previousTeacherID, changed, err := s.repository.UnassignHomeroomTeacher(ctx, classGroupID)
	if err != nil {
		return mapHomeroomAssignmentError(err)
	}
	if changed {
		audit.RecordBestEffort(ctx, s.audit, audit.Record{
			ActorID: actor.UserID, Action: "class_group.homeroom_unassigned", EntityType: "class_group", EntityID: classGroupID,
			Metadata: map[string]any{"teacher_id": previousTeacherID},
		})
	}
	return nil
}

func (s *Service) TeacherHomeroom(ctx context.Context, actor authz.Principal) (TeacherHomeroomResponse, error) {
	if err := actor.RequireRole(string(users.RoleTeacher)); err != nil {
		return TeacherHomeroomResponse{}, err
	}
	if strings.TrimSpace(actor.UserID) == "" {
		return TeacherHomeroomResponse{}, apperror.New(http.StatusForbidden, "HOMEROOM_ACCESS_DENIED", "Daftar wali kelas tidak tersedia untuk akun ini")
	}
	data, err := s.repository.FindTeacherHomeroom(ctx, actor.UserID)
	if errors.Is(err, ErrInvalidHomeroomTeacher) {
		return TeacherHomeroomResponse{}, apperror.New(http.StatusForbidden, "HOMEROOM_ACCESS_DENIED", "Daftar wali kelas tidak tersedia untuk akun ini")
	}
	if err != nil {
		return TeacherHomeroomResponse{}, internalReadError(err)
	}
	return toTeacherHomeroomResponse(data), nil
}

func (s *Service) CreateSubject(ctx context.Context, actor authz.Principal, request CreateSubjectRequest) (SubjectResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return SubjectResponse{}, err
	}
	value := Subject{ID: recordid.New(), Code: strings.ToUpper(strings.TrimSpace(request.Code)), Name: strings.TrimSpace(request.Name), IsActive: true}
	if err := s.repository.CreateSubject(ctx, &value); err != nil {
		return SubjectResponse{}, mapWriteError(err, "Mata pelajaran dengan kode atau nama tersebut sudah tersedia")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "subject.created", EntityType: "subject", EntityID: value.ID})
	return toSubjectResponse(value), nil
}

func (s *Service) UpdateSubject(ctx context.Context, actor authz.Principal, id string, request UpdateSubjectRequest) (SubjectResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return SubjectResponse{}, err
	}
	current, err := s.repository.FindSubject(ctx, id)
	if err != nil {
		return SubjectResponse{}, mapMutationError(err, "Mata pelajaran dengan kode atau nama tersebut sudah tersedia")
	}
	value := Subject{Code: strings.ToUpper(strings.TrimSpace(request.Code)), Name: strings.TrimSpace(request.Name), IsActive: current.IsActive}
	if request.IsActive != nil {
		value.IsActive = *request.IsActive
	}
	if value.Code == "" || value.Name == "" {
		return SubjectResponse{}, apperror.New(http.StatusUnprocessableEntity, "INVALID_SUBJECT", "Kode dan nama mata pelajaran wajib diisi")
	}
	updated, err := s.repository.UpdateSubject(ctx, id, value)
	if err != nil {
		return SubjectResponse{}, mapMutationError(err, "Mata pelajaran dengan kode atau nama tersebut sudah tersedia")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "subject.updated", EntityType: "subject", EntityID: id})
	return toSubjectResponse(updated), nil
}

func (s *Service) DeleteSubject(ctx context.Context, actor authz.Principal, id string) error {
	if err := requireAcademicManager(actor); err != nil {
		return err
	}
	if err := s.repository.DeleteSubject(ctx, id); err != nil {
		return mapDeleteError(err, "subject")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "subject.deleted", EntityType: "subject", EntityID: id})
	return nil
}

func (s *Service) ListSubjects(ctx context.Context, actor authz.Principal) ([]SubjectResponse, error) {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin), string(users.RoleTeacher)); err != nil {
		return nil, err
	}
	values, err := s.repository.ListSubjects(ctx)
	if err != nil {
		return nil, internalReadError(err)
	}
	result := make([]SubjectResponse, len(values))
	for i, value := range values {
		result[i] = toSubjectResponse(value)
	}
	return result, nil
}

func (s *Service) CreateCourse(ctx context.Context, actor authz.Principal, request CreateCourseRequest) (CourseResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return CourseResponse{}, err
	}
	value := Course{ID: recordid.New(), AcademicYearID: strings.TrimSpace(request.AcademicYearID), ClassGroupID: request.ClassGroupID, SubjectID: request.SubjectID, Status: "active"}
	if err := s.repository.CreateCourse(ctx, &value); err != nil {
		if errors.Is(err, ErrAcademicYearInactive) {
			return CourseResponse{}, apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_YEAR_INACTIVE", "Pilih tahun ajaran aktif untuk membuat course")
		}
		if errors.Is(err, ErrCourseClassYearMismatch) {
			return CourseResponse{}, apperror.New(http.StatusUnprocessableEntity, "COURSE_CLASS_YEAR_MISMATCH", "Tahun ajaran harus mengikuti kelas yang dipilih")
		}
		if errors.Is(err, ErrSubjectInactive) {
			return CourseResponse{}, apperror.New(http.StatusUnprocessableEntity, "SUBJECT_INACTIVE", "Pilih mata pelajaran yang masih aktif")
		}
		return CourseResponse{}, mapWriteError(err, "Course untuk konteks akademik tersebut sudah tersedia")
	}
	created, err := s.repository.FindCourse(ctx, value.ID)
	if err != nil {
		return CourseResponse{}, internalReadError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "course.created", EntityType: "course", EntityID: value.ID})
	return toCourseResponse(created), nil
}

func (s *Service) UpdateCourse(ctx context.Context, actor authz.Principal, id string, request UpdateCourseRequest) (CourseResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return CourseResponse{}, err
	}
	updated, err := s.repository.UpdateCourse(ctx, id, Course{Status: request.Status})
	if err != nil {
		return CourseResponse{}, mapMutationError(err, "Course untuk konteks akademik tersebut sudah tersedia")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "course.updated", EntityType: "course", EntityID: id})
	return toCourseResponse(updated), nil
}

func (s *Service) DeleteCourse(ctx context.Context, actor authz.Principal, id string) error {
	if err := requireAcademicManager(actor); err != nil {
		return err
	}
	if err := s.repository.DeleteCourse(ctx, id); err != nil {
		return mapDeleteError(err, "course")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "course.deleted", EntityType: "course", EntityID: id})
	return nil
}

type CourseListFilter struct {
	Search         string
	AcademicYearID string
	ClassGroupID   string
	Status         string
}

func (s *Service) ListCourses(ctx context.Context, actor authz.Principal, page pagination.Request, filter CourseListFilter) ([]CourseResponse, int64, error) {
	values, total, err := s.repository.ListCourses(ctx, actor.Role, actor.UserID, page, filter)
	if err != nil {
		return nil, 0, internalReadError(err)
	}
	result := make([]CourseResponse, len(values))
	for i, value := range values {
		result[i] = toCourseResponse(value)
	}
	return result, total, nil
}

func (s *Service) AssignTeachers(ctx context.Context, actor authz.Principal, courseID string, userIDs []string) error {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin)); err != nil {
		return err
	}
	if err := s.repository.ReplaceTeachers(ctx, courseID, userIDs); err != nil {
		return mapAssignmentError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "course.teachers_assigned", EntityType: "course", EntityID: courseID, Metadata: map[string]any{"count": len(userIDs)}})
	return nil
}

func (s *Service) AssignStudents(ctx context.Context, actor authz.Principal, courseID string, userIDs []string) error {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleAdmin)); err != nil {
		return err
	}
	return courseRosterDerivedError()
}

func (s *Service) UpdateTeachers(ctx context.Context, actor authz.Principal, courseID string, request UpdateMembersRequest) error {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleCurriculum), string(users.RoleAdmin)); err != nil {
		return err
	}
	if err := validateMemberDelta(request); err != nil {
		return err
	}
	if err := s.repository.UpdateTeachers(ctx, courseID, request.ExpectedUserIDs, request.AddUserIDs, request.RemoveUserIDs); err != nil {
		return mapAssignmentError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "course.teachers_changed", EntityType: "course", EntityID: courseID, Metadata: map[string]any{"added": len(request.AddUserIDs), "removed": len(request.RemoveUserIDs)}})
	return nil
}

func (s *Service) UpdateStudents(ctx context.Context, actor authz.Principal, courseID string, request UpdateMembersRequest) error {
	if err := actor.RequireRole(string(users.RoleSuperadmin), string(users.RolePrincipal), string(users.RoleAdmin)); err != nil {
		return err
	}
	return courseRosterDerivedError()
}

func courseRosterDerivedError() error {
	return apperror.New(http.StatusConflict, "COURSE_STUDENT_ROSTER_DERIVED", "Peserta siswa mengikuti penempatan rombel pada tahun ajaran aktif. Ubah penempatan siswa melalui Pengguna.")
}

func validateMemberDelta(request UpdateMembersRequest) error {
	if request.ExpectedUserIDs == nil || len(request.ExpectedUserIDs) > 500 || len(request.AddUserIDs) > 500 || len(request.RemoveUserIDs) > 500 || !validMemberIDs(request.ExpectedUserIDs) || !validMemberIDs(request.AddUserIDs) || !validMemberIDs(request.RemoveUserIDs) || intersects(request.AddUserIDs, request.RemoveUserIDs) {
		return apperror.New(http.StatusUnprocessableEntity, "COURSE_MEMBER_CHANGE_INVALID", "Perubahan anggota course tidak valid. Muat ulang daftar anggota lalu coba lagi")
	}
	return nil
}

func (s *Service) CourseMembers(ctx context.Context, actor authz.Principal, courseID string) (CourseMembersResponse, error) {
	if err := s.RequireCourseManager(ctx, actor, courseID); err != nil {
		return CourseMembersResponse{}, err
	}
	teachers, students, err := s.repository.CourseMembers(ctx, courseID)
	if err != nil {
		return CourseMembersResponse{}, internalReadError(err)
	}
	result := CourseMembersResponse{Teachers: make([]users.Response, len(teachers)), Students: make([]users.Response, len(students)), RosterSource: "class_placement"}
	for index, teacher := range teachers {
		result.Teachers[index] = users.ToResponse(teacher)
	}
	for index, student := range students {
		result.Students[index] = users.ToResponse(student)
		if actor.Role == string(users.RoleAdmin) || actor.Role == string(users.RoleSuperadmin) {
			result.Students[index].AssignedClassGroupID = student.ClassGroupID
		}
	}
	if actor.Role == string(users.RoleAdmin) || actor.Role == string(users.RoleSuperadmin) {
		newlyEligible, legacyOnly, err := s.repository.CourseRosterTransition(ctx, courseID)
		if err != nil {
			return CourseMembersResponse{}, internalReadError(err)
		}
		transition := &CourseRosterTransitionResponse{
			NewlyEligible:              make([]users.Response, len(newlyEligible)),
			LegacyMembersWithoutAccess: make([]CourseRosterLegacyMemberResponse, len(legacyOnly)),
		}
		for index, student := range newlyEligible {
			response := users.ToResponse(student)
			response.AssignedClassGroupID = student.ClassGroupID
			transition.NewlyEligible[index] = response
		}
		for index, mismatch := range legacyOnly {
			response := users.ToResponse(mismatch.User)
			response.AssignedClassGroupID = mismatch.User.ClassGroupID
			transition.LegacyMembersWithoutAccess[index] = CourseRosterLegacyMemberResponse{Student: response, Reason: mismatch.Reason}
		}
		result.RosterTransition = transition
	}
	return result, nil
}

func (s *Service) RequireCourseManager(ctx context.Context, actor authz.Principal, courseID string) error {
	if actor.IsSchoolAdmin() {
		return nil
	}
	if !actor.IsTeachingStaff() {
		return apperror.New(http.StatusForbidden, "COURSE_ACCESS_DENIED", "Course tidak tersedia untuk akun ini")
	}
	allowed, err := s.repository.IsTeacherAssigned(ctx, courseID, actor.UserID)
	if err != nil {
		return internalReadError(err)
	}
	if !allowed {
		return apperror.New(http.StatusForbidden, "COURSE_ACCESS_DENIED", "Course tidak tersedia untuk akun ini")
	}
	return nil
}

func (s *Service) RequireCourseStudent(ctx context.Context, actor authz.Principal, courseID string) error {
	if actor.Role != string(users.RoleStudent) {
		return apperror.New(http.StatusForbidden, "COURSE_ACCESS_DENIED", "Course tidak tersedia untuk akun ini")
	}
	allowed, err := s.repository.IsStudentEnrolled(ctx, courseID, actor.UserID)
	if err != nil {
		return internalReadError(err)
	}
	if !allowed {
		return apperror.New(http.StatusForbidden, "COURSE_ACCESS_DENIED", "Course tidak tersedia untuk akun ini")
	}
	return nil
}

func mapWriteError(err error, conflictMessage string) error {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return apperror.New(http.StatusConflict, "ACADEMIC_CONFLICT", conflictMessage)
	}
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return apperror.New(http.StatusUnprocessableEntity, "ACADEMIC_REFERENCE_INVALID", "Relasi akademik tidak valid")
	}
	return apperror.Wrap(http.StatusInternalServerError, "ACADEMIC_WRITE_FAILED", "Gagal menyimpan data akademik", err)
}

func mapAssignmentError(err error) error {
	if errors.Is(err, ErrCourseNotFound) {
		return apperror.New(http.StatusNotFound, "COURSE_NOT_FOUND", "Course tidak ditemukan")
	}
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_MEMBER_INVALID", "Ada pengguna yang tidak aktif atau role-nya tidak sesuai")
	}
	if errors.Is(err, ErrRosterConflict) {
		return apperror.New(http.StatusConflict, "COURSE_ROSTER_CHANGED", "Daftar anggota berubah. Muat ulang sebelum menyimpan lagi")
	}
	if errors.Is(err, ErrLastTeacher) {
		return apperror.New(http.StatusConflict, "COURSE_TEACHER_REQUIRED", "Course harus tetap memiliki sedikitnya satu guru pengelola")
	}
	if errors.Is(err, ErrInvalidMemberChange) {
		return apperror.New(http.StatusUnprocessableEntity, "COURSE_MEMBER_CHANGE_INVALID", "Daftar anggota tidak konsisten. Muat ulang lalu coba lagi")
	}
	if errors.Is(err, ErrStudentRosterDerived) {
		return courseRosterDerivedError()
	}
	return apperror.Wrap(http.StatusInternalServerError, "ASSIGNMENT_FAILED", "Gagal menyimpan assignment", err)
}

func internalReadError(err error) error {
	return apperror.Wrap(http.StatusInternalServerError, "ACADEMIC_READ_FAILED", "Gagal memuat data akademik", err)
}
