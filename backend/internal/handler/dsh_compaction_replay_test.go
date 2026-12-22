package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dsh"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// 2026-12-22 coder(lq): 使用不可用的虚拟工具，验证客户端的真实配对与恢复，不执行外部命令。
func dshReplayText(w http.ResponseWriter, text, excerpt string) {
	w.Header().Set("Content-Type", "text/event-stream")
	stream := dsh.Stream{Excerpt: excerpt}
	event := func(kind string, fields gin.H) {
		fields["type"] = kind
		b, _ := json.Marshal(fields)
		for _, line := range []string{"event: " + kind, "data: " + string(b), ""} {
			_, _ = io.WriteString(w, stream.Line(line))
		}
	}
	event("message_start", gin.H{"message": gin.H{"id": "msg_test", "role": "assistant", "type": "message", "model": "deepseek-flash", "content": []any{}, "usage": gin.H{"input_tokens": 30, "output_tokens": 0}}})
	if text == "offline-tool" {
		event("content_block_start", gin.H{"index": 0, "content_block": gin.H{"type": "tool_use", "id": "offline-tool-1", "name": "offline_probe_unknown", "input": gin.H{}}})
		event("content_block_delta", gin.H{"index": 0, "delta": gin.H{"type": "input_json_delta", "partial_json": "{}"}})
		event("content_block_stop", gin.H{"index": 0})
		event("message_delta", gin.H{"delta": gin.H{"stop_reason": "tool_use"}, "usage": gin.H{"output_tokens": 5}})
		event("message_stop", gin.H{})
		return
	}
	idx := 0
	if strings.HasPrefix(text, "REPLY-保留-") {
		event("content_block_start", gin.H{"index": 0, "content_block": gin.H{"type": "thinking", "thinking": ""}})
		event("content_block_delta", gin.H{"index": 0, "delta": gin.H{"type": "thinking_delta", "thinking": "private-thinking-marker"}})
		event("content_block_stop", gin.H{"index": 0})
		idx = 1
	}
	event("content_block_start", gin.H{"index": idx, "content_block": gin.H{"type": "text", "text": ""}})
	delta := func(s string) {
		event("content_block_delta", gin.H{"index": idx, "delta": gin.H{"type": "text_delta", "text": s}})
	}
	delta(text)

	event("content_block_stop", gin.H{"index": idx})
	event("message_delta", gin.H{"delta": gin.H{"stop_reason": "end_turn"}, "usage": gin.H{"output_tokens": 5}})
	event("message_stop", gin.H{})
}

