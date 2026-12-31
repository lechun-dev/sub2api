package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type openRouterVideoHistoryFakeRepo struct {
	generation  *OpenRouterVideoGeneration
	created     *OpenRouterVideoGeneration
	status      string
	cost        *float64
	errorText   string
	fileName    string
	clearedIDs  []int64
	expiredList []OpenRouterVideoGeneration
}

func (f *openRouterVideoHistoryFakeRepo) CreateOpenRouterVideoGeneration(_ context.Context, g *OpenRouterVideoGeneration) error {
	copy := *g
	f.created = &copy
	return nil
}

func (f *openRouterVideoHistoryFakeRepo) UpdateOpenRouterVideoGenerationStatus(_ context.Context, _ string, status string, cost *float64, errorMessage string) error {
	f.status = status
	f.cost = cost
	f.errorText = errorMessage
	return nil
}

func (f *openRouterVideoHistoryFakeRepo) SetOpenRouterVideoGenerationFile(_ context.Context, _ string, fileName, _ string, _ int64) error {
	f.fileName = fileName
	return nil
}

func (f *openRouterVideoHistoryFakeRepo) ClearOpenRouterVideoGenerationFile(_ context.Context, id int64) error {
	f.clearedIDs = append(f.clearedIDs, id)
	return nil
}

func (f *openRouterVideoHistoryFakeRepo) ListOpenRouterVideoGenerations(_ context.Context, _ int64, _ bool, _ int, _ int) ([]OpenRouterVideoGeneration, int64, error) {
	return nil, 0, nil
}

func (f *openRouterVideoHistoryFakeRepo) GetOpenRouterVideoGenerationByID(_ context.Context, _ int64) (*OpenRouterVideoGeneration, error) {
	return nil, errors.New("not implemented")
}

func (f *openRouterVideoHistoryFakeRepo) GetOpenRouterVideoGenerationByJobID(_ context.Context, _ string) (*OpenRouterVideoGeneration, error) {
	if f.generation == nil {
		return nil, errors.New("not found")
	}
	return f.generation, nil
}

func (f *openRouterVideoHistoryFakeRepo) DeleteOpenRouterVideoGenerationByID(_ context.Context, _ int64) (*OpenRouterVideoGeneration, error) {
	return nil, errors.New("not implemented")
}

func (f *openRouterVideoHistoryFakeRepo) ListExpiredOpenRouterVideoGenerationFiles(_ context.Context, _ time.Time, _ int) ([]OpenRouterVideoGeneration, error) {
	items := f.expiredList
	f.expiredList = nil
	return items, nil
}

func (f *openRouterVideoHistoryFakeRepo) ListPendingOpenRouterVideoHistoryPolls(_ context.Context, _ int) ([]OpenRouterVideoHistoryPollTask, error) {
	return nil, nil
}

func newOpenRouterVideoHistoryTestService(t *testing.T, repo OpenRouterVideoHistoryRepository) *OpenRouterVideoHistoryService {
	t.Helper()
	svc := NewOpenRouterVideoHistoryService(repo, &config.Config{Pricing: config.PricingConfig{DataDir: t.TempDir()}})
	return svc
}

func TestOpenRouterVideoHistoryCapturePersistsPrivateFile(t *testing.T) {
	repo := &openRouterVideoHistoryFakeRepo{generation: &OpenRouterVideoGeneration{JobID: "job-1", Status: "completed"}}
	svc := newOpenRouterVideoHistoryTestService(t, repo)

	capture, err := svc.BeginContentCapture(context.Background(), "job-1")
	require.NoError(t, err)
	require.NotNil(t, capture)

	_, err = capture.Write([]byte("fake-mp4-bytes"))
	require.NoError(t, err)
	require.NoError(t, capture.Commit(context.Background(), "video/mp4"))
	require.NotEmpty(t, repo.fileName)

	path := svc.filePath(repo.fileName)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "fake-mp4-bytes", string(data))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
}

func TestOpenRouterVideoHistoryCleanupDeletesExpiredFileButKeepsRecord(t *testing.T) {
	repo := &openRouterVideoHistoryFakeRepo{}
	svc := newOpenRouterVideoHistoryTestService(t, repo)
	require.NoError(t, os.MkdirAll(svc.root, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(svc.root, "expired.mp4"), []byte("old"), 0600))
	repo.expiredList = []OpenRouterVideoGeneration{{ID: 42, FileName: "expired.mp4"}}

	require.NoError(t, svc.CleanupExpired(context.Background()))
	require.NoFileExists(t, filepath.Join(svc.root, "expired.mp4"))
	require.Equal(t, []int64{42}, repo.clearedIDs)
	require.False(t, repo.expiredList != nil)
}

func TestOpenRouterVideoHistoryStatusNormalizesCancelledAndDefaultsRetention(t *testing.T) {
	repo := &openRouterVideoHistoryFakeRepo{}
	svc := newOpenRouterVideoHistoryTestService(t, repo)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }

	require.NoError(t, svc.RecordStatus(context.Background(), "job-1", "canceled", nil, ""))
	require.Equal(t, "cancelled", repo.status)

	require.NoError(t, svc.Create(context.Background(), &OpenRouterVideoGeneration{JobID: "job-2", UserID: 1}))
	require.Equal(t, "pending", repo.created.Status)
	require.Equal(t, now.Add(7*24*time.Hour), repo.created.ExpiresAt)
}
