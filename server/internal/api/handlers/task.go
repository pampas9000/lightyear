package handlers

import (
	"encoding/json"
	"errors"

	"transcoder/server/internal/api/apierr"
	"transcoder/server/internal/api/middleware"
	"transcoder/server/internal/api/response"
	"transcoder/server/internal/models"
	"transcoder/server/internal/services/lifecycle"
	"transcoder/server/internal/services/task"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type TaskHandler struct {
	service *task.Service
	files   *lifecycle.Service
}

func NewTaskHandler(service *task.Service, files *lifecycle.Service) *TaskHandler {
	return &TaskHandler{service: service, files: files}
}

func (h *TaskHandler) Install(router fiber.Router) {
	router.Post("/tasks", h.CreateTask)
	router.Get("/tasks", h.ListTasks)
	router.Get("/tasks/stats", h.GetStats)
	router.Get("/tasks/:id", h.GetTask)
	router.Post("/tasks/:id/retry", h.RetryTask)
	router.Post("/tasks/:id/cancel", h.CancelTask)
	router.Delete("/tasks/:id", h.DeleteTask)
}

// DeleteTask deletes a finished task, its jobs and the outputs only it uses.
// Unfinished tasks are a 409; the console cancels first.
func (h *TaskHandler) DeleteTask(c fiber.Ctx) error {
	taskID, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, "Invalid task id format.", response.ValidationDetail{Field: "id", Reason: "must be a valid UUID"})
	}
	ownerID, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}
	res, err := h.files.DeleteTask(c.Context(), ownerID, taskID)
	if err != nil {
		return apierr.RespondTask(c, err, "delete task")
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Task deleted.", res)
}

func (h *TaskHandler) ListTasks(c fiber.Ctx) error {
	ownerID, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}

	p, ok, err := response.ParsePage(c)
	if !ok {
		return err
	}
	projectID, ok, err := response.ParseUUIDQuery(c, "project_id")
	if !ok {
		return err
	}
	results, total, err := h.service.ListTasks(c.Context(), ownerID, task.ListTasksParams{
		Page:      p.Page,
		Limit:     p.Limit,
		Status:    c.Query("status"),
		ProjectID: projectID,
	})
	if err != nil {
		return apierr.RespondTask(c, err, "list tasks")
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Tasks fetched.", response.NewList(results, p, total))
}

func (h *TaskHandler) GetStats(c fiber.Ctx) error {
	ownerID, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}

	projectID, ok, err := response.ParseUUIDQuery(c, "project_id")
	if !ok {
		return err
	}
	stats, err := h.service.GetStats(c.Context(), ownerID, projectID)
	if err != nil {
		return apierr.RespondTask(c, err, "fetch stats")
	}

	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Stats fetched.", stats)
}

type CreateTaskRequest struct {
	ProjectID      *uuid.UUID           `json:"project_id,omitempty"`
	WorkflowID     *uuid.UUID           `json:"workflow_id,omitempty"`
	Items          []task.TaskItemInput `json:"items"`
	Options        json.RawMessage      `json:"options,omitempty"`
	Target         json.RawMessage      `json:"target,omitempty"`
	Outputs        json.RawMessage      `json:"outputs,omitempty"`
	IdempotencyKey string               `json:"idempotency_key,omitempty"`
}

func (h *TaskHandler) CreateTask(c fiber.Ctx) error {
	var req CreateTaskRequest
	if err := c.Bind().Body(&req); err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeBodyInvalid, "Invalid request body.", map[string]any{"reason": err.Error()})
	}
	ownerID, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}

	created, err := h.service.CreateTask(c.Context(), task.CreateTaskInput{
		OwnerID:        ownerID,
		ProjectID:      req.ProjectID,
		Source:         models.TaskSourceWeb,
		WorkflowID:     req.WorkflowID,
		Items:          req.Items,
		Options:        req.Options,
		Target:         req.Target,
		Outputs:        req.Outputs,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err == nil {
		return response.RespondSuccess(c, fiber.StatusCreated, response.CodeOK, "Task created successfully.", created)
	}

	if e := apierr.Task(err); e != nil {
		if errors.Is(err, task.ErrIdempotencyKey) {
			// The console sends the key in the body, not the /v1 header.
			e.Details = response.ValidationDetail{Field: "idempotency_key", Reason: "too long"}
		}
		return e.Respond(c)
	}
	return apierr.Internal(c, "create task", err)
}

func (h *TaskHandler) GetTask(c fiber.Ctx) error {
	idStr := c.Params("id")
	parsedID, err := uuid.Parse(idStr)
	if err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, "Invalid task id format.", response.ValidationDetail{Field: "id", Reason: "must be a valid UUID"})
	}

	ownerID, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}

	result, err := h.service.GetTask(c.Context(), ownerID, parsedID)
	if err != nil {
		return apierr.RespondTask(c, err, "fetch task")
	}

	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Task fetched.", result)
}

type RetryTaskRequest struct {
	JobIDs   []uuid.UUID     `json:"job_ids,omitempty"`
	RetryAll bool            `json:"retry_all,omitempty"`
	Options  json.RawMessage `json:"options,omitempty"`
	Target   json.RawMessage `json:"target,omitempty"`
}

func (h *TaskHandler) RetryTask(c fiber.Ctx) error {
	idStr := c.Params("id")
	taskID, err := uuid.Parse(idStr)
	if err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, "Invalid task id format.", response.ValidationDetail{Field: "id", Reason: "must be a valid UUID"})
	}

	ownerID, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}

	var req RetryTaskRequest
	if len(c.Body()) > 0 {
		if err := c.Bind().Body(&req); err != nil {
			return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeBodyInvalid, "Invalid request body.", map[string]any{"reason": err.Error()})
		}
	}

	updatedTask, err := h.service.RetryTask(c.Context(), task.RetryTaskInput{
		OwnerID:  ownerID,
		TaskID:   taskID,
		JobIDs:   req.JobIDs,
		RetryAll: req.RetryAll,
		Options:  req.Options,
		Target:   req.Target,
	})

	if err != nil {
		return apierr.RespondTask(c, err, "retry task")
	}

	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Task retry initiated successfully.", updatedTask)
}

func (h *TaskHandler) CancelTask(c fiber.Ctx) error {
	idStr := c.Params("id")
	taskID, err := uuid.Parse(idStr)
	if err != nil {
		return response.RespondErrorWithDetails(c, fiber.StatusBadRequest, response.CodeParamInvalid, "Invalid task id format.", response.ValidationDetail{Field: "id", Reason: "must be a valid UUID"})
	}

	ownerID, ok := middleware.UserID(c)
	if !ok {
		return respondNoUser(c)
	}

	cancelledTask, err := h.service.CancelTask(c.Context(), ownerID, taskID)
	if err != nil {
		return apierr.RespondTask(c, err, "cancel task")
	}

	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Task cancelled successfully.", cancelledTask)
}
