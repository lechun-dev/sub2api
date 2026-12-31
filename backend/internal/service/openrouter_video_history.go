package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

const openRouterVideoHistoryRetention = 7 * 24 * time.Hour
const openRouterVideoHistoryObjectPrefix = "codex2api/video-history/"
const (
	VideoGenerationProviderOpenRouter       = "openrouter"
	VideoGenerationProviderMetaAPI          = "meta_api"
	VideoGenerationProviderMuseSubscription = "muse_subscription"
)

// OpenRouterVideoGeneration is the durable metadata for one OpenRouter video
// job. The MP4 bytes are kept in a private file below the service data dir;
// FileName is deliberately omitted from API JSON responses.
type OpenRouterVideoGeneration struct {
	ID              int64      `json:"id"`
	JobID           string     `json:"job_id"`
	UserID          int64      `json:"user_id"`
	Provider        string     `json:"provider"`
	APIKeyID        int64      `json:"api_key_id,omitempty"`
	GroupID         int64      `json:"group_id,omitempty"`
	AccountID       int64      `json:"account_id,omitempty"`
	OwnerLabel      string     `json:"owner_label,omitempty"`
	Model           string     `json:"model"`
	Prompt          string     `json:"prompt"`
	Resolution      string     `json:"resolution"`
	DurationSeconds int        `json:"duration_seconds"`
	AspectRatio     string     `json:"aspect_ratio"`
	Status          string     `json:"status"`
	UsageCost       *float64   `json:"usage_cost"`
	ErrorMessage    string     `json:"error_message,omitempty"`
	FileName        string     `json:"-"`
	FileSize        int64      `json:"file_size"`
	ContentType     string     `json:"content_type,omitempty"`
	HasFile         bool       `json:"has_file"`
	FileExpired     bool       `json:"file_expired,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	CompletedAt     *time.Time `json:"completed_at,omitempty"`
	ExpiresAt       time.Time  `json:"expires_at"`
}

// OpenRouterVideoHistoryRepository persists durable video generation metadata.
type OpenRouterVideoHistoryRepository interface {
	CreateOpenRouterVideoGeneration(ctx context.Context, generation *OpenRouterVideoGeneration) error
	UpdateOpenRouterVideoGenerationStatus(ctx context.Context, jobID, status string, usageCost *float64, errorMessage string) error
	SetOpenRouterVideoGenerationFile(ctx context.Context, jobID, fileName, contentType string, fileSize int64) error
	ClearOpenRouterVideoGenerationFile(ctx context.Context, id int64) error
	ListOpenRouterVideoGenerations(ctx context.Context, userID int64, includeAll bool, limit, offset int) ([]OpenRouterVideoGeneration, int64, error)
	GetOpenRouterVideoGenerationByID(ctx context.Context, id int64) (*OpenRouterVideoGeneration, error)
	GetOpenRouterVideoGenerationByJobID(ctx context.Context, jobID string) (*OpenRouterVideoGeneration, error)
	DeleteOpenRouterVideoGenerationByID(ctx context.Context, id int64) (*OpenRouterVideoGeneration, error)
	ListExpiredOpenRouterVideoGenerationFiles(ctx context.Context, before time.Time, limit int) ([]OpenRouterVideoGeneration, error)
	ListPendingOpenRouterVideoHistoryPolls(ctx context.Context, limit int) ([]OpenRouterVideoHistoryPollTask, error)
}

// OpenRouterVideoHistoryPollTask is the minimal credential pair needed for
// the background worker to call the normal authenticated gateway status route.
type OpenRouterVideoHistoryPollTask struct {
	JobID  string
	APIKey string
}

// OpenRouterVideoHistoryService owns the private on-disk retention for video
// history. Metadata stays in PostgreSQL; files are only reachable through the
// authenticated history download endpoint.
type OpenRouterVideoHistoryService struct {
	repo               OpenRouterVideoHistoryRepository
	root               string
	now                func() time.Time
	imageStorageConfig config.ImageStorageConfig
	objectStorage      OpenRouterVideoObjectStorage
}

// OpenRouterVideoObjectStorage is the optional S3-compatible storage side of
// video history. The existing S3ImageStorage implements it; local development
// and unit tests simply leave objectStorage nil and use the private data dir.
type OpenRouterVideoObjectStorage interface {
	ImageStorage
	GetObject(ctx context.Context, key string) (io.ReadCloser, error)
	DeleteObject(ctx context.Context, key string) error
}

func NewOpenRouterVideoHistoryService(repo OpenRouterVideoHistoryRepository, cfg *config.Config) *OpenRouterVideoHistoryService {
	base := "./data"
	if cfg != nil && strings.TrimSpace(cfg.Pricing.DataDir) != "" {
		base = strings.TrimSpace(cfg.Pricing.DataDir)
	}
	root := filepath.Join(base, "openrouter-video-history")
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	var imageStorageConfig config.ImageStorageConfig
	if cfg != nil {
		imageStorageConfig = cfg.ImageStorage
	}
	return &OpenRouterVideoHistoryService{
		repo: repo, root: root, now: time.Now, imageStorageConfig: imageStorageConfig,
	}
}

// ProvideOpenRouterVideoHistoryService is the Wire provider used by the app:
// it constructs the history service and enables private OSS when image_storage
// credentials (endpoint/bucket/key) are configured.
func ProvideOpenRouterVideoHistoryService(repo OpenRouterVideoHistoryRepository, cfg *config.Config, factory ImageStorageFactory) *OpenRouterVideoHistoryService {
	service := NewOpenRouterVideoHistoryService(repo, cfg)
	service.ConfigureObjectStorage(factory)
	return service
}

func (s *OpenRouterVideoHistoryService) Root() string {
	if s == nil {
		return ""
	}
	return s.root
}

// ConfigureObjectStorage enables the private S3-compatible OSS backend when
// image_storage credentials are present. It intentionally ignores the image
// feature's Enabled toggle: video history can use the same private bucket
// without enabling the unrelated async image task feature.
func (s *OpenRouterVideoHistoryService) ConfigureObjectStorage(factory ImageStorageFactory) {
	if s == nil || factory == nil || !s.imageStorageConfig.IsConfigured() {
		return
	}
	storage, err := factory(context.Background(), &s.imageStorageConfig)
	if err != nil {
		log.Printf("[openrouter-video-history] create OSS storage client failed: %v", err)
		return
	}
	objectStorage, ok := storage.(OpenRouterVideoObjectStorage)
	if !ok {
		log.Printf("[openrouter-video-history] configured storage does not support object read/delete")
		return
	}
	s.objectStorage = objectStorage
}

func (s *OpenRouterVideoHistoryService) objectKey(fileName string) string {
	return openRouterVideoHistoryObjectPrefix + filepath.Base(fileName)
}

func (s *OpenRouterVideoHistoryService) Create(ctx context.Context, generation *OpenRouterVideoGeneration) error {
	if s == nil || s.repo == nil {
		return errors.New("openrouter video history service is unavailable")
	}
	if generation == nil || strings.TrimSpace(generation.JobID) == "" {
		return errors.New("video job id is required")
	}
	if generation.ExpiresAt.IsZero() {
		generation.ExpiresAt = s.now().Add(openRouterVideoHistoryRetention)
	}
	if strings.TrimSpace(generation.Status) == "" {
		generation.Status = "pending"
	}
	if strings.TrimSpace(generation.Provider) == "" {
		generation.Provider = VideoGenerationProviderOpenRouter
	}
	return s.repo.CreateOpenRouterVideoGeneration(ctx, generation)
}

func (s *OpenRouterVideoHistoryService) RecordStatus(ctx context.Context, jobID, status string, usageCost *float64, errorMessage string) error {
	if s == nil || s.repo == nil || strings.TrimSpace(jobID) == "" {
		return nil
	}
	status = normalizeOpenRouterVideoHistoryStatus(status)
	if status == "" && usageCost == nil && strings.TrimSpace(errorMessage) == "" {
		return nil
	}
	return s.repo.UpdateOpenRouterVideoGenerationStatus(ctx, jobID, status, usageCost, errorMessage)
}

func normalizeOpenRouterVideoHistoryStatus(status string) string {
	status = strings.ToLower(strings.TrimSpace(status))
	switch status {
	case "", "pending", "in_progress", "completed", "failed", "cancelled", "canceled", "expired":
		if status == "canceled" {
			return "cancelled"
		}
		return status
	default:
		return status
	}
}

func (s *OpenRouterVideoHistoryService) List(ctx context.Context, userID int64, includeAll bool, page, pageSize int) ([]OpenRouterVideoGeneration, int64, int, int, error) {
	if s == nil || s.repo == nil {
		return nil, 0, page, pageSize, errors.New("openrouter video history service is unavailable")
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	if err := s.CleanupExpired(ctx); err != nil {
		// Cleanup is best-effort; a failed cleanup must not hide a readable list.
	}
	items, total, err := s.repo.ListOpenRouterVideoGenerations(ctx, userID, includeAll, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, page, pageSize, err
	}
	now := s.now()
	for i := range items {
		decorateOpenRouterVideoGeneration(&items[i], now)
	}
	return items, total, page, pageSize, nil
}

func decorateOpenRouterVideoGeneration(g *OpenRouterVideoGeneration, now time.Time) {
	if g == nil {
		return
	}
	g.HasFile = strings.TrimSpace(g.FileName) != ""
	if !g.HasFile && g.Status == "completed" && !g.ExpiresAt.After(now) {
		g.FileExpired = true
	}
}

func (s *OpenRouterVideoHistoryService) GetByID(ctx context.Context, id int64) (*OpenRouterVideoGeneration, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("openrouter video history service is unavailable")
	}
	return s.repo.GetOpenRouterVideoGenerationByID(ctx, id)
}

func (s *OpenRouterVideoHistoryService) GetByJobID(ctx context.Context, jobID string) (*OpenRouterVideoGeneration, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("openrouter video history service is unavailable")
	}
	return s.repo.GetOpenRouterVideoGenerationByJobID(ctx, jobID)
}

func (s *OpenRouterVideoHistoryService) Delete(ctx context.Context, id int64) (*OpenRouterVideoGeneration, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("openrouter video history service is unavailable")
	}
	generation, err := s.repo.DeleteOpenRouterVideoGenerationByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if generation != nil && strings.TrimSpace(generation.FileName) != "" {
		if err := s.removeStoredFile(ctx, generation.FileName); err != nil {
			log.Printf("[openrouter-video-history] delete %s failed: %v", generation.JobID, err)
		}
	}
	return generation, nil
}

func (s *OpenRouterVideoHistoryService) removeStoredFile(ctx context.Context, fileName string) error {
	if s == nil || strings.TrimSpace(fileName) == "" {
		return nil
	}
	if s.objectStorage != nil {
		return s.objectStorage.DeleteObject(ctx, s.objectKey(fileName))
	}
	err := os.Remove(s.filePath(fileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// OpenContent opens the retained MP4 from private OSS, falling back to the
// local data dir for local development/unit tests.
func (s *OpenRouterVideoHistoryService) OpenContent(ctx context.Context, generation *OpenRouterVideoGeneration) (io.ReadCloser, error) {
	if s == nil || generation == nil || strings.TrimSpace(generation.FileName) == "" {
		return nil, os.ErrNotExist
	}
	if s.objectStorage != nil {
		reader, err := s.objectStorage.GetObject(ctx, s.objectKey(generation.FileName))
		if err == nil {
			return reader, nil
		}
		// Legacy local files remain downloadable until the next content fetch
		// re-uploads them to OSS.
		if local, localErr := os.Open(s.filePath(generation.FileName)); localErr == nil {
			return local, nil
		}
		return nil, err
	}
	return os.Open(s.filePath(generation.FileName))
}

func (s *OpenRouterVideoHistoryService) FilePath(generation *OpenRouterVideoGeneration) (string, error) {
	if s == nil || generation == nil || strings.TrimSpace(generation.FileName) == "" {
		return "", os.ErrNotExist
	}
	name := strings.TrimSpace(generation.FileName)
	if filepath.Base(name) != name || strings.Contains(name, "..") {
		return "", errors.New("invalid video history file name")
	}
	return s.filePath(name), nil
}

func (s *OpenRouterVideoHistoryService) filePath(fileName string) string {
	return filepath.Join(s.root, filepath.Base(fileName))
}

// CleanupExpired removes MP4 files whose 7-day retention elapsed. Metadata is
// retained so the user can still see the historical charge in the list.
func (s *OpenRouterVideoHistoryService) CleanupExpired(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return nil
	}
	now := s.now()
	for {
		items, err := s.repo.ListExpiredOpenRouterVideoGenerationFiles(ctx, now, 200)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		for i := range items {
			g := &items[i]
			if strings.TrimSpace(g.FileName) != "" {
				if err := s.removeStoredFile(ctx, g.FileName); err != nil {
					return err
				}
			}
			if err := s.repo.ClearOpenRouterVideoGenerationFile(ctx, g.ID); err != nil {
				return err
			}
		}
		if len(items) < 200 {
			return nil
		}
	}
}

// StartWorker lets pending video jobs continue after the user closes the page.
// It calls the normal local /v1/videos/:id gateway with the owner's API key so
// existing auth, account binding, billing claims and usage records are reused.
// It is intentionally single-process and safe to run on every replica because
// the existing per-task billing claim is idempotent.
func (s *OpenRouterVideoHistoryService) StartWorker(ctx context.Context, baseURL string) {
	if s == nil || s.repo == nil || ctx == nil {
		return
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return
	}
	client := &http.Client{Timeout: 90 * time.Second}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.CleanupExpired(ctx); err != nil {
				log.Printf("[openrouter-video-history] cleanup expired failed: %v", err)
			}
			s.pollPendingHistory(ctx, client, baseURL)
		}
	}
}

func (s *OpenRouterVideoHistoryService) pollPendingHistory(ctx context.Context, client *http.Client, baseURL string) {
	tasks, err := s.repo.ListPendingOpenRouterVideoHistoryPolls(ctx, 10)
	if err != nil {
		log.Printf("[openrouter-video-history] list pending failed: %v", err)
		return
	}
	for _, task := range tasks {
		if ctx.Err() != nil {
			return
		}
		statusURL := baseURL + "/v1/videos/" + url.PathEscape(task.JobID)
		if err := fetchOpenRouterVideoHistoryURL(ctx, client, statusURL, task.APIKey); err != nil {
			log.Printf("[openrouter-video-history] poll %s failed: %v", task.JobID, err)
			continue
		}
		generation, err := s.repo.GetOpenRouterVideoGenerationByJobID(ctx, task.JobID)
		if err != nil || generation == nil {
			continue
		}
		if generation.Status == "completed" && strings.TrimSpace(generation.FileName) == "" &&
			time.Now().Before(generation.ExpiresAt) {
			if err := fetchOpenRouterVideoHistoryURL(ctx, client, statusURL+"/content", task.APIKey); err != nil {
				log.Printf("[openrouter-video-history] content %s failed: %v", task.JobID, err)
			}
		}
	}
}

func fetchOpenRouterVideoHistoryURL(ctx context.Context, client *http.Client, target, apiKey string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	request.Header.Set("Accept", "application/json, video/mp4, */*")
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		return err
	}
	if response.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("gateway status %d", response.StatusCode)
	}
	return nil
}

// OpenRouterVideoContentCapture streams a completed video to a private temp
// file while the normal content response is sent to the client.
type OpenRouterVideoContentCapture struct {
	service   *OpenRouterVideoHistoryService
	jobID     string
	tempPath  string
	finalName string
	file      *os.File
	size      int64
	writeErr  error
}

func (s *OpenRouterVideoHistoryService) BeginContentCapture(ctx context.Context, jobID string) (*OpenRouterVideoContentCapture, error) {
	if s == nil || s.repo == nil || strings.TrimSpace(jobID) == "" {
		return nil, nil
	}
	generation, err := s.repo.GetOpenRouterVideoGenerationByJobID(ctx, jobID)
	if err != nil || generation == nil {
		return nil, err
	}
	if name := strings.TrimSpace(generation.FileName); name != "" {
		alreadyStored := false
		if s.objectStorage != nil {
			if reader, getErr := s.objectStorage.GetObject(ctx, s.objectKey(name)); getErr == nil {
				_ = reader.Close()
				alreadyStored = true
			}
		} else if info, statErr := os.Stat(s.filePath(name)); statErr == nil && info.Size() > 0 {
			alreadyStored = true
		}
		if alreadyStored {
			return nil, nil
		}
	}
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return nil, fmt.Errorf("create video history directory: %w", err)
	}
	file, err := os.CreateTemp(s.root, ".openrouter-video-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create video history temp file: %w", err)
	}
	sum := sha256.Sum256([]byte(jobID))
	finalName := hex.EncodeToString(sum[:]) + ".mp4"
	return &OpenRouterVideoContentCapture{
		service: s, jobID: jobID, tempPath: file.Name(), finalName: finalName, file: file,
	}, nil
}

// Write is a best-effort tee writer: a local disk failure must never break the
// client's video download. The error is surfaced on Commit.
func (c *OpenRouterVideoContentCapture) Write(p []byte) (int, error) {
	if c == nil || c.file == nil {
		return len(p), nil
	}
	if c.writeErr != nil {
		return len(p), nil
	}
	n, err := c.file.Write(p)
	c.size += int64(n)
	if err != nil {
		c.writeErr = err
	}
	return len(p), nil
}

func (c *OpenRouterVideoContentCapture) Commit(ctx context.Context, contentType string) error {
	if c == nil {
		return nil
	}
	if c.writeErr != nil {
		c.Abort()
		return c.writeErr
	}
	if c.size <= 0 {
		c.Abort()
		return errors.New("video content response was empty")
	}
	if err := c.file.Sync(); err != nil {
		c.Abort()
		return err
	}
	if err := c.file.Close(); err != nil {
		c.Abort()
		return err
	}
	c.file = nil
	_ = os.Chmod(c.tempPath, 0600)
	if strings.TrimSpace(contentType) == "" {
		contentType = "video/mp4"
	}
	if c.service.objectStorage != nil {
		data, err := os.ReadFile(c.tempPath)
		if err != nil {
			c.Abort()
			return err
		}
		objectKey := c.service.objectKey(c.finalName)
		if _, err := c.service.objectStorage.Save(ctx, objectKey, contentType, data); err != nil {
			c.Abort()
			return err
		}
		if err := c.service.repo.SetOpenRouterVideoGenerationFile(ctx, c.jobID, c.finalName, contentType, c.size); err != nil {
			_ = c.service.objectStorage.DeleteObject(ctx, objectKey)
			c.Abort()
			return err
		}
		_ = os.Remove(c.tempPath)
		_ = os.Remove(c.service.filePath(c.finalName))
		c.tempPath = ""
		return nil
	}
	finalPath := c.service.filePath(c.finalName)
	if err := os.Rename(c.tempPath, finalPath); err != nil {
		c.Abort()
		return err
	}
	if err := c.service.repo.SetOpenRouterVideoGenerationFile(ctx, c.jobID, c.finalName, contentType, c.size); err != nil {
		_ = os.Remove(finalPath)
		return err
	}
	return nil
}

func (c *OpenRouterVideoContentCapture) Abort() {
	if c == nil {
		return
	}
	if c.file != nil {
		_ = c.file.Close()
		c.file = nil
	}
	if c.tempPath != "" {
		_ = os.Remove(c.tempPath)
	}
}

type openRouterVideoContentSinkKey struct{}

func WithOpenRouterVideoContentSink(ctx context.Context, sink io.Writer) context.Context {
	return context.WithValue(ctx, openRouterVideoContentSinkKey{}, sink)
}

func openRouterVideoContentSinkFromContext(ctx context.Context) io.Writer {
	if ctx == nil {
		return nil
	}
	sink, _ := ctx.Value(openRouterVideoContentSinkKey{}).(io.Writer)
	return sink
}
