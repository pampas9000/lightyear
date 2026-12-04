package handlers

import (
	"transcoder/server/internal/api/apierr"
	"transcoder/server/internal/api/middleware"
	"transcoder/server/internal/api/response"
	"transcoder/server/internal/services/project"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

// ProjectHandler lets the web console list, create, rename and delete the
// projects tasks are grouped by.
type ProjectHandler struct {
	service *project.Service
}

func NewProjectHandler(service *project.Service) *ProjectHandler {
	return &ProjectHandler{service: service}
}

func (h *ProjectHandler) Install(router fiber.Router) {
	router.Get("/projects", h.List)
	router.Post("/projects", h.Create)
	router.Patch("/projects/:id", h.Rename)
	router.Delete("/projects/:id", h.Delete)
}

// ProjectRequest is the body of creating or renaming a project.
type ProjectRequest struct {
	Name string `json:"name"`
}

func (h *ProjectHandler) List(c fiber.Ctx) error {
	owner, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}
	p, ok, err := response.ParsePage(c)
	if !ok {
		return err
	}
	projects, total, err := h.service.List(c.Context(), owner, p.Limit, p.Offset())
	if err != nil {
		return apierr.RespondProject(c, err, "list projects")
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Projects fetched.", response.NewList(projects, p, total))
}

func (h *ProjectHandler) Create(c fiber.Ctx) error {
	owner, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}
	var req ProjectRequest
	if err := c.Bind().Body(&req); err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeBodyInvalid, "Invalid request body.", map[string]any{"reason": err.Error()})
	}
	created, err := h.service.Create(c.Context(), owner, req.Name)
	if err != nil {
		return apierr.RespondProject(c, err, "create project")
	}
	return response.RespondSuccess(c, fiber.StatusCreated, response.CodeOK, "Project created.", created)
}

func (h *ProjectHandler) Rename(c fiber.Ctx) error {
	owner, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, "Invalid project id.", response.ValidationDetail{Field: "id", Reason: "must be a valid UUID"})
	}
	var req ProjectRequest
	if err := c.Bind().Body(&req); err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeBodyInvalid, "Invalid request body.", map[string]any{"reason": err.Error()})
	}
	renamed, err := h.service.Rename(c.Context(), owner, id, req.Name)
	if err != nil {
		return apierr.RespondProject(c, err, "rename project")
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Project renamed.", renamed)
}

// Delete removes an empty project. The default project, a project with tasks
// and one an active API key submits into are a 409 whose details.reason
// says which.
func (h *ProjectHandler) Delete(c fiber.Ctx) error {
	owner, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, "Invalid project id.", response.ValidationDetail{Field: "id", Reason: "must be a valid UUID"})
	}
	deleted, err := h.service.Delete(c.Context(), owner, id)
	if err != nil {
		return apierr.RespondProject(c, err, "delete project")
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Project deleted.", deleted)
}
