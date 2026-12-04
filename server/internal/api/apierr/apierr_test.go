package apierr

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"transcoder/server/internal/api/response"
	"transcoder/server/internal/compression"
	"transcoder/server/internal/imageoptions"
	"transcoder/server/internal/services/lifecycle"
	"transcoder/server/internal/services/project"
	"transcoder/server/internal/services/task"
	"transcoder/server/internal/services/upload"
	"transcoder/server/internal/services/usage"

	"gorm.io/gorm"
)

type classifier func(error) *Error

// mapped is every exported service error a route can return, keyed by
// "<package>.<name>", with the classifier /api, /v1 and /mcp all use for it.
var mapped = []struct {
	name     string
	err      error
	classify classifier
	status   int
	code     response.ResponseCode
}{
	{"task.ErrNoItemsProvided", task.ErrNoItemsProvided, Task, 400, response.CodeParamRequired},
	{"task.ErrItemSource", task.ErrItemSource, Task, 400, response.CodeParamRequired},
	{"task.ErrTooManyItems", task.ErrTooManyItems, Task, 400, response.CodeParamInvalid},
	{"task.ErrOptionsRequired", task.ErrOptionsRequired, Task, 400, response.CodeParamInvalid},
	{"task.ErrTargetNotAllowed", task.ErrTargetNotAllowed, Task, 400, response.CodeParamInvalid},
	{"task.ErrRetrySingleJob", task.ErrRetrySingleJob, Task, 400, response.CodeParamInvalid},
	{"task.ErrWorkflowNotFound", task.ErrWorkflowNotFound, Task, 400, response.CodeParamInvalid},
	{"task.ErrInvalidURL", task.ErrInvalidURL, Task, 400, response.CodeParamInvalid},
	{"task.ErrFileNotFound", task.ErrFileNotFound, Task, 400, response.CodeParamInvalid},
	{"task.ErrIdempotencyKey", task.ErrIdempotencyKey, Task, 400, response.CodeParamInvalid},
	{"task.ErrNoJobsToRetry", task.ErrNoJobsToRetry, Task, 400, response.CodeParamInvalid},
	{"task.ErrInvalidJobID", task.ErrInvalidJobID, Task, 400, response.CodeParamInvalid},
	{"task.ErrInvalidStatus", task.ErrInvalidStatus, Task, 400, response.CodeParamInvalid},
	{"task.ErrIdempotencyConflict", task.ErrIdempotencyConflict, Task, 409, response.CodeIdempotencyConflict},
	{"task.ErrJobNotRetryable", task.ErrJobNotRetryable, Task, 409, response.CodeTaskConflict},
	{"task.ErrSourceUnavailable", task.ErrSourceUnavailable, Task, 409, response.CodeFileGone},
	{"task.ErrTaskNotFound", task.ErrTaskNotFound, Task, 404, response.CodeTaskNotFound},
	{"imageoptions.ErrInvalid", fmt.Errorf("%w: format", imageoptions.ErrInvalid), Task, 400, response.CodeParamInvalid},
	{"compression.ErrInvalidTarget", compression.ErrInvalidTarget, Task, 400, response.CodeParamInvalid},
	{"compression.ErrInvalidOutputs", compression.ErrInvalidOutputs, Task, 400, response.CodeParamInvalid},
	{"compression.ErrTooManyOutputs", compression.ErrTooManyOutputs, Task, 400, response.CodeParamInvalid},
	{"compression.ErrTooManyJobs", compression.ErrTooManyJobs, Task, 400, response.CodeParamInvalid},
	{"lifecycle.ErrTaskNotFound", lifecycle.ErrTaskNotFound, Task, 404, response.CodeTaskNotFound},
	{"lifecycle.ErrTaskActive", lifecycle.ErrTaskActive, Task, 409, response.CodeTaskConflict},
	{"lifecycle.ErrFileNotFound", lifecycle.ErrFileNotFound, File, 404, response.CodeFileNotFound},
	{"lifecycle.ErrFileInUse", lifecycle.ErrFileInUse, File, 409, response.CodeFileConflict},
	{"upload.ErrFilenameRequired", upload.ErrFilenameRequired, Upload, 400, response.CodeParamRequired},
	{"upload.ErrInvalidSize", upload.ErrInvalidSize, Upload, 400, response.CodeParamInvalid},
	{"upload.ErrTooLarge", fmt.Errorf("%w: at most 1 bytes", upload.ErrTooLarge), Upload, 400, response.CodeParamInvalid},
	{"upload.ErrInvalidHash", upload.ErrInvalidHash, Upload, 400, response.CodeParamInvalid},
	{"upload.ErrInvalidPart", upload.ErrInvalidPart, Upload, 400, response.CodeParamInvalid},
	{"upload.ErrNotFound", upload.ErrNotFound, Upload, 404, response.CodeFileNotFound},
	{"upload.ErrForbidden", upload.ErrForbidden, Upload, 404, response.CodeFileNotFound},
	{"upload.ErrNotMultipart", upload.ErrNotMultipart, Upload, 409, response.CodeParamInvalid},
	{"upload.ErrAlreadyUploaded", upload.ErrAlreadyUploaded, Upload, 409, response.CodeParamInvalid},
	{"upload.ErrObjectMissing", upload.ErrObjectMissing, Upload, 409, response.CodeParamInvalid},
	{"project.ErrNotFound", project.ErrNotFound, Task, 404, response.CodeProjectNotFound},
	{"project.ErrNotFound", project.ErrNotFound, Project, 404, response.CodeProjectNotFound},
	{"project.ErrInvalidName", project.ErrInvalidName, Project, 400, response.CodeParamInvalid},
	{"project.ErrIsDefault", project.ErrIsDefault, Project, 409, response.CodeProjectConflict},
	{"project.ErrHasTasks", project.ErrHasTasks, Project, 409, response.CodeProjectConflict},
	{"project.ErrUsedByKey", project.ErrUsedByKey, Project, 409, response.CodeProjectConflict},
	{"usage.ErrInvalidMonth", usage.ErrInvalidMonth, Usage, 400, response.CodeParamInvalid},
	{"usage.ErrQuotaExceeded", &usage.QuotaError{Quota: usage.QuotaStorage, Limit: 1, Requested: 2}, Task, 403, response.CodeQuotaExceeded},
}

