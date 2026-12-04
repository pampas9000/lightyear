// Package project manages projects, the long-lived groups a user's tasks are
// submitted into, and decides which project a new task belongs to.
//
// Every user has exactly one default project, created with the user (see
// CreateDefault) and never deleted. A project can be deleted only while no
// task belongs to it and no unrevoked API key names it as its default.
// There are no foreign keys: Delete locks the project FOR UPDATE, and
// everything that starts pointing at a project (a task, a key) locks it
// FOR SHARE first (Lock), so neither can slip in while it is being deleted.
package project

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"transcoder/server/internal/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DefaultName is the name of the project every user starts with. Users may
// rename it.
const DefaultName = "Default"

const maxNameLen = 64

var (
	ErrInvalidName = errors.New("name must be 1-64 characters")
	// ErrNotFound: no such project, or it belongs to someone else.
	ErrNotFound = errors.New("project not found")
	// ErrIsDefault: the default project cannot be deleted.
	ErrIsDefault = errors.New("the default project cannot be deleted")
	// ErrHasTasks: a project with tasks cannot be deleted.
	ErrHasTasks = errors.New("a project with tasks cannot be deleted; delete its tasks first")
	// ErrUsedByKey: an unrevoked API key submits into the project by default.
	ErrUsedByKey = errors.New("an active API key uses this project as its default; revoke the key or delete it first")
)

// Reasons a project cannot be deleted, as error details give them.
const (
	ReasonDefault   = "default"
	ReasonHasTasks  = "has_tasks"
	ReasonUsedByKey = "used_by_api_key"
)

// Reason is the details reason of a deletion refused with err, or "".
func Reason(err error) string {
	switch {
	case errors.Is(err, ErrIsDefault):
		return ReasonDefault
	case errors.Is(err, ErrHasTasks):
		return ReasonHasTasks
	case errors.Is(err, ErrUsedByKey):
		return ReasonUsedByKey
	}
	return ""
}

type Service struct {
	db *gorm.DB
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

func normalizeName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen || !utf8.ValidString(name) {
		return "", ErrInvalidName
	}
	return name, nil
}

// CreateDefault creates owner's default project in tx. Call it in the
// transaction that creates the user.
func CreateDefault(tx *gorm.DB, owner uuid.UUID) (*models.Project, error) {
	p := models.Project{OwnerID: owner, Name: DefaultName, IsDefault: true}
	if err := tx.Create(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// Lock locks owner's project id FOR SHARE in tx, so it cannot be deleted
// before tx ends. A project that does not exist or is someone else's is
// ErrNotFound.
func Lock(tx *gorm.DB, owner, id uuid.UUID) error {
	var p models.Project
	err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Select("id").
		First(&p, "id = ? AND owner_id = ?", id, owner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

// Exists reports ErrNotFound unless owner has a project id.
func Exists(db *gorm.DB, owner, id uuid.UUID) error {
	var n int64
	if err := db.Model(&models.Project{}).Where("id = ? AND owner_id = ?", id, owner).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Resolve picks the project of a new task: requested if given, else the
// API key's default project (keyDefault), else owner's default project.
// requested must be owner's; keyDefault is trusted, as Delete keeps it
// pointing at a live project while the key is unrevoked.
func Resolve(db *gorm.DB, owner uuid.UUID, requested, keyDefault *uuid.UUID) (uuid.UUID, error) {
	var p models.Project
	q := db.Select("id")
	var err error
	switch {
	case requested != nil:
		err = q.First(&p, "id = ? AND owner_id = ?", *requested, owner).Error
	case keyDefault != nil:
		err = q.First(&p, "id = ? AND owner_id = ?", *keyDefault, owner).Error
	default:
		err = q.First(&p, "owner_id = ? AND is_default", owner).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return p.ID, nil
}

// Get returns owner's project id.
func (s *Service) Get(ctx context.Context, owner, id uuid.UUID) (*models.Project, error) {
	var p models.Project
	err := s.db.WithContext(ctx).First(&p, "id = ? AND owner_id = ?", id, owner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// List returns one page of owner's projects, the default one first and the
// rest oldest first, and how many there are in all.
func (s *Service) List(ctx context.Context, owner uuid.UUID, limit, offset int) ([]models.Project, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Project{}).Where("owner_id = ?", owner)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	projects := []models.Project{}
	if err := q.Order("is_default DESC, created_at, id").Limit(limit).Offset(offset).Find(&projects).Error; err != nil {
		return nil, 0, err
	}
	return projects, total, nil
}

// Create adds a project named name.
func (s *Service) Create(ctx context.Context, owner uuid.UUID, name string) (*models.Project, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	p := models.Project{OwnerID: owner, Name: name}
	if err := s.db.WithContext(ctx).Create(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

// Rename changes the name of owner's project id.
func (s *Service) Rename(ctx context.Context, owner, id uuid.UUID, name string) (*models.Project, error) {
	name, err := normalizeName(name)
	if err != nil {
		return nil, err
	}
	res := s.db.WithContext(ctx).Model(&models.Project{}).
		Where("id = ? AND owner_id = ?", id, owner).Update("name", name)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return s.Get(ctx, owner, id)
}

// Delete removes owner's project id. The default project, a project with
// tasks and one an unrevoked key submits into by default are refused.
// Revoked keys that named it lose their default project.
func (s *Service) Delete(ctx context.Context, owner, id uuid.UUID) (*models.Project, error) {
	var p models.Project
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			First(&p, "id = ? AND owner_id = ?", id, owner).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if p.IsDefault {
			return ErrIsDefault
		}
		var n int64
		if err := tx.Model(&models.Task{}).Where("owner_id = ? AND project_id = ?", owner, id).
			Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrHasTasks
		}
		if err := tx.Model(&models.APIKey{}).
			Where("owner_id = ? AND default_project_id = ? AND revoked_at IS NULL", owner, id).
			Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrUsedByKey
		}
		if err := tx.Model(&models.APIKey{}).Where("owner_id = ? AND default_project_id = ?", owner, id).
			Update("default_project_id", nil).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Project{}, "id = ?", id).Error
	})
	if err != nil {
		return nil, err
	}
	return &p, nil
}
