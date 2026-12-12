package task

import (
	"errors"
	"testing"

	"transcoder/server/internal/models"
	"transcoder/server/internal/services/project"
	"transcoder/server/internal/testutil"

	"github.com/google/uuid"
)

// A task goes to the project the request names, else the key's default
// project, else the owner's default project, and keeps its source and key.
func TestCreateTaskResolvesTheProject(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := NewService(db, nil)
	projects := project.NewService(db)
	owner := uuid.New()
	file := uploadedFile(t, db, owner)
	def := testutil.DefaultProject(t, db, owner)
	keyProject, _ := projects.Create(t.Context(), owner, "key")
	asked, _ := projects.Create(t.Context(), owner, "asked")
	key := &models.APIKey{Base: models.Base{ID: uuid.New()}, OwnerID: owner, DefaultProjectID: &keyProject.ID}
	bareKey := &models.APIKey{Base: models.Base{ID: uuid.New()}, OwnerID: owner}
	items := []TaskItemInput{{FileID: file.ID}}

	for name, c := range map[string]struct {
		in   CreateTaskInput
		want uuid.UUID
	}{
		"web, no project":       {CreateTaskInput{Source: models.TaskSourceWeb}, def},
		"web, named project":    {CreateTaskInput{Source: models.TaskSourceWeb, ProjectID: &asked.ID}, asked.ID},
		"key default":           {CreateTaskInput{Source: models.TaskSourceAPI, APIKey: key}, keyProject.ID},
		"request beats the key": {CreateTaskInput{Source: models.TaskSourceMCP, APIKey: key, ProjectID: &asked.ID}, asked.ID},
		"key without a default": {CreateTaskInput{Source: models.TaskSourceAPI, APIKey: bareKey}, def},
	} {
		in := c.in
		in.OwnerID, in.Items, in.Options = owner, items, avif(70)
		got, err := s.CreateTask(t.Context(), in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.ProjectID != c.want || got.Source != in.Source {
			t.Errorf("%s: project %s source %q; want %s %q", name, got.ProjectID, got.Source, c.want, in.Source)
		}
		switch {
		case in.APIKey == nil && got.APIKeyID != nil:
			t.Errorf("%s: api_key_id %s on a web task", name, *got.APIKeyID)
		case in.APIKey != nil && (got.APIKeyID == nil || *got.APIKeyID != in.APIKey.ID):
			t.Errorf("%s: api_key_id %v, want %s", name, got.APIKeyID, in.APIKey.ID)
		}
	}

	theirs, _ := projects.Create(t.Context(), uuid.New(), "theirs")
	for _, id := range []uuid.UUID{theirs.ID, uuid.New()} {
		_, err := s.CreateTask(t.Context(), CreateTaskInput{OwnerID: owner, Source: models.TaskSourceWeb, ProjectID: &id, Items: items, Options: avif(70)})
		if !errors.Is(err, project.ErrNotFound) {
			t.Errorf("project %s: %v, want project.ErrNotFound", id, err)
		}
	}
}

// The idempotency fingerprint holds the resolved project: naming the
// default project is the same request as naming none, another project is
// a different one.
func TestIdempotencyKeyCoversTheProject(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := NewService(db, nil)
	owner := uuid.New()
	file := uploadedFile(t, db, owner)
	def := testutil.DefaultProject(t, db, owner)
	other, _ := project.NewService(db).Create(t.Context(), owner, "other")
	in := CreateTaskInput{OwnerID: owner, Source: models.TaskSourceAPI, Items: []TaskItemInput{{FileID: file.ID}},
		Options: avif(70), IdempotencyKey: "k"}

	first, replayed, err := s.Create(t.Context(), in)
	if err != nil || replayed {
		t.Fatalf("first: %v replayed=%v", err, replayed)
	}
	in.ProjectID = &def
	again, replayed, err := s.Create(t.Context(), in)
	if err != nil || !replayed || again.ID != first.ID {
		t.Fatalf("naming the default project: %v replayed=%v", err, replayed)
	}
	in.ProjectID = &other.ID
	if _, _, err := s.Create(t.Context(), in); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("another project with the same key: %v, want ErrIdempotencyConflict", err)
	}
}

