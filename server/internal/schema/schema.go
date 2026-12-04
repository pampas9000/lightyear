package schema

import (
	"transcoder/server/internal/models"

	"gorm.io/gorm"
)

// tables lists every table the application owns, for Reset.
var tables = []any{
	&models.APIKey{}, &models.Attempt{}, &models.Job{}, &models.Task{}, &models.Project{}, &models.Workflow{},
	&models.DraftFile{}, &models.File{}, &models.UserOauthAccount{}, &models.User{}, &models.UsageRecord{},
	&models.OutboxMessage{},
}

func Migrate(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := lockMigration(tx); err != nil {
			return err
		}
		if err := tx.Exec(`DO $$
		BEGIN
			IF NOT EXISTS (
				SELECT 1 FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
				WHERE t.typname = 'job_status' AND n.nspname = current_schema()
			) THEN
				CREATE TYPE job_status AS ENUM ('PENDING', 'PROCESSING', 'COMPLETED', 'FAILED', 'CANCELLED');
			END IF;
		END $$;`).Error; err != nil {
			return err
		}
		if err := tx.Exec(oauthAccountIndexCleanup).Error; err != nil {
			return err
		}
		if err := tx.AutoMigrate(
			&models.User{}, &models.UserOauthAccount{}, &models.File{}, &models.DraftFile{},
			&models.Workflow{}, &models.Project{}, &models.Task{}, &models.Job{}, &models.Attempt{}, &models.APIKey{},
			&models.UsageRecord{}, &models.OutboxMessage{},
		); err != nil {
			return err
		}
		if err := tx.Exec(dispatchIndexes).Error; err != nil {
			return err
		}
		if err := tx.Exec(projectIndexes).Error; err != nil {
			return err
		}
		return tx.Exec(outboxSchema).Error
	})
}

// outboxSchema indexes the relay's scan of unsent messages, which stays small
// however many sent messages are kept, and the pruning of old sent ones.
//
// attempts.dispatched_at predates the outbox, when an attempt row was its own
// outbox entry. Attempts it marks as never sent are moved into the outbox
// before the column goes (AutoMigrate never drops columns); sent attempts
// that never started are re-sent by the StartTimeout path as before.
const outboxSchema = `
CREATE INDEX IF NOT EXISTS idx_outbox_unsent ON outbox_messages (available_at, id) WHERE sent_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_outbox_sent ON outbox_messages (sent_at) WHERE sent_at IS NOT NULL;
DO $$
BEGIN
	IF EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'attempts' AND column_name = 'dispatched_at'
	) THEN
		INSERT INTO outbox_messages (id, created_at, queue, payload, attempt_id, available_at)
		SELECT gen_random_uuid(), now(), queue, payload, id, now()
		FROM attempts WHERE status = 'QUEUED' AND dispatched_at IS NULL;
		ALTER TABLE attempts DROP COLUMN dispatched_at;
	END IF;
END $$;`

// oauthAccountIndexCleanup drops an older idx_provider_account that included
// user_id so AutoMigrate recreates it as unique on (provider, provider_account_id)
// alone: one third-party account can never be bound to two users.
const oauthAccountIndexCleanup = `
DO $$
BEGIN
	IF EXISTS (
		SELECT 1
		FROM pg_index i
		JOIN pg_class c ON c.oid = i.indexrelid
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE n.nspname = current_schema()
			AND c.relname = 'idx_provider_account'
			AND a.attname = 'user_id'
	) THEN
		DROP INDEX idx_provider_account;
	END IF;
END $$;`

// dispatchIndexes back the orchestrator's fair dispatch query: a skip scan
// over the owners of PENDING jobs, each owner's due jobs in (next_run_at, id)
// order, and each owner's PROCESSING count. idx_jobs_due is the global
// (status, next_run_at) index the previous dispatch query used.
const dispatchIndexes = `
DROP INDEX IF EXISTS idx_jobs_due;
CREATE INDEX IF NOT EXISTS idx_jobs_pending_owner ON jobs (owner_id, next_run_at, id) WHERE status = 'PENDING';
CREATE INDEX IF NOT EXISTS idx_jobs_processing_owner ON jobs (owner_id) WHERE status = 'PROCESSING';`

// projectIndexes keep one default project per user and back the task list
// of one project, newest first.
const projectIndexes = `
CREATE UNIQUE INDEX IF NOT EXISTS idx_projects_owner_default ON projects (owner_id) WHERE is_default;
CREATE INDEX IF NOT EXISTS idx_tasks_owner_project_created ON tasks (owner_id, project_id, created_at);`

// Reset drops every application table, including ones from earlier schema
// versions, and migrates from scratch. Development only: all data is lost.
func Reset(db *gorm.DB) error {
	if err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockMigration(tx); err != nil {
			return err
		}
		legacy := []string{"job_inputs", "job_outputs", "job_attempts", "outbox_events", "provider_invocations"}
		for _, name := range legacy {
			if err := tx.Migrator().DropTable(name); err != nil {
				return err
			}
		}
		if err := tx.Migrator().DropTable(tables...); err != nil {
			return err
		}
		return tx.Exec(`DROP TYPE IF EXISTS job_status`).Error
	}); err != nil {
		return err
	}
	return Migrate(db)
}

func lockMigration(db *gorm.DB) error {
	return db.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('lightyear:schema:' || current_schema(), 0))`).Error
}
