package controllers_test

import (
	"context"
	"testing"
	"time"

	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
)

func TestTheGateGetsTheRepositoriesAndOnlyTheSecretsTheyName(t *testing.T) {
	r := startWith(t, controllers.GateKinds(), func(d dynamic.Interface) dynamic.Interface { return d })
	for _, name := range []string{"github-read", "github-write", "other"} {
		r.secret(t, name, map[string]any{"token": "token-of-" + name})
	}
	r.create(t, "repositories", example(t, "repository-app-a.yaml"))
	r.ready(t, "repositories", "app-a", isReady)
	list, err := r.c.Repositories(t.Context())
	if err != nil || len(list) != 1 || list[0].Namespace != r.ns || list[0].Spec.WriteCredentialRef == nil {
		t.Fatalf("repositories = %+v, err %v", list, err)
	}
	if got, err := r.c.Secret(t.Context(), r.ns, *list[0].Spec.WriteCredentialRef); err != nil || got != "token-of-github-write" {
		t.Fatalf("secret = %q, err %v", got, err)
	}
	for name, c := range map[string]struct{ ns, secret string }{"a secret nobody names": {r.ns, "other"}, "another namespace": {"default", "github-read"}} {
		if got, err := r.c.Secret(t.Context(), c.ns, v1alpha1.SecretKeyReference{Name: c.secret, Key: "token"}); err == nil || got != "" {
			t.Errorf("%s was read: %q", name, got)
		}
	}
	idle, err := controllers.New(controllers.Options{Kinds: controllers.GateKinds(), Dyn: dynamic.NewForConfigOrDie(kubetest.Config(t)), Namespace: r.ns, AgentNamespace: "kagent"})
	if err != nil {
		t.Fatal(err)
	}
	soon, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := idle.Repositories(soon); err == nil {
		t.Error("a cache that never synced says that there are no repositories")
	}
}
