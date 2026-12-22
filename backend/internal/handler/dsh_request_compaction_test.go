package handler

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDSHRequestCompactionRequired(t *testing.T) {
	const (
		dshUA      = "deepseek-harness/0.3.0-rc.4 (+https://github.com/deepseek-ai/deepseek-harness) dsh-profile/desktop"
		regularUA  = "Mozilla/5.0"
		deepseek   = service.PlatformDeepseek
		threshold5 = 5
	)
	cases := []struct {
		name          string
		userAgent     string
		platform      string
		compactHeader string
		bodyBytes     int
		thresholdMB   int
		want          bool
	}{
		{name: "disabled", userAgent: dshUA, platform: deepseek, bodyBytes: 8 << 20, thresholdMB: 0, want: false},
		{name: "other platform", userAgent: dshUA, platform: service.PlatformOpenAI, bodyBytes: 8 << 20, thresholdMB: threshold5, want: false},
		{name: "other client", userAgent: regularUA, platform: deepseek, bodyBytes: 8 << 20, thresholdMB: threshold5, want: false},
		{name: "at threshold", userAgent: dshUA, platform: deepseek, bodyBytes: threshold5 << 20, thresholdMB: threshold5, want: false},
		{name: "over 5MB", userAgent: dshUA, platform: deepseek, bodyBytes: threshold5<<20 + 1, thresholdMB: threshold5, want: true},
		{name: "over 6MB", userAgent: dshUA, platform: deepseek, bodyBytes: 6<<20 + 1, thresholdMB: 6, want: true},
		{name: "over 7MB", userAgent: dshUA, platform: deepseek, bodyBytes: 7<<20 + 1, thresholdMB: 7, want: true},
		{name: "over 8MB", userAgent: dshUA, platform: deepseek, bodyBytes: 8<<20 + 1, thresholdMB: 8, want: true},
		{name: "over 10MB", userAgent: dshUA, platform: deepseek, bodyBytes: 10<<20 + 1, thresholdMB: 10, want: true},
		{name: "compaction request exempt", userAgent: dshUA, platform: deepseek, compactHeader: "1", bodyBytes: 8 << 20, thresholdMB: threshold5, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, dshRequestCompactionRequired(tc.userAgent, tc.platform, tc.compactHeader, tc.bodyBytes, tc.thresholdMB))
		})
	}
}

func TestWriteDSHRequestCompactionErrorEnvelopes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, anthropic := range []bool{true, false} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		writeDSHRequestCompactionError(c, anthropic)

		require.Equal(t, 400, w.Code, "anthropic=%v", anthropic)
		var payload map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
		if anthropic {
			require.Equal(t, "error", payload["type"])
		}
		errObj, ok := payload["error"].(map[string]any)
		require.True(t, ok)
		require.Equal(t, "invalid_request_error", errObj["type"])
		require.Equal(t, dshRequestCompactionErrorCode, errObj["code"])
		require.Contains(t, errObj["message"], "context window exceeded")
	}
}
