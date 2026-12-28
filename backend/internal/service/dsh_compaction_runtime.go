package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dsh"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/tidwall/gjson"
)

var ErrDSHCompactionRequired = errors.New("DSH compaction required")

const dshTTL = 10 * time.Minute
const dshTimeout = 300 * time.Millisecond

// 2026-12-22 coder(lq): Redis 只存摘要边界、指纹与计数。分组、用户、密钥、模型和会话共同隔离。
// 保留冷却期防止大尾部、历史变化或并发请求让客户端陷入反复 400。
type dshTicket struct {
	Stats    bool
	Plan     *dsh.Plan
	Original int
	Last     [32]byte
	Fallback bool
	Mode     string
	Summary  int64
	Retained int
	Quote    [32]byte
}

type dshAttempt struct {
	store   *dshRuntime
	group   int64
	key     string
	ticket  dshTicket
	stats   bool
	summary bool
	stream  dsh.Stream
	raw     string
	sent    int64
}

func dshStatsKey(id int64) string { return fmt.Sprintf("dsh:stats:%d", id) }

func (s *SettingService) DSHStats(ctx context.Context, id int64) map[string]string {
	if s.dsh.redis == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, dshTimeout)
	defer cancel()
	stats, err := s.dsh.redis.HGetAll(ctx, dshStatsKey(id)).Result()
	if err != nil {
		return nil
	}
	return stats
}

func (a *dshAttempt) count(values map[string]int64) {
	if !a.stats {
		return
	}
	if a.store.redis == nil {
		warnDSHRedis()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dshTimeout)
	defer cancel()
	k := dshStatsKey(a.group)
	pipe := a.store.redis.TxPipeline()
	pipe.HSetNX(ctx, k, "since", time.Now().UTC().Format(time.RFC3339))
	for field, n := range values {
		if prefix, _, ok := strings.Cut(field, "_version:"); ok {
			pipe.Eval(ctx, dshVersionCounter, []string{k}, field, prefix+"_other")
		} else {
			pipe.HIncrBy(ctx, k, field, n)
		}
	}
	pipe.Expire(ctx, k, 30*24*time.Hour)
	if _, err := pipe.Exec(ctx); err != nil {
		warnDSHRedis()
	}
}

// 2026-12-22 coder(lq): 同一张票只能完成一次阶段切换，防止并发重放和重复计数。
var dshCAS = redis.NewScript(`
if redis.call("GET", KEYS[1]) ~= ARGV[1] then return 0 end
redis.call("SET", KEYS[1], ARGV[2], "EX", ARGV[3])
return 1`)

func (a *dshAttempt) advance(next string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), dshTimeout)
	defer cancel()
	ok, err := dshCAS.Run(ctx, a.store.redis, []string{a.key}, a.raw, next, int(dshTTL.Seconds())).Int()
	if err != nil {
		warnDSHRedis()
	}
	return err == nil && ok == 1
}

