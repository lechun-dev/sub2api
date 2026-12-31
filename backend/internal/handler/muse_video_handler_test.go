package handler

import (
	"math"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func TestParseMuseVideoProvider(t *testing.T) {
	for _, provider := range []string{service.VideoGenerationProviderMetaAPI, service.VideoGenerationProviderMuseSubscription} {
		if got, ok := parseMuseVideoProvider(provider); !ok || got != provider {
			t.Fatalf("parseMuseVideoProvider(%q) = %q, %v", provider, got, ok)
		}
	}
	for _, provider := range []string{"", "openrouter", "unknown"} {
		if _, ok := parseMuseVideoProvider(provider); ok {
			t.Fatalf("parseMuseVideoProvider(%q) unexpectedly accepted", provider)
		}
	}
}

func TestNormalizeMuseVideoStatus(t *testing.T) {
	cases := map[string]string{
		"queued":       "pending",
		"processing":   "in_progress",
		"in_progress":  "in_progress",
		"succeeded":    "completed",
		"completed":    "completed",
		"failed":       "failed",
		"cancelled":    "cancelled",
		"future_state": "future_state",
	}
	for input, want := range cases {
		if got := normalizeMuseVideoStatus(input); got != want {
			t.Fatalf("normalizeMuseVideoStatus(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestMuseVideoUsageCost(t *testing.T) {
	if got := museVideoUsageCost(4); math.Abs(got-0.32) > 1e-9 {
		t.Fatalf("4s cost = %v, want 0.32", got)
	}
	if got := museVideoUsageCost(30); math.Abs(got-2.4) > 1e-9 {
		t.Fatalf("30s cost = %v, want 2.4", got)
	}
}
