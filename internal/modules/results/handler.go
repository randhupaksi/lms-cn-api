package results

import (
	"net/http"

	"lms-cn-api/internal/middleware"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/request"
	"lms-cn-api/pkg/response"

	"github.com/gin-gonic/gin"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) RegisterStaffRoutes(group *gin.RouterGroup) {
	group.GET("", h.listByExam)
	group.GET("/export", h.exportReport)
	group.POST("/exams/:examID/publish", h.publishByExam)
}

func (h *Handler) exportReport(c *gin.Context) {
	filter := ListFilter{ExamID: c.Query("exam_id"), CourseID: c.Query("course_id"), Search: c.Query("search")}
	principal, _ := middleware.Principal(c)
	data, err := h.service.ExportReport(c.Request.Context(), principal, filter)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.WorkbookAttachment(c, "citra-negara-laporan-hasil-ujian.xlsx", data)
}

func (h *Handler) RegisterStudentRoutes(group *gin.RouterGroup) {
	group.GET("", h.listStudent)
}

func (h *Handler) listByExam(c *gin.Context) {
	examID := c.Query("exam_id")
	principal, _ := middleware.Principal(c)
	page := pagination.FromContext(c)
	filter := ListFilter{ExamID: examID, CourseID: c.Query("course_id"), Search: c.Query("search")}
	data, total, err := h.service.ListScoped(c.Request.Context(), principal, filter, page)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.SuccessWithMeta(c, http.StatusOK, "Hasil ujian berhasil dimuat", data, page.Meta(total))
}

func (h *Handler) publishByExam(c *gin.Context) {
	examID, err := request.RequireID(c, "examID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	count, err := h.service.PublishByExam(c.Request.Context(), principal, examID)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Hasil ujian berhasil dipublikasikan", gin.H{"published_count": count})
}

func (h *Handler) listStudent(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	page := pagination.FromContext(c)
	data, total, err := h.service.ListStudent(c.Request.Context(), principal, page, c.Query("search"))
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.SuccessWithMeta(c, http.StatusOK, "Hasil siswa berhasil dimuat", data, page.Meta(total))
}
