package users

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

func (h *Handler) userWorkbookTemplate(c *gin.Context) {
	scope, ok := userWorkbookScopeFromQuery(c)
	if !ok {
		return
	}
	actor, _ := middleware.Principal(c)
	data, err := h.service.UserWorkbookTemplateForYear(c.Request.Context(), actor, scope, c.Query("academic_year_id"))
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.WorkbookAttachment(c, "citra-negara-users-template.xlsx", data)
}

func (h *Handler) exportUserWorkbook(c *gin.Context) {
	scope, ok := userWorkbookScopeFromQuery(c)
	if !ok {
		return
	}
	actor, _ := middleware.Principal(c)
	data, err := h.service.ExportUserWorkbookForYear(c.Request.Context(), actor, scope, c.Query("search"), c.Query("role"), c.Query("academic_year_id"))
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.WorkbookAttachment(c, "citra-negara-users-export.xlsx", data)
}

func (h *Handler) previewUserWorkbook(c *gin.Context) {
	scope, ok := userWorkbookScopeFromQuery(c)
	if !ok {
		return
	}
	data, ok := readUserWorkbookUpload(c)
	if !ok {
		return
	}
	actor, _ := middleware.Principal(c)
	preview, err := h.service.PreviewUserWorkbookForYear(c.Request.Context(), actor, scope, data, c.Query("academic_year_id"))
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusOK, "Preview workbook pengguna berhasil dibuat", preview)
}

func (h *Handler) importUserWorkbook(c *gin.Context) {
	scope, ok := userWorkbookScopeFromQuery(c)
	if !ok {
		return
	}
	data, ok := readUserWorkbookUpload(c)
	if !ok {
		return
	}
	actor, _ := middleware.Principal(c)
	result, err := h.service.ImportUserWorkbookForYear(c.Request.Context(), actor, scope, data, c.Query("academic_year_id"))
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, http.StatusCreated, "Pengguna berhasil diimpor", result)
}

func userWorkbookScopeFromQuery(c *gin.Context) (UserWorkbookScope, bool) {
	scope := UserWorkbookScope(c.DefaultQuery("scope", string(UserWorkbookManaged)))
	if scope != UserWorkbookManaged && scope != UserWorkbookAll {
		response.Error(c, http.StatusBadRequest, "USER_WORKBOOK_SCOPE_INVALID", "Cakupan workbook pengguna tidak valid.")
		return "", false
	}
	return scope, true
}

func readUserWorkbookUpload(c *gin.Context) ([]byte, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUserWorkbookBytes+(1<<20))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			response.Error(c, http.StatusRequestEntityTooLarge, "USER_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB.")
			return nil, false
		}
		response.Error(c, http.StatusBadRequest, "USER_WORKBOOK_UPLOAD_INVALID", "Pilih file XLSX berukuran maksimal 5 MiB.")
		return nil, false
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "USER_WORKBOOK_UPLOAD_REQUIRED", "Pilih workbook XLSX untuk diimpor.")
		return nil, false
	}
	defer file.Close()
	if strings.ToLower(filepath.Ext(header.Filename)) != ".xlsx" {
		response.Error(c, http.StatusUnsupportedMediaType, "USER_WORKBOOK_FORMAT_INVALID", "File harus menggunakan format XLSX.")
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(file, maxUserWorkbookBytes+1))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "USER_WORKBOOK_UPLOAD_INVALID", "Workbook belum dapat dibaca.")
		return nil, false
	}
	if len(data) > maxUserWorkbookBytes {
		response.Error(c, http.StatusRequestEntityTooLarge, "USER_WORKBOOK_TOO_LARGE", "Workbook maksimal berukuran 5 MiB.")
		return nil, false
	}
	return data, true
}
