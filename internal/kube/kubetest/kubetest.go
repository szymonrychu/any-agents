// Package kubetest gives tests a real Kubernetes API server (envtest) that serves the CRDs of the
// console, a subset of the kagent and Agent Substrate CRDs and stand-ins for the Matrix kinds.
//
// A test package calls Main from TestMain, which starts the server once and stops it after the
// tests; a test then calls Env. The binaries come from KUBEBUILDER_ASSETS, or from the offline
// lookup `setup-envtest use -i -p path` of the version that `mise run test:assets` fetched once.
// Without them the tests fail.
package kubetest

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	apiextv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/szymonrychu/any-agents/internal/brand"
)

//go:embed testdata/*.json
var schemas embed.FS

// k8sVersion is the Kubernetes of the API server; it matches k8s.io/client-go in go.mod.
const k8sVersion = "1.37.0"

var shared *envtest.Environment

// Main starts the API server, runs the tests of the package and stops the server.
func Main(m *testing.M) {
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "kubetest:", err)
		os.Exit(1)
	}
	os.Exit(code)
}

func run(m *testing.M) (int, error) {
	stop, err := Start()
	if err != nil {
		return 0, err
	}
	code := m.Run()
	return code, stop()
}

// Start starts the API server for a program that is no test; stop ends it.
func Start() (stop func() error, err error) {
	assets := os.Getenv("KUBEBUILDER_ASSETS")
	if assets == "" {
		out, err := exec.Command("setup-envtest", "use", "-i", "-p", "path", k8sVersion).Output()
		if err != nil {
			var said []byte
			if ee, ok := errors.AsType[*exec.ExitError](err); ok {
				said = ee.Stderr
			}
			return nil, fmt.Errorf("no KUBEBUILDER_ASSETS and the API server %s is not downloaded: run `mise run test:assets` once (setup-envtest said: %v: %s)", k8sVersion, err, strings.TrimSpace(string(said)))
		}
		assets = strings.TrimSpace(string(out))
	}
	crds, err := crdObjects()
	if err != nil {
		return nil, err
	}
	env := &envtest.Environment{
		BinaryAssetsDirectory: assets,
		CRDInstallOptions:     envtest.CRDInstallOptions{CRDs: crds, ErrorIfPathMissing: true, Paths: []string{filepath.Join(repoRoot(), "charts", brand.Name, "files", "crds")}},
	}
	if _, err := env.Start(); err != nil {
		return nil, fmt.Errorf("start the API server: %w", err)
	}
	shared = env
	return env.Stop, nil
}

func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

// Config is the client configuration of the shared server, with the rights of an administrator.
func Config(t testing.TB) *rest.Config {
	t.Helper()
	if shared == nil {
		t.Fatal("kubetest: the package must call kubetest.Main from TestMain")
	}
	return rest.CopyConfig(shared.Config)
}

// Namespace creates a namespace for the test and returns its name.
func Namespace(t testing.TB) string {
	t.Helper()
	name := "t-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	dyn := dynamic.NewForConfigOrDie(Config(t))
	ns := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": name}}}
	gvr := schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := dyn.Resource(gvr).Create(ctx, ns, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	return name
}

type schemaDoc struct {
	Group   string          `json:"group"`
	Version string          `json:"version"`
	Kind    string          `json:"kind"`
	Plural  string          `json:"plural"`
	Scope   string          `json:"scope"`
	Spec    json.RawMessage `json:"spec"`
	Status  json.RawMessage `json:"status"`
}

func crdObjects() ([]*apiextv1.CustomResourceDefinition, error) {
	var out []*apiextv1.CustomResourceDefinition
	files, err := fs.Glob(schemas, "testdata/*.json")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		raw, err := schemas.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var d schemaDoc
		if err := json.Unmarshal(raw, &d); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		spec, status := new(apiextv1.JSONSchemaProps), new(apiextv1.JSONSchemaProps)
		if err := json.Unmarshal(d.Spec, spec); err != nil {
			return nil, fmt.Errorf("%s spec: %w", f, err)
		}
		if len(d.Status) > 0 {
			if err := json.Unmarshal(d.Status, status); err != nil {
				return nil, fmt.Errorf("%s status: %w", f, err)
			}
		}
		out = append(out, crd(d.Group, d.Version, d.Kind, d.Plural, apiextv1.ResourceScope(d.Scope), spec, status))
	}
	// The Matrix CRDs are not published yet; their spec is open so that a test can put any field in.
	open := true
	for _, k := range []struct{ kind, plural string }{{"MatrixConnector", "matrixconnectors"}, {"MatrixRoom", "matrixrooms"}, {"MatrixAccessRule", "matrixaccessrules"}} {
		spec := &apiextv1.JSONSchemaProps{Type: "object", XPreserveUnknownFields: &open}
		out = append(out, crd("matrix.szymonrychu.github.io", "v1alpha1", k.kind, k.plural, apiextv1.NamespaceScoped, spec, &apiextv1.JSONSchemaProps{Type: "object", XPreserveUnknownFields: &open}))
	}
	return out, nil
}

func crd(group, version, kind, plural string, scope apiextv1.ResourceScope, spec, status *apiextv1.JSONSchemaProps) *apiextv1.CustomResourceDefinition {
	for _, p := range []*apiextv1.JSONSchemaProps{spec, status} {
		if p.Type == "" {
			p.Type = "object" // a kind without a status has an empty one in the dump
		}
	}
	return &apiextv1.CustomResourceDefinition{
		ObjectMeta: metav1.ObjectMeta{Name: plural + "." + group},
		Spec: apiextv1.CustomResourceDefinitionSpec{
			Group: group,
			Scope: scope,
			Names: apiextv1.CustomResourceDefinitionNames{Plural: plural, Singular: strings.ToLower(kind), Kind: kind, ListKind: kind + "List"},
			Versions: []apiextv1.CustomResourceDefinitionVersion{{
				Name: version, Served: true, Storage: true,
				Schema:       &apiextv1.CustomResourceValidation{OpenAPIV3Schema: &apiextv1.JSONSchemaProps{Type: "object", Properties: map[string]apiextv1.JSONSchemaProps{"spec": *spec, "status": *status}}},
				Subresources: &apiextv1.CustomResourceSubresources{Status: &apiextv1.CustomResourceSubresourceStatus{}},
			}},
		},
	}
}
