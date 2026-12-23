package service

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dsh"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// 2026-12-23 coder(lq): 限制外部版本号带来的统计字段数量；新版本超过容量后汇总，
// 已有版本和固定指标仍可累加。脚本与本次覆盖计数在同一 Redis 事务中执行。
const dshVersionCounter = `
local field = ARGV[1]
if redis.call("HLEN",KEYS[1]) >= 128 and redis.call("HEXISTS",KEYS[1],field) == 0 then
    field = ARGV[2]
end
return redis.call("HINCRBY",KEYS[1],field,1)`

var lastDSHRedisWarning atomic.Int64

func warnDSHRedis() {
	now := time.Now().Unix()
	last := lastDSHRedisWarning.Load()
	if now-last >= 60 && lastDSHRedisWarning.CompareAndSwap(last, now) {
		logger.LegacyPrintf("service.gateway", "[DSH] Redis unavailable; compaction or counters may be skipped")
	}
}

// 2026-12-22 coder(lq): 观察与增强分开累计，避免观察样本稀释实际重试确认率。
// 每个超限请求只有一个主要跳过原因；thinking 和工具为可重叠特征。键不使用原始 UA。
func (a *dshAttempt) coverage(c *gin.Context, body []byte, route string) map[string]int64 {
	if !a.stats {
		return nil
	}
	const seen = "dsh.coverage.recorded"
	if _, ok := c.Get(seen); ok {
		return nil
	}
	c.Set(seen, true)
	version := dsh.ClientVersion(c.Request.UserAgent())
	values := map[string]int64{"large": 1, version: 1, "large_bytes": int64(len(body))}
	if route != "native" {
		values[route] = 1
	}
	gjson.GetBytes(body, "messages").ForEach(func(_, m gjson.Result) bool {
		if m.Get("tool_calls.0").Exists() || m.Get("role").Str == "tool" {
			values["tools"] = 1
		}
		if m.Get("reasoning_content").Str != "" {
			values["thinking"] = 1
		}
		if content := m.Get("content"); content.IsArray() {
			content.ForEach(func(_, b gjson.Result) bool {
				switch b.Get("type").Str {
				case "thinking", "redacted_thinking":
					values["thinking"] = 1
				case "tool_use", "tool_result":
					values["tools"] = 1
				}
				return values["tools"]+values["thinking"] < 2
			})
		}
		return values["tools"]+values["thinking"] < 2
	})
	return values
}

func (a *dshAttempt) recordCoverage(cfg DSHConfig, values map[string]int64, reason string, plan *dsh.Plan) {
	if values == nil {
		return
	}
	if reason != "" {
		values["skip_"+reason] = 1
	} else if plan != nil && plan.Native != "" {
		values["native"] = 1
		values["native_"+plan.Native] = 1
	} else if plan != nil {
		values["eligible"] = 1
		values["estimated_bytes"] = int64(plan.Retained)
		values["history_bytes"] = int64(plan.History)
	}
	counters := make(map[string]int64, len(values))
	for key, n := range values {
		counters[cfg.Mode+"_"+key] = n
	}
	a.count(counters)
}

// 2026-12-22 coder(lq): Chat 和非原生流式 Messages 仅纳入覆盖率，不改变它们的协议。
func (s *OpenAIGatewayService) ObserveDSHUnsupported(ctx context.Context, c *gin.Context, body []byte, chat bool) {
	if c == nil || c.Request == nil || !strings.HasPrefix(c.Request.UserAgent(), "deepseek-harness/") ||
		strings.TrimSpace(c.GetHeader("x-deepseek-harness-compact")) == "1" {
		return
	}
	k := getAPIKeyFromContext(c)
	cfg := s.DSHPolicy(ctx, k)
	if !cfg.Statistics || (cfg.Mode != "shadow" && cfg.Mode != "enhanced") || len(body) <= cfg.ThresholdMB<<20 {
		return
	}
	route := "messages_other"
	if chat {
		route = "chat"
	}
	a := dshAttempt{store: &s.settingService.dsh, group: *k.GroupID, stats: true}
	a.recordCoverage(cfg, a.coverage(c, body, route), "protocol", nil)
}
