package task

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"transcoder/server/internal/compression"
	"transcoder/server/internal/imageoptions"
	"transcoder/server/internal/models"
	"transcoder/server/internal/pkg/dberr"
	"transcoder/server/internal/services/jobstate"
	"transcoder/server/internal/services/project"
	"transcoder/server/internal/services/storage"
	"transcoder/server/internal/services/usage"
	taskqueue "transcoder/server/internal/task"
	"transcoder/server/pkg/util"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

var (
	ErrNoItemsProvided  = errors.New("at least one item is required to create a task")
	ErrTooManyItems     = errors.New("at most 100 items are allowed per task")
	ErrOptionsRequired  = errors.New("exactly one of options, outputs, or workflow_id is required")
	ErrTargetNotAllowed = errors.New("target is only allowed alongside top-level options")
	ErrRetrySingleJob   = errors.New("changing options or target requires specifying a single job")
	ErrWorkflowNotFound = errors.New("workflow not found")
	// ErrItemSource: an item gives neither or both of file_id and url.
	ErrItemSource = errors.New("each item needs exactly one of file_id or url")
	// ErrInvalidURL: an item's url is not an absolute http(s) URL the worker
	// could fetch. Whether the address is allowed is decided by the worker.
	ErrInvalidURL          = errors.New("url must be an absolute http or https URL without user info, at most 2048 bytes")
	ErrFileNotFound        = errors.New("file not found or not uploaded")
	ErrIdempotencyConflict = errors.New("idempotency key conflict: request payload mismatch")
	ErrIdempotencyKey      = errors.New("idempotency key is too long (max 255 bytes)")
	ErrTaskNotFound        = errors.New("task not found")
	ErrNoJobsToRetry       = errors.New("no failed jobs available to retry")
	ErrJobNotRetryable     = errors.New("active jobs cannot be retried")
	ErrInvalidJobID        = errors.New("job does not belong to task")
	// ErrSourceUnavailable: a job to retry reads a source file that has
	// expired or was deleted.
	ErrSourceUnavailable = errors.New("source file has expired or was deleted")
	// ErrInvalidStatus: a task list filter names no task status.
	ErrInvalidStatus = errors.New("unknown task status")
	// ErrInvalidSource: the caller set no known task source. A programming
	// error, not the client's.
	ErrInvalidSource = errors.New("unknown task source")
)

const maxItems = compression.MaxItems

// MaxIdempotencyKeyLen is the longest accepted idempotency key, in bytes.
const MaxIdempotencyKeyLen = 255

type CreateTaskInput struct {
	OwnerID uuid.UUID
	// ProjectID is the project the request names; nil picks the API key's
	// default project, then the owner's (see project.Resolve).
	ProjectID *uuid.UUID
	// Source is the entry point (models.TaskSource*); required.
	Source string
	// APIKey is the key a /v1 or MCP request authenticated with; nil for
	// the web console.
	APIKey     *models.APIKey
	WorkflowID *uuid.UUID
	Items      []TaskItemInput
	// Options (+ optional Target), Outputs, and WorkflowID are mutually exclusive.
	Options        json.RawMessage
	Target         json.RawMessage
	Outputs        json.RawMessage
	IdempotencyKey string
}

// TaskItemInput is one source: an uploaded file, or a URL the worker fetches
// before processing. Exactly one of FileID and URL is set.
type TaskItemInput struct {
	FileID uuid.UUID `json:"file_id"`
	URL    string    `json:"url,omitempty"`
}

// MaxURLLen is the longest accepted source URL, in bytes. Presigned URLs
// carry long signatures, so this is generous.
const MaxURLLen = 2048

