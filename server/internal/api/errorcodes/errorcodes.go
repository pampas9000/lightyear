// Package errorcodes is the table of every error code a client can see: the
// envelope's error.* codes (API) and a failed job's error_code (Job). The web
// console's types are generated from it (task gen:types writes
// web/app/lib/types/error-codes.ts), and tests keep it in step with the code
// that emits each one.
package errorcodes

import (
	"transcoder/server/internal/api/response"

	"github.com/gofiber/fiber/v3"
)

// APICategory groups API codes as docs/contracts/http-api.md lists them.
type APICategory string

const (
	CategoryRequest        APICategory = "request"
	CategoryRoute          APICategory = "route"
	CategoryAuth           APICategory = "auth"
	CategoryResource       APICategory = "resource"
	CategoryConflict       APICategory = "conflict"
	CategoryQuota          APICategory = "quota"
	CategoryInfrastructure APICategory = "infrastructure"
)

// API describes one envelope error code.
type API struct {
	Code response.ResponseCode
	// Statuses are the HTTP statuses the code is sent with.
	Statuses []int
	Category APICategory
	// Retryable: the same request can succeed later without changes.
	Retryable bool
	// Message is a default English message for a client that has no
	// message of its own (every envelope carries one).
	Message string
}

// APICodes lists every error code the API sends, in documentation order.
// error.request.invalid is also the code of any other 4xx the framework
// raises; its Statuses name the usual one.
var APICodes = []API{
	{response.CodeRequestInvalid, []int{fiber.StatusBadRequest}, CategoryRequest, false, "The request is invalid."},
	{response.CodeBodyInvalid, []int{fiber.StatusBadRequest}, CategoryRequest, false, "The request body could not be parsed."},
	{response.CodeBodyTooLarge, []int{fiber.StatusRequestEntityTooLarge}, CategoryRequest, false, "The request is too large."},
	{response.CodeParamInvalid, []int{fiber.StatusBadRequest, fiber.StatusConflict}, CategoryRequest, false, "One or more parameters are invalid."},
	{response.CodeParamRequired, []int{fiber.StatusBadRequest}, CategoryRequest, false, "A required parameter is missing."},

	{response.CodeRouteNotFound, []int{fiber.StatusNotFound}, CategoryRoute, false, "The requested resource was not found."},
	{response.CodeMethodNotAllowed, []int{fiber.StatusMethodNotAllowed}, CategoryRoute, false, "This action is not supported."},

	{response.CodeUnauthorized, []int{fiber.StatusUnauthorized}, CategoryAuth, false, "You are not signed in."},
	{response.CodeForbidden, []int{fiber.StatusForbidden}, CategoryAuth, false, "You do not have permission to do this."},
	{response.CodeInvalidCreds, []int{fiber.StatusUnauthorized}, CategoryAuth, false, "The username or password is incorrect."},
	{response.CodeOriginRejected, []int{fiber.StatusForbidden}, CategoryAuth, false, "The request did not come from the console."},
	{response.CodeInsufficientScope, []int{fiber.StatusForbidden}, CategoryAuth, false, "The API key lacks the required scope."},

	{response.CodeJobNotFound, []int{fiber.StatusNotFound}, CategoryResource, false, "The job was not found."},
	{response.CodeTaskNotFound, []int{fiber.StatusNotFound}, CategoryResource, false, "The task was not found."},
	{response.CodeFileNotFound, []int{fiber.StatusNotFound}, CategoryResource, false, "The file was not found."},
	{response.CodeWorkflowNotFound, []int{fiber.StatusNotFound}, CategoryResource, false, "The workflow was not found."},
	{response.CodeAPIKeyNotFound, []int{fiber.StatusNotFound}, CategoryResource, false, "The API key was not found."},
	{response.CodeProjectNotFound, []int{fiber.StatusNotFound}, CategoryResource, false, "The project was not found."},
	{response.CodeUserExists, []int{fiber.StatusConflict}, CategoryResource, false, "A user with this email or username already exists."},
	{response.CodeFileGone, []int{fiber.StatusConflict, fiber.StatusGone}, CategoryResource, false, "The file has expired or was deleted."},

	{response.CodeAPIKeyLimit, []int{fiber.StatusConflict}, CategoryConflict, false, "The API key limit has been reached."},
	{response.CodeIdempotencyConflict, []int{fiber.StatusConflict}, CategoryConflict, false, "The idempotency key was already used with a different request."},
	{response.CodeTaskConflict, []int{fiber.StatusConflict}, CategoryConflict, false, "The task's state does not allow this."},
	{response.CodeFileConflict, []int{fiber.StatusConflict}, CategoryConflict, false, "The file's state does not allow this."},
	{response.CodeProjectConflict, []int{fiber.StatusConflict}, CategoryConflict, false, "The project cannot be deleted."},

	{response.CodeQuotaExceeded, []int{fiber.StatusForbidden}, CategoryQuota, false, "The quota has been exceeded."},
	{response.CodeRateLimited, []int{fiber.StatusTooManyRequests}, CategoryQuota, true, "Too many requests. Try again later."},

	{response.CodeInternal, []int{fiber.StatusInternalServerError}, CategoryInfrastructure, true, "A server error occurred. Try again."},
}

// JobCategory groups job codes by where the failure lies.
type JobCategory string

const (
	JobInput     JobCategory = "input"
	JobEngine    JobCategory = "engine"
	JobStorage   JobCategory = "storage"
	JobSystem    JobCategory = "system"
	JobCancelled JobCategory = "cancelled"
)

// Retry says whether a failure is retried automatically, as
// docs/contracts/queue.md §错误码 lists it.
type Retry string

const (
	RetryYes Retry = "yes"
	RetryNo  Retry = "no"
	// RetryDepends: the worker decides per failure (fetch_failed).
	RetryDepends Retry = "depends"
)

// Source is who writes a job code.
type Source string

const (
	SourceWorker       Source = "worker"
	SourceOrchestrator Source = "orchestrator"
)

// Job describes one error_code a failed or cancelled job can carry.
type Job struct {
	Code      string
	Sources   []Source
	Retryable Retry
	Category  JobCategory
}

var (
	worker       = []Source{SourceWorker}
	orchestrator = []Source{SourceOrchestrator}
)

// JobCodes lists every job error code. The worker's come from
// compute/worker/src/error.rs; the orchestrator writes execution_timeout and
// cancelled (jobstate.CancelCode).
var JobCodes = []Job{
	{"invalid_request", worker, RetryNo, JobInput},
	{"unsupported_input", worker, RetryNo, JobInput},
	{"source_unavailable", worker, RetryNo, JobStorage},
	{"processing_failed", worker, RetryNo, JobEngine},
	{"storage_failed", worker, RetryYes, JobStorage},
	{"url_rejected", worker, RetryNo, JobInput},
	{"fetch_failed", worker, RetryDepends, JobInput},
	{"worker_shutdown", worker, RetryYes, JobSystem},
	{"internal_error", worker, RetryNo, JobSystem},
	{"execution_timeout", orchestrator, RetryYes, JobSystem},
	{"cancelled", []Source{SourceWorker, SourceOrchestrator}, RetryNo, JobCancelled},
}
