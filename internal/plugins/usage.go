package plugins

import (
	"context"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/repourl"
)

const usagePage = 200

type holder struct {
	kind string
	path []string
}

var holders = []holder{
	{"agenttemplates", []string{"spec", "plugins"}},
	{"agents", []string{"spec", "template", "inline", "plugins"}},
}

type usage struct{ templates, agents []contract.ObjectRef }

func (u usage) names() []string {
	var out []string
	for _, r := range append(append([]contract.ObjectRef{}, u.templates...), u.agents...) {
		out = append(out, r.Kind+"/"+r.Namespace+"/"+r.Name)
	}
	return out
}

func (s *Service) PluginUsage(ctx context.Context, in contract.PluginIDIn) (contract.PluginUsage, error) {
	id, err := parseID(in.ID)
	if err != nil {
		return contract.PluginUsage{}, err
	}
	u, err := s.usage(ctx, id)
	if err != nil {
		return contract.PluginUsage{}, err
	}
	return contract.PluginUsage{Templates: u.templates, Agents: u.agents}, nil
}

func (s *Service) usage(ctx context.Context, id int64) (usage, error) {
	p, err := get(ctx, s.o.Pool, id)
	if err != nil {
		return usage{}, err
	}
	key := repourl.Key(p.Repo)
	out := usage{templates: []contract.ObjectRef{}, agents: []contract.ObjectRef{}}
	for _, h := range holders {
		k, _ := kube.KindByID(h.kind)
		srv, err := s.o.Access.Served(ctx, k)
		if err != nil {
			return usage{}, kube.Translate(err)
		}
		for _, ns := range s.o.Namespaces {
			for cont := ""; ; {
				list, err := s.o.Access.List(ctx, srv, ns, usagePage, cont)
				if err != nil {
					return usage{}, kube.Translate(err)
				}
				for i := range list.Items {
					if !pins(&list.Items[i], h.path, key, p.Commit) {
						continue
					}
					ref := contract.ObjectRef{Kind: h.kind, Namespace: ns, Name: list.Items[i].GetName()}
					if h.kind == "agents" {
						out.agents = append(out.agents, ref)
					} else {
						out.templates = append(out.templates, ref)
					}
				}
				if cont = list.GetContinue(); cont == "" {
					break
				}
			}
		}
	}
	return out, nil
}

func pins(o *unstructured.Unstructured, path []string, key, commit string) bool {
	plugins, _, _ := unstructured.NestedSlice(o.Object, path...)
	for _, raw := range plugins {
		bundle, _ := raw.(map[string]any)
		git, _, _ := unstructured.NestedStringMap(bundle, "source", "git")
		if git["commit"] == commit && repourl.Key(git["url"]) == key {
			return true
		}
	}
	return false
}
