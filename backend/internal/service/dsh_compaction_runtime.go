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
	ctx, cancel := context.WithTimeout(context.Background(), dshTimeout)
	defer cancel()
	k := dshStatsKey(a.group)
	pipe := a.store.redis.TxPipeline()
	pipe.HSetNX(ctx, k, "since", time.Now().UTC().Format(time.RFC3339))
	for field, n := range values {
		pipe.HIncrBy(ctx, k, field, n)
	}
	pipe.Expire(ctx, k, 30*24*time.Hour)
	_, _ = pipe.Exec(ctx)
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
	return err == nil && ok == 1
}

func (s *OpenAIGatewayService) beginDSH(ctx context.Context, c *gin.Context, account *Account, body []byte) ([]byte, *dshAttempt, error) {
	if c == nil || c.Request == nil || account.Platform != PlatformDeepseek || s.settingService == nil || s.settingService.dsh.redis == nil {
		return body, nil, nil
	}
	ua := c.Request.UserAgent()
	sid := strings.TrimSpace(c.GetHeader("x-deepseek-harness-session-id"))
	if !strings.HasPrefix(ua, "deepseek-harness/") || sid == "" || len(sid) > 192 {
		return body, nil, nil
	}
	k := getAPIKeyFromContext(c)
	cfg := s.DSHPolicy(ctx, k)
	if cfg.Mode == "" {
		return body, nil, nil
	}
	model := gjson.GetBytes(body, "model").Str
	if cfg.Mode == "enhanced" && (!strings.HasPrefix(ua, "deepseek-harness/0.3.0-rc.4 ") || model != "deepseek-flash") {
		return body, nil, nil
	}
	compact := strings.TrimSpace(c.GetHeader("x-deepseek-harness-compact")) == "1"
	large := len(body) > cfg.ThresholdMB<<20
	if !compact && !large && (!cfg.Statistics || !bytes.Contains(body, []byte("compacted-summary"))) {
		return body, nil, nil
	}
	a := &dshAttempt{store: &s.settingService.dsh, group: *k.GroupID, stats: cfg.Statistics, summary: compact}
	a.key = fmt.Sprintf("dsh:v1:%d:%d:%d:%x", a.group, k.UserID, k.ID, sha256.Sum256([]byte(model+"\x00"+sid)))
	rctx, cancel := context.WithTimeout(ctx, dshTimeout)
	raw, err := a.store.redis.Get(rctx, a.key).Result()
	cancel()
	if err != nil && !errors.Is(err, redis.Nil) {
		return body, nil, nil
	}
	if raw == "" {
		if compact || !large || c.Writer.Written() {
			return body, nil, nil
		}
		if cfg.Mode == "enhanced" {
			a.ticket.Plan = dsh.Prepare(body, cfg.RetainPercent, cfg.MaxRetainKB)
			if a.ticket.Plan == nil {
				a.count(map[string]int64{"skipped_unsafe": 1})
				return body, nil, nil
			}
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
			return body, nil, nil
		}
		a.count(map[string]int64{"triggered": 1})
		return body, nil, ErrDSHCompactionRequired
	}
	if json.Unmarshal([]byte(raw), &a.ticket) != nil || a.ticket.Mode != cfg.Mode {
		return body, nil, nil
	}
	a.stats = a.stats && a.ticket.Stats
	a.raw = raw
	if compact && a.ticket.Summary == 0 {
		if cfg.Mode == "enhanced" {
			trimmed, q := a.ticket.Plan.Split(body)
			if q == "" {
				a.count(map[string]int64{"skipped_mismatch": 1})
				return body, nil, nil
			}
			body = trimmed
			a.stream.Excerpt = q
			a.ticket.Quote = sha256.Sum256([]byte(q))
			a.ticket.Retained = len(q)
		}
		return body, a, nil
	}
	if !compact && a.stats && a.ticket.Summary > 0 && dsh.MatchesRetry(body, a.ticket.Last, a.ticket.Quote, cfg.Mode == "enhanced") {
		return body, a, nil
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
			a.count(map[string]int64{"summaries": 1, "retained_bytes": int64(a.ticket.Retained), "summary_tokens": int64(u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens + u.OutputTokens)})
		}
	} else if a.advance("done") {
		a.count(map[string]int64{"confirmed": 1, "before_bytes": int64(a.ticket.Original), "summary_bytes": a.ticket.Summary, "retry_bytes": a.sent})
	}
}