// 2026-12-22 coder(lq): DSH_POC_CLI 指向本地 lib/bin.js，DSH_POC_VERSION 指定期望版本；用兼容的 Node 运行时
// 和独立 HOME 启动真实 headless。默认不启动外部进程，不读取员工会话或调用模型。
func TestDSHTailReplay(t *testing.T) {
	cli := os.Getenv("DSH_POC_CLI")
	if cli == "" {
		t.Skip("set DSH_POC_CLI to run the optional DSH headless replay")
	}
	require.True(t, filepath.IsAbs(cli))
	version := os.Getenv("DSH_POC_VERSION")
	if version == "" {
		version = "0.3.0-rc.4"
	}
	_, supported := dsh.ClientVersion("deepseek-harness/" + version + " dsh-profile/headless")
	require.True(t, supported)
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	for _, mode := range []string{"unlimited", "overflow", "with_plain", "with_tail", "with_tools"} {
		t.Run(mode, func(t *testing.T) {
			enhance := strings.HasPrefix(mode, "with_")
			threshold := 1
			wantStages := []string{"normal", "normal", "rejected", "summary", "retry", "resumed"}
			if mode == "with_tools" {
				wantStages = []string{"normal", "tool", "normal", "rejected", "summary", "retry", "resumed"}
			}
			if mode == "unlimited" {
				threshold = 0
				wantStages = []string{"normal", "normal", "normal", "normal"}
			}
			home := t.TempDir()
			const marker = "RECENT-原文-7129"
			const reply = "REPLY-保留-9451"
			const checkpoint = "CHECKPOINT-测试摘要"
			var mu sync.Mutex
			var session string
			var plan *dsh.Plan
			var quoteDigest, lastDigest [32]byte
			var stages []string
			var outgoing, afterThreshold int
			recentQuestion := marker + strings.Repeat("abc ", 22500)
			recentAnswer := reply + strings.Repeat("new ", 11000)
			if mode == "with_plain" {
				recentAnswer = "plain-" + recentAnswer
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
				sid := r.Header.Get("x-deepseek-harness-session-id")
				if err != nil || sid == "" || (session != "" && session != sid) || r.URL.Path != "/anthropic/v1/messages" ||
					!strings.HasPrefix(r.UserAgent(), "deepseek-harness/"+version+" ") {
					t.Errorf("unexpected profile: path=%s agent=%s missingSession=%v", r.URL.Path, r.UserAgent(), sid == "")
					http.Error(w, "unexpected DSH request", 400)
					return
				}
				session = sid
				compact := r.Header.Get(dshRequestCompactionHeader)
				messages := gjson.GetBytes(body, "messages").Raw
				stage := "normal"
				answer := "OK"
				if compact == "1" {
					stage = "summary"
					upstream, q := plan.Split(body)
					if enhance != (q != "") || bytes.Contains(upstream, []byte(marker)) == enhance ||
						!bytes.Contains(upstream, []byte("OLD-HISTORY")) || (!bytes.Contains(upstream, []byte("CONTEXT CHECKPOINT COMPACTION")) && !bytes.Contains(upstream, []byte("acting as a compaction engine"))) {
						t.Error("wrong summary input or missing tail")
					}
					if enhance {
						if strings.Contains(q, "private-thinking-marker") || (mode == "with_tools" && !strings.Contains(q, "offline-tool-1")) {
							t.Error("unsafe excerpt or missing tool data")
						}
						quoteDigest = sha256.Sum256([]byte(q))
						lastDigest = plan.Last
					}
					plan = nil
					outgoing += len(upstream)
					afterThreshold += len(upstream)
					stages = append(stages, stage)
					t.Logf("summary received=%d simulated upstream=%d excerpt=%d", len(body), len(upstream), len(q))
					dshReplayText(w, checkpoint, q)
					return
				}
				if dshRequestCompactionRequired(r.UserAgent(), service.PlatformDeepseek, compact, len(body), threshold) {
					if enhance {
						plan = dsh.Prepare(body, 16, 256)
						if plan == nil {
							t.Errorf("no eligible complete text turn: %s", gjson.GetBytes(body, "messages.#.content.#.type").Raw)
							http.Error(w, "ineligible", 400)
							return
						}
					}
					stages = append(stages, "rejected")
					t.Logf("rejected=%d", len(body))
					c, _ := gin.CreateTestContext(w)
					writeDSHRequestCompactionError(c, true)
					return
				}
				if strings.Contains(messages, checkpoint) {
					stage = "retry"
					if strings.Contains(messages, "NEXT-SESSION") {
						stage = "resumed"
					}
					if enhance && dsh.MatchesRetry(body, lastDigest, quoteDigest, true) != (stage == "retry") {
						t.Errorf("retry classification: %s", stage)
					}
					want := 0
					if enhance {
						want = 1
					}
					if strings.Count(messages, recentQuestion) != want || strings.Count(messages, recentAnswer) != want ||
						strings.Contains(messages, "OLD-HISTORY") || strings.Count(messages, "CONTINUE-NOW") != 1 ||
						strings.Count(messages, "<compacted-summary>") != 1 {
						t.Errorf("%s: lost, duplicated or stale checkpoint content", stage)
					}
					t.Logf("%s body=%d", stage, len(body))
				} else if mode == "with_tools" && len(stages) == 1 {
					answer = "offline-tool"
					stage = "tool"
				} else if (len(stages) == 1 || mode == "with_tools" && len(stages) == 2) && strings.Contains(messages, marker) {
					answer = recentAnswer
				}
				if stage == "retry" || stage == "resumed" || mode == "unlimited" && len(stages) >= 2 {
					afterThreshold += len(body)
				}
				stages = append(stages, stage)
				outgoing += len(body)
				dshReplayText(w, answer, "")
			}))
			defer server.Close()
			patch := filepath.Join(home, "offline.yml")
			require.NoError(t, os.WriteFile(patch, []byte("- id: llm-deepseek\n  config:\n    baseURL: "+server.URL+"/anthropic\n- id: session-log-deepseek\n  disabled: true\n"), 0600))
			for i, prompt := range []string{"OLD-HISTORY " + strings.Repeat("old ", 226750), recentQuestion, "CONTINUE-NOW", "NEXT-SESSION"} {
				args := []string{cli, "--profile", "headless", "--patch", patch}
				mu.Lock()
				if session != "" {
					args = append(args, "--session-id", session)
				}
				mu.Unlock()
				cmd := exec.CommandContext(ctx, node, append(args, "-")...)
				cmd.Dir = home
				cmd.Env = []string{"HOME=" + home, "DSH_HOME=" + filepath.Join(home, ".dsh"), "PATH=" + filepath.Dir(node) + ":/usr/bin:/bin", "DEEPSEEK_API_KEY=offline-stub", "NODE_USE_ENV_PROXY=1", "HTTP_PROXY=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1", "NO_PROXY=127.0.0.1"}
				cmd.Stdin = strings.NewReader(prompt)
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				out, err := cmd.Output()
				require.NoError(t, err, "headless turn %d: %.500s", i, stderr.String())
				if i >= 2 {
					require.Equal(t, "OK", strings.TrimSpace(string(out)))
				}
			}
			mu.Lock()
			defer mu.Unlock()
			require.Equal(t, wantStages, stages)
			t.Logf("simulated upstream body bytes: all=%d turns 3+4=%d", outgoing, afterThreshold)
		})
	}
}