// ValidateSourceURL checks the form of a source URL only. Nothing is fetched
// or resolved here: the worker decides whether the address may be reached.
func ValidateSourceURL(raw string) error {
	if raw == "" || len(raw) > MaxURLLen || strings.TrimSpace(raw) != raw {
		return ErrInvalidURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Hostname() == "" {
		return ErrInvalidURL
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return ErrInvalidURL
	}
	return nil
}

func validateItems(items []TaskItemInput) error {
	for _, item := range items {
		hasFile, hasURL := item.FileID != uuid.Nil, item.URL != ""
		if hasFile == hasURL {
			return ErrItemSource
		}
		if hasURL {
			if err := ValidateSourceURL(item.URL); err != nil {
				return err
			}
		}
	}
	return nil
}

// urlFile is the FETCHING file for a URL item. Its name is the last segment
// of the URL path, which names the outputs; its object is written by the
// worker that fetches it.
func urlFile(owner uuid.UUID, raw string) models.File {
	id := util.NewUuidV7()
	name := "image"
	if u, err := url.Parse(raw); err == nil {
		if base := sanitizeName(path.Base(u.Path)); base != "" && base != "." && base != ".." {
			name = base
		}
	}
	ext := strings.ToLower(path.Ext(name))
	if !simpleExt.MatchString(ext) {
		ext = ""
	}
	return models.File{
		Base: models.Base{ID: id}, OwnerID: owner, Name: name, Status: models.FileFetching,
		Path: fmt.Sprintf("uploads/%s/%s%s", owner, id, ext), SourceURL: raw,
	}
}

var simpleExt = regexp.MustCompile(`^\.[a-z0-9]{1,5}$`)

// sanitizeName drops control characters and path separators and caps the
// name at 200 bytes without splitting a character.
func sanitizeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' || r == utf8.RuneError {
			return -1
		}
		return r
	}, strings.TrimSpace(name))
	for len(name) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

type Service struct {
	db     *gorm.DB
	kv     *redis.Client
	queue  taskqueue.Queue
	quotas *usage.Quotas
}

// WithQuotas makes the service check work against q when tasks are created
// or retried. Without it nothing is checked.
func (s *Service) WithQuotas(q *usage.Quotas) *Service {
	s.quotas = q
	return s
}

func NewService(db *gorm.DB, kv *redis.Client) *Service {
	s := &Service{db: db, kv: kv}
	if kv != nil {
		s.queue = taskqueue.RedisQueue{Client: kv}
	}
	return s
}

// fingerprint identifies a creation request for idempotency: the same files
// with the same effective outputs into the same resolved project (item order
// is irrelevant). Naming the default project and naming none are the same
// request.
func fingerprint(projectID uuid.UUID, workflowID *uuid.UUID, outputs []compression.OutputSpec, items []TaskItemInput) (string, error) {
	ids := make([]string, len(items))
	for i, item := range items {
		if item.URL != "" {
			ids[i] = "url:" + item.URL
		} else {
			ids[i] = item.FileID.String()
		}
	}
	slices.Sort(ids)
	raw, err := json.Marshal(struct {
		ProjectID  uuid.UUID                `json:"project_id"`
		WorkflowID *uuid.UUID               `json:"workflow_id,omitempty"`
		Outputs    []compression.OutputSpec `json:"outputs"`
		Files      []string                 `json:"files"`
	}{projectID, workflowID, outputs, ids})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Service) resolveOutputs(ctx context.Context, input CreateTaskInput) ([]compression.OutputSpec, error) {
	hasOptions := compression.HasJSONValue(input.Options)
	hasOutputs := compression.HasJSONValue(input.Outputs)
	hasWorkflow := input.WorkflowID != nil
	sources := 0
	for _, present := range []bool{hasOptions, hasOutputs, hasWorkflow} {
		if present {
			sources++
		}
	}
	if sources != 1 {
		return nil, ErrOptionsRequired
	}
	if !hasOptions && compression.HasJSONValue(input.Target) {
		return nil, ErrTargetNotAllowed
	}
	if hasOptions {
		spec, err := compression.ParseSingleOutput(input.Options, input.Target)
		if err != nil {
			return nil, err
		}
		return []compression.OutputSpec{spec}, nil
	}
	if hasOutputs {
		return compression.ParseOutputsJSON(input.Outputs)
	}
	var wf models.Workflow
	if err := s.db.WithContext(ctx).First(&wf, "id = ? AND owner_id = ?", *input.WorkflowID, input.OwnerID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrWorkflowNotFound
		}
		return nil, fmt.Errorf("fetch workflow: %w", err)
	}
	canonical, err := compression.ValidateWorkflowOutputs(wf.Outputs)
	if err != nil {
		return nil, err
	}
	return []compression.OutputSpec(canonical), nil
}

func (s *Service) CreateTask(ctx context.Context, input CreateTaskInput) (*models.Task, error) {
	t, _, err := s.Create(ctx, input)
	return t, err
}

