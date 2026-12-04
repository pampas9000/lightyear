package orchestrator_test

import (
	"encoding/json"
	"testing"

	"transcoder/server/internal/models"
	"transcoder/server/internal/services/orchestrator"
	"transcoder/server/internal/services/project"
	taskservice "transcoder/server/internal/services/task"
	"transcoder/server/internal/testutil"

	"github.com/google/uuid"
)

func (f fixture) usage(t *testing.T) []models.UsageRecord {
	t.Helper()
	var recs []models.UsageRecord
	if err := f.db.Order("created_at, kind").Find(&recs).Error; err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestCompletedAttemptIsMeteredOnceByEncodeRounds(t *testing.T) {
	f := setup(t, 1)
	f.dispatch(t)
	job := f.job(t, 0)
	r := completed(job, f.attempt(t, job).OutputKey)
	rounds, ms := 6, int64(820)
	r.EncodeRounds, r.ComputeMS = &rounds, &ms
	f.process(t, r)
	// A redelivered result is ignored, and a record for the same attempt
	// would be refused by the (attempt_id, kind) key anyway.
	f.process(t, r)

	recs := f.usage(t)
	if len(recs) != 1 {
		t.Fatalf("want one usage record, got %+v", recs)
	}
	got := recs[0]
	if got.Kind != models.UsageProcess || got.Units != 6 || got.EncodeRounds != 6 || got.ComputeMS != 820 ||
		got.OwnerID != f.task.OwnerID || got.TaskID != f.task.ID || got.JobID != job.ID ||
		got.AttemptID == nil || *got.AttemptID != *job.CurrentAttemptID ||
		got.OutputBytes != 1234 || got.OutputPixels != 640*480 {
		t.Fatalf("unexpected record: %+v", got)
	}
}

func TestCompletionWithoutReportedRoundsCostsOneUnit(t *testing.T) {
	f := setup(t, 1)
	f.dispatch(t)
	job := f.job(t, 0)
	f.process(t, completed(job, f.attempt(t, job).OutputKey))
	if recs := f.usage(t); len(recs) != 1 || recs[0].Units != 1 {
		t.Fatalf("want 1 unit, got %+v", recs)
	}
}

func TestFailedAttemptsAreRecordedWithoutUnits(t *testing.T) {
	f := setup(t, 1)
	f.dispatch(t)
	job := f.job(t, 0)
	r := failed(job, false)
	ms := int64(300)
	r.ComputeMS = &ms
	f.process(t, r)
	recs := f.usage(t)
	if len(recs) != 1 || recs[0].Kind != models.UsageFailed || recs[0].Units != 0 || recs[0].ComputeMS != 300 {
		t.Fatalf("unexpected records: %+v", recs)
	}
}

func TestURLFetchIsRecordedOnce(t *testing.T) {
	f := newFixture(t, orchestrator.Limits{})
	f.submitURL(t, uuid.New(), `[{"options":{"format":"avif"}}]`)
	f.dispatch(t)
	file, job := f.source(t), f.job(t, 0)
	f.process(t, fetchedReport(job, file))
	f.process(t, fetchedReport(job, file))
	f.process(t, completed(job, f.attempt(t, job).OutputKey))

	var fetches, processes []models.UsageRecord
	for _, r := range f.usage(t) {
		switch r.Kind {
		case models.UsageFetch:
			fetches = append(fetches, r)
		case models.UsageProcess:
			processes = append(processes, r)
		}
	}
	if len(fetches) != 1 || fetches[0].InputBytes != 4321 || fetches[0].Units != 0 {
		t.Fatalf("want one fetch of 4321 bytes, got %+v", fetches)
	}
	if len(processes) != 1 || processes[0].Units != 1 {
		t.Fatalf("want one processed output, got %+v", processes)
	}
}

// Every usage record carries the project of its job's task: a completed
// attempt, a reuse in a task of another project, and a URL fetch.
func TestUsageRecordsCarryTheTaskProject(t *testing.T) {
	f := newFixture(t, orchestrator.Limits{})
	owner := uuid.New()
	testutil.DefaultProject(t, f.db, owner)
	projects := project.NewService(f.db)
	first, _ := projects.Create(t.Context(), owner, "first")
	second, _ := projects.Create(t.Context(), owner, "second")
	fetching, _ := projects.Create(t.Context(), owner, "fetching")

	file := models.File{OwnerID: owner, Status: models.FileUploaded, Name: "a.png", Path: "uploads/" + uuid.NewString() + ".png"}
	if err := f.db.Create(&file).Error; err != nil {
		t.Fatal(err)
	}
	submit := func(p uuid.UUID, item taskservice.TaskItemInput) *models.Task {
		t.Helper()
		tk, err := f.tasks.CreateTask(t.Context(), taskservice.CreateTaskInput{OwnerID: owner, Source: models.TaskSourceAPI,
			ProjectID: &p, Items: []taskservice.TaskItemInput{item}, Options: json.RawMessage(`{"format":"avif"}`)})
		if err != nil {
			t.Fatal(err)
		}
		return tk
	}

	f.task = submit(first.ID, taskservice.TaskItemInput{FileID: file.ID})
	f.dispatch(t)
	job := f.job(t, 0)
	f.process(t, completed(job, f.attempt(t, job).OutputKey))

	reused := submit(second.ID, taskservice.TaskItemInput{FileID: file.ID})
	if reused.Status != models.TaskCompleted {
		t.Fatalf("second task was not completed by reuse: %s", reused.Status)
	}

	f.task = submit(fetching.ID, taskservice.TaskItemInput{URL: sourceURL})
	f.dispatch(t)
	job = f.job(t, 0)
	f.process(t, fetchedReport(job, f.source(t)))

	want := map[string]uuid.UUID{models.UsageProcess: first.ID, models.UsageReuse: second.ID, models.UsageFetch: fetching.ID}
	recs := f.usage(t)
	if len(recs) != len(want) {
		t.Fatalf("records: %+v", recs)
	}
	for _, r := range recs {
		if r.ProjectID != want[r.Kind] {
			t.Errorf("%s record: project %s, want %s", r.Kind, r.ProjectID, want[r.Kind])
		}
	}
}
