package v1

import (
	"errors"

	"transcoder/server/internal/api/apierr"
	"transcoder/server/internal/api/response"
	"transcoder/server/internal/services/usage"

	"github.com/gofiber/fiber/v3"
)

// GetUsage reports the caller's usage in a calendar month (UTC) and quotas.
func (h *Handler) GetUsage(c fiber.Ctx) error {
	month, err := usage.ParseMonth(c.Query("month"), h.now())
	if err != nil {
		return apierr.RespondUsage(c, err, "fetch usage")
	}
	if h.quotas == nil {
		return internalError(c, "fetch usage", errors.New("usage not configured"))
	}
	s, err := h.quotas.Summary(c.Context(), owner(c), month)
	if err != nil {
		return internalError(c, "fetch usage", err)
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Usage fetched.", s)
}
