package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAdminOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name       string
		role       string
		setRole    bool
		wantStatus int
		wantNext   bool
	}{
		{name: "admin passes", role: service.RoleAdmin, setRole: true, wantStatus: http.StatusNoContent, wantNext: true},
		{name: "user is forbidden", role: service.RoleUser, setRole: true, wantStatus: http.StatusForbidden},
		{name: "missing role is unauthorized", wantStatus: http.StatusUnauthorized},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			nextCalled := false
			router := gin.New()
			router.GET("/keys", func(c *gin.Context) {
				if tt.setRole {
					c.Set(string(ContextKeyUserRole), tt.role)
				}
			}, AdminOnly(), func(c *gin.Context) {
				nextCalled = true
				c.Status(http.StatusNoContent)
			})

			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/keys", nil)
			router.ServeHTTP(recorder, request)

			require.Equal(t, tt.wantStatus, recorder.Code)
			require.Equal(t, tt.wantNext, nextCalled)
		})
	}
}