// Create is CreateTask that also reports whether the result is the task an
// earlier request with the same idempotency key created (a replay).
func (s *Service) Create(ctx context.Context, input CreateTaskInput) (*models.Task, bool, error) {
	if len(input.Items) == 0 {
		return nil, false, ErrNoItemsProvided
	}
	if len(input.Items) > maxItems {
		return nil, false, ErrTooManyItems
	}
	if err := validateItems(input.Items); err != nil {
		return nil, false, err
	}
	if !slices.Contains(models.TaskSources, input.Source) {
		return nil, false, fmt.Errorf("%w: %q", ErrInvalidSource, input.Source)
	}
	key := strings.TrimSpace(input.IdempotencyKey)
	if len(key) > MaxIdempotencyKeyLen {
		return nil, false, ErrIdempotencyKey
	}
	outputs, err := s.resolveOutputs(ctx, input)
	if err != nil {
		return nil, false, err
	}
	if len(input.Items)*len(outputs) > compression.MaxTotalJobs {
		return nil, false, fmt.Errorf("%w: %d items x %d outputs exceeds limit %d",
			compression.ErrTooManyJobs, len(input.Items), len(outputs), compression.MaxTotalJobs)
	}
	var keyID, keyProject *uuid.UUID
	if input.APIKey != nil {
		keyID, keyProject = &input.APIKey.ID, input.APIKey.DefaultProjectID
	}
	projectID, err := project.Resolve(s.db.WithContext(ctx), input.OwnerID, input.ProjectID, keyProject)
	if err != nil {
		return nil, false, err
	}
	fp, err := fingerprint(projectID, input.WorkflowID, outputs, input.Items)
	if err != nil {
		return nil, false, err
	}
	existing := func() (*models.Task, bool, error) {
		var t models.Task
		err := s.db.WithContext(ctx).Where("idempotency_key = ? AND owner_id = ?", key, input.OwnerID).First(&t).Error
		if err != nil {
			return nil, false, err
		}
		if t.RequestFingerprint != fp {
			return nil, false, ErrIdempotencyConflict
		}
		got, err := s.GetTask(ctx, input.OwnerID, t.ID)
		return got, err == nil, err
	}
	if key != "" {
		if t, replayed, err := existing(); !errors.Is(err, gorm.ErrRecordNotFound) {
			return t, replayed, err
		}
	}

	var taskID uuid.UUID
	err = jobstate.Run(s.db.WithContext(ctx), func(st *jobstate.Tx) error {
		tx := st.DB()
		// The project must outlive this transaction's commit: Delete locks
		// it FOR UPDATE before counting its tasks.
		if err := project.Lock(tx, input.OwnerID, projectID); err != nil {
			return err
		}
		files, err := lockSourceFiles(tx, input.OwnerID, input.Items)
		if err != nil {
			return err
		}
		t := models.Task{OwnerID: input.OwnerID, ProjectID: projectID, Source: input.Source, APIKeyID: keyID,
			Status: models.TaskPending, WorkflowID: input.WorkflowID, RequestFingerprint: fp}
		if key != "" {
			t.IdempotencyKey = &key
		}
		if err := st.CreateTask(&t); err != nil {
			return err
		}
		taskID = t.ID
		now := time.Now()
		var requested int64
		for itemIdx, item := range input.Items {
			fileID := files[item.FileID].ID
			if item.URL != "" {
				// Each URL item is its own file, fetched again even when
				// another task names the same URL: outputs are reused by
				// source file, so a URL source never matches an old one.
				f := urlFile(input.OwnerID, item.URL)
				if err := tx.Create(&f).Error; err != nil {
					return fmt.Errorf("create url file: %w", err)
				}
				fileID = f.ID
			}
			for outIdx, out := range outputs {
				job := models.Job{
					OwnerID:      input.OwnerID,
					TaskID:       t.ID,
					WorkflowID:   input.WorkflowID,
					ItemIndex:    itemIdx,
					OutputIndex:  outIdx,
					OutputName:   out.Name,
					Operation:    models.OpImageConvert,
					Options:      out.Options,
					Target:       out.Target,
					SourceFileID: fileID,
					MaxAttempts:  3,
				}
				reusable, err := findReusable(tx, &job)
				if err != nil {
					return err
				}
				if err := st.Insert(&job, now); err != nil {
					return fmt.Errorf("create job: %w", err)
				}
				reused, err := reuse(st, &job, reusable)
				if err != nil {
					return err
				}
				if err := meter(tx, &job, reused, &requested); err != nil {
					return err
				}
			}
		}
		return s.quotas.CheckWork(tx, input.OwnerID, requested)
	})
	if err != nil {
		if key != "" && dberr.IsUniqueViolation(err) {
			return existing()
		}
		return nil, false, err
	}
	t, err := s.GetTask(ctx, input.OwnerID, taskID)
	return t, false, err
}

