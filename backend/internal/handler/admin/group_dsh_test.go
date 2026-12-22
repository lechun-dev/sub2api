package admin

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type dshGroupStore struct {
	service.SettingRepository
	raw string
}

func (s *dshGroupStore) GetByID(_ context.Context, id int64) (*service.Group, error) {
	if id == 1 {
		return &service.Group{ID: id, Platform: service.PlatformDeepseek}, nil
	}
	return &service.Group{ID: id, Platform: service.PlatformOpenAI}, nil
}

func (s *dshGroupStore) GetValue(context.Context, string) (string, error) {
	if s.raw == "" {
		return "", service.ErrSettingNotFound
	}
	return s.raw, nil
}

func (s *dshGroupStore) Set(_ context.Context, _, raw string) error { s.raw = raw; return nil }

func TestDSHGroupAdmin(t *testing.T) {
	store := new(dshGroupStore)
	svc := service.NewSettingService(store, nil)
	svc.SetDefaultSubscriptionGroupReader(store)
	h := &SettingHandler{settingService: svc}
	r := gin.New()
	r.GET("/:id", h.GetGroupDSH)
	r.PUT("/:id", h.SaveGroupDSH)
	call := func(method, path, body string, status int) gjson.Result {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		require.Equal(t, status, w.Code)
		return gjson.Get(w.Body.String(), "data.config")
	}
	require.Equal(t, "off", call("GET", "/1", "", 200).Get("mode").Str)
	d := service.DefaultDSHConfig()
	d.Mode = "enhanced"
	b, _ := json.Marshal(d)
	call("PUT", "/1", string(b), 400)
	d.UserIDs = []int64{9}
	b, _ = json.Marshal(d)
	call("PUT", "/2", string(b), 400)
	require.Empty(t, store.raw)
	call("PUT", "/1", string(b), 200)
	require.JSONEq(t, string(b), call("GET", "/1", "", 200).Raw)
	call("PUT", "/1", "{}", 400)
	require.JSONEq(t, string(b), store.raw)
}
