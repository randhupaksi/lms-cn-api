package learning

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

func (h *Handler) RegisterRoutes(group *gin.RouterGroup) {
	group.GET("/announcements", h.listAnnouncements)
	group.POST("/announcements", h.createAnnouncement)
	group.PUT("/announcements/:announcementID", h.updateAnnouncement)
	group.POST("/announcements/:announcementID/publish", h.publishAnnouncement)
	group.GET("/calendar", h.calendar)
}

func (h *Handler) listAnnouncements(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	page := pagination.FromContext(c)
	data, total, err := h.service.ListAnnouncements(c.Request.Context(), principal, c.Query("course_id"), page)
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.SuccessWithMeta(c, http.StatusOK, "Pengumuman berhasil dimuat", data, page.Meta(total))
}

func (h *Handler) createAnnouncement(c *gin.Context) {
	var body AnnouncementWriteRequest
	if err := request.BindJSON(c, &body); err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.CreateAnnouncement(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Draft pengumuman berhasil dibuat", data, err)
}

func (h *Handler) updateAnnouncement(c *gin.Context) {
	id, err := request.RequireID(c, "announcementID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body AnnouncementWriteRequest
	if err := request.BindJSON(c, &body); err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.UpdateAnnouncement(c.Request.Context(), principal, id, body)
	respond(c, http.StatusOK, "Draft pengumuman berhasil diperbarui", data, err)
}

func (h *Handler) publishAnnouncement(c *gin.Context) {
	id, err := request.RequireID(c, "announcementID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.PublishAnnouncement(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Pengumuman berhasil dipublikasikan", nil, err)
}

func (h *Handler) calendar(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.Calendar(c.Request.Context(), principal, c.Query("from"), c.Query("to"))
	respond(c, http.StatusOK, "Kalender belajar berhasil dimuat", data, err)
}

func respond(c *gin.Context, status int, message string, data any, err error) {
	if err != nil {
		response.FromError(c, err)
		return
	}
	response.Success(c, status, message, data)
}
