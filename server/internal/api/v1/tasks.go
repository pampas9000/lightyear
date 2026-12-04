package v1

import (
	"encoding/json"
	"strings"

	"transcoder/server/internal/api/middleware"
	"transcoder/server/internal/api/response"
	"transcoder/server/internal/models"
	"transcoder/server/internal/services/task"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type CreateTaskRequest struct {
	ProjectID  *uuid.UUID           `json:"project_id,omitempty"`
	Items      []task.TaskItemInput `json:"items"`
	Options    json.RawMessage      `json:"options,omitempty"`
	Target     json.RawMessage      `json:"target,omitempty"`
	Outputs    json.RawMessage      `json:"outputs,omitempty"`
	WorkflowID *uuid.UUID           `json:"workflow_id,omitempty"`
}

type RetryTaskRequest struct {
	JobIDs   []uuid.UUID     `json:"job_ids,omitempty"`
	RetryAll bool            `json:"retry_all,omitempty"`
	Options  json.RawMessage `json:"options,omitempty"`
	Target   json.RawMessage `json:"target,omitempty"`
}

// accepted answers a request that queued work with 202, the task and where to poll.
func (h *Handler) accepted(c fiber.Ctx, t *models.Task, message string) error {
	c.Location("/v1/tasks/" + t.ID.String())
	setRetryAfter(c)
	return response.RespondSuccess(c, fiber.StatusAccepted, response.CodeOK, message, NewTask(t))
}

func (h *Handler) CreateTask(c fiber.Ctx) error {
	var req CreateTaskRequest
	if err := decodeJSON(c.Body(), &req, false); err != nil {
		return badBody(c, err)
	}
	t, replayed, err := h.tasks.Create(c.Context(), task.CreateTaskInput{
		OwnerID:        owner(c),
		ProjectID:      req.ProjectID,
		Source:         models.TaskSourceAPI,
		APIKey:         middleware.APIKey(c),
		WorkflowID:     req.WorkflowID,
		Items:          req.Items,
		Options:        req.Options,
		Target:         req.Target,
		Outputs:        req.Outputs,
		IdempotencyKey: strings.TrimSpace(c.Get(HeaderIdempotencyKey)),
	})
	if err != nil {
		return respondTaskError(c, err, "create task")
	}
	if replayed {
		c.Set(HeaderIdempotentReplayed, "true")
		return h.accepted(c, t, "Task already created for this Idempotency-Key.")
	}
	return h.accepted(c, t, "Task accepted.")
}

func (h *Handler) GetTask(c fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return badID(c, "id")
	}
	t, err := h.tasks.GetTask(c.Context(), owner(c), id)
	if err != nil {
		return respondTaskError(c, err, "fetch task")
	}
	out := NewTask(t)
	now := h.now()
	etag, err := taskETag(&out, now, etagWindow)
	if err != nil {
		return internalError(c, "fetch task", err)
	}
	c.Set(fiber.HeaderETag, etag)
	c.Set(fiber.HeaderCacheControl, "private, no-cache")
	if !Terminal(t.Status) {
		setRetryAfter(c)
	}
	if inm := c.Get(fiber.HeaderIfNoneMatch); inm != "" && matchesETag(inm, etag) {
		return c.SendStatus(fiber.StatusNotModified)
	}
	if err := AttachDownloads(c.Context(), &out, t, h.sign, DownloadURLTTL, now); err != nil {
		return internalError(c, "sign download URLs", err)
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Task fetched.", out)
}

func Terminal(s models.TaskStatus) bool {
	switch s {
	case models.TaskCompleted, models.TaskFailed, models.TaskPartiallyFailed, models.TaskCancelled:
		return true
	}
	return false
}

func (h *Handler) ListTasks(c fiber.Ctx) error {
	p, ok, err := response.ParsePage(c)
	if !ok {
		return err
	}
	projectID, ok, err := response.ParseUUIDQuery(c, "project_id")
	if !ok {
		return err
	}
	tasks, total, err := h.tasks.ListTasks(c.Context(), owner(c), task.ListTasksParams{
		Page: p.Page, Limit: p.Limit, Status: c.Query("status"), ProjectID: projectID,
	})
	if err != nil {
		return respondTaskError(c, err, "list tasks")
	}
	out := make([]Task, len(tasks))
	for i := range tasks {
		out[i] = NewTask(&tasks[i])
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Tasks fetched.", response.NewList(out, p, total))
}

func (h *Handler) CancelTask(c fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return badID(c, "id")
	}
	t, err := h.tasks.CancelTask(c.Context(), owner(c), id)
	if err != nil {
		return respondTaskError(c, err, "cancel task")
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Task cancelled.", NewTask(t))
}

func (h *Handler) RetryTask(c fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return badID(c, "id")
	}
	var req RetryTaskRequest
	if err := decodeJSON(c.Body(), &req, true); err != nil {
		return badBody(c, err)
	}
	t, err := h.tasks.RetryTask(c.Context(), task.RetryTaskInput{
		OwnerID: owner(c), TaskID: id, JobIDs: req.JobIDs, RetryAll: req.RetryAll,
		Options: req.Options, Target: req.Target,
	})
	if err != nil {
		return respondTaskError(c, err, "retry task")
	}
	return h.accepted(c, t, "Task retry accepted.")
}

// DeleteTask deletes a finished task with its jobs and the outputs no other
// task reuses. A task with unfinished jobs is a 409: cancel it first.
func (h *Handler) DeleteTask(c fiber.Ctx) error {
	id, err := uuid.Parse(c.Params("id"))
	if err != nil {
		return badID(c, "id")
	}
	res, err := h.files.DeleteTask(c.Context(), owner(c), id)
	if err != nil {
		return respondTaskError(c, err, "delete task")
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Task deleted.", res)
}

// ListProjects lists the caller's projects, the default one first, so a
// client can find the project_id to submit into.
func (h *Handler) ListProjects(c fiber.Ctx) error {
	p, ok, err := response.ParsePage(c)
	if !ok {
		return err
	}
	projects, total, err := h.projects.List(c.Context(), owner(c), p.Limit, p.Offset())
	if err != nil {
		return internalError(c, "list projects", err)
	}
	out := make([]Project, len(projects))
	for i := range projects {
		out[i] = NewProject(&projects[i])
	}
	return response.RespondSuccess(c, fiber.StatusOK, response.CodeOK, "Projects fetched.", response.NewList(out, p, total))
}
