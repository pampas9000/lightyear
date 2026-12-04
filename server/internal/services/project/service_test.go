package project_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"transcoder/server/internal/models"
	"transcoder/server/internal/services/apikey"
	"transcoder/server/internal/services/project"
	"transcoder/server/internal/testutil"

	"github.com/google/uuid"
)

func TestCreateRenameAndList(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := project.NewService(db)
	owner := uuid.New()
	def := testutil.DefaultProject(t, db, owner)

	for _, name := range []string{"", "   ", strings.Repeat("x", 65)} {
		if _, err := s.Create(t.Context(), owner, name); !errors.Is(err, project.ErrInvalidName) {
			t.Errorf("create %q: %v, want ErrInvalidName", name, err)
		}
	}
	a, err := s.Create(t.Context(), owner, "  Site A  ")
	if err != nil || a.Name != "Site A" || a.IsDefault {
		t.Fatalf("create: %+v %v", a, err)
	}
	if _, err := s.Create(t.Context(), owner, "Site B"); err != nil {
		t.Fatal(err)
	}
	renamed, err := s.Rename(t.Context(), owner, a.ID, "Shop")
	if err != nil || renamed.Name != "Shop" {
		t.Fatalf("rename: %+v %v", renamed, err)
	}
	// The default project may be renamed; it stays the default.
	if p, err := s.Rename(t.Context(), owner, def, "Inbox"); err != nil || !p.IsDefault {
		t.Fatalf("rename default: %+v %v", p, err)
	}
	if _, err := s.Rename(t.Context(), uuid.New(), a.ID, "theirs"); !errors.Is(err, project.ErrNotFound) {
		t.Errorf("rename someone else's: %v", err)
	}

	list, total, err := s.List(t.Context(), owner, 10, 0)
	if err != nil || total != 3 || len(list) != 3 {
		t.Fatalf("list: %d of %d, %v", len(list), total, err)
	}
	if !list[0].IsDefault || list[1].Name != "Shop" || list[2].Name != "Site B" {
		t.Errorf("order: %s, %s, %s; want the default first, then oldest first", list[0].Name, list[1].Name, list[2].Name)
	}
	if others, total, _ := s.List(t.Context(), uuid.New(), 10, 0); total != 0 || len(others) != 0 {
		t.Errorf("another owner sees %d projects", total)
	}
}

func TestResolveOrder(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := project.NewService(db)
	owner := uuid.New()
	def := testutil.DefaultProject(t, db, owner)
	keyProject, _ := s.Create(t.Context(), owner, "key")
	asked, _ := s.Create(t.Context(), owner, "asked")
	theirs, _ := s.Create(t.Context(), uuid.New(), "theirs")

	for name, c := range map[string]struct {
		requested, keyDefault *uuid.UUID
		want                  uuid.UUID
		err                   error
	}{
		"request wins":           {&asked.ID, &keyProject.ID, asked.ID, nil},
		"key default":            {nil, &keyProject.ID, keyProject.ID, nil},
		"user default":           {nil, nil, def, nil},
		"someone else's project": {&theirs.ID, nil, uuid.Nil, project.ErrNotFound},
		"no such project":        {new(uuid.New()), nil, uuid.Nil, project.ErrNotFound},
	} {
		got, err := project.Resolve(db, owner, c.requested, c.keyDefault)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: %s, %v; want %s, %v", name, got, err, c.want, c.err)
		}
	}
	if _, err := project.Resolve(db, uuid.New(), nil, nil); !errors.Is(err, project.ErrNotFound) {
		t.Errorf("owner without a default project: %v", err)
	}
}

func TestDeleteRules(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := project.NewService(db)
	keys := apikey.NewService(db)
	owner := uuid.New()
	def := testutil.DefaultProject(t, db, owner)

	if _, err := s.Delete(t.Context(), owner, def); !errors.Is(err, project.ErrIsDefault) {
		t.Errorf("delete default: %v", err)
	}

	busy, _ := s.Create(t.Context(), owner, "busy")
	task := models.Task{OwnerID: owner, ProjectID: busy.ID, Source: models.TaskSourceWeb, Status: models.TaskCompleted}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(t.Context(), owner, busy.ID); !errors.Is(err, project.ErrHasTasks) {
		t.Errorf("delete with tasks: %v", err)
	}
	db.Delete(&task)
	if _, err := s.Delete(t.Context(), owner, busy.ID); err != nil {
		t.Errorf("delete once empty: %v", err)
	}

	keyed, _ := s.Create(t.Context(), owner, "keyed")
	key, _, err := keys.Create(t.Context(), owner, apikey.CreateInput{Name: "ci", DefaultProjectID: &keyed.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(t.Context(), owner, keyed.ID); !errors.Is(err, project.ErrUsedByKey) {
		t.Errorf("delete a key's default: %v", err)
	}
	if _, err := keys.Revoke(t.Context(), owner, key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Delete(t.Context(), owner, keyed.ID); err != nil {
		t.Fatalf("delete after revoking the key: %v", err)
	}
	var reloaded models.APIKey
	if err := db.First(&reloaded, "id = ?", key.ID).Error; err != nil || reloaded.DefaultProjectID != nil {
		t.Errorf("revoked key still names the deleted project: %v %v", reloaded.DefaultProjectID, err)
	}

	other, _ := s.Create(t.Context(), owner, "other")
	if _, err := s.Delete(t.Context(), uuid.New(), other.ID); !errors.Is(err, project.ErrNotFound) {
		t.Errorf("delete someone else's: %v", err)
	}
	if _, err := s.Delete(t.Context(), owner, uuid.New()); !errors.Is(err, project.ErrNotFound) {
		t.Errorf("delete missing: %v", err)
	}
}

// A key can only default to one of its owner's projects.
func TestKeyDefaultProjectMustBeTheOwners(t *testing.T) {
	db := testutil.OpenDatabase(t)
	keys := apikey.NewService(db)
	owner := uuid.New()
	theirs, _ := project.NewService(db).Create(t.Context(), uuid.New(), "theirs")
	for _, id := range []uuid.UUID{theirs.ID, uuid.New()} {
		if _, _, err := keys.Create(t.Context(), owner, apikey.CreateInput{Name: "k", DefaultProjectID: &id}); !errors.Is(err, project.ErrNotFound) {
			t.Errorf("default %s: %v, want ErrNotFound", id, err)
		}
	}
}

// Delete holds the project while it checks; a task created against it in
// the meantime waits and then finds no project.
func TestDeleteBlocksConcurrentUse(t *testing.T) {
	db := testutil.OpenDatabase(t)
	s := project.NewService(db)
	owner := uuid.New()
	p, _ := s.Create(t.Context(), owner, "p")

	tx := db.Begin()
	defer tx.Rollback()
	if err := project.Lock(tx, owner, p.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.Delete(t.Context(), owner, p.ID)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("delete did not wait for the lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	// The holder adds a task, as task creation does, then commits.
	if err := tx.Create(&models.Task{OwnerID: owner, ProjectID: p.ID, Source: models.TaskSourceAPI}).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, project.ErrHasTasks) {
		t.Fatalf("delete after a concurrent task: %v, want ErrHasTasks", err)
	}
}
