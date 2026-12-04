package handlers

import (
	"errors"

	"transcoder/server/internal/api/apierr"
	"transcoder/server/internal/api/middleware"
	"transcoder/server/internal/api/response"
	"transcoder/server/internal/models"
	"transcoder/server/internal/services/apikey"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

// APIKeyHandler lets the web console manage the keys used by /v1. It is
// mounted behind session auth, so an API key cannot mint other keys.
type APIKeyHandler struct {
	service *apikey.Service
}

func NewAPIKeyHandler(service *apikey.Service) *APIKeyHandler {
	return &APIKeyHandler{service: service}
}

func (h *APIKeyHandler) Install(router fiber.Router) {
	router.Get("/api-keys", h.List)
	router.Post("/api-keys", h.Create)
	router.Delete("/api-keys/:id", h.Revoke)
}

type CreateAPIKeyRequest struct {
	Name             string     `json:"name"`
	Scopes           []string   `json:"scopes"`
	DefaultProjectID *uuid.UUID `json:"default_project_id,omitempty"`
}

func (h *APIKeyHandler) Create(c fiber.Ctx) error {
	owner, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}
	var req CreateAPIKeyRequest
	if err := c.Bind().Body(&req); err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeBodyInvalid, "Invalid request body.", map[string]any{"reason": err.Error()})
	}
	key, plaintext, err := h.service.Create(c.Context(), owner, apikey.CreateInput{
		Name: req.Name, Scopes: req.Scopes, DefaultProjectID: req.DefaultProjectID,
	})
	if e := apierr.Project(err); e != nil {
		return e.Respond(c)
	}
	switch {
	case errors.Is(err, apikey.ErrInvalidName):
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, err.Error(), response.ValidationDetail{Field: "name", Reason: "must be 1-64 characters"})
	case errors.Is(err, apikey.ErrInvalidScopes):
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, err.Error(), response.ValidationDetail{Field: "scopes", Reason: "unknown scope"})
	case errors.Is(err, apikey.ErrTooManyKeys):
		return response.RespondError(c, fiber.StatusConflict, response.CodeAPIKeyLimit, err.Error())
	case err != nil:
		return response.RespondInternal(c, "Failed to create API key.", err)
	}
	return response.RespondSuccess(c, fiber.StatusCreated, response.CodeOK, "API key created. Store it now; it is not shown again.", fiber.Map{
		"api_key": key,
		"key":     plaintext,
	})
}

func (h *APIKeyHandler) List(c fiber.Ctx) error {
	owner, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}
	p, ok, err := response.ParsePage(c)
	if !ok {
		return err
	}
	keys, total, err := h.service.List(c.Context(), owner, p.Limit, p.Offset())
	if err != nil {
		return response.RespondInternal(c, "Failed to list API keys.", err)
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "API keys fetched.", APIKeyList{
		List:   response.NewList(keys, p, total),
		Scopes: apikey.AllScopes,
	})
}

// APIKeyList is a page of keys plus the scopes a new key may be given.
type APIKeyList struct {
	response.List[models.APIKey]
	Scopes []string `json:"scopes"`
}

func (h *APIKeyHandler) Revoke(c fiber.Ctx) error {
	owner, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, "Invalid API key id.", response.ValidationDetail{Field: "id", Reason: "must be a valid UUID"})
	}
	key, err := h.service.Revoke(c.Context(), owner, id)
	if errors.Is(err, apikey.ErrNotFound) {
		return response.RespondError(c, fiber.StatusNotFound, response.CodeAPIKeyNotFound, "API key not found.")
	}
	if err != nil {
		return response.RespondInternal(c, "Failed to revoke API key.", err)
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "API key revoked.", key)
}
