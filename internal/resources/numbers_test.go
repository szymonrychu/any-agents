package resources_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/resources"
	"github.com/szymonrychu/any-agents/internal/server"
)

// service is the contract with the resource operations of this package and nothing else.
type service struct {
	contract.Unimplemented
	svc *resources.Service
}

func (s service) ResourceGet(ctx context.Context, in contract.ResourceIn) (contract.Resource, error) {
	return s.svc.ResourceGet(ctx, in)
}

func (s service) ResourceApply(ctx context.Context, in contract.ResourceApplyIn) (contract.Resource, error) {
	return s.svc.ResourceApply(ctx, in)
}

var roomGVR = schema.GroupVersionResource{Group: "matrix.szymonrychu.github.io", Version: "v1alpha1", Resource: "matrixrooms"}

type authAdmin struct{}

func (authAdmin) Authenticate(*http.Request) (ops.Actor, error) { return admin, nil }

// transport sends one operation as the raw JSON of its input and returns the raw JSON of its answer.
type transport func(t *testing.T, op string, input string) string

func (r *rig) transports(t *testing.T) map[string]transport {
	t.Helper()
	reg := ops.NewRegistry(ops.Options{Auditor: ops.Discard{}})
	if err := contract.Register(reg, service{svc: r.svc}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(server.New(server.Options{Registry: reg, Auth: authAdmin{}}).Handler())
	t.Cleanup(srv.Close)

	httpCall := func(t *testing.T, op, input string) string {
		var in map[string]json.RawMessage
		if err := json.Unmarshal([]byte(input), &in); err != nil {
			t.Fatal(err)
		}
		str := func(k string) string {
			var s string
			_ = json.Unmarshal(in[k], &s)
			return s
		}
		path := srv.URL + "/api/v1/resources/" + str("kind") + "/" + str("namespace") + "/" + str("name")
		method := http.MethodGet
		var body io.Reader
		if op == "resource_apply" {
			method = http.MethodPut
			delete(in, "kind")
			delete(in, "namespace")
			delete(in, "name")
			b, _ := json.Marshal(in)
			body = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, path, body)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", op, resp.StatusCode, b)
		}
		return string(b)
	}
	mcpCall := func(t *testing.T, op, input string) string {
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).
			Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = cs.Close() }()
		res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: op, Arguments: json.RawMessage(input)})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", op, err, res)
		}
		return res.Content[0].(*mcp.TextContent).Text
	}
	return map[string]transport{"http": httpCall, "mcp": mcpCall}
}

// A number the browser or a client sends must come back digit for digit: an integer above 2^53
// is not a float, and a float keeps its fraction, in the object and in the YAML, on both
// transports, through read, edit and write.
func TestIntegersAboveTwoToThe53AndFloatsSurviveReadEditAndWriteOnBothTransports(t *testing.T) {
	const big = "9007199254740993"
	for _, name := range []string{"http", "mcp"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			call := r.transports(t)[name]
			spec := `{"roomID":"!abc:example.org","futureThing":{"big":` + big + `,"neg":-` + big + `,"ratio":1.5,"nested":[` + big + `,2.25]}}`
			obj := `{"apiVersion":"matrix.szymonrychu.github.io/v1alpha1","kind":"MatrixRoom","metadata":{"name":"room-1"},"spec":` + spec + `}`
			head := `{"kind":"matrixrooms","namespace":"` + r.ns + `","name":"room-1"`

			created := call(t, "resource_apply", head+`,"object":`+obj+`}`)
			for _, want := range []string{`"big":` + big, `"neg":-` + big, `"ratio":1.5`, `[` + big + `,2.25]`} {
				if !strings.Contains(created, want) {
					t.Fatalf("after create, want %s in %s", want, created)
				}
			}
			stored, err := r.dyn.Resource(roomGVR).Namespace(r.ns).Get(t.Context(), "room-1", metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if v, _, _ := unstructured.NestedInt64(stored.Object, "spec", "futureThing", "big"); v != 9007199254740993 {
				t.Fatalf("the cluster stored %d", v)
			}

			got := call(t, "resource_get", head+`}`)
			var read contract.Resource
			if err := json.Unmarshal([]byte(got), &read); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, `"big":`+big) || !strings.Contains(read.YAML, "big: "+big) {
				t.Fatalf("after read: %s", got)
			}

			// Edit the YAML text and write it back with the version that was read.
			edited := strings.Replace(read.YAML, "ratio: 1.5", "ratio: 2.5", 1)
			yamlIn, _ := json.Marshal(map[string]any{"yaml": edited, "resource_version": read.Version})
			again := call(t, "resource_apply", head+","+string(yamlIn)[1:])
			if !strings.Contains(again, `"big":`+big) || !strings.Contains(again, `"ratio":2.5`) || !strings.Contains(again, `[`+big+`,2.25]`) {
				t.Fatalf("after a YAML write: %s", again)
			}

			// Edit the object and write it back, the way the console does.
			// A client that keeps the digits reads with UseNumber; a plain Unmarshal would round it itself.
			var second contract.Resource
			dec := json.NewDecoder(strings.NewReader(again))
			dec.UseNumber()
			if err := dec.Decode(&second); err != nil {
				t.Fatal(err)
			}
			second.Object["spec"].(map[string]any)["roomID"] = "!other:example.org"
			objIn, _ := json.Marshal(second.Object)
			third := call(t, "resource_apply", head+`,"object":`+string(objIn)+`,"resource_version":"`+second.Version+`"}`)
			if !strings.Contains(third, `"big":`+big) || !strings.Contains(third, `"neg":-`+big) || !strings.Contains(third, `!other:example.org`) {
				t.Fatalf("after an object write: %s", third)
			}
		})
	}
}

// Null and an empty list are kept as far as the API server keeps them: what the console returns
// is what the cluster holds.
func TestNullAndEmptyListsAreWhatTheClusterHolds(t *testing.T) {
	for _, name := range []string{"http", "mcp"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			call := r.transports(t)[name]
			obj := `{"apiVersion":"matrix.szymonrychu.github.io/v1alpha1","kind":"MatrixRoom","metadata":{"name":"room-1"},"spec":{"roomID":"!abc:example.org","futureThing":{"none":null,"empty":[],"emptyMap":{}}}}`
			head := `{"kind":"matrixrooms","namespace":"` + r.ns + `","name":"room-1"`
			call(t, "resource_apply", head+`,"object":`+obj+`}`)
			stored, err := r.dyn.Resource(roomGVR).Namespace(r.ns).Get(t.Context(), "room-1", metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			held, _ := json.Marshal(stored.Object["spec"])
			got := call(t, "resource_get", head+`}`)
			var read contract.Resource
			if err := json.Unmarshal([]byte(got), &read); err != nil {
				t.Fatal(err)
			}
			shown, _ := json.Marshal(read.Object["spec"])
			if string(held) != string(shown) {
				t.Fatalf("the cluster holds %s, the console shows %s", held, shown)
			}
			if !strings.Contains(string(held), `"empty":[]`) || !strings.Contains(string(held), `"emptyMap":{}`) {
				t.Fatalf("the cluster dropped an empty value: %s", held)
			}
			// A write of what was read changes nothing.
			objIn, _ := json.Marshal(read.Object)
			again := call(t, "resource_apply", head+`,"object":`+string(objIn)+`,"resource_version":"`+read.Version+`"}`)
			var second contract.Resource
			if err := json.Unmarshal([]byte(again), &second); err != nil {
				t.Fatal(err)
			}
			if second.Version != read.Version {
				t.Fatalf("a write of an unchanged object moved the version %s to %s", read.Version, second.Version)
			}
		})
	}
}