// lockSourceFiles locks drafts before files, in UUID order (cleanup uses the
// same order), then consumes the drafts.
func lockSourceFiles(tx *gorm.DB, owner uuid.UUID, items []TaskItemInput) (map[uuid.UUID]models.File, error) {
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		if item.URL == "" && !slices.Contains(ids, item.FileID) {
			ids = append(ids, item.FileID)
		}
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return cmp.Compare(a.String(), b.String()) })
	if len(ids) == 0 {
		return map[uuid.UUID]models.File{}, nil
	}
	var drafts []models.DraftFile
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("file_id IN ? AND owner_id = ?", ids, owner).Order("file_id").Find(&drafts).Error; err != nil {
		return nil, err
	}
	files := make(map[uuid.UUID]models.File, len(ids))
	for _, id := range ids {
		var f models.File
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&f, "id = ? AND owner_id = ? AND status = ?", id, owner, models.FileUploaded).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrFileNotFound
			}
			return nil, fmt.Errorf("lock input file %q: %w", id, err)
		}
		files[id] = f
	}
	if err := tx.Where("file_id IN ? AND owner_id = ?", ids, owner).Delete(&models.DraftFile{}).Error; err != nil {
		return nil, fmt.Errorf("delete draft files: %w", err)
	}
	return files, nil
}

// meter records a job completed by reuse, or adds the units a PENDING job
// reserves to requested.
func meter(tx *gorm.DB, job *models.Job, reused *models.File, requested *int64) error {
	if reused != nil {
		return usage.RecordReuse(tx, job, reused)
	}
	*requested += usage.EstimateUnits(job.Options, job.Target)
	return nil
}

// reusable is an existing output a new run of a job can complete with.
type reusable struct {
	output   *models.File
	resolved imageoptions.Options
}

