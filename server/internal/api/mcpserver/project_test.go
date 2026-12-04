package mcpserver

import (
	"testing"

	"transcoder/server/internal/models"
	"transcoder/server/internal/services/apikey"
	"transcoder/server/internal/services/project"
	"transcoder/server/internal/testutil"

	v1 "transcoder/server/internal/api/v1"

	"github.com/google/uuid"
)

// submit_task files the task under project_id, else the key's default
// project, and records source mcp and the calling key.
func TestSubmitTaskProject(t *testing.T) {
	e := setup(t)
	testutil.DefaultProject(t, e.db, e.owner)
	projects := project.NewService(e.db)
	keyProject, _ := projects.Create(t.Context(), e.owner, "agents")
	asked, _ := projects.Create(t.Context(), e.owner, "asked")
	key, plaintext, err := e.keys.Create(t.Context(), e.owner, apikey.CreateInput{Name: "agent", DefaultProjectID: &keyProject.ID})
	if err != nil {
		t.Fatal(err)
	}
	session := e.session(plaintext)
	file := e.uploaded("a.png")

	for name, c := range map[string]struct {
		args map[string]any
		want uuid.UUID
	}{
		"key default": {map[string]any{"options": map[string]any{"format": "avif"}}, keyProject.ID},
		"project_id":  {map[string]any{"options": map[string]any{"format": "webp"}, "project_id": asked.ID}, asked.ID},
	} {
		c.args["items"] = []any{map[string]any{"file_id": file.ID}}
		got, terr := call[v1.Task](t, session, "submit_task", c.args)
		if terr != nil {
			t.Fatalf("%s: %+v", name, terr)
		}
		if got.ProjectID != c.want || got.Source != models.TaskSourceMCP {
			t.Errorf("%s: project %s source %q", name, got.ProjectID, got.Source)
		}
		var stored models.Task
		if err := e.db.First(&stored, "id = ?", got.ID).Error; err != nil || stored.APIKeyID == nil || *stored.APIKeyID != key.ID {
			t.Errorf("%s: api_key_id %v, want %s", name, stored.APIKeyID, key.ID)
		}
	}

	_, terr := call[v1.Task](t, session, "submit_task", map[string]any{
		"items": []any{map[string]any{"file_id": file.ID}}, "options": map[string]any{"format": "jpeg"}, "project_id": uuid.New(),
	})
	if terr == nil || terr.Code != "error.project.not_found" {
		t.Fatalf("unknown project: %+v", terr)
	}
}
