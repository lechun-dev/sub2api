package handler

import (
	"net/http/httptest"
	"testing"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCanAccessOpenRouterVideoGeneration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	generation := &service.OpenRouterVideoGeneration{UserID: 13}
	cases := []struct {
		name   string
		userID int64
		role   string
		want   bool
	}{
		{name: "owner", userID: 13, role: "user", want: true},
		{name: "other user denied", userID: 14, role: "user", want: false},
		{name: "admin allowed", userID: 14, role: "admin", want: true},
		{name: "anonymous denied", userID: 0, role: "", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			if tc.userID > 0 {
				c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: tc.userID})
			}
			if tc.role != "" {
				c.Set(string(middleware2.ContextKeyUserRole), tc.role)
			}
			require.Equal(t, tc.want, canAccessOpenRouterVideoGeneration(c, generation))
		})
	}
	require.False(t, canAccessOpenRouterVideoGeneration(nil, nil))
}