// unmapped are exported errors no shared route returns, with the reason.
var unmapped = map[string]string{
	"lifecycle.ErrDraftNotFound": "drafts exist only on /api; the draft handler maps it",
	"task.ErrInvalidSource":      "the entry point sets the source; a missing one is a server bug (500)",
}

func TestEveryServiceErrorIsMapped(t *testing.T) {
	for _, m := range mapped {
		e := m.classify(m.err)
		if e == nil {
			t.Errorf("%s: classified as internal", m.name)
			continue
		}
		if e.Status != m.status || e.Code != m.code {
			t.Errorf("%s: %d %s, want %d %s", m.name, e.Status, e.Code, m.status, m.code)
		}
		if e.Message == "" {
			t.Errorf("%s: empty message", m.name)
		}
	}
	// The quota error reaches uploads too, the same way.
	if e := Upload(&usage.QuotaError{Quota: usage.QuotaStorage}); e == nil || e.Code != response.CodeQuotaExceeded {
		t.Errorf("upload quota error: %+v", e)
	}
	// A bare ErrQuotaExceeded without numbers to report is internal.
	if e := Task(usage.ErrQuotaExceeded); e != nil {
		t.Errorf("bare ErrQuotaExceeded: %+v, want internal", e)
	}
	if e := Task(gorm.ErrRecordNotFound); e == nil || e.Status != http.StatusNotFound {
		t.Errorf("gorm.ErrRecordNotFound: %+v, want 404", e)
	}
	if e := Task(fmt.Errorf("db down")); e != nil {
		t.Errorf("unknown error: %+v, want internal", e)
	}
}

// Every exported Err* variable of the services behind /api and /v1 is in
// mapped or unmapped, so a new service error cannot fall through to a 500
// on one route and a client error on another.
func TestMappedCoversExportedErrors(t *testing.T) {
	dirs := map[string]string{
		"task":         "../../services/task",
		"upload":       "../../services/upload",
		"lifecycle":    "../../services/lifecycle",
		"usage":        "../../services/usage",
		"project":      "../../services/project",
		"imageoptions": "../../imageoptions",
		"compression":  "../../compression",
	}
	listed := map[string]bool{}
	for _, m := range mapped {
		listed[m.name] = true
	}
	for name := range unmapped {
		listed[name] = true
	}
	found := 0
	for pkg, dir := range dirs {
		for _, name := range exportedErrors(t, dir) {
			found++
			if !listed[pkg+"."+name] {
				t.Errorf("%s.%s is not in mapped or unmapped", pkg, name)
			}
		}
	}
	if found < len(mapped) {
		t.Fatalf("found %d exported errors, fewer than the %d mapped", found, len(mapped))
	}
}

func exportedErrors(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				for _, n := range spec.(*ast.ValueSpec).Names {
					if strings.HasPrefix(n.Name, "Err") {
						out = append(out, n.Name)
					}
				}
			}
		}
	}
	return out
}
