// Package toolcatalogue lists the tools the system exposes: this service's own operations, the tools every
// RemoteMCPServer reported, and the tool names templates bind from a server that reported none.
package toolcatalogue

import (
	"context"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// Server is the catalogue name of this service's own operations.
const Server = brand.Name

const (
	SourceRegistry   = "registry"
	SourceDiscovered = "discovered"
	SourceBound      = "bound"
)

type Options struct {
	Access     *kube.Access
	Namespace  string
	Operations func() []*ops.Operation
}

type Service struct{ o Options }

var _ contract.ToolCatalogueOps = (*Service)(nil)

func New(o Options) *Service {
	if o.Access == nil || o.Namespace == "" || o.Operations == nil {
		panic("toolcatalogue: Access, Namespace and Operations are required")
	}
	return &Service{o: o}
}

// Build returns the whole catalogue by server and name.
func (s *Service) Build(ctx context.Context) ([]contract.CatalogueTool, error) {
	seen := map[string]bool{}
	var out []contract.CatalogueTool
	add := func(t contract.CatalogueTool) {
		if key := t.Server + "/" + t.Name; !seen[key] {
			seen[key] = true
			out = append(out, t)
		}
	}
	for _, op := range s.o.Operations() {
		add(contract.CatalogueTool{Server: Server, Name: op.Name, Description: op.Summary, Formerly: append([]string{}, op.Formerly...), Source: SourceRegistry})
	}
	reported := map[string]bool{}
	servers, err := s.list(ctx, "remotemcpservers")
	if err != nil {
		return nil, err
	}
	for _, o := range servers {
		tools, _, _ := unstructured.NestedSlice(o.Object, "status", "discoveredTools")
		for _, raw := range tools {
			m, _ := raw.(map[string]any)
			name, _ := m["name"].(string)
			if name == "" {
				continue
			}
			desc, _ := m["description"].(string)
			reported[o.GetName()] = true
			add(contract.CatalogueTool{Server: o.GetName(), Name: name, Description: desc, Formerly: []string{}, Source: SourceDiscovered})
		}
	}
	for _, path := range [][]string{{"spec", "tools"}, {"spec", "template", "inline", "tools"}} {
		plural := "agenttemplates"
		if len(path) > 2 {
			plural = "agents"
		}
		objs, err := s.list(ctx, plural)
		if err != nil {
			return nil, err
		}
		for _, o := range objs {
			bindings, _, _ := unstructured.NestedSlice(o.Object, path...)
			for _, raw := range bindings {
				b, _ := raw.(map[string]any)
				server, _, _ := unstructured.NestedString(b, "mcp", "server", "name")
				if server == "" || reported[server] {
					continue
				}
				names, _, _ := unstructured.NestedStringSlice(b, "mcp", "tools")
				for _, name := range names {
					add(contract.CatalogueTool{Server: server, Name: name, Formerly: []string{}, Source: SourceBound})
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b contract.CatalogueTool) int {
		if c := strings.Compare(a.Server, b.Server); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}

func (s *Service) list(ctx context.Context, plural string) ([]unstructured.Unstructured, error) {
	kind, _ := kube.KindByID(plural)
	served, err := s.o.Access.Served(ctx, kind)
	if err != nil {
		return nil, err
	}
	var out []unstructured.Unstructured
	cont := ""
	for {
		page, err := s.o.Access.List(ctx, served, s.o.Namespace, 200, cont)
		if err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if cont = page.GetContinue(); cont == "" {
			return out, nil
		}
	}
}

func key(t contract.CatalogueTool) string { return t.Server + "/" + t.Name }

func (s *Service) ToolCatalogueList(ctx context.Context, in contract.ToolCatalogueListIn) (ops.List[contract.CatalogueTool], error) {
	all, err := s.Build(ctx)
	if err != nil {
		return ops.List[contract.CatalogueTool]{}, ops.Unavailable("the tool catalogue cannot be read")
	}
	limit := in.Limit.Or(ops.DefaultLimit)
	out := ops.List[contract.CatalogueTool]{Items: []contract.CatalogueTool{}}
	for _, t := range all {
		if (in.Server != "" && t.Server != in.Server) || key(t) <= in.Cursor {
			continue
		}
		if len(out.Items) == limit {
			out.NextCursor = key(out.Items[limit-1])
			break
		}
		out.Items = append(out.Items, t)
	}
	return out, nil
}
