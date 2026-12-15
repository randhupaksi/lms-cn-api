package academics

import (
	"context"
	"net/http"

	"lms-cn-api/internal/authz"
	"lms-cn-api/internal/middleware"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/request"
	"lms-cn-api/pkg/response"

	"github.com/gin-gonic/gin"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) RegisterRoutes(api *gin.RouterGroup) {
	api.GET("/academic-structure/workbook/template", h.structureWorkbookTemplate)
	api.POST("/academic-structure/workbook/import", h.importAcademicStructureWorkbook)
	api.GET("/academic-years", h.listAcademicYears)
	api.POST("/academic-years", h.createAcademicYear)
	api.PUT("/academic-years/:academicYearID", h.updateAcademicYear)
	api.DELETE("/academic-years/:academicYearID", h.deleteAcademicYear)
	api.GET("/class-majors", h.listClassMajors)
	api.POST("/class-majors", h.createClassMajor)
	api.PUT("/class-majors/:classMajorID", h.updateClassMajor)
	api.DELETE("/class-majors/:classMajorID", h.deleteClassMajor)
	api.GET("/class-groups", h.listClassGroups)
	api.GET("/class-groups/form-options", h.classGroupFormOptions)
	api.GET("/class-groups/:classGroupID/overview", h.classGroupOverview)
	api.POST("/class-groups", h.createClassGroup)
	api.PUT("/class-groups/:classGroupID", h.updateClassGroup)
	api.DELETE("/class-groups/:classGroupID", h.deleteClassGroup)
	api.PUT("/class-groups/:classGroupID/homeroom", h.setHomeroomTeacher)
	api.DELETE("/class-groups/:classGroupID/homeroom", h.unassignHomeroomTeacher)
	api.GET("/teacher/homeroom", h.teacherHomeroom)
	api.GET("/subjects", h.listSubjects)
	api.POST("/subjects", h.createSubject)
	api.PUT("/subjects/:subjectID", h.updateSubject)
	api.DELETE("/subjects/:subjectID", h.deleteSubject)
	api.GET("/courses", h.listCourses)
	api.POST("/courses", h.createCourse)
	api.GET("/courses/workbook/template", h.courseWorkbookTemplate)
	api.POST("/courses/workbook/import", h.importCourseWorkbook)
	api.PUT("/courses/:courseID", h.updateCourse)
	api.DELETE("/courses/:courseID", h.deleteCourse)
	api.GET("/courses/:courseID/members", h.courseMembers)
	api.PUT("/courses/:courseID/teachers", h.assignTeachers)
	api.PUT("/courses/:courseID/students", h.assignStudents)
	api.PATCH("/courses/:courseID/teachers", h.updateTeachers)
	api.PATCH("/courses/:courseID/students", h.updateStudents)
}

func (h *Handler) structureWorkbookTemplate(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.StructureWorkbookTemplate(principal)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.WorkbookAttachment(c, "citra-negara-template-struktur-akademik.xlsx", data)
}

