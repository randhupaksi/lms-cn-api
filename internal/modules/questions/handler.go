package questions

import (
	"errors"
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
	group.GET("", h.list)
	group.POST("", h.create)
	group.GET("/workbook/template", h.workbookTemplate)
	group.POST("/workbook/preview", h.previewWorkbook)
	group.POST("/workbook/import", h.importWorkbook)
	group.PUT("/:questionID", h.update)
	group.DELETE("/:questionID", h.archive)
}

func (h *Handler) workbookTemplate(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.WorkbookTemplate(principal)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.WorkbookAttachment(c, "citra-negara-question-template.xlsx", data)
}

func (h *Handler) previewWorkbook(c *gin.Context) {
	courseID, data, err := readQuestionWorkbookUpload(c)
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	preview, err := h.service.PreviewWorkbook(c.Request.Context(), principal, courseID, data)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Preview workbook soal berhasil diperiksa", preview)
}

func (h *Handler) importWorkbook(c *gin.Context) {
	courseID, data, err := readQuestionWorkbookUpload(c)
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	result, err := h.service.ImportWorkbook(c.Request.Context(), principal, courseID, c.GetHeader("Idempotency-Key"), data)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Soal berhasil disimpan di Bank Soal", result)
}

func readQuestionWorkbookUpload(c *gin.Context) (string, []byte, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxQuestionWorkbookBytes+(1<<20))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			return "", nil, apperror.New(http.StatusRequestEntityTooLarge, "QUESTION_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB")
		}
		return "", nil, apperror.New(http.StatusBadRequest, "QUESTION_WORKBOOK_UPLOAD_INVALID", "Pilih file XLSX maksimal 5 MiB")
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		return "", nil, apperror.New(http.StatusBadRequest, "QUESTION_WORKBOOK_UPLOAD_REQUIRED", "Pilih workbook XLSX untuk diperiksa")
	}
	defer file.Close()
	if strings.ToLower(filepath.Ext(header.Filename)) != ".xlsx" {
		return "", nil, apperror.New(http.StatusUnsupportedMediaType, "QUESTION_WORKBOOK_FORMAT_INVALID", "File harus menggunakan format XLSX")
	}
	if header.Size > maxQuestionWorkbookBytes {
		return "", nil, apperror.New(http.StatusRequestEntityTooLarge, "QUESTION_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxQuestionWorkbookBytes+1))
	if err != nil {
		return "", nil, apperror.New(http.StatusBadRequest, "QUESTION_WORKBOOK_READ_FAILED", "Workbook tidak dapat dibaca")
	}
	if len(data) > maxQuestionWorkbookBytes {
		return "", nil, apperror.New(http.StatusRequestEntityTooLarge, "QUESTION_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB")
	}
	return strings.TrimSpace(c.Request.FormValue("course_id")), data, nil
}

func (h *Handler) list(c *gin.Context) {
	courseID := c.Query("course_id")
	principal, _ := middleware.Principal(c)
	page := pagination.FromContext(c)
	filter := ListFilter{Category: c.Query("category"), Tag: c.Query("tag"), Status: c.Query("status"), Search: c.Query("search")}
	data, total, err := h.service.List(c.Request.Context(), principal, courseID, page, filter)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.SuccessWithMeta(c, http.StatusOK, "Bank soal berhasil dimuat", data, page.Meta(total))
}

func (h *Handler) create(c *gin.Context) {
	var body WriteRequest
	if err := request.BindJSON(c, &body); err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.Create(c.Request.Context(), principal, body)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Soal berhasil dibuat", data)
}

func (h *Handler) update(c *gin.Context) {
	questionID, err := request.RequireID(c, "questionID")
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
	data, err := h.service.Update(c.Request.Context(), principal, questionID, body)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Soal berhasil diperbarui", data)
}

func (h *Handler) archive(c *gin.Context) {
	questionID, err := request.RequireID(c, "questionID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	if err := h.service.Archive(c.Request.Context(), principal, questionID); err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Soal berhasil diarsipkan", nil)
}
