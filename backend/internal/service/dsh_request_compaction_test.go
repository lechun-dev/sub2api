package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type dshTestSettings struct {
	SettingRepository
	values map[string]string
}

func (r *dshTestSettings) GetValue(_ context.Context, key string) (string, error) {
	v, ok := r.values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return v, nil
}
func (r *dshTestSettings) Set(_ context.Context, key, v string) error { r.values[key] = v; return nil }
func (r *dshTestSettings) GetByID(_ context.Context, id int64) (*Group, error) {
	if id > 2 {
		return &Group{ID: id, Platform: PlatformOpenAI}, nil
	}
	return &Group{ID: id, Platform: PlatformDeepseek}, nil
}
func newDSHSettings() *SettingService {
	repo := &dshTestSettings{values: map[string]string{}}
	s := NewSettingService(repo, nil)
	s.SetDefaultSubscriptionGroupReader(repo)
	return s
}
func TestDSHGroupPolicy(t *testing.T) {
	ctx := context.Background()
	s := newDSHSettings()
	d, err := s.GetDSHConfig(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, DefaultDSHConfig(), d)
	d.Mode = "enhanced"
	require.Error(t, s.SetDSHConfig(ctx, 1, d))
	d.UserIDs = []int64{9}
	require.ErrorIs(t, s.SetDSHConfig(ctx, 3, d), ErrGroupNotFound)
	require.NoError(t, s.SetDSHConfig(ctx, 1, d))
	got, err := s.dshConfig(ctx, 1, false)
	require.NoError(t, err)
	require.Equal(t, d, got)
	require.True(t, got.allows(9))
	require.False(t, got.allows(10))
	gateway := &OpenAIGatewayService{settingService: s}
	gid := int64(1)
	key := &APIKey{ID: 4, UserID: 9, GroupID: &gid, Group: &Group{ID: 2, Platform: PlatformDeepseek}}
	require.Empty(t, gateway.DSHPolicy(ctx, key).Mode)
	key.Group.ID = gid
	require.Equal(t, "enhanced", gateway.DSHPolicy(ctx, key).Mode)
	other, err := s.GetDSHConfig(ctx, 2)
	require.NoError(t, err)
	require.Equal(t, "off", other.Mode)
	d.Mode = "off"
	require.NoError(t, s.SetDSHConfig(ctx, 1, d))
	got, err = s.dshConfig(ctx, 1, false)
	require.NoError(t, err)
	require.False(t, got.allows(9))
	d.ThresholdMB = 1
	require.Error(t, d.Validate())
	d.ThresholdMB = 10
	d.MaxOutputTokens = -1
	require.Error(t, d.Validate())
	d.MaxOutputTokens = 1_000_001
	require.Error(t, d.Validate())
	d.MaxOutputTokens = 16384
	require.NoError(t, d.Validate())
	d.ThresholdMB = 10
	d.RetainPercent = 30
	require.Error(t, d.Validate())
	d.RetainPercent = 25
	d.MaxRetainKB = 8192
	require.Error(t, d.Validate())
}

func TestDSHMaxOutputTokensWorksWhenCompactionIsOff(t *testing.T) {
	ctx := context.Background()
	s := newDSHSettings()
	d := DefaultDSHConfig()
	require.Equal(t, 0, s.dshMaxOutputTokens(ctx, 1))
	d.MaxOutputTokens = 16384
	require.NoError(t, s.SetDSHConfig(ctx, 1, d))
	require.Equal(t, 16384, s.dshMaxOutputTokens(ctx, 1))
	require.Equal(t, 0, s.dshMaxOutputTokens(ctx, 2))
}
