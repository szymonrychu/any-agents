package app

import (
	"errors"
	"fmt"
	"net"

	"github.com/szymonrychu/any-agents/internal/deliver"
	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/httpapi"
	"github.com/szymonrychu/any-agents/internal/projectsfeed"
)

// composeDeliver builds the operation through which the messages service sends into sessions; it is off without
// ServiceAccounts and WakeServiceAccounts. Its listener is its own: the public one and the one of the agents never serve it.
func (a *App) composeDeliver(o Options) error {
	d := a.Config.Deliver
	if len(d.ServiceAccounts) == 0 && len(d.WakeServiceAccounts) == 0 {
		return nil
	}
	rc, err := clusterConfig(a.Config.Kubeconfig, o)
	if err != nil {
		return err
	}
	if rc == nil {
		return errors.New("deliver.service_accounts and deliver.wake_service_accounts need access to Kubernetes to review the tokens")
	}
	rv, err := forgecalls.NewKubeReviewer(rc, deliver.Audience)
	if err != nil {
		return fmt.Errorf("kubernetes: %w", err)
	}
	ln, err := net.Listen("tcp", d.Listen)
	if err != nil {
		return fmt.Errorf("deliver listener: %w", err)
	}
	a.OnClose(func() { _ = ln.Close() })
	a.deliver, a.deliverServer = ln, httpapi.NewServer(deliver.Handler(deliver.Options{Sessions: a.Sessions, Scopes: a.Sessions, Reviewer: rv, ServiceAccounts: d.ServiceAccounts, Waker: a.Sessions, WakeServiceAccounts: d.WakeServiceAccounts}))
	return nil
}

func (a *App) composeProjectsFeed(o Options) error {
	f := a.Config.ProjectsFeed
	if len(f.ServiceAccounts) == 0 {
		return nil
	}
	rc, err := clusterConfig(a.Config.Kubeconfig, o)
	if err != nil {
		return err
	}
	if rc == nil {
		return errors.New("projects_feed.service_accounts needs access to Kubernetes to review the tokens")
	}
	rv, err := forgecalls.NewKubeReviewer(rc, projectsfeed.Audience)
	if err != nil {
		return fmt.Errorf("kubernetes: %w", err)
	}
	ln, err := net.Listen("tcp", f.Listen)
	if err != nil {
		return fmt.Errorf("projects feed listener: %w", err)
	}
	a.OnClose(func() { _ = ln.Close() })
	a.feed, a.feedServer = ln, httpapi.NewServer(projectsfeed.Handler(projectsfeed.Options{Projects: a.Projects, Reviewer: rv, ServiceAccounts: f.ServiceAccounts}))
	return nil
}