// Every job records the index of its item, so an item listed twice still
// makes two rows, and jobs come back in item then output order.
func TestJobsRecordTheirItemIndex(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := NewService(db, nil)
	owner := uuid.New()
	a, b := uploadedFile(t, db, owner), uploadedFile(t, db, owner)
	got, err := s.CreateTask(t.Context(), CreateTaskInput{OwnerID: owner, Source: models.TaskSourceWeb,
		Items:   []TaskItemInput{{FileID: b.ID}, {FileID: a.ID}, {FileID: b.ID}, {URL: "https://example.com/c.png"}},
		Outputs: []byte(`[{"options":{"format":"avif"}},{"options":{"format":"webp"}}]`)})
	if err != nil {
		t.Fatal(err)
	}
	wantSources := []uuid.UUID{b.ID, a.ID, b.ID}
	if len(got.Jobs) != 8 {
		t.Fatalf("%d jobs, want 8", len(got.Jobs))
	}
	for i, j := range got.Jobs {
		if j.ItemIndex != i/2 || j.OutputIndex != i%2 {
			t.Errorf("job %d: item %d output %d", i, j.ItemIndex, j.OutputIndex)
		}
		if i/2 < len(wantSources) && j.SourceFileID != wantSources[i/2] {
			t.Errorf("job %d: source %s, want %s", i, j.SourceFileID, wantSources[i/2])
		}
	}
}

func TestListTasksByProject(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := NewService(db, nil)
	owner := uuid.New()
	file := uploadedFile(t, db, owner)
	other, _ := project.NewService(db).Create(t.Context(), owner, "other")
	for _, p := range []*uuid.UUID{nil, nil, &other.ID} {
		if _, err := s.CreateTask(t.Context(), CreateTaskInput{OwnerID: owner, Source: models.TaskSourceWeb, ProjectID: p,
			Items: []TaskItemInput{{FileID: file.ID}}, Options: avif(70)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, total, err := s.ListTasks(t.Context(), owner, ListTasksParams{}); err != nil || total != 3 {
		t.Fatalf("all: %d %v", total, err)
	}
	tasks, total, err := s.ListTasks(t.Context(), owner, ListTasksParams{ProjectID: &other.ID})
	if err != nil || total != 1 || tasks[0].ProjectID != other.ID {
		t.Fatalf("one project: %d %v", total, err)
	}
	if _, _, err := s.ListTasks(t.Context(), uuid.New(), ListTasksParams{ProjectID: &other.ID}); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("someone else's project: %v", err)
	}
}

// Stats count the tasks of one project when asked; storage stays per user.
func TestStatsByProject(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := NewService(db, nil)
	owner := uuid.New()
	file := uploadedFile(t, db, owner)
	other, _ := project.NewService(db).Create(t.Context(), owner, "other")
	for _, p := range []*uuid.UUID{nil, nil, &other.ID} {
		if _, err := s.CreateTask(t.Context(), CreateTaskInput{OwnerID: owner, Source: models.TaskSourceWeb, ProjectID: p,
			Items: []TaskItemInput{{URL: "https://example.com/a.jpg"}}, Options: avif(70)}); err != nil {
			t.Fatal(err)
		}
	}
	total := func(st *StatsResponse) int {
		return st.Pending + st.Processing + st.Completed + st.Failed + st.PartiallyFailed
	}
	all, err := s.GetStats(t.Context(), owner, nil)
	if err != nil || total(all) != 3 || all.DailyChart[6] != 3 {
		t.Fatalf("all: %+v %v", all, err)
	}
	one, err := s.GetStats(t.Context(), owner, &other.ID)
	if err != nil || total(one) != 1 || one.DailyChart[6] != 1 {
		t.Fatalf("one project: %+v %v", one, err)
	}
	if one.StorageUsed != all.StorageUsed || one.StorageUsed < file.Size {
		t.Errorf("storage: %d in the project, %d in all; want the user's %d+", one.StorageUsed, all.StorageUsed, file.Size)
	}
	if _, err := s.GetStats(t.Context(), uuid.New(), &other.ID); !errors.Is(err, project.ErrNotFound) {
		t.Fatalf("someone else's project: %v", err)
	}
}
