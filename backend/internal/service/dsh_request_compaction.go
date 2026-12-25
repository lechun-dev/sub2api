package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

type DSHConfig struct {
	Mode            string  `json:"mode"`
	ThresholdMB     int     `json:"threshold_mb"`
	RetainPercent   int     `json:"retain_percent"`
	MaxRetainKB     int     `json:"max_retain_kb"`
	MaxOutputTokens int     `json:"max_output_tokens"`
	AllUsers        bool    `json:"all_users"`
	UserIDs         []int64 `json:"user_ids"`
	Statistics      bool    `json:"statistics"`
}

func DefaultDSHConfig() DSHConfig {
	return DSHConfig{Mode: "off", ThresholdMB: 8, RetainPercent: 16, MaxRetainKB: 2048, UserIDs: []int64{}, Statistics: true}
}

func (d DSHConfig) Validate() error {
	if !slices.Contains([]string{"off", "overflow", "enhanced", "shadow"}, d.Mode) ||
		!slices.Contains([]int{5, 6, 7, 8, 10}, d.ThresholdMB) ||
		!slices.Contains([]int{10, 16, 20, 25}, d.RetainPercent) ||
		!slices.Contains([]int{256, 512, 1024, 2048}, d.MaxRetainKB) {
		return errors.New("DSH 压缩策略、阈值或保留量无效")
	}
	if d.MaxOutputTokens < 0 || d.MaxOutputTokens > 1_000_000 {
		return errors.New("DSH 最大输出 Token 无效")
	}
	if d.Mode == "shadow" && !d.Statistics {
		return errors.New("仅观察模式需要启用统计")
	}
	if len(d.UserIDs) > 500 || (d.Mode != "off" && !d.AllUsers && len(d.UserIDs) == 0) {
		return errors.New("请指定 1 至 500 个灰度用户，或明确选择全部用户")
	}
	seen := map[int64]bool{}
	for _, id := range d.UserIDs {
		if id <= 0 || seen[id] {
			return errors.New("用户 ID 必须是正整数且不能重复")
		}
		seen[id] = true
	}
	return nil
}

func (d DSHConfig) allows(uid int64) bool {
	return d.Mode != "off" && uid > 0 && (d.AllUsers || slices.Contains(d.UserIDs, uid))
}

type dshRuntime struct {
	redis   *redis.Client
	configs sync.Map
}

type dshGroupCache struct {
	sync.Mutex
	expires time.Time
	config  DSHConfig
}

func (s *SettingService) dshCache(id int64) *dshGroupCache {
	v, _ := s.dsh.configs.LoadOrStore(id, &dshGroupCache{})
	return v.(*dshGroupCache)
}

func dshSettingKey(id int64) string { return fmt.Sprintf("dsh_compaction_group_%d", id) }

func (s *SettingService) dshConfig(ctx context.Context, id int64, fresh bool) (DSHConfig, error) {
	if s == nil || s.settingRepo == nil || id <= 0 {
		return DSHConfig{}, ErrGroupNotFound
	}
	cache := s.dshCache(id)
	cache.Lock()
	defer cache.Unlock()
	if !fresh && time.Now().Before(cache.expires) {
		return cache.config, nil
	}
	ctx, cancel := context.WithTimeout(ctx, gatewayForwardingDBTimeout)
	defer cancel()
	raw, err := s.settingRepo.GetValue(ctx, dshSettingKey(id))
	var d DSHConfig
	if errors.Is(err, ErrSettingNotFound) {
		d = DefaultDSHConfig()
	} else if err != nil {
		return DSHConfig{}, err
	} else if err = json.Unmarshal([]byte(raw), &d); err != nil {
		return DSHConfig{}, err
	}
	if err := d.Validate(); err != nil {
		return DSHConfig{}, err
	}
	cache.config = d
	cache.expires = time.Now().Add(5 * time.Second)
	return d, nil
}

func (s *SettingService) checkDSHGroup(ctx context.Context, id int64) error {
	if id <= 0 || s.defaultSubGroupReader == nil {
		return ErrGroupNotFound
	}
	group, err := s.defaultSubGroupReader.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if group == nil || group.ID != id || group.Platform != PlatformDeepseek {
		return ErrGroupNotFound
	}
	return nil
}

func (s *SettingService) GetDSHConfig(ctx context.Context, id int64) (DSHConfig, error) {
	if err := s.checkDSHGroup(ctx, id); err != nil {
		return DSHConfig{}, err
	}
	return s.dshConfig(ctx, id, true)
}

func (s *SettingService) dshMaxOutputTokens(ctx context.Context, id int64) int {
	if s == nil || id <= 0 {
		return 0
	}
	d, err := s.dshConfig(ctx, id, false)
	if err != nil {
		return 0
	}
	return d.MaxOutputTokens
}

func (s *SettingService) SetDSHConfig(ctx context.Context, id int64, d DSHConfig) error {
	if err := d.Validate(); err != nil {
		return err
	}
	if err := s.checkDSHGroup(ctx, id); err != nil {
		return err
	}
	if d.AllUsers || d.UserIDs == nil {
		d.UserIDs = []int64{}
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	cache := s.dshCache(id)
	cache.Lock()
	defer cache.Unlock()
	if err = s.settingRepo.Set(ctx, dshSettingKey(id), string(data)); err != nil {
		return err
	}
	cache.expires = time.Time{}
	return nil
}

func (s *OpenAIGatewayService) DSHPolicy(ctx context.Context, k *APIKey) DSHConfig {
	if s == nil || k == nil || k.ID <= 0 || k.GroupID == nil || k.Group == nil ||
		k.Group.ID != *k.GroupID || k.Group.Platform != PlatformDeepseek {
		return DSHConfig{}
	}
	d, err := s.settingService.dshConfig(ctx, *k.GroupID, false)
	if err != nil || !d.allows(k.UserID) {
		return DSHConfig{}
	}
	return d
}
