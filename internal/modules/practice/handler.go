package practice

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"lms-cn-api/internal/middleware"
	"lms-cn-api/pkg/apperror"
	"lms-cn-api/pkg/pagination"
	"lms-cn-api/pkg/request"
	"lms-cn-api/pkg/response"

	"github.com/gin-gonic/gin"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) RegisterRoutes(group *gin.RouterGroup) {
	group.GET("/workbook/template", h.workbookTemplate)
	group.POST("/workbook/preview", h.previewWorkbook)
	group.GET("", h.list)
	group.POST("", h.create)
	group.GET("/:quizID", h.get)
	group.PUT("/:quizID", h.update)
	group.POST("/:quizID/publish", h.publish)
	group.POST("/:quizID/attempts", h.startAttempt)
	group.GET("/attempts/:attemptID", h.getAttempt)
	group.POST("/attempts/:attemptID/submit", h.submitAttempt)
}

func (h *Handler) workbookTemplate(c *gin.Context) {
	courseID := strings.TrimSpace(c.Query("course_id"))
	principal, _ := middleware.Principal(c)
	workbook, err := h.service.WorkbookTemplate(c.Request.Context(), principal, courseID)
	if err != nil {
		response.FromError(c, err)
		return
	}
	c.Header("Content-Disposition", "attachment; filename=\"citra-negara-template-soal-kuis-latihan.xlsx\"")
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", workbook)
}

func (h *Handler) previewWorkbook(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPracticeWorkbookBytes+(1<<20))
	courseID := strings.TrimSpace(c.PostForm("course_id"))
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		response.FromError(c, apperror.New(http.StatusBadRequest, "PRACTICE_WORKBOOK_FILE_REQUIRED", "Pilih file Excel .xlsx untuk diperiksa"))
		return
	}
	defer file.Close()
	if strings.ToLower(filepath.Ext(header.Filename)) != ".xlsx" {
		response.FromError(c, apperror.New(http.StatusUnprocessableEntity, "PRACTICE_WORKBOOK_INVALID", "File harus berformat .xlsx"))
		return
	}
	if header.Size > maxPracticeWorkbookBytes {
		response.FromError(c, apperror.New(http.StatusRequestEntityTooLarge, "PRACTICE_WORKBOOK_TOO_LARGE", "Ukuran file workbook maksimal 5 MiB"))
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxPracticeWorkbookBytes+1))
	if err != nil || len(data) > maxPracticeWorkbookBytes {
		response.FromError(c, apperror.New(http.StatusRequestEntityTooLarge, "PRACTICE_WORKBOOK_TOO_LARGE", "Ukuran file workbook maksimal 5 MiB"))
		return
	}
	principal, _ := middleware.Principal(c)
	preview, err := h.service.PreviewWorkbook(c.Request.Context(), principal, courseID, data)
	respond(c, http.StatusOK, "Preview soal Kuis Latihan berhasil dibuat", preview, err)
}
func (h *Handler) list(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, total, err := h.service.List(c.Request.Context(), principal, c.Query("course_id"), pagination.FromContext(c))
	if err != nil {
		response.FromError(c, err)
		return
	}
	page := pagination.FromContext(c)
	response.SuccessWithMeta(c, http.StatusOK, "Kuis latihan berhasil dimuat", data, page.Meta(total))
}

func (h *Handler) get(c *gin.Context) {
	id, err := request.RequireID(c, "quizID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.Get(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Kuis latihan berhasil dimuat", data, err)
}

func (h *Handler) create(c *gin.Context) {
	var body WriteRequest
	if err := request.BindJSON(c, &body); err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.Create(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Draft kuis latihan berhasil dibuat", data, err)
}

func (h *Handler) update(c *gin.Context) {
	id, err := request.RequireID(c, "quizID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body WriteRequest
	if err := request.BindJSON(c, &body); err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.Update(c.Request.Context(), principal, id, body)
	respond(c, http.StatusOK, "Draft kuis latihan berhasil diperbarui", data, err)
}

func (h *Handler) publish(c *gin.Context) {
	id, err := request.RequireID(c, "quizID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.Publish(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Kuis latihan berhasil dipublikasikan", nil, err)
}

func (h *Handler) startAttempt(c *gin.Context) {
	id, err := request.RequireID(c, "quizID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.StartAttempt(c.Request.Context(), principal, id)
	respond(c, http.StatusCreated, "Attempt kuis latihan dimulai", data, err)
}

func (h *Handler) getAttempt(c *gin.Context) {
	id, err := request.RequireID(c, "attemptID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.GetAttempt(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Attempt kuis berhasil dimuat", data, err)
}

func (h *Handler) submitAttempt(c *gin.Context) {
	id, err := request.RequireID(c, "attemptID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body SubmitRequest
	if err := request.BindJSON(c, &body); err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.SubmitAttempt(c.Request.Context(), principal, id, body)
	respond(c, http.StatusOK, "Jawaban kuis berhasil dikumpulkan", data, err)
}

func respond(c *gin.Context, status int, message string, data any, err error) {
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, status, message, data)
}
