package app

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/auth"
	"github.com/szymonrychu/any-agents/internal/server"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/webui"
)

func (a *App) firstStart(ctx context.Context) error {
	return store.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
		if err := store.Lock(ctx, tx, "first_start"); err != nil {
			return err
		}
		var before bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM first_start)").Scan(&before); err != nil || before {
			return err
		}
		if a.Config.StartPaused {
			if err := a.Queue.Pause(ctx, store.System, "", "paused at the first start"); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, "INSERT INTO first_start DEFAULT VALUES")
		return err
	})
}

func (a *App) serve() error {
	web, err := webui.Embedded()
	if err != nil {
		return err
	}
	o := server.Options{Registry: a.Registry, Events: a.Events, Web: web, Ready: func(ctx context.Context) error {
		if a.Controllers != nil {
			if err := a.Controllers.Ready(); err != nil {
				return err
			}
		}
		return store.Ready(ctx, a.Pool)
	}}
	if a.Config.OIDC() {
		ctx, cancel := context.WithCancel(context.Background())
		a.OnClose(cancel)
		set := a.Config.SignIn()
		s, err := signin.New(ctx, signin.Options{Settings: set, Logger: a.Log, Store: store.NewLogins(a.Pool),
			SessionKey: a.Config.Auth.SessionKey.Plain(), Agents: a.Kagent.AgentResolver(set.Audience())})
		if err != nil {
			return err
		}
		o.Auth, o.Identity, o.Mount, a.wrap, a.public = s, s, s.Mount, s.Middleware, signin.Public
	} else {
		o.Auth, o.Identity = auth.Loopback{}, auth.Loopback{}
		a.wrap = func(h http.Handler) http.Handler { return h }
		a.public = a.wrap
	}
	if a.Upstream != nil {
		o.Upstreams = a.Upstream.Mount
	}
	a.Server = server.New(o)
	return nil
}
