package schedules

import (
	"net/http"

	"lms-cn-api/internal/middleware"
	"lms-cn-api/pkg/request"
	"lms-cn-api/pkg/response"

	"github.com/gin-gonic/gin"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) RegisterManagementRoutes(api *gin.RouterGroup) {
	api.GET("/courses", h.courseOptions)
	api.GET("/courses/:courseID/teachers", h.courseTeachers)
	api.GET("/plans", h.listPlans)
	api.POST("/plans", h.createPlan)
	api.PUT("/plans/:planID", h.updatePlan)
	api.PATCH("/plans/:planID/status", h.setPlanStatus)
	api.GET("/overrides", h.listOverrides)
	api.POST("/overrides", h.createOverride)
	api.PATCH("/overrides/:overrideID/status", h.setOverrideStatus)
	api.GET("/overrides/:overrideID/history", h.overrideHistory)
	api.GET("/holidays", h.listHolidays)
	api.POST("/holidays", h.createHoliday)
	api.PATCH("/holidays/:holidayID/status", h.setHolidayStatus)
}

func (h *Handler) courseOptions(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListCourseOptions(c.Request.Context(), principal)
	respond(c, http.StatusOK, "Course untuk jadwal berhasil dimuat", data, err)
}

func (h *Handler) RegisterTeacherRoutes(api *gin.RouterGroup) {
	api.GET("/schedule", h.teacherSchedule)
}

func (h *Handler) courseTeachers(c *gin.Context) {
	id, err := request.RequireID(c, "courseID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListCourseTeachers(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Guru course berhasil dimuat", data, err)
}

func (h *Handler) listPlans(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListPlans(c.Request.Context(), principal)
	respond(c, http.StatusOK, "Jadwal mengajar berhasil dimuat", data, err)
}
func (h *Handler) createPlan(c *gin.Context) {
	var body SavePlanRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.SavePlan(c.Request.Context(), principal, body, "")
	respond(c, http.StatusCreated, "Jadwal mengajar berhasil disimpan", data, err)
}
func (h *Handler) updatePlan(c *gin.Context) {
	id, err := request.RequireID(c, "planID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body SavePlanRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.SavePlan(c.Request.Context(), principal, body, id)
	respond(c, http.StatusOK, "Versi jadwal baru berhasil disimpan", data, err)
}
func (h *Handler) setPlanStatus(c *gin.Context) {
	id, err := request.RequireID(c, "planID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body PlanStatusRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.SetPlanActive(c.Request.Context(), principal, id, body.IsActive)
	respond(c, http.StatusOK, "Status jadwal berhasil diperbarui", nil, err)
}
func (h *Handler) listOverrides(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListOverrides(c.Request.Context(), principal)
	respond(c, http.StatusOK, "Perubahan jadwal berhasil dimuat", data, err)
}
func (h *Handler) createOverride(c *gin.Context) {
	var body SaveOverrideRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.SaveOverride(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Perubahan jadwal berhasil disimpan", data, err)
}
func (h *Handler) setOverrideStatus(c *gin.Context) {
	id, err := request.RequireID(c, "overrideID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body OverrideStatusRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.SetOverrideStatus(c.Request.Context(), principal, id, body.Status)
	respond(c, http.StatusOK, "Status perubahan jadwal berhasil diperbarui", nil, err)
}
func (h *Handler) overrideHistory(c *gin.Context) {
	id, err := request.RequireID(c, "overrideID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.OverrideHistory(c.Request.Context(), principal, id)
	respond(c, http.StatusOK, "Riwayat perubahan berhasil dimuat", data, err)
}
func (h *Handler) listHolidays(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.ListHolidays(c.Request.Context(), principal)
	respond(c, http.StatusOK, "Hari libur berhasil dimuat", data, err)
}
func (h *Handler) createHoliday(c *gin.Context) {
	var body CreateHolidayRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	data, err := h.service.CreateHoliday(c.Request.Context(), principal, body)
	respond(c, http.StatusCreated, "Hari libur berhasil disimpan", data, err)
}
func (h *Handler) setHolidayStatus(c *gin.Context) {
	id, err := request.RequireID(c, "holidayID")
	if err != nil {
		response.FromError(c, err)
		return
	}
	var body HolidayStatusRequest
	if !bind(c, &body) {
		return
	}
	principal, _ := middleware.Principal(c)
	err = h.service.SetHolidayActive(c.Request.Context(), principal, id, body.IsActive)
	respond(c, http.StatusOK, "Status hari libur berhasil diperbarui", nil, err)
}
func (h *Handler) teacherSchedule(c *gin.Context) {
	principal, _ := middleware.Principal(c)
	data, err := h.service.TeacherOccurrences(c.Request.Context(), principal, c.Query("from"), c.Query("to"))
	respond(c, http.StatusOK, "Jadwal mengajar berhasil dimuat", data, err)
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