// findReusable sets the job's artifact key and returns the same owner's
// existing output for it, if there is one still fresh enough to hand out.
func findReusable(tx *gorm.DB, job *models.Job) (*reusable, error) {
	key, err := compression.ArtifactKey(job.SourceFileID.String(), job.Options, job.Target)
	if err != nil {
		return nil, err
	}
	job.ArtifactKey = key
	var done models.Job
	err = tx.Joins("JOIN files ON files.id = jobs.output_file_id AND files.status = ?", models.FileUploaded).
		Where("jobs.owner_id = ? AND jobs.artifact_key = ? AND jobs.status = ?", job.OwnerID, key, models.JobCompleted).
		Where(storage.FreshEnough, time.Now()).
		Order("jobs.created_at DESC").First(&done).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Lock the output so expiry or deletion (which lock it FOR UPDATE and then
	// count the jobs using it) either finishes first, and the status re-check
	// fails, or waits for this job to be committed and counted.
	var output models.File
	err = tx.Clauses(clause.Locking{Strength: "SHARE"}).
		First(&output, "id = ? AND status = ?", *done.OutputFileID, models.FileUploaded).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	resolved := done.Options
	if done.ResolvedOptions != nil {
		resolved = *done.ResolvedOptions
	}
	return &reusable{output: &output, resolved: resolved}, nil
}

// reuse completes a fresh job with r, if there is one, and returns the output.
func reuse(st *jobstate.Tx, job *models.Job, r *reusable) (*models.File, error) {
	if r == nil {
		return nil, nil
	}
	return r.output, st.Reuse(job, r.output, r.resolved)
}

// withJobs preloads what a task is presented with: its jobs in item and
// output order with their files, and the API key it was submitted with.
func withJobs(db *gorm.DB) *gorm.DB {
	return db.
		Preload("Jobs", func(db *gorm.DB) *gorm.DB { return db.Order("item_index, output_index, id") }).
		Preload("Jobs.SourceFile").Preload("Jobs.OutputFile").Preload("APIKey")
}

func (s *Service) GetTask(ctx context.Context, ownerID uuid.UUID, id uuid.UUID) (*models.Task, error) {
	var t models.Task
	if err := withJobs(s.db.WithContext(ctx)).First(&t, "id = ? AND owner_id = ?", id, ownerID).Error; err != nil {
		return nil, err
	}
	models.PopulateJobsDerived(t.Jobs)
	return &t, nil
}

type RetryTaskInput struct {
	OwnerID  uuid.UUID
	TaskID   uuid.UUID
	JobIDs   []uuid.UUID
	RetryAll bool
	// Options and Target, when present, replace the retried job's settings (single job only).
	Options json.RawMessage
	Target  json.RawMessage
}

func (s *Service) RetryTask(ctx context.Context, input RetryTaskInput) (*models.Task, error) {
	hasOptions := compression.HasJSONValue(input.Options)
	hasTargetField := len(bytes.TrimSpace(input.Target)) > 0
	changingParams := hasOptions || hasTargetField
	if changingParams && (len(input.JobIDs) != 1 || input.RetryAll) {
		return nil, ErrRetrySingleJob
	}
	var parsedTarget *compression.Target
	if hasTargetField {
		var err error
		parsedTarget, err = compression.ParseTarget(input.Target)
		if err != nil {
			return nil, err
		}
	}
	err := jobstate.Run(s.db.WithContext(ctx), func(st *jobstate.Tx) error {
		tx := st.DB()
		_, jobs, err := st.LockTask(input.OwnerID, input.TaskID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTaskNotFound
		}
		if err != nil {
			return err
		}
		for _, id := range input.JobIDs {
			if !slices.ContainsFunc(jobs, func(j models.Job) bool { return j.ID == id }) {
				return ErrInvalidJobID
			}
		}
		now, selected := time.Now(), 0
		var requested int64
		for i := range jobs {
			j := &jobs[i]
			explicit := slices.Contains(input.JobIDs, j.ID)
			if len(input.JobIDs) > 0 && !explicit {
				continue
			}
			if !explicit && !input.RetryAll && j.Status != models.JobFailed {
				continue
			}
			if !jobstate.Terminal(j.Status) {
				if explicit {
					return ErrJobNotRetryable
				}
				continue
			}
			// The source must still be stored, or still be a URL to fetch;
			// the lock keeps the lifecycle sweep from expiring it before this
			// job is PENDING.
			if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).
				First(&models.File{}, "id = ? AND status IN ?", j.SourceFileID,
					[]string{models.FileUploaded, models.FileFetching}).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrSourceUnavailable
				}
				return err
			}
			if changingParams {
				newTarget := j.Target
				if hasTargetField {
					newTarget = parsedTarget
				}
				var (
					newOpts imageoptions.Options
					err     error
				)
				switch {
				case hasOptions && newTarget != nil:
					newOpts, err = imageoptions.ParseForTarget(input.Options)
				case hasOptions:
					newOpts, err = imageoptions.Parse(input.Options)
				case newTarget != nil:
					opts := j.Options
					if j.Target == nil && !opts.Lossless {
						// Adding a target to a non-target job without new options must clear
						// the old default/fixed quality so the worker searches for the target.
						opts.Quality = nil
						opts.Distance = nil
					}
					newOpts, err = opts.CanonicalizeForTarget()
				default:
					newOpts, err = j.Options.Canonicalize()
				}
				if err != nil {
					return err
				}
				if err := compression.ValidateTarget(newOpts, newTarget); err != nil {
					return err
				}
				j.Options, j.Target = newOpts, newTarget
			}
			reusable, err := findReusable(tx, j)
			if err != nil {
				return err
			}
			if err := st.Reset(j, now); err != nil {
				return err
			}
			reused, err := reuse(st, j, reusable)
			if err != nil {
				return err
			}
			if err := meter(tx, j, reused, &requested); err != nil {
				return err
			}
			selected++
		}
		if selected == 0 {
			return ErrNoJobsToRetry
		}
		return s.quotas.CheckWork(tx, input.OwnerID, requested)
	})
	if err != nil {
		return nil, err
	}
	return s.GetTask(ctx, input.OwnerID, input.TaskID)
}