func (s *OpenAIGatewayService) beginDSH(ctx context.Context, c *gin.Context, account *Account, body []byte) ([]byte, *dshAttempt, error) {
	if c == nil || c.Request == nil || account.Platform != PlatformDeepseek || s.settingService == nil {
		return body, nil, nil
	}
	ua := c.Request.UserAgent()
	if !strings.HasPrefix(ua, "deepseek-harness/") {
		return body, nil, nil
	}
	k := getAPIKeyFromContext(c)
	cfg := s.DSHPolicy(ctx, k)
	if cfg.Mode == "" {
		return body, nil, nil
	}
	compact := strings.TrimSpace(c.GetHeader("x-deepseek-harness-compact")) == "1"
	large := len(body) > cfg.ThresholdMB<<20
	shadow := cfg.Mode == "shadow"
	if (shadow && (!large || compact)) || (!compact && !large && (!cfg.Statistics || !bytes.Contains(body, []byte("compacted-summary")))) {
		return body, nil, nil
	}
	a := &dshAttempt{store: &s.settingService.dsh, group: *k.GroupID, stats: cfg.Statistics, summary: compact}
	if a.store.redis == nil {
		warnDSHRedis()
		return body, nil, nil
	}
	sid := strings.TrimSpace(c.GetHeader("x-deepseek-harness-session-id"))
	model := gjson.GetBytes(body, "model").Str
	var reason string
	var plan *dsh.Plan
	if cfg.Mode == "enhanced" || shadow {
		if !compact && large {
			values := a.coverage(c, body, "native")
			if shadow && values == nil {
				return body, nil, nil
			}
			defer func() { a.recordCoverage(cfg, values, reason, plan) }()
		}
		if model != "deepseek-flash" {
			reason = "model"
		}
	}
	if reason == "" && (sid == "" || len(sid) > 192) {
		reason = "session"
	}
	if reason != "" {
		return body, nil, nil
	}
	if !compact && large && c.Writer.Written() {
		reason = "started"
		return body, nil, nil
	}
	// 2026-12-22 coder(lq): 仅观察不创建、读取或消费压缩票据，不改原始请求与上游响应。
	if shadow {
		plan, reason = dsh.Analyze(body, cfg.RetainPercent, cfg.MaxRetainKB)
		return body, nil, nil
	}
	a.key = fmt.Sprintf("dsh:v2:%d:%d:%d:%x", a.group, k.UserID, k.ID, sha256.Sum256([]byte(model+"\x00"+sid+"\x00"+strings.SplitN(ua, " ", 2)[0])))
	rctx, cancel := context.WithTimeout(ctx, dshTimeout)
	raw, err := a.store.redis.Get(rctx, a.key).Result()
	cancel()
	if err != nil && !errors.Is(err, redis.Nil) {
		reason = "redis"
		warnDSHRedis()
		return body, nil, nil
	}
	if raw == "" {
		if compact || !large {
			return body, nil, nil
		}
		if cfg.Mode == "enhanced" {
			plan, reason = dsh.Analyze(body, cfg.RetainPercent, cfg.MaxRetainKB)
			if plan == nil {
				if reason == "active_tool" {
					a.count(map[string]int64{"active_tool_reason_" + dsh.ExplainActiveTool(body): 1})
				}
				if reason == "unsafe" {
					a.count(map[string]int64{"unsafe_reason_" + dsh.ExplainLoose(body): 1})
				}
				a.count(map[string]int64{"skipped_unsafe": 1})
				return body, nil, nil
			}
			a.ticket.Plan = plan
			a.ticket.Fallback = plan.Native != ""
		}
		a.ticket.Mode = cfg.Mode
		a.ticket.Stats = cfg.Statistics
		a.ticket.Original = len(body)
		if a.ticket.Plan != nil {
			a.ticket.Last = a.ticket.Plan.Last
		} else {
			var last gjson.Result
			gjson.GetBytes(body, "messages").ForEach(func(_, v gjson.Result) bool { last = v; return true })
			a.ticket.Last = sha256.Sum256([]byte(last.Get("content.0.text").Str))
		}
		data, _ := json.Marshal(a.ticket)
		wctx, done := context.WithTimeout(ctx, dshTimeout)
		defer done()
		if ok, err := a.store.redis.SetNX(wctx, a.key, data, dshTTL).Result(); err != nil || !ok {
			reason = "cooldown"
			if err != nil {
				reason = "redis"
				warnDSHRedis()
			}
			return body, nil, nil
		}
		metrics := map[string]int64{"triggered": 1}
		if plan != nil {
			if plan.Native != "" {
				metrics["triggered_fallback"] = 1
			} else {
				metrics["triggered_enhanced"] = 1
			}
		}
		a.count(metrics)
		return body, nil, ErrDSHCompactionRequired
	}
	reason = "cooldown"
	if json.Unmarshal([]byte(raw), &a.ticket) != nil || a.ticket.Mode != cfg.Mode {
		return body, nil, nil
	}
	a.stats = a.stats && a.ticket.Stats
	a.raw = raw
	if compact && a.ticket.Summary == 0 {
		if cfg.Mode == "enhanced" && !a.ticket.Fallback {
			trimmed, q := a.ticket.Plan.Split(body)
			if q == "" {
				a.count(map[string]int64{"skipped_mismatch": 1})
				a.ticket.Fallback = true
				return body, a, nil
			}
			body = trimmed
			a.stream.Excerpt = q
			a.ticket.Quote = sha256.Sum256([]byte(q))
			a.ticket.Retained = len(q)
		}
		return body, a, nil
	}
	if !compact && a.stats && a.ticket.Summary > 0 {
		if a.ticket.Plan != nil && a.ticket.Plan.Native == "tool" {
			if a.ticket.Plan.MatchesToolRetry(body) {
				return body, a, nil
			}
		} else if dsh.MatchesRetry(body, a.ticket.Last, a.ticket.Quote, cfg.Mode == "enhanced" && !a.ticket.Fallback) {
			return body, a, nil
		}
	}
	return body, nil, nil
}

func (a *dshAttempt) finish(result *OpenAIForwardResult, err error) {
	if a == nil {
		return
	}
	if err != nil || result == nil || result.ClientDisconnect || a.sent <= 0 || (a.stream.Excerpt != "" && !a.stream.Complete) {
		a.count(map[string]int64{"failed_attempts": 1})
		return
	}
	if a.summary {
		a.ticket.Summary = a.sent
		data, _ := json.Marshal(a.ticket)
		if a.advance(string(data)) {
			u := result.Usage
			metrics := map[string]int64{"summaries": 1, "retained_bytes": int64(a.ticket.Retained), "summary_tokens": int64(u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens + u.OutputTokens)}
			if a.ticket.Fallback {
				metrics["fallback"] = 1
			} else if a.ticket.Plan != nil {
				metrics["retained_history_bytes"] = int64(a.ticket.Plan.History)
				metrics["enhanced_retained_bytes"] = int64(a.ticket.Retained)
			}
			a.count(metrics)
		}
	} else if a.advance("done") {
		metrics := map[string]int64{"confirmed": 1, "before_bytes": int64(a.ticket.Original), "summary_bytes": a.ticket.Summary, "retry_bytes": a.sent}
		if a.ticket.Fallback {
			metrics["confirmed_fallback"] = 1
		} else if a.ticket.Plan != nil {
			metrics["confirmed_enhanced"] = 1
		}
		a.count(metrics)
	}
}
