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

	"github.com/google/uuid"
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
			"class_group":   "Kelas masih digunakan oleh course dan tidak dapat dihapus.",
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
	value := AcademicYear{ID: uuid.NewString(), Name: strings.TrimSpace(request.Name), StartsOn: startsOn, EndsOn: endsOn, Status: request.Status}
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
	value := ClassGroup{ID: uuid.NewString(), AcademicYearID: request.AcademicYearID, Name: strings.TrimSpace(request.Name), GradeLevel: request.GradeLevel}
	if err := s.repository.CreateClassGroup(ctx, &value); err != nil {
		return ClassGroupResponse{}, mapWriteError(err, "Kelas sudah tersedia pada tahun ajaran ini")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "class_group.created", EntityType: "class_group", EntityID: value.ID})
	return toClassGroupResponse(value), nil
}

func (s *Service) UpdateClassGroup(ctx context.Context, actor authz.Principal, id string, request UpdateClassGroupRequest) (ClassGroupResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return ClassGroupResponse{}, err
	}
	value := ClassGroup{Name: strings.TrimSpace(request.Name), GradeLevel: request.GradeLevel}
	if value.Name == "" {
		return ClassGroupResponse{}, apperror.New(http.StatusUnprocessableEntity, "INVALID_CLASS_GROUP", "Nama kelas wajib diisi")
	}
	updated, err := s.repository.UpdateClassGroup(ctx, id, value)
	if err != nil {
		return ClassGroupResponse{}, mapMutationError(err, "Kelas dengan nama tersebut sudah tersedia")
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "class_group.updated", EntityType: "class_group", EntityID: id})
	return toClassGroupResponse(updated), nil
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

func (s *Service) CreateSubject(ctx context.Context, actor authz.Principal, request CreateSubjectRequest) (SubjectResponse, error) {
	if err := requireAcademicManager(actor); err != nil {
		return SubjectResponse{}, err
	}
	value := Subject{ID: uuid.NewString(), Code: strings.ToUpper(strings.TrimSpace(request.Code)), Name: strings.TrimSpace(request.Name)}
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
	value := Subject{Code: strings.ToUpper(strings.TrimSpace(request.Code)), Name: strings.TrimSpace(request.Name)}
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
	value := Course{ID: uuid.NewString(), AcademicYearID: request.AcademicYearID, ClassGroupID: request.ClassGroupID, SubjectID: request.SubjectID, Name: strings.TrimSpace(request.Name), Status: "active"}
	if err := s.repository.CreateCourse(ctx, &value); err != nil {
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
	name := strings.TrimSpace(request.Name)
	if name == "" {
		return CourseResponse{}, apperror.New(http.StatusUnprocessableEntity, "INVALID_COURSE", "Nama course wajib diisi")
	}
	updated, err := s.repository.UpdateCourse(ctx, id, Course{Name: name, Status: request.Status})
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

func (s *Service) ListCourses(ctx context.Context, actor authz.Principal, page pagination.Request, searches ...string) ([]CourseResponse, int64, error) {
	values, total, err := s.repository.ListCourses(ctx, actor.Role, actor.UserID, page, searches...)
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
	if err := s.repository.ReplaceStudents(ctx, courseID, userIDs); err != nil {
		return mapAssignmentError(err)
	}
	audit.RecordBestEffort(ctx, s.audit, audit.Record{ActorID: actor.UserID, Action: "course.students_assigned", EntityType: "course", EntityID: courseID, Metadata: map[string]any{"count": len(userIDs)}})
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
	result := CourseMembersResponse{Teachers: make([]users.Response, len(teachers)), Students: make([]users.Response, len(students))}
	for index, teacher := range teachers {
		result.Teachers[index] = users.ToResponse(teacher)
	}
	for index, student := range students {
		result.Students[index] = users.ToResponse(student)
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
	if errors.Is(err, ErrNotFound) {
		return apperror.New(http.StatusUnprocessableEntity, "ASSIGNMENT_MEMBER_INVALID", "Ada pengguna yang tidak aktif atau role-nya tidak sesuai")
	}
	return apperror.Wrap(http.StatusInternalServerError, "ASSIGNMENT_FAILED", "Gagal menyimpan assignment", err)
}

func internalReadError(err error) error {
	return apperror.Wrap(http.StatusInternalServerError, "ACADEMIC_READ_FAILED", "Gagal memuat data akademik", err)
}
