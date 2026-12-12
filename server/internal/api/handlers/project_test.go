package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"transcoder/server/internal/models"
	"transcoder/server/internal/services/apikey"
	"transcoder/server/internal/services/lifecycle"
	"transcoder/server/internal/services/project"
	"transcoder/server/internal/services/task"
	"transcoder/server/internal/testutil"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
)

type consoleEnvelope struct {
	Code    string          `json:"code"`
	Data    json.RawMessage `json:"data"`
	Details json.RawMessage `json:"details"`
}

// The console manages projects, submits into them (source web, no key) and
// filters the task list by them; deletion refusals name their reason.
func TestConsoleProjects(t *testing.T) {
	db := testutil.OpenDatabase(t)
	owner := uuid.New()
	def := testutil.DefaultProject(t, db, owner)
	app := fiber.New()
	app.Use(asTestUser)
	api := app.Group("/api")
	NewProjectHandler(project.NewService(db)).Install(api)
	NewTaskHandler(task.NewService(db, nil), lifecycle.NewService(db, nopStore{}, "bucket", lifecycle.Days(30, 30))).Install(api)
	NewAPIKeyHandler(apikey.NewService(db)).Install(api)

	call := func(method, path, body string) (int, consoleEnvelope) {
		t.Helper()
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-User", owner.String())
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var env consoleEnvelope
		raw, _ := io.ReadAll(res.Body)
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("%s %s: %s", method, path, raw)
		}
		return res.StatusCode, env
	}

	status, env := call(http.MethodPost, "/api/projects", `{"name":"Blog"}`)
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, env.Code)
	}
	var blog models.Project
	_ = json.Unmarshal(env.Data, &blog)
	if status, env := call(http.MethodPost, "/api/projects", `{"name":"  "}`); status != http.StatusBadRequest || env.Code != "error.param.invalid" {
		t.Errorf("blank name: %d %s", status, env.Code)
	}
	if status, _ := call(http.MethodPatch, "/api/projects/"+blog.ID.String(), `{"name":"Journal"}`); status != http.StatusOK {
		t.Errorf("rename: %d", status)
	}
	if status, env := call(http.MethodPatch, "/api/projects/"+uuid.NewString(), `{"name":"x"}`); status != http.StatusNotFound || env.Code != "error.project.not_found" {
		t.Errorf("rename missing: %d %s", status, env.Code)
	}

	src := models.File{OwnerID: owner, Name: "a.png", Path: "uploads/a.png", Status: models.FileUploaded}
	db.Create(&src)
	status, env = call(http.MethodPost, "/api/tasks", `{"project_id":"`+blog.ID.String()+`","items":[{"file_id":"`+src.ID.String()+`"}],"options":{"format":"webp"}}`)
	if status != http.StatusCreated {
		t.Fatalf("create task: %d %s", status, env.Code)
	}
	var created models.Task
	_ = json.Unmarshal(env.Data, &created)
	if created.ProjectID != blog.ID || created.Source != models.TaskSourceWeb || created.APIKeyID != nil {
		t.Errorf("task: project %s source %q key %v", created.ProjectID, created.Source, created.APIKeyID)
	}
	if status, env := call(http.MethodPost, "/api/tasks", `{"project_id":"`+uuid.NewString()+`","items":[{"file_id":"`+src.ID.String()+`"}],"options":{"format":"webp"}}`); status != http.StatusNotFound || env.Code != "error.project.not_found" {
		t.Errorf("task into a missing project: %d %s", status, env.Code)
	}
	_, env = call(http.MethodGet, "/api/tasks?project_id="+def.String(), "")
	var page struct {
		Total int64 `json:"total"`
	}
	_ = json.Unmarshal(env.Data, &page)
	if page.Total != 0 {
		t.Errorf("default project lists %d tasks", page.Total)
	}

	// Stats follow the same filter: the Blog task, none in the default project.
	for id, want := range map[string]int{blog.ID.String(): 1, def.String(): 0} {
		status, env := call(http.MethodGet, "/api/tasks/stats?project_id="+id, "")
		var st struct {
			Pending         int `json:"PENDING"`
			Processing      int `json:"PROCESSING"`
			Completed       int `json:"COMPLETED"`
			Failed          int `json:"FAILED"`
			PartiallyFailed int `json:"PARTIALLY_FAILED"`
		}
		_ = json.Unmarshal(env.Data, &st)
		if n := st.Pending + st.Processing + st.Completed + st.Failed + st.PartiallyFailed; status != http.StatusOK || n != want {
			t.Errorf("stats of %s: %d, %d tasks; want %d", id, status, n, want)
		}
	}
	if status, env := call(http.MethodGet, "/api/tasks/stats?project_id="+uuid.NewString(), ""); status != http.StatusNotFound || env.Code != "error.project.not_found" {
		t.Errorf("stats of a missing project: %d %s", status, env.Code)
	}

	reason := func(env consoleEnvelope) string {
		var d struct {
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(env.Details, &d)
		return d.Reason
	}
	if status, env := call(http.MethodDelete, "/api/projects/"+def.String(), ""); status != http.StatusConflict || reason(env) != project.ReasonDefault {
		t.Errorf("delete default: %d %s", status, reason(env))
	}
	if status, env := call(http.MethodDelete, "/api/projects/"+blog.ID.String(), ""); status != http.StatusConflict || env.Code != "error.project.conflict" || reason(env) != project.ReasonHasTasks {
		t.Errorf("delete with tasks: %d %s %s", status, env.Code, reason(env))
	}

	status, env = call(http.MethodPost, "/api/projects", `{"name":"CI"}`)
	var ci models.Project
	_ = json.Unmarshal(env.Data, &ci)
	if status, env := call(http.MethodPost, "/api/api-keys", `{"name":"k","default_project_id":"`+uuid.NewString()+`"}`); status != http.StatusNotFound || env.Code != "error.project.not_found" {
		t.Errorf("key with a missing default project: %d %s", status, env.Code)
	}
	status, env = call(http.MethodPost, "/api/api-keys", `{"name":"k","default_project_id":"`+ci.ID.String()+`"}`)
	var key struct {
		APIKey models.APIKey `json:"api_key"`
	}
	_ = json.Unmarshal(env.Data, &key)
	if status != http.StatusCreated || key.APIKey.DefaultProjectID == nil || *key.APIKey.DefaultProjectID != ci.ID {
		t.Fatalf("key with a default project: %d %+v", status, key.APIKey)
	}
	if status, env := call(http.MethodDelete, "/api/projects/"+ci.ID.String(), ""); status != http.StatusConflict || reason(env) != project.ReasonUsedByKey {
		t.Errorf("delete a key's default: %d %s", status, reason(env))
	}
	call(http.MethodDelete, "/api/api-keys/"+key.APIKey.ID.String(), "")
	if status, _ := call(http.MethodDelete, "/api/projects/"+ci.ID.String(), ""); status != http.StatusOK {
		t.Errorf("delete after revoking: %d", status)
	}
}
