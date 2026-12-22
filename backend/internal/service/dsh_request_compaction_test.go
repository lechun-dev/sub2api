package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseDSHRequestCompactionThresholdMB(t *testing.T) {
	for raw, want := range map[string]int{
		"":     0,
		"0":    0,
		"5":    5,
		"6":    6,
		"7":    7,
		" 8 ":  8,
		"10":   10,
		"-1":   0,
		"abc":  0,
		"1025": 0,
	} {
		require.Equal(t, want, ParseDSHRequestCompactionThresholdMB(raw), raw)
	}
}

func TestValidateDSHRequestCompactionThresholdMB(t *testing.T) {
	require.NoError(t, ValidateDSHRequestCompactionThresholdMB(0))
	require.NoError(t, ValidateDSHRequestCompactionThresholdMB(5))
	require.NoError(t, ValidateDSHRequestCompactionThresholdMB(6))
	require.NoError(t, ValidateDSHRequestCompactionThresholdMB(7))
	require.NoError(t, ValidateDSHRequestCompactionThresholdMB(10))
	require.Error(t, ValidateDSHRequestCompactionThresholdMB(-1))
	require.Error(t, ValidateDSHRequestCompactionThresholdMB(1025))
}

func TestSettingServiceGetDSHRequestCompactionThresholdMB(t *testing.T) {
	svc := NewSettingService(conversationArchiveMapSettingRepo{values: map[string]string{
		SettingKeyDSHRequestCompactionThresholdMB: "8",
	}}, nil)
	require.Equal(t, 8, svc.GetDSHRequestCompactionThresholdMB(context.Background()))

	empty := NewSettingService(nil, nil)
	require.Equal(t, 0, empty.GetDSHRequestCompactionThresholdMB(context.Background()))
}
