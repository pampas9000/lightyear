/* Generated from server/internal/api/errorcodes by: task gen:types. Do not edit. */

export type ApiErrorCategory = "request" | "route" | "auth" | "resource" | "conflict" | "quota" | "infrastructure";

/** An error.* code of the response envelope. */
export type ApiErrorCode =
    | "error.request.invalid"
    | "error.body.invalid"
    | "error.body.too_large"
    | "error.param.invalid"
    | "error.param.required"
    | "error.route.not_found"
    | "error.route.method_not_allowed"
    | "error.auth.unauthorized"
    | "error.auth.forbidden"
    | "error.auth.invalid_credentials"
    | "error.auth.origin_rejected"
    | "error.auth.insufficient_scope"
    | "error.job.not_found"
    | "error.task.not_found"
    | "error.file.not_found"
    | "error.workflow.not_found"
    | "error.api_key.not_found"
    | "error.project.not_found"
    | "error.user.already_exists"
    | "error.file.gone"
    | "error.api_key.limit_reached"
    | "error.idempotency.conflict"
    | "error.task.conflict"
    | "error.file.conflict"
    | "error.project.conflict"
    | "error.quota.exceeded"
    | "error.rate_limit.exceeded"
    | "error.internal";

export interface ApiErrorCodeInfo {
    /** The HTTP statuses the code is sent with. */
    statuses: readonly number[];
    category: ApiErrorCategory;
    /** The same request can succeed later without changes. */
    retryable: boolean;
    /** Default English message, for a response that carries none. */
    message: string;
}

export const API_ERROR_CODES: Readonly<Record<ApiErrorCode, ApiErrorCodeInfo>> = {
    "error.request.invalid": { statuses: [400], category: "request", retryable: false, message: "The request is invalid." },
    "error.body.invalid": { statuses: [400], category: "request", retryable: false, message: "The request body could not be parsed." },
    "error.body.too_large": { statuses: [413], category: "request", retryable: false, message: "The request is too large." },
    "error.param.invalid": { statuses: [400, 409], category: "request", retryable: false, message: "One or more parameters are invalid." },
    "error.param.required": { statuses: [400], category: "request", retryable: false, message: "A required parameter is missing." },
    "error.route.not_found": { statuses: [404], category: "route", retryable: false, message: "The requested resource was not found." },
    "error.route.method_not_allowed": { statuses: [405], category: "route", retryable: false, message: "This action is not supported." },
    "error.auth.unauthorized": { statuses: [401], category: "auth", retryable: false, message: "You are not signed in." },
    "error.auth.forbidden": { statuses: [403], category: "auth", retryable: false, message: "You do not have permission to do this." },
    "error.auth.invalid_credentials": { statuses: [401], category: "auth", retryable: false, message: "The username or password is incorrect." },
    "error.auth.origin_rejected": { statuses: [403], category: "auth", retryable: false, message: "The request did not come from the console." },
    "error.auth.insufficient_scope": { statuses: [403], category: "auth", retryable: false, message: "The API key lacks the required scope." },
    "error.job.not_found": { statuses: [404], category: "resource", retryable: false, message: "The job was not found." },
    "error.task.not_found": { statuses: [404], category: "resource", retryable: false, message: "The task was not found." },
    "error.file.not_found": { statuses: [404], category: "resource", retryable: false, message: "The file was not found." },
    "error.workflow.not_found": { statuses: [404], category: "resource", retryable: false, message: "The workflow was not found." },
    "error.api_key.not_found": { statuses: [404], category: "resource", retryable: false, message: "The API key was not found." },
    "error.project.not_found": { statuses: [404], category: "resource", retryable: false, message: "The project was not found." },
    "error.user.already_exists": { statuses: [409], category: "resource", retryable: false, message: "A user with this email or username already exists." },
    "error.file.gone": { statuses: [409, 410], category: "resource", retryable: false, message: "The file has expired or was deleted." },
    "error.api_key.limit_reached": { statuses: [409], category: "conflict", retryable: false, message: "The API key limit has been reached." },
    "error.idempotency.conflict": { statuses: [409], category: "conflict", retryable: false, message: "The idempotency key was already used with a different request." },
    "error.task.conflict": { statuses: [409], category: "conflict", retryable: false, message: "The task's state does not allow this." },
    "error.file.conflict": { statuses: [409], category: "conflict", retryable: false, message: "The file's state does not allow this." },
    "error.project.conflict": { statuses: [409], category: "conflict", retryable: false, message: "The project cannot be deleted." },
    "error.quota.exceeded": { statuses: [403], category: "quota", retryable: false, message: "The quota has been exceeded." },
    "error.rate_limit.exceeded": { statuses: [429], category: "quota", retryable: true, message: "Too many requests. Try again later." },
    "error.internal": { statuses: [500], category: "infrastructure", retryable: true, message: "A server error occurred. Try again." },
};

export type JobErrorCategory = "input" | "engine" | "storage" | "system" | "cancelled";

export type JobErrorSource = "worker" | "orchestrator";

/** A failed or cancelled job's error_code. */
export type JobErrorCode =
    | "invalid_request"
    | "unsupported_input"
    | "source_unavailable"
    | "processing_failed"
    | "storage_failed"
    | "url_rejected"
    | "fetch_failed"
    | "worker_shutdown"
    | "internal_error"
    | "execution_timeout"
    | "cancelled";

export interface JobErrorCodeInfo {
    /** Who writes the code: the Rust worker or the Go orchestrator. */
    sources: readonly JobErrorSource[];
    /** Whether the failure is retried automatically; "depends" when the worker decides per failure. */
    retryable: boolean | "depends";
    category: JobErrorCategory;
}

export const JOB_ERROR_CODES: Readonly<Record<JobErrorCode, JobErrorCodeInfo>> = {
    invalid_request: { sources: ["worker"], retryable: false, category: "input" },
    unsupported_input: { sources: ["worker"], retryable: false, category: "input" },
    source_unavailable: { sources: ["worker"], retryable: false, category: "storage" },
    processing_failed: { sources: ["worker"], retryable: false, category: "engine" },
    storage_failed: { sources: ["worker"], retryable: true, category: "storage" },
    url_rejected: { sources: ["worker"], retryable: false, category: "input" },
    fetch_failed: { sources: ["worker"], retryable: "depends", category: "input" },
    worker_shutdown: { sources: ["worker"], retryable: true, category: "system" },
    internal_error: { sources: ["worker"], retryable: false, category: "system" },
    execution_timeout: { sources: ["orchestrator"], retryable: true, category: "system" },
    cancelled: { sources: ["worker", "orchestrator"], retryable: false, category: "cancelled" },
};

export const isApiErrorCode = (code: string): code is ApiErrorCode => Object.hasOwn(API_ERROR_CODES, code);

export const isJobErrorCode = (code: string): code is JobErrorCode => Object.hasOwn(JOB_ERROR_CODES, code);
