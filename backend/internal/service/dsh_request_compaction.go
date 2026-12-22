package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

const (
	dshRequestCompactionThresholdMaxMB = 1024
)

// ParseDSHRequestCompactionThresholdMB parses the admin setting. Invalid or
// out-of-range values fall back to 0 (unlimited), preserving the old behavior.
func ParseDSHRequestCompactionThresholdMB(raw string) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || value < 0 || value > dshRequestCompactionThresholdMaxMB {
		return 0
	}
	return value
}

// ValidateDSHRequestCompactionThresholdMB validates an admin-provided value.
// Zero means unlimited; positive values are in MiB.
func ValidateDSHRequestCompactionThresholdMB(value int) error {
	if value < 0 || value > dshRequestCompactionThresholdMaxMB {
		return fmt.Errorf("dsh_request_compaction_threshold_mb must be between 0 and %d", dshRequestCompactionThresholdMaxMB)
	}
	return nil
}

// GetDSHRequestCompactionThresholdMB reads the threshold directly from settings.
// Only DSH/DeepSeek requests reach this read, so the small DB lookup avoids
// putting another field into the much hotter gateway-forwarding cache.
func (s *SettingService) GetDSHRequestCompactionThresholdMB(ctx context.Context) int {
	if s == nil || s.settingRepo == nil {
		return 0
	}
	dbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), gatewayForwardingDBTimeout)
	defer cancel()
	raw, err := s.settingRepo.GetValue(dbCtx, SettingKeyDSHRequestCompactionThresholdMB)
	if err != nil {
		if !errors.Is(err, ErrSettingNotFound) {
			slog.Warn("failed to get dsh request compaction threshold", "error", err)
		}
		return 0
	}
	return ParseDSHRequestCompactionThresholdMB(raw)
}

// GetDSHRequestCompactionThresholdMB exposes the admin setting to the OpenAI
// gateway handler without adding another dependency to its constructor.
func (s *OpenAIGatewayService) GetDSHRequestCompactionThresholdMB(ctx context.Context) int {
	if s == nil || s.settingService == nil {
		return 0
	}
	return s.settingService.GetDSHRequestCompactionThresholdMB(ctx)
}
