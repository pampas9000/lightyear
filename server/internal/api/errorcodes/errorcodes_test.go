package errorcodes

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"transcoder/server/internal/services/jobstate"

	"github.com/gofiber/fiber/v3"
)

const (
	internalDir = "../.."       // server/internal
	repoRoot    = "../../../.." // the repository
)

// responseCodes reads the Code* constants of package response: name to value.
func responseCodes(t *testing.T) map[string]string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filepath.Join(internalDir, "api/response/codes.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if lit, ok := vs.Values[i].(*ast.BasicLit); ok {
					v, _ := strconv.Unquote(lit.Value)
					out[name.Name] = v
				}
			}
		}
	}
	return out
}

// sourceFiles parses every non-test Go file under server/internal.
func sourceFiles(t *testing.T) map[string]*ast.File {
	t.Helper()
	out := map[string]*ast.File{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(internalDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		out[path] = f
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// codeName returns X for an expression CodeX or response.CodeX.
func codeName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		if strings.HasPrefix(e.Name, "Code") {
			return e.Name
		}
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && x.Name == "response" && strings.HasPrefix(e.Sel.Name, "Code") {
			return e.Sel.Name
		}
	}
	return ""
}

var fiberStatuses = map[string]int{
	"StatusBadRequest":            fiber.StatusBadRequest,
	"StatusUnauthorized":          fiber.StatusUnauthorized,
	"StatusForbidden":             fiber.StatusForbidden,
	"StatusNotFound":              fiber.StatusNotFound,
	"StatusMethodNotAllowed":      fiber.StatusMethodNotAllowed,
	"StatusConflict":              fiber.StatusConflict,
	"StatusGone":                  fiber.StatusGone,
	"StatusRequestEntityTooLarge": fiber.StatusRequestEntityTooLarge,
	"StatusTooManyRequests":       fiber.StatusTooManyRequests,
	"StatusInternalServerError":   fiber.StatusInternalServerError,
	"StatusServiceUnavailable":    fiber.StatusServiceUnavailable,
}

// The table holds exactly the error codes package response defines, once each.
func TestAPICodesMatchResponseCodes(t *testing.T) {
	consts := responseCodes(t)
	want := map[string]bool{}
	for name, v := range consts {
		if name != "CodeOK" {
			want[v] = true
		}
	}
	seen := map[string]bool{}
	for _, c := range APICodes {
		if seen[string(c.Code)] {
			t.Errorf("%s is listed twice", c.Code)
		}
		seen[string(c.Code)] = true
		if !want[string(c.Code)] {
			t.Errorf("%s is not a constant in response/codes.go", c.Code)
		}
		if len(c.Statuses) == 0 || c.Message == "" || !slices.Contains(apiCategories, c.Category) {
			t.Errorf("%s: incomplete entry %+v", c.Code, c)
		}
	}
	for v := range want {
		if !seen[v] {
			t.Errorf("%s is defined in response/codes.go but missing from APICodes", v)
		}
	}
}

// Every status and code the server writes together is in the table, and
// every code in the table is written somewhere. Calls whose status is not a
// fiber.Status* constant (the framework error handler) are checked by hand.
func TestAPICodesMatchCallSites(t *testing.T) {
	consts := responseCodes(t)
	statuses := map[string][]int{}
	for _, c := range APICodes {
		statuses[string(c.Code)] = c.Statuses
	}
	used := map[string]bool{}
	for path, f := range sourceFiles(t) {
		if strings.HasSuffix(filepath.ToSlash(path), "api/response/codes.go") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if name := codeName(asExpr(n)); name != "" && name != "CodeOK" {
				used[consts[name]] = true
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			var fn string
			switch f := call.Fun.(type) {
			case *ast.Ident:
				fn = f.Name
			case *ast.SelectorExpr:
				fn = f.Sel.Name
			}
			var statusArg, codeArg ast.Expr
			switch {
			case (fn == "RespondError" || fn == "RespondErrorWithDetails") && len(call.Args) >= 3:
				statusArg, codeArg = call.Args[1], call.Args[2]
			case fn == "newError" && len(call.Args) >= 2:
				statusArg, codeArg = call.Args[0], call.Args[1]
			default:
				return true
			}
			name := codeName(codeArg)
			sel, ok := statusArg.(*ast.SelectorExpr)
			if name == "" || !ok {
				return true
			}
			status, known := fiberStatuses[sel.Sel.Name]
			if !known {
				t.Errorf("%s: add fiber.%s to fiberStatuses", path, sel.Sel.Name)
				return true
			}
			if code := consts[name]; !slices.Contains(statuses[code], status) {
				t.Errorf("%s: %s is sent with %d, which APICodes does not list", path, code, status)
			}
			return true
		})
	}
	for _, c := range APICodes {
		if !used[string(c.Code)] {
			t.Errorf("%s is never sent; remove it", c.Code)
		}
	}
}

func asExpr(n ast.Node) ast.Expr {
	e, _ := n.(ast.Expr)
	return e
}

// The worker's codes are the ones compute/worker/src/error.rs writes, and the
// orchestrator's are the ones it writes.
func TestJobCodesMatchWriters(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "compute/worker/src/error.rs"))
	if err != nil {
		t.Fatal(err)
	}
	rust := map[string]bool{}
	for _, m := range regexp.MustCompile(`=> "([a-z_]+)",`).FindAllStringSubmatch(string(raw), -1) {
		rust[m[1]] = true
	}
	if len(rust) == 0 {
		t.Fatal("found no codes in error.rs; the pattern no longer matches")
	}
	listed := map[string]bool{}
	for _, c := range JobCodes {
		if listed[c.Code] {
			t.Errorf("%s is listed twice", c.Code)
		}
		listed[c.Code] = true
		if !slices.Contains(jobCategories, c.Category) || len(c.Sources) == 0 {
			t.Errorf("%s: incomplete entry %+v", c.Code, c)
		}
		if slices.Contains(c.Sources, SourceWorker) != rust[c.Code] {
			t.Errorf("%s: sources %v, but error.rs writes it: %v", c.Code, c.Sources, rust[c.Code])
		}
	}
	for code := range rust {
		if !listed[code] {
			t.Errorf("error.rs writes %s, which JobCodes does not list", code)
		}
	}

	orch, err := os.ReadFile(filepath.Join(internalDir, "services/orchestrator/service.go"))
	if err != nil {
		t.Fatal(err)
	}
	written := map[string]bool{jobstate.CancelCode: true}
	for _, m := range regexp.MustCompile(`retryOrFail\([^,]+, [^,]+, "([a-z_]+)"`).FindAllStringSubmatch(string(orch), -1) {
		written[m[1]] = true
	}
	for _, c := range JobCodes {
		if slices.Contains(c.Sources, SourceOrchestrator) != written[c.Code] {
			t.Errorf("%s: sources %v, but the orchestrator writes it: %v", c.Code, c.Sources, written[c.Code])
		}
	}
	for code := range written {
		if !listed[code] {
			t.Errorf("the orchestrator writes %s, which JobCodes does not list", code)
		}
	}
	if !slices.Contains(slices.Collect(maps.Keys(written)), "execution_timeout") {
		t.Error("the orchestrator no longer writes execution_timeout through retryOrFail; update this test")
	}
}