func (s *Service) CancelTask(ctx context.Context, ownerID uuid.UUID, taskID uuid.UUID) (*models.Task, error) {
	var running []uuid.UUID
	err := jobstate.Run(s.db.WithContext(ctx), func(st *jobstate.Tx) error {
		tx := st.DB()
		_, jobs, err := st.LockTask(ownerID, taskID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrTaskNotFound
		}
		if err != nil {
			return err
		}
		now := time.Now()
		for i := range jobs {
			if jobstate.Terminal(jobs[i].Status) {
				continue
			}
			stopped, err := st.Cancel(&jobs[i])
			if err != nil {
				return fmt.Errorf("cancel job %s: %w", jobs[i].ID, err)
			}
			if stopped == nil {
				continue
			}
			if err := tx.Model(&models.Attempt{}).Where("id = ?", *stopped).
				Updates(map[string]any{"status": models.AttemptCancelled, "finished_at": now}).Error; err != nil {
				return err
			}
			// An unsent dispatch would only make a worker start a
			// cancelled attempt.
			if err := tx.Where("attempt_id = ? AND sent_at IS NULL", *stopped).
				Delete(&models.OutboxMessage{}).Error; err != nil {
				return err
			}
			running = append(running, *stopped)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Best effort: a worker that misses the signal finishes, and its result is
	// ignored because the job is no longer PROCESSING.
	if s.queue != nil {
		for _, id := range running {
			if err := s.queue.Cancel(ctx, id.String()); err != nil {
				slog.Warn("signal attempt cancellation", "attempt_id", id, "error", err)
			}
		}
	}
	return s.GetTask(ctx, ownerID, taskID)
}

// ListTasksParams selects a page of tasks: Limit per page (1-100, else 20),
// Page from 1, and optionally one Status, matched without regard to case,
// and one ProjectID.
type ListTasksParams struct {
	Limit     int
	Page      int
	Status    string
	ProjectID *uuid.UUID
}

// taskStatuses are the values a task list can be filtered by.
var taskStatuses = []models.TaskStatus{
	models.TaskPending, models.TaskProcessing, models.TaskCompleted,
	models.TaskFailed, models.TaskPartiallyFailed, models.TaskCancelled,
}

// ParseStatus reads a task status filter without regard to case; empty means
// no filter. Anything else is ErrInvalidStatus.
func ParseStatus(raw string) (models.TaskStatus, error) {
	if raw == "" {
		return "", nil
	}
	s := models.TaskStatus(strings.ToUpper(raw))
	if !slices.Contains(taskStatuses, s) {
		return "", ErrInvalidStatus
	}
	return s, nil
}

// ListTasks returns one page of the owner's tasks and the total count. An
// unknown Status is ErrInvalidStatus; a ProjectID that is not the owner's is
// project.ErrNotFound.
func (s *Service) ListTasks(ctx context.Context, ownerID uuid.UUID, params ListTasksParams) ([]models.Task, int64, error) {
	status, err := ParseStatus(params.Status)
	if err != nil {
		return nil, 0, err
	}
	if params.ProjectID != nil {
		if err := project.Exists(s.db.WithContext(ctx), ownerID, *params.ProjectID); err != nil {
			return nil, 0, err
		}
	}
	var tasks []models.Task
	var total int64
	query := s.db.WithContext(ctx).Model(&models.Task{}).Where("owner_id = ?", ownerID)
	if params.ProjectID != nil {
		query = query.Where("project_id = ?", *params.ProjectID)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	limit, offset := 20, 0
	if params.Limit > 0 && params.Limit <= 100 {
		limit = params.Limit
	}
	if params.Page > 0 {
		offset = (params.Page - 1) * limit
	}
	if err := withJobs(query).Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&tasks).Error; err != nil {
		return nil, 0, err
	}
	for i := range tasks {
		models.PopulateJobsDerived(tasks[i].Jobs)
	}
	return tasks, total, nil
}

type StatsResponse struct {
	Pending         int `json:"PENDING"`
	Processing      int `json:"PROCESSING"`
	Completed       int `json:"COMPLETED"`
	Failed          int `json:"FAILED"`
	PartiallyFailed int `json:"PARTIALLY_FAILED"`
	// StorageUsed and StorageLimit are counted as usage counts them for the
	// storage quota; StorageLimit is null when storage is unlimited.
	StorageUsed   int64   `json:"storage_used"`
	StorageLimit  *int64  `json:"storage_limit"`
	ActiveWorkers int     `json:"active_workers"`
	DailyChart    []int   `json:"daily_chart"`
	GrowthRate    float64 `json:"growth_rate"`
}

// GetStats summarizes the owner's tasks (in one project when projectID is
// set), storage and the active workers.
func (s *Service) GetStats(ctx context.Context, ownerID uuid.UUID, projectID *uuid.UUID) (*StatsResponse, error) {
	if projectID != nil {
		if err := project.Exists(s.db.WithContext(ctx), ownerID, *projectID); err != nil {
			return nil, err
		}
	}
	// The task counts and the trend cover one project when projectID is
	// set; storage and workers are per user and global.
	tasks := func() *gorm.DB {
		q := s.db.WithContext(ctx).Model(&models.Task{}).Where("owner_id = ?", ownerID)
		if projectID != nil {
			q = q.Where("project_id = ?", *projectID)
		}
		return q
	}
	var results []struct {
		Status string `gorm:"column:status"`
		Count  int    `gorm:"column:count"`
	}
	if err := tasks().
		Select("status, count(id) as count").
		Group("status").Scan(&results).Error; err != nil {
		return nil, err
	}
	stats := &StatsResponse{}
	for _, r := range results {
		switch models.TaskStatus(r.Status) {
		case models.TaskPending:
			stats.Pending = r.Count
		case models.TaskProcessing:
			stats.Processing = r.Count
		case models.TaskCompleted:
			stats.Completed = r.Count
		case models.TaskFailed:
			stats.Failed = r.Count
		case models.TaskPartiallyFailed:
			stats.PartiallyFailed = r.Count
		}
	}

	used, err := usage.StorageUsed(s.db.WithContext(ctx), ownerID)
	if err != nil {
		return nil, fmt.Errorf("storage used: %w", err)
	}
	stats.StorageUsed = used
	// Without quotas (s.quotas nil) nothing limits storage.
	if s.quotas != nil {
		limits, err := s.quotas.LimitsFor(s.db.WithContext(ctx), ownerID)
		if err != nil {
			return nil, fmt.Errorf("storage limit: %w", err)
		}
		if limits.StorageBytes > 0 {
			stats.StorageLimit = &limits.StorageBytes
		}
	}

	// Workers create their consumer group on first start; until then there are none.
	if s.kv != nil {
		if consumers, err := s.kv.XInfoConsumers(ctx, taskqueue.QueueImage, taskqueue.WorkerGroup).Result(); err == nil {
			for _, c := range consumers {
				if c.Idle < 5*time.Minute {
					stats.ActiveWorkers++
				}
			}
		}
	}

	var dailyCounts []struct {
		Date  time.Time `gorm:"column:date"`
		Count int       `gorm:"column:count"`
	}
	if err := tasks().
		Select("date_trunc('day', created_at) as date, count(id) as count").
		Where("created_at >= now() - interval '7 days'").
		Group("date_trunc('day', created_at)").Order("date_trunc('day', created_at) ASC").
		Scan(&dailyCounts).Error; err != nil {
		slog.Error("failed to query daily task volume", "owner_id", ownerID, "error", err)
	}
	daily := make(map[string]int, len(dailyCounts))
	for _, dc := range dailyCounts {
		daily[dc.Date.Format("2006-01-02")] = dc.Count
	}
	stats.DailyChart = make([]int, 7)
	now := time.Now()
	for i := range 7 {
		stats.DailyChart[i] = daily[now.AddDate(0, 0, -6+i).Format("2006-01-02")]
	}

	var thisWeek, prevWeek int64
	tasks().Where("created_at >= now() - interval '7 days'").Count(&thisWeek)
	tasks().Where("created_at >= now() - interval '14 days' AND created_at < now() - interval '7 days'").
		Count(&prevWeek)
	switch {
	case prevWeek > 0:
		stats.GrowthRate = float64(thisWeek-prevWeek) / float64(prevWeek) * 100.0
	case thisWeek > 0:
		stats.GrowthRate = 100.0
	}
	return stats, nil
}
