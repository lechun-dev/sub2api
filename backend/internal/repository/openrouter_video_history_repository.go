package repository

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type openRouterVideoHistoryRepository struct {
	db *sql.DB
}

func NewOpenRouterVideoHistoryRepository(db *sql.DB) service.OpenRouterVideoHistoryRepository {
	return &openRouterVideoHistoryRepository{db: db}
}

const openRouterVideoGenerationSelect = `
SELECT g.id, g.job_id, g.user_id,
       COALESCE(g.provider, 'openrouter'),
       COALESCE(g.api_key_id, 0), COALESCE(g.group_id, 0), COALESCE(g.account_id, 0),
       COALESCE(u.username, u.email, '') AS owner_label,
       COALESCE(g.model, ''), COALESCE(g.prompt, ''), COALESCE(g.resolution, ''),
       COALESCE(g.duration_seconds, 0), COALESCE(g.aspect_ratio, ''),
       COALESCE(g.status, 'pending'), g.usage_cost, COALESCE(g.error_message, ''),
       COALESCE(g.file_name, ''), COALESCE(g.file_size, 0), COALESCE(g.content_type, ''),
       g.created_at, g.updated_at, g.completed_at, g.expires_at
FROM openrouter_video_generations g
LEFT JOIN users u ON u.id = g.user_id`

type openRouterVideoGenerationScanner interface {
	Scan(dest ...any) error
}

func scanOpenRouterVideoGeneration(row openRouterVideoGenerationScanner) (*service.OpenRouterVideoGeneration, error) {
	var g service.OpenRouterVideoGeneration
	var cost sql.NullFloat64
	var completedAt sql.NullTime
	if err := row.Scan(
		&g.ID, &g.JobID, &g.UserID, &g.Provider, &g.APIKeyID, &g.GroupID, &g.AccountID, &g.OwnerLabel,
		&g.Model, &g.Prompt, &g.Resolution, &g.DurationSeconds, &g.AspectRatio,
		&g.Status, &cost, &g.ErrorMessage,
		&g.FileName, &g.FileSize, &g.ContentType,
		&g.CreatedAt, &g.UpdatedAt, &completedAt, &g.ExpiresAt,
	); err != nil {
		return nil, err
	}
	if cost.Valid {
		value := cost.Float64
		g.UsageCost = &value
	}
	if completedAt.Valid {
		value := completedAt.Time
		g.CompletedAt = &value
	}
	return &g, nil
}

func (r *openRouterVideoHistoryRepository) CreateOpenRouterVideoGeneration(ctx context.Context, g *service.OpenRouterVideoGeneration) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO openrouter_video_generations
  (job_id, user_id, provider, api_key_id, group_id, account_id, model, prompt, resolution,
   duration_seconds, aspect_ratio, status, usage_cost, error_message, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (job_id) DO NOTHING`,
		g.JobID, g.UserID, g.Provider, g.APIKeyID, g.GroupID, g.AccountID, g.Model, g.Prompt, g.Resolution,
		g.DurationSeconds, g.AspectRatio, g.Status, g.UsageCost, g.ErrorMessage, g.ExpiresAt,
	)
	return err
}

func (r *openRouterVideoHistoryRepository) UpdateOpenRouterVideoGenerationStatus(ctx context.Context, jobID, status string, usageCost *float64, errorMessage string) error {
	var cost any
	if usageCost != nil {
		cost = *usageCost
	}
	_, err := r.db.ExecContext(ctx, `
UPDATE openrouter_video_generations
SET status = CASE WHEN $2 = '' THEN status ELSE $2 END,
    usage_cost = COALESCE($3, usage_cost),
    error_message = CASE WHEN $2 = 'completed' THEN '' WHEN $4 <> '' THEN $4 ELSE error_message END,
    completed_at = CASE
      WHEN $2 IN ('completed', 'failed', 'cancelled', 'expired') AND completed_at IS NULL THEN NOW()
      ELSE completed_at
    END,
    updated_at = NOW()
WHERE job_id = $1`,
		jobID, status, cost, errorMessage,
	)
	return err
}

func (r *openRouterVideoHistoryRepository) SetOpenRouterVideoGenerationFile(ctx context.Context, jobID, fileName, contentType string, fileSize int64) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE openrouter_video_generations
SET file_name = $2, content_type = $3, file_size = $4, updated_at = NOW()
WHERE job_id = $1`,
		jobID, fileName, contentType, fileSize,
	)
	return err
}

