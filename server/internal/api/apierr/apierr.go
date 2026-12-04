// Package apierr maps service errors to the HTTP status, error code and
// details a client sees. /api, /v1 and /mcp all classify errors here, so the
// same service error answers the same way on every entry point.
package apierr

import (
	"errors"

	"transcoder/server/internal/api/response"
	"transcoder/server/internal/compression"
	"transcoder/server/internal/imageoptions"
	"transcoder/server/internal/services/lifecycle"
	"transcoder/server/internal/services/project"
	"transcoder/server/internal/services/task"
	"transcoder/server/internal/services/upload"
	"transcoder/server/internal/services/usage"

	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

// HeaderIdempotencyKey carries the client's idempotency key on POST /v1/tasks.
// The ErrIdempotencyKey details name it; /api renames the field to its body
// field, idempotency_key.
const HeaderIdempotencyKey = "Idempotency-Key"

// Error is a client error before it is written. The MCP server reports the
// same Code, Message and Details as a tool error.
type Error struct {
	Status  int
	Code    response.ResponseCode
	Message string
	Details any
}

// Respond writes e as an error envelope.
func (e *Error) Respond(c fiber.Ctx) error {
	if e.Details == nil {
		return response.RespondError(c, e.Status, e.Code, e.Message)
	}
	return response.RespondErrorWithDetails(c, e.Status, e.Code, e.Message, e.Details)
}

func newError(status int, code response.ResponseCode, message string, details any) *Error {
	return &Error{Status: status, Code: code, Message: message, Details: details}
}

func invalid(message string, field, reason string) *Error {
	return newError(fiber.StatusBadRequest, response.CodeParamInvalid, message, response.ValidationDetail{Field: field, Reason: reason})
}

// quotaError classifies usage.ErrQuotaExceeded; nil for other errors.
func quotaError(err error) *Error {
	if !errors.Is(err, usage.ErrQuotaExceeded) {
		return nil
	}
	message, detail, ok := response.QuotaExceeded(err)
	if !ok {
		return nil
	}
	return newError(fiber.StatusForbidden, response.CodeQuotaExceeded, message, detail)
}

// Task classifies an error from the task and lifecycle services. It returns
// nil for errors that are not the client's: those are internal.
func Task(err error) *Error {
	switch {
	case errors.Is(err, task.ErrNoItemsProvided):
		return newError(fiber.StatusBadRequest, response.CodeParamRequired, "items are required.", response.ValidationDetail{Field: "items", Reason: "empty"})
	case errors.Is(err, task.ErrItemSource):
		return newError(fiber.StatusBadRequest, response.CodeParamRequired, err.Error(), response.ValidationDetail{Field: "items", Reason: "exactly one of file_id or url is required"})
	case errors.Is(err, task.ErrInvalidURL):
		return invalid(err.Error(), "items", "invalid url")
	case errors.Is(err, task.ErrFileNotFound):
		return invalid(err.Error(), "items", "file not found or not uploaded")
	case errors.Is(err, task.ErrWorkflowNotFound):
		return invalid(err.Error(), "workflow_id", "not found")
	case errors.Is(err, project.ErrNotFound):
		return projectNotFound()
	case errors.Is(err, task.ErrIdempotencyKey):
		return invalid(err.Error(), HeaderIdempotencyKey, "too long")
	case errors.Is(err, task.ErrInvalidStatus):
		return invalid("Invalid status.", "status", "unknown status")
	case errors.Is(err, imageoptions.ErrInvalid),
		errors.Is(err, compression.ErrInvalidTarget),
		errors.Is(err, compression.ErrInvalidOutputs),
		errors.Is(err, compression.ErrTooManyOutputs),
		errors.Is(err, compression.ErrTooManyJobs),
		errors.Is(err, task.ErrOptionsRequired),
		errors.Is(err, task.ErrTargetNotAllowed),
		errors.Is(err, task.ErrTooManyItems),
		errors.Is(err, task.ErrRetrySingleJob),
		errors.Is(err, task.ErrInvalidJobID),
		errors.Is(err, task.ErrNoJobsToRetry):
		return newError(fiber.StatusBadRequest, response.CodeParamInvalid, err.Error(), nil)
	case errors.Is(err, usage.ErrQuotaExceeded):
		return quotaError(err)
	case errors.Is(err, task.ErrIdempotencyConflict):
		return newError(fiber.StatusConflict, response.CodeIdempotencyConflict,
			"Idempotency-Key was already used with a different request.", nil)
	case errors.Is(err, task.ErrJobNotRetryable), errors.Is(err, lifecycle.ErrTaskActive):
		return newError(fiber.StatusConflict, response.CodeTaskConflict, err.Error(), nil)
	case errors.Is(err, task.ErrSourceUnavailable):
		return newError(fiber.StatusConflict, response.CodeFileGone, err.Error(), nil)
	case errors.Is(err, task.ErrTaskNotFound), errors.Is(err, lifecycle.ErrTaskNotFound), errors.Is(err, gorm.ErrRecordNotFound):
		return newError(fiber.StatusNotFound, response.CodeTaskNotFound, "Task not found.", nil)
	}
	return nil
}

func projectNotFound() *Error {
	return newError(fiber.StatusNotFound, response.CodeProjectNotFound, "Project not found.",
		response.ValidationDetail{Field: "project_id", Reason: "not found"})
}

// Project classifies an error from the project service, and a project an
// API key names; nil means internal. A project that is someone else's is
// not found, like one that does not exist.
func Project(err error) *Error {
	switch {
	case errors.Is(err, project.ErrInvalidName):
		return invalid(err.Error(), "name", "must be 1-64 characters")
	case errors.Is(err, project.ErrNotFound):
		return projectNotFound()
	case errors.Is(err, project.ErrIsDefault), errors.Is(err, project.ErrHasTasks), errors.Is(err, project.ErrUsedByKey):
		return newError(fiber.StatusConflict, response.CodeProjectConflict, err.Error(),
			map[string]string{"reason": project.Reason(err)})
	}
	return nil
}

// Upload classifies an error from the upload service; nil means internal.
// A file that is not the caller's, or an upload ID that does not belong to
// the file, is not found: neither says whether the other owner's file exists.
func Upload(err error) *Error {
	switch {
	case errors.Is(err, usage.ErrQuotaExceeded):
		return quotaError(err)
	case errors.Is(err, upload.ErrFilenameRequired):
		return newError(fiber.StatusBadRequest, response.CodeParamRequired, "filename is required.", response.ValidationDetail{Field: "filename", Reason: "empty"})
	case errors.Is(err, upload.ErrInvalidSize):
		return invalid(err.Error(), "size", "must be positive")
	case errors.Is(err, upload.ErrTooLarge):
		return invalid(err.Error(), "size", "too large")
	case errors.Is(err, upload.ErrInvalidHash):
		return invalid("sha256 must be a hex SHA-256.", "sha256", "must be 64 hex characters")
	case errors.Is(err, upload.ErrInvalidPart):
		return invalid(err.Error(), "part_number", "out of range")
	case errors.Is(err, upload.ErrNotFound), errors.Is(err, upload.ErrForbidden):
		return newError(fiber.StatusNotFound, response.CodeFileNotFound, "Upload not found.", nil)
	case errors.Is(err, upload.ErrNotMultipart), errors.Is(err, upload.ErrAlreadyUploaded), errors.Is(err, upload.ErrObjectMissing):
		return newError(fiber.StatusConflict, response.CodeParamInvalid, err.Error(), nil)
	}
	return nil
}

// File classifies an error from deleting a file; nil means internal.
func File(err error) *Error {
	switch {
	case errors.Is(err, lifecycle.ErrFileNotFound):
		return newError(fiber.StatusNotFound, response.CodeFileNotFound, "File not found.", nil)
	case errors.Is(err, lifecycle.ErrFileInUse):
		return newError(fiber.StatusConflict, response.CodeFileConflict, err.Error(), nil)
	}
	return nil
}

// Usage classifies an error from reading usage; nil means internal.
func Usage(err error) *Error {
	if errors.Is(err, usage.ErrInvalidMonth) {
		return invalid("Invalid month.", "month", "must be YYYY-MM")
	}
	return nil
}

// RespondTask writes the client error for err, or a logged 500 when err is
// not the client's. action completes "Failed to ...".
func RespondTask(c fiber.Ctx, err error, action string) error {
	return respond(c, Task(err), err, action)
}

// RespondProject is RespondTask for project service errors.
func RespondProject(c fiber.Ctx, err error, action string) error {
	return respond(c, Project(err), err, action)
}

// RespondUpload is RespondTask for upload service errors.
func RespondUpload(c fiber.Ctx, err error, action string) error {
	return respond(c, Upload(err), err, action)
}

// RespondFile is RespondTask for file deletion errors.
func RespondFile(c fiber.Ctx, err error, action string) error {
	return respond(c, File(err), err, action)
}

// RespondUsage is RespondTask for usage errors.
func RespondUsage(c fiber.Ctx, err error, action string) error {
	return respond(c, Usage(err), err, action)
}

func respond(c fiber.Ctx, e *Error, err error, action string) error {
	if e != nil {
		return e.Respond(c)
	}
	return Internal(c, action, err)
}

// Internal logs err and answers 500 "Failed to <action>.".
func Internal(c fiber.Ctx, action string, err error) error {
	return response.RespondInternal(c, "Failed to "+action+".", err)
}
