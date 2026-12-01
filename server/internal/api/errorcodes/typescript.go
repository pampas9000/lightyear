package errorcodes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

var (
	apiCategories = []APICategory{CategoryRequest, CategoryRoute, CategoryAuth, CategoryResource, CategoryConflict, CategoryQuota, CategoryInfrastructure}
	jobCategories = []JobCategory{JobInput, JobEngine, JobStorage, JobSystem, JobCancelled}
	sources       = []Source{SourceWorker, SourceOrchestrator}
)

// Header is the first line of the generated file.
const Header = "/* Generated from server/internal/api/errorcodes by: task gen:types. Do not edit. */"

// TypeScript renders the tables as web/app/lib/types/error-codes.ts.
func TypeScript() []byte {
	var b bytes.Buffer
	w := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	w("%s\n\n", Header)

	w("export type ApiErrorCategory = %s;\n\n", union(apiCategories))
	apiCodes := make([]string, len(APICodes))
	for i, c := range APICodes {
		apiCodes[i] = string(c.Code)
	}
	w("/** An error.* code of the response envelope. */\n")
	w("export type ApiErrorCode =%s;\n\n", unionLines(apiCodes))
	w("export interface ApiErrorCodeInfo {\n")
	w("    /** The HTTP statuses the code is sent with. */\n")
	w("    statuses: readonly number[];\n")
	w("    category: ApiErrorCategory;\n")
	w("    /** The same request can succeed later without changes. */\n")
	w("    retryable: boolean;\n")
	w("    /** Default English message, for a response that carries none. */\n")
	w("    message: string;\n")
	w("}\n\n")
	w("export const API_ERROR_CODES: Readonly<Record<ApiErrorCode, ApiErrorCodeInfo>> = {\n")
	for _, c := range APICodes {
		statuses := make([]string, len(c.Statuses))
		for i, s := range c.Statuses {
			statuses[i] = fmt.Sprint(s)
		}
		w("    %s: { statuses: [%s], category: %s, retryable: %t, message: %s },\n",
			quote(c.Code), strings.Join(statuses, ", "), quote(c.Category), c.Retryable, quote(c.Message))
	}
	w("};\n\n")

	w("export type JobErrorCategory = %s;\n\n", union(jobCategories))
	w("export type JobErrorSource = %s;\n\n", union(sources))
	jobCodes := make([]string, len(JobCodes))
	for i, c := range JobCodes {
		jobCodes[i] = c.Code
	}
	w("/** A failed or cancelled job's error_code. */\n")
	w("export type JobErrorCode =%s;\n\n", unionLines(jobCodes))
	w("export interface JobErrorCodeInfo {\n")
	w("    /** Who writes the code: the Rust worker or the Go orchestrator. */\n")
	w("    sources: readonly JobErrorSource[];\n")
	w("    /** Whether the failure is retried automatically; \"depends\" when the worker decides per failure. */\n")
	w("    retryable: boolean | \"depends\";\n")
	w("    category: JobErrorCategory;\n")
	w("}\n\n")
	w("export const JOB_ERROR_CODES: Readonly<Record<JobErrorCode, JobErrorCodeInfo>> = {\n")
	for _, c := range JobCodes {
		srcs := make([]string, len(c.Sources))
		for i, s := range c.Sources {
			srcs[i] = quote(s)
		}
		retry := "false"
		switch c.Retryable {
		case RetryYes:
			retry = "true"
		case RetryDepends:
			retry = quote(RetryDepends)
		}
		w("    %s: { sources: [%s], retryable: %s, category: %s },\n",
			c.Code, strings.Join(srcs, ", "), retry, quote(c.Category))
	}
	w("};\n\n")

	w("export const isApiErrorCode = (code: string): code is ApiErrorCode => Object.hasOwn(API_ERROR_CODES, code);\n\n")
	w("export const isJobErrorCode = (code: string): code is JobErrorCode => Object.hasOwn(JOB_ERROR_CODES, code);\n")
	return b.Bytes()
}

func union[T ~string](values []T) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = quote(v)
	}
	return strings.Join(out, " | ")
}

// unionLines writes a union one member per line.
func unionLines(values []string) string {
	var b strings.Builder
	for _, v := range values {
		b.WriteString("\n    | " + quote(v))
	}
	return b.String()
}

func quote[T ~string](s T) string {
	raw, err := json.Marshal(string(s))
	if err != nil {
		panic(err)
	}
	return string(raw)
}
