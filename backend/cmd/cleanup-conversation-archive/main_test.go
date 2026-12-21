package main

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func TestBuildConversationArchiveCandidate(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantChanged bool
		want        []service.ConversationArchiveMessage
	}{
		{
			name:        "multiple history messages keep current user",
			raw:         `[{"role":"system","content":"sys"},{"role":"user","content":"first"},{"role":"assistant","content":"answer"},{"role":"user","content":"second"}]`,
			wantChanged: true,
			want:        []service.ConversationArchiveMessage{{Role: "user", Content: "second"}},
		},
		{
			name:        "strip agent context",
			raw:         `[{"role":"user","content":"real question\n<system-reminder>internal</system-reminder>\n<environment_context><cwd>/tmp</cwd></environment_context>"}]`,
			wantChanged: true,
			want:        []service.ConversationArchiveMessage{{Role: "user", Content: "real question"}},
		},
		{
			name:        "clean automation prompt is kept",
			raw:         `[{"role":"user","content":"你是乐纯质检主管，请按标准复核这批会话"}]`,
			wantChanged: false,
			want:        []service.ConversationArchiveMessage{{Role: "user", Content: "你是乐纯质检主管，请按标准复核这批会话"}},
		},
		{
			name:        "context only user message becomes empty",
			raw:         `[{"role":"user","content":"<system-reminder>time reminder</system-reminder>"}]`,
			wantChanged: true,
			want:        []service.ConversationArchiveMessage{},
		},
		{
			name:        "automation prompt keeps its words after context stripped",
			raw:         `[{"role":"user","content":"<system-reminder>runtime context</system-reminder>修复这个 issue 并跑测试"}]`,
			wantChanged: true,
			want:        []service.ConversationArchiveMessage{{Role: "user", Content: "修复这个 issue 并跑测试"}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candidate, err := buildConversationArchiveCandidate(1, []byte(tt.raw))
			if err != nil {
				t.Fatalf("build candidate: %v", err)
			}
			if candidate.changed != tt.wantChanged {
				t.Fatalf("changed = %v, want %v", candidate.changed, tt.wantChanged)
			}
			payload := candidate.normalizedJSON
			if !candidate.changed {
				payload = []byte(tt.raw)
			}
			var got []service.ConversationArchiveMessage
			if err := json.Unmarshal(payload, &got); err != nil {
				t.Fatalf("decode candidate payload: %v", err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("messages = %#v, want %#v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("messages = %#v, want %#v", got, tt.want)
				}
			}
		})
	}
}

func TestConversationArchiveMessagesEqual(t *testing.T) {
	a := []service.ConversationArchiveMessage{{Role: "user", Content: "x"}}
	b := []service.ConversationArchiveMessage{{Role: "user", Content: "x"}}
	if !conversationArchiveMessagesEqual(a, b) {
		t.Fatal("identical messages should compare equal")
	}
	b[0].Content = "y"
	if conversationArchiveMessagesEqual(a, b) {
		t.Fatal("different messages should not compare equal")
	}
}