func (h *Handler) courseMembers(c *gin.Context) {
	courseID, err := request.RequireID(c, "courseID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.CourseMembers(c.Request.Context(), principal, courseID)
	respond(c, http.StatusOK, "Anggota course berhasil dimuat", data, err)
}

func (h *Handler) listAcademicYears(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListAcademicYears(c.Request.Context(), principal)
	respond(c, http.StatusOK, "Tahun ajaran berhasil dimuat", data, err)
}

func (h *Handler) createAcademicYear(c *gin.Context) {
	var body CreateAcademicYearRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.CreateAcademicYear(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Tahun ajaran berhasil dibuat", data, err)
}

func (h *Handler) updateAcademicYear(c *gin.Context) {
	id, err := request.RequireID(c, "academicYearID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body UpdateAcademicYearRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.UpdateAcademicYear(c.Request.Context(), principal, id, body)
	respond(c, http.StatusOK, "Tahun ajaran berhasil diperbarui", data, err)
}

func (h *Handler) deleteAcademicYear(c *gin.Context) {
	id, err := request.RequireID(c, "academicYearID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.DeleteAcademicYear(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Tahun ajaran berhasil dihapus", nil, err)
}

func (h *Handler) listClassGroups(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListClassGroups(c.Request.Context(), principal, c.Query("academic_year_id"))
	respond(c, http.StatusOK, "Kelas berhasil dimuat", data, err)
}

func (h *Handler) listClassMajors(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListClassMajors(c.Request.Context(), principal)
	respond(c, http.StatusOK, "Jurusan berhasil dimuat", data, err)
}

func (h *Handler) createClassMajor(c *gin.Context) {
	var body CreateClassMajorRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.CreateClassMajor(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Jurusan berhasil dibuat", data, err)
}

func (h *Handler) updateClassMajor(c *gin.Context) {
	id, err := request.RequireID(c, "classMajorID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body UpdateClassMajorRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.UpdateClassMajor(c.Request.Context(), principal, id, body)
	respond(c, http.StatusOK, "Jurusan berhasil diperbarui", data, err)
}

func (h *Handler) deleteClassMajor(c *gin.Context) {
	id, err := request.RequireID(c, "classMajorID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.DeleteClassMajor(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Jurusan berhasil dihapus", nil, err)
}

func (h *Handler) classGroupFormOptions(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ClassGroupFormOptions(c.Request.Context(), principal, c.Query("academic_year_id"))
	respond(c, http.StatusOK, "Pilihan kelas berhasil dimuat", data, err)
}

func (h *Handler) classGroupOverview(c *gin.Context) {
	id, err := request.RequireID(c, "classGroupID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.ClassGroupOverview(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Ringkasan kelas berhasil dimuat", data, err)
}

func (h *Handler) setHomeroomTeacher(c *gin.Context) {
	id, err := request.RequireID(c, "classGroupID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body AssignHomeroomTeacherRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.SetHomeroomTeacher(c.Request.Context(), principal, id, body.TeacherID)
	respond(c, http.StatusOK, "Wali kelas berhasil ditetapkan", data, err)
}

func (h *Handler) unassignHomeroomTeacher(c *gin.Context) {
	id, err := request.RequireID(c, "classGroupID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.UnassignHomeroomTeacher(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Wali kelas berhasil dihapus", nil, err)
}

func (h *Handler) teacherHomeroom(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.TeacherHomeroom(c.Request.Context(), principal)
	respond(c, http.StatusOK, "Daftar wali kelas berhasil dimuat", data, err)
}

func (h *Handler) createClassGroup(c *gin.Context) {
	var body CreateClassGroupRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.CreateClassGroup(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Kelas berhasil dibuat", data, err)
}

func (h *Handler) updateClassGroup(c *gin.Context) {
	id, err := request.RequireID(c, "classGroupID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body UpdateClassGroupRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.UpdateClassGroup(c.Request.Context(), principal, id, body)
	respond(c, http.StatusOK, "Kelas berhasil diperbarui", data, err)
}

func (h *Handler) deleteClassGroup(c *gin.Context) {
	id, err := request.RequireID(c, "classGroupID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.DeleteClassGroup(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Kelas berhasil dihapus", nil, err)
}

func (h *Handler) listSubjects(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListSubjects(c.Request.Context(), principal)
	respond(c, http.StatusOK, "Mata pelajaran berhasil dimuat", data, err)
}

func (h *Handler) createSubject(c *gin.Context) {
	var body CreateSubjectRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.CreateSubject(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Mata pelajaran berhasil dibuat", data, err)
}

func (h *Handler) updateSubject(c *gin.Context) {
	id, err := request.RequireID(c, "subjectID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body UpdateSubjectRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.UpdateSubject(c.Request.Context(), principal, id, body)
	respond(c, http.StatusOK, "Mata pelajaran berhasil diperbarui", data, err)
}

func (h *Handler) deleteSubject(c *gin.Context) {
	id, err := request.RequireID(c, "subjectID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.DeleteSubject(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Mata pelajaran berhasil dihapus", nil, err)
}

func (h *Handler) listCourses(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	page := pagination.FromContext(c)
	data, total, err := h.service.ListCourses(c.Request.Context(), principal, page, CourseListFilter{
		Search:         c.Query("search"),
		AcademicYearID: c.Query("academic_year_id"),
		ClassGroupID:   c.Query("class_group_id"),
		Status:         c.Query("status"),
	})
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.SuccessWithMeta(c, http.StatusOK, "Course berhasil dimuat", data, page.Meta(total))
}

func (h *Handler) createCourse(c *gin.Context) {
	var body CreateCourseRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.CreateCourse(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Course berhasil dibuat", data, err)
}

func (h *Handler) updateCourse(c *gin.Context) {
	id, err := request.RequireID(c, "courseID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body UpdateCourseRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.UpdateCourse(c.Request.Context(), principal, id, body)
	respond(c, http.StatusOK, "Course berhasil diperbarui", data, err)
}

func (h *Handler) deleteCourse(c *gin.Context) {
	id, err := request.RequireID(c, "courseID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.DeleteCourse(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Course berhasil dihapus", nil, err)
}

func (h *Handler) assignTeachers(c *gin.Context) {
	h.assignMembers(c, h.service.AssignTeachers, "Assignment guru berhasil diperbarui")
}

func (h *Handler) assignStudents(c *gin.Context) {
	h.assignMembers(c, h.service.AssignStudents, "Peserta course berhasil diperbarui")
}

func (h *Handler) updateTeachers(c *gin.Context) {
	h.updateMembers(c, h.service.UpdateTeachers, "Guru course berhasil diperbarui")
}

func (h *Handler) updateStudents(c *gin.Context) {
	h.updateMembers(c, h.service.UpdateStudents, "Siswa course berhasil diperbarui")
}

func (h *Handler) updateMembers(c *gin.Context, action func(ctx context.Context, actor authz.Principal, courseID string, request UpdateMembersRequest) error, message string) {
	courseID, err := request.RequireID(c, "courseID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body UpdateMembersRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	if err := action(c.Request.Context(), principal, courseID, body); err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, message, nil)
}

func (h *Handler) assignMembers(c *gin.Context, action func(ctx context.Context, actor authz.Principal, courseID string, userIDs []string) error, message string) {
	courseID, err := request.RequireID(c, "courseID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body AssignMembersRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	if err := action(c.Request.Context(), principal, courseID, body.UserIDs); err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, message, nil)
}

func bind(c *gin.Context, target any) bool {
	if err := request.BindJSON(c, target); err != nil {
		response.FromError(c, err)
		return false
	}
	return true
}

func respond(c *gin.Context, status int, message string, data any, err error) {
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, status, message, data)
}
