package practice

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
	group.GET("", h.list)
	group.POST("", h.create)
	group.GET("/:quizID", h.get)
	group.PUT("/:quizID", h.update)
	group.POST("/:quizID/publish", h.publish)
	group.POST("/:quizID/attempts", h.startAttempt)
	group.GET("/attempts/:attemptID", h.getAttempt)
	group.POST("/attempts/:attemptID/submit", h.submitAttempt)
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