func (r *openRouterVideoHistoryRepository) ClearOpenRouterVideoGenerationFile(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `
UPDATE openrouter_video_generations
SET file_name = '', content_type = '', file_size = 0, updated_at = NOW()
WHERE id = $1`, id)
	return err
}

func (r *openRouterVideoHistoryRepository) ListOpenRouterVideoGenerations(ctx context.Context, userID int64, includeAll bool, limit, offset int) ([]service.OpenRouterVideoGeneration, int64, error) {
	where := " WHERE g.user_id = $1"
	args := []any{userID}
	if includeAll {
		where = ""
		args = nil
	}
	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM openrouter_video_generations g"+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := openRouterVideoGenerationSelect + where + " ORDER BY g.created_at DESC, g.id DESC LIMIT $" +
		strconv.Itoa(len(args)+1) + " OFFSET $" + strconv.Itoa(len(args)+2)
	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := r.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]service.OpenRouterVideoGeneration, 0, limit)
	for rows.Next() {
		g, err := scanOpenRouterVideoGeneration(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *g)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *openRouterVideoHistoryRepository) GetOpenRouterVideoGenerationByID(ctx context.Context, id int64) (*service.OpenRouterVideoGeneration, error) {
	return scanOpenRouterVideoGeneration(r.db.QueryRowContext(ctx,
		openRouterVideoGenerationSelect+" WHERE g.id = $1", id))
}

func (r *openRouterVideoHistoryRepository) GetOpenRouterVideoGenerationByJobID(ctx context.Context, jobID string) (*service.OpenRouterVideoGeneration, error) {
	return scanOpenRouterVideoGeneration(r.db.QueryRowContext(ctx,
		openRouterVideoGenerationSelect+" WHERE g.job_id = $1", jobID))
}

func (r *openRouterVideoHistoryRepository) DeleteOpenRouterVideoGenerationByID(ctx context.Context, id int64) (*service.OpenRouterVideoGeneration, error) {
	return scanOpenRouterVideoGeneration(r.db.QueryRowContext(ctx, `
DELETE FROM openrouter_video_generations
WHERE id = $1
RETURNING id, job_id, user_id, COALESCE(provider, 'openrouter'),
          COALESCE(api_key_id, 0), COALESCE(group_id, 0), COALESCE(account_id, 0),
          '', COALESCE(model, ''), COALESCE(prompt, ''),
          COALESCE(resolution, ''), COALESCE(duration_seconds, 0), COALESCE(aspect_ratio, ''),
          COALESCE(status, 'pending'), usage_cost, COALESCE(error_message, ''),
          COALESCE(file_name, ''), COALESCE(file_size, 0), COALESCE(content_type, ''),
          created_at, updated_at, completed_at, expires_at`, id))
}

func (r *openRouterVideoHistoryRepository) ListExpiredOpenRouterVideoGenerationFiles(ctx context.Context, before time.Time, limit int) ([]service.OpenRouterVideoGeneration, error) {
	rows, err := r.db.QueryContext(ctx, openRouterVideoGenerationSelect+`
WHERE COALESCE(g.file_name, '') <> '' AND g.expires_at <= $1
ORDER BY g.id
LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]service.OpenRouterVideoGeneration, 0, limit)
	for rows.Next() {
		g, err := scanOpenRouterVideoGeneration(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *g)
	}
	return items, rows.Err()
}

func (r *openRouterVideoHistoryRepository) ListPendingOpenRouterVideoHistoryPolls(ctx context.Context, limit int) ([]service.OpenRouterVideoHistoryPollTask, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT g.job_id, COALESCE(k.key, '')
FROM openrouter_video_generations g
JOIN api_keys k ON k.id = g.api_key_id
WHERE g.status IN ('pending', 'in_progress')
  AND COALESCE(g.provider, 'openrouter') = 'openrouter'
  AND g.expires_at > NOW()
  AND g.updated_at < NOW() - INTERVAL '10 seconds'
  AND k.status = 'active'
  AND COALESCE(k.key, '') <> ''
ORDER BY g.updated_at ASC, g.id ASC
LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]service.OpenRouterVideoHistoryPollTask, 0, limit)
	for rows.Next() {
		var task service.OpenRouterVideoHistoryPollTask
		if err := rows.Scan(&task.JobID, &task.APIKey); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}
