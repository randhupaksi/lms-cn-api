package academics

import (
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"lms-cn-api/internal/middleware"
	"lms-cn-api/pkg/response"

	"github.com/gin-gonic/gin"
)

func (h *Handler) courseWorkbookTemplate(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.CourseWorkbookTemplate(
		c.Request.Context(), principal, c.Query("academic_year_id"), c.Query("class_group_id"),
	)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.WorkbookAttachment(c, "citra-negara-template-course.xlsx", data)
}

func (h *Handler) importCourseWorkbook(c *gin.Context) {
	data, ok := readCourseWorkbookUpload(c)
	if !ok {
		return
	}
	principal, _ := middleware.Principal(c)
	result, err := h.service.ImportCourseWorkbook(c.Request.Context(), principal, data)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Course berhasil diimpor.", result)
}

func readCourseWorkbookUpload(c *gin.Context) ([]byte, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxCourseWorkbookBytes+(1<<20))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			response.Error(c, http.StatusRequestEntityTooLarge, "COURSE_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB.")
			return nil, false
		}
		response.Error(c, http.StatusBadRequest, "COURSE_WORKBOOK_UPLOAD_INVALID", "Pilih file XLSX berukuran maksimal 5 MiB.")
		return nil, false
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "COURSE_WORKBOOK_UPLOAD_REQUIRED", "Pilih workbook XLSX untuk diimpor.")
		return nil, false
	}
	defer file.Close()
	if strings.ToLower(filepath.Ext(header.Filename)) != ".xlsx" {
		response.Error(c, http.StatusUnsupportedMediaType, "COURSE_WORKBOOK_FORMAT_INVALID", "File harus menggunakan format XLSX.")
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(file, maxCourseWorkbookBytes+1))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "COURSE_WORKBOOK_UPLOAD_INVALID", "Workbook belum dapat dibaca.")
		return nil, false
	}
	if len(data) > maxCourseWorkbookBytes {
		response.Error(c, http.StatusRequestEntityTooLarge, "COURSE_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB.")
		return nil, false
	}
	return data, true
}
