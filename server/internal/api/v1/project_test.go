package v1

import (
	"net/http"
	"testing"

	"transcoder/server/internal/api/response"
	"transcoder/server/internal/models"
	"transcoder/server/internal/services/apikey"
	"transcoder/server/internal/services/project"
	"transcoder/server/internal/testutil"

	"github.com/google/uuid"
)

// POST /v1/tasks files the task under the requested project, else the key's
// default project, else the user's; records source api and the key; and
// GET /v1/tasks filters by project.
func TestTasksAndProjects(t *testing.T) {
	e := setup(t)
	def := testutil.DefaultProject(t, e.db, e.owner)
	projects := project.NewService(e.db)
	keyProject, _ := projects.Create(t.Context(), e.owner, "key project")
	asked, _ := projects.Create(t.Context(), e.owner, "asked")
	theirs, _ := projects.Create(t.Context(), uuid.New(), "theirs")
	plain := e.key()
	keyed, keyedPlain, err := e.keys.Create(t.Context(), e.owner, apikey.CreateInput{Name: "keyed", DefaultProjectID: &keyProject.ID})
	if err != nil {
		t.Fatal(err)
	}
	file := e.uploaded("a.png")

	submit := func(key, projectField string, quality int) (int, string, Task) {
		t.Helper()
		body := `{` + projectField + `"items":[{"file_id":"` + file.ID.String() + `"}],"options":{"format":"webp","quality":` + itoa(quality) + `}}`
		res, env := e.do(http.MethodPost, "/v1/tasks", key, body)
		if res.StatusCode != http.StatusAccepted {
			return res.StatusCode, env.Code, Task{}
		}
		return res.StatusCode, env.Code, decode[Task](t, env.Data)
	}
	for name, c := range map[string]struct {
		key, field string
		want       uuid.UUID
	}{
		"user default":       {plain, ``, def},
		"key default":        {keyedPlain, ``, keyProject.ID},
		"request beats key":  {keyedPlain, `"project_id":"` + asked.ID.String() + `",`, asked.ID},
		"request, plain key": {plain, `"project_id":"` + asked.ID.String() + `",`, asked.ID},
	} {
		status, code, task := submit(c.key, c.field, 50+len(name))
		if status != http.StatusAccepted {
			t.Fatalf("%s: %d %s", name, status, code)
		}
		if task.ProjectID != c.want || task.Source != models.TaskSourceAPI {
			t.Errorf("%s: project %s source %q, want %s api", name, task.ProjectID, task.Source, c.want)
		}
		var stored models.Task
		e.db.First(&stored, "id = ?", task.ID)
		if stored.APIKeyID == nil || (c.key == keyedPlain) != (*stored.APIKeyID == keyed.ID) {
			t.Errorf("%s: api_key_id %v", name, stored.APIKeyID)
		}
	}
	for name, id := range map[string]uuid.UUID{"someone else's": theirs.ID, "missing": uuid.New()} {
		if status, code, _ := submit(plain, `"project_id":"`+id.String()+`",`, 90); status != http.StatusNotFound || code != string(response.CodeProjectNotFound) {
			t.Errorf("%s project: %d %s, want 404 %s", name, status, code, response.CodeProjectNotFound)
		}
	}

	_, env := e.do(http.MethodGet, "/v1/tasks?project_id="+asked.ID.String(), plain, "")
	if list := decode[response.List[Task]](t, env.Data); list.Total != 2 || list.Items[0].ProjectID != asked.ID {
		t.Errorf("filtered list: %+v", list)
	}
	if res, env := e.do(http.MethodGet, "/v1/tasks?project_id="+theirs.ID.String(), plain, ""); res.StatusCode != http.StatusNotFound || env.Code != string(response.CodeProjectNotFound) {
		t.Errorf("filter by someone else's project: %d %s", res.StatusCode, env.Code)
	}
	if res, env := e.do(http.MethodGet, "/v1/tasks?project_id=nope", plain, ""); res.StatusCode != http.StatusBadRequest || env.Code != string(response.CodeParamInvalid) {
		t.Errorf("malformed project_id: %d %s", res.StatusCode, env.Code)
	}

	_, env = e.do(http.MethodGet, "/v1/projects", plain, "")
	list := decode[response.List[Project]](t, env.Data)
	if list.Total != 3 || list.Items[0].ID != def || !list.Items[0].IsDefault {
		t.Errorf("projects: %+v", list)
	}
	if res, _ := e.do(http.MethodGet, "/v1/projects", e.key(apikey.ScopeTasksWrite), ""); res.StatusCode != http.StatusForbidden {
		t.Errorf("projects without tasks:read: %d", res.StatusCode)
	}
}
