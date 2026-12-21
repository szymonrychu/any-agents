package controllers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"

	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/kube/kubetest"
	"github.com/szymonrychu/any-agents/internal/rooms"
)

type chanState struct {
	own         bool
	membersOnly bool
	topic       string
	archived    bool
	members     []string
}

type fakeMessages struct {
	mu       sync.Mutex
	channels map[string]*chanState
	calls    []string
}

func newFakeMessages(t *testing.T) (*fakeMessages, *httptest.Server) {
	f := &fakeMessages{channels: map[string]*chanState{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if len(parts) == 3 {
			var in struct {
				Name        string `json:"name"`
				Topic       string `json:"topic"`
				MembersOnly *bool  `json:"members_only"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if c, ok := f.channels[in.Name]; ok {
				if !c.own {
					w.WriteHeader(http.StatusConflict)
					return
				}
				w.WriteHeader(http.StatusOK)
				return
			}
			if in.MembersOnly == nil {
				t.Error("create without members_only")
				in.MembersOnly = new(bool)
			}
			f.channels[in.Name] = &chanState{own: true, membersOnly: *in.MembersOnly, topic: in.Topic}
			w.WriteHeader(http.StatusCreated)
			return
		}
		c := f.channels[parts[3]]
		switch {
		case c == nil:
			w.WriteHeader(http.StatusNotFound)
		case r.Method == http.MethodPatch:
			var in struct{ Topic string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			c.topic = in.Topic
		case parts[len(parts)-1] == "archive":
			if c.archived {
				w.WriteHeader(http.StatusConflict)
				return
			}
			c.archived = true
		case parts[len(parts)-1] == "unarchive":
			if !c.archived {
				w.WriteHeader(http.StatusConflict)
				return
			}
			c.archived = false
		case parts[4] == "members" && r.Method == http.MethodPost:
			var in struct{ Session, Trigger string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Trigger != "all" {
				t.Errorf("trigger %q", in.Trigger)
			}
			if !slices.Contains(c.members, in.Session) {
				c.members = append(c.members, in.Session)
			}
		case parts[4] == "members" && r.Method == http.MethodDelete:
			c.members = slices.DeleteFunc(c.members, func(m string) bool { return "session:"+m == parts[5] })
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeMessages) channel(name string) (chanState, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.channels[name]
	if !ok {
		return chanState{}, false
	}
	return chanState{own: c.own, membersOnly: c.membersOnly, topic: c.topic, archived: c.archived, members: slices.Clone(c.members)}, true
}

func (f *fakeMessages) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeMessages) called(call string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.calls, call)
}

type channelRig struct {
	*rig
	f        *fakeMessages
	mu       sync.Mutex
	sessions []string
	leads    atomic.Bool
}

func startChannels(t *testing.T) *channelRig {
	t.Helper()
	cr := &channelRig{sessions: []string{"s2", "s1"}}
	cr.leads.Store(true)
	f, srv := newFakeMessages(t)
	cr.f = f
	static := &rooms.Static{Client: rooms.Client{URL: srv.URL, HTTP: srv.Client()}, AgentNamespace: "kagent",
		Sessions: func(_ context.Context, agent, project string) ([]string, error) {
			cr.mu.Lock()
			defer cr.mu.Unlock()
			if agent != "kagent/owner-chat" || project != "default" {
				return nil, nil
			}
			return slices.Clone(cr.sessions), nil
		}}
	dyn := dynamic.NewForConfigOrDie(kubetest.Config(t))
	ns := kubetest.Namespace(t)
	c, err := controllers.New(controllers.Options{Kinds: []string{"messagechannels"}, Channels: static, Dyn: dyn, Namespace: ns, AgentNamespace: "kagent",
		Resync: time.Second, Leads: cr.leads.Load})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	cr.rig = &rig{dyn: dyn, ns: ns, c: c}
	return cr
}

func (cr *channelRig) setSessions(s ...string) {
	cr.mu.Lock()
	defer cr.mu.Unlock()
	cr.sessions = s
}

func channelObject(name string) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": group + "/v1alpha1", "kind": "MessageChannel", "metadata": map[string]any{"name": name},
		"spec": map[string]any{"project": "default", "membersOnly": false, "topic": "reports",
			"members":    []any{map[string]any{"agent": "owner-chat", "trigger": "all", "sessions": "latest"}},
			"runReports": map[string]any{"projects": []any{"default", "global"}}},
	}}
}

func (cr *channelRig) eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("never: %s", what)
}

func (cr *channelRig) gone(t *testing.T, name string) {
	t.Helper()
	cr.eventually(t, name+" is deleted", func() bool {
		_, err := cr.dyn.Resource(gvr("messagechannels")).Namespace(cr.ns).Get(t.Context(), name, metav1.GetOptions{})
		return apierrors.IsNotFound(err)
	})
}

func (cr *channelRig) del(t *testing.T, name string) {
	t.Helper()
	if err := cr.dyn.Resource(gvr("messagechannels")).Namespace(cr.ns).Delete(t.Context(), name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestMessageChannel(t *testing.T) {
	t.Run("a new object is created, topped, invited and ready", func(t *testing.T) {
		cr := startChannels(t)
		cr.create(t, "messagechannels", channelObject("agent-reports"))
		cr.ready(t, "messagechannels", "agent-reports", isReady)
		got, _ := cr.dyn.Resource(gvr("messagechannels")).Namespace(cr.ns).Get(t.Context(), "agent-reports", metav1.GetOptions{})
		if !slices.Contains(got.GetFinalizers(), "console.szymonrychu.github.io/archive-channel") {
			t.Fatalf("finalizers %v", got.GetFinalizers())
		}
		if created, _, _ := unstructured.NestedBool(got.Object, "status", "created"); !created {
			t.Fatal("status.created is false")
		}
		c, ok := cr.f.channel("agent-reports")
		if !ok || c.membersOnly || c.topic != "reports" || !slices.Equal(c.members, []string{"s2"}) {
			t.Fatalf("channel %+v", c)
		}

		cr.eventually(t, "the sink of global is the channel", func() bool {
			tenant, channel, members, open, ok := cr.c.ReportSink("global")
			return ok && tenant == "default" && channel == "agent-reports" && open && slices.Equal(members, []string{"kagent/owner-chat"})
		})
		if _, _, _, _, ok := cr.c.ReportSink("mtg"); ok {
			t.Fatal("a project the channel does not list has a sink")
		}

		cr.setSessions("s3", "s2", "s1")
		cr.eventually(t, "s3 replaces s2", func() bool {
			c, _ := cr.f.channel("agent-reports")
			return slices.Equal(c.members, []string{"s3"})
		})
	})

	t.Run("a name someone else holds is not ready and deletes without a call", func(t *testing.T) {
		cr := startChannels(t)
		cr.f.channels["agent-reports"] = &chanState{own: false}
		cr.create(t, "messagechannels", channelObject("agent-reports"))
		cr.ready(t, "messagechannels", "agent-reports", notReady("NameHeld"))
		before := cr.f.callCount()
		cr.del(t, "agent-reports")
		cr.gone(t, "agent-reports")
		if cr.f.called("POST /api/v1/channels/agent-reports/archive") || cr.f.callCount() > before+2 {
			t.Fatalf("calls %v", cr.f.calls)
		}
	})

	t.Run("deleting a created object archives its channel, and an archived one counts as done", func(t *testing.T) {
		cr := startChannels(t)
		cr.create(t, "messagechannels", channelObject("agent-reports"))
		cr.ready(t, "messagechannels", "agent-reports", isReady)
		cr.del(t, "agent-reports")
		cr.gone(t, "agent-reports")
		if c, _ := cr.f.channel("agent-reports"); !c.archived {
			t.Fatal("the channel is not archived")
		}

		cr.create(t, "messagechannels", channelObject("agent-reports"))
		cr.ready(t, "messagechannels", "agent-reports", isReady)
		if c, _ := cr.f.channel("agent-reports"); c.archived {
			t.Fatal("recreating reopens the channel")
		}
		cr.f.mu.Lock()
		cr.f.channels["agent-reports"].archived = true
		cr.f.mu.Unlock()
		cr.del(t, "agent-reports")
		cr.gone(t, "agent-reports")
	})

	t.Run("a replica that does not lead makes no call", func(t *testing.T) {
		cr := startChannels(t)
		cr.leads.Store(false)
		cr.create(t, "messagechannels", channelObject("agent-reports"))
		time.Sleep(3 * time.Second)
		if n := cr.f.callCount(); n != 0 {
			t.Fatalf("%d calls: %v", n, cr.f.calls)
		}
		got, _ := cr.dyn.Resource(gvr("messagechannels")).Namespace(cr.ns).Get(t.Context(), "agent-reports", metav1.GetOptions{})
		if len(got.GetFinalizers()) != 0 {
			t.Fatalf("finalizers %v", got.GetFinalizers())
		}
	})
}
