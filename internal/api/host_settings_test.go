package api

import (
	"context"
	"log/slog"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"

	"github.com/Easy5GCore/EasyDNS/internal/agentapi"
	"github.com/Easy5GCore/EasyDNS/internal/audit"
	"github.com/Easy5GCore/EasyDNS/internal/auth"
)

type fakeHostAgent struct{ tz string }

func (f *fakeHostAgent) TimeState(context.Context) (*agentapi.TimeState, error) {
	return &agentapi.TimeState{Timezone: f.tz}, nil
}
func (f *fakeHostAgent) HostSettings(_ context.Context, r agentapi.HostSettingsRequest) (*agentapi.TimeState, error) {
	if r.Timezone != "" {
		f.tz = r.Timezone
	}
	return &agentapi.TimeState{Timezone: f.tz}, nil
}

func hostSettingsAPI(t *testing.T, f *fakeHostAgent, au *[]audit.Entry) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t)
	p := &auth.Principal{UserID: 1, Username: "pat", Permissions: map[auth.Permission]bool{auth.PermSystemWrite: true}}
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) { next(huma.WithValue(ctx, principalKey, p)) })
	s := &Server{api: api, d: Deps{Log: slog.New(slog.DiscardHandler)}, onAudit: func(e audit.Entry) { *au = append(*au, e) }}
	s.registerHostSettingsWith(f)
	return api
}
