package app

import (
	"context"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/auth"
	"github.com/szymonrychu/any-agents/internal/server"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/webui"
)

func (a *App) serve() error {
	web, err := webui.Embedded()
	if err != nil {
		return err
	}
	o := server.Options{Registry: a.Registry, Events: a.Events, Web: web, Ready: func(ctx context.Context) error { return store.Ready(ctx, a.Pool) }}
	if a.Config.OIDC() {
		ctx, cancel := context.WithCancel(context.Background())
		a.OnClose(cancel)
		set := a.Config.SignIn()
		s, err := signin.New(ctx, signin.Options{Settings: set, Logger: a.Log, Store: store.NewLogins(a.Pool),
			SessionKey: a.Config.Auth.SessionKey.Plain(), Agents: a.Kagent.AgentResolver(set.Audience())})
		if err != nil {
			return err
		}
		o.Auth, o.Identity, o.Mount, a.wrap = s, s, s.Mount, s.Middleware
	} else {
		o.Auth, o.Identity, a.wrap = auth.Loopback{}, auth.Loopback{}, func(h http.Handler) http.Handler { return h }
	}
	a.Server = server.New(o)
	return nil
}
