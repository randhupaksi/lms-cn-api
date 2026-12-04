package learningworkbooks

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"lms-cn-api/internal/middleware"
	"lms-cn-api/pkg/request"
	"lms-cn-api/pkg/response"

	"github.com/gin-gonic/gin"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) RegisterRoutes(group *gin.RouterGroup) {
	group.GET("/template", h.template)
	group.GET("/courses/:courseID/export", h.export)
	group.POST("/courses/:courseID/import", h.importWorkbook)
}

func (h *Handler) template(c *gin.Context) {
	actor, _ := middleware.Principal(c)
	data, err := h.service.Template(actor)
	if err != nil {
		response.FromError(c, err)
		return
	}
	writeWorkbook(c, "citra-negara-learning-template.xlsx", data)
}

func (h *Handler) export(c *gin.Context) {
	courseID, err := request.RequireID(c, "courseID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	actor, _ := middleware.Principal(c)
	data, err := h.service.Export(c.Request.Context(), actor, courseID)
	if err != nil {
		response.FromError(c, err)
		return
	}
	writeWorkbook(c, "citra-negara-learning-export.xlsx", data)
}

func (h *Handler) importWorkbook(c *gin.Context) {
	courseID, err := request.RequireID(c, "courseID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxWorkbookBytes+(1<<20))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		response.Error(c, http.StatusBadRequest, "LEARNING_WORKBOOK_UPLOAD_INVALID", "Pilih file XLSX dengan ukuran maksimal 5 MiB")
		return
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "LEARNING_WORKBOOK_UPLOAD_REQUIRED", "Pilih workbook XLSX untuk diimpor")
		return
	}
	defer file.Close()
	if strings.ToLower(filepath.Ext(header.Filename)) != ".xlsx" {
		response.Error(c, http.StatusUnsupportedMediaType, "LEARNING_WORKBOOK_FORMAT_INVALID", "File harus menggunakan format XLSX")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, maxWorkbookBytes+1))
	if err != nil || len(data) > maxWorkbookBytes {
		response.Error(c, http.StatusRequestEntityTooLarge, "LEARNING_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB")
		return
	}
	actor, _ := middleware.Principal(c)
	result, err := h.service.Import(c.Request.Context(), actor, courseID, data)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Workbook berhasil diimpor sebagai draft", result)
}

func writeWorkbook(c *gin.Context, name string, data []byte) {
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", name))
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}
