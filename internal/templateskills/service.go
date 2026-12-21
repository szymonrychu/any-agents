// Package templateskills attaches skills to the AgentTemplates and to the inline templates of Agents, always with the
// skills they need: any-skills computes the closure, this package writes it digest-pinned in one update.
package templateskills

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/kube"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/upstream"
)

// MaxSkills is the most entries kagent accepts in spec.skills.
const MaxSkills = 50

var digestPinned = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)

// Skills is what any-skills answers.
type Skills interface {
	Closure(ctx context.Context, tenant string, names []string) ([]upstream.ClosureSkill, error)
	Published(ctx context.Context, tenant, category string) ([]string, error)
}

type Options struct {
	Access    *kube.Access
	Skills    Skills
	Namespace string
	// Prefix is the repository prefix of the skill bundles; an entry outside it (a git source) is not an any-skills skill.
	Prefix string
	// Users names the projects of the agents that use an object (plural is agenttemplates or agents, key namespace/name).
	Users func(plural, key string) []string
	// Project is the project the calling agent is bound to; it is only asked for agent callers.
	Project func(ctx context.Context) (string, error)
}

type Service struct{ o Options }

var _ contract.TemplateSkillsOps = (*Service)(nil)

func New(o Options) *Service {
	if o.Access == nil || o.Skills == nil || o.Namespace == "" || o.Users == nil || o.Project == nil {
		panic("templateskills: Access, Skills, Namespace, Users and Project are required")
	}
	return &Service{o: o}
}

type target struct {
	kind   string
	plural string
	path   []string
	tools  []string
}

var targets = []target{
	{"agenttemplate", "agenttemplates", []string{"spec", "skills"}, []string{"spec", "tools"}},
	{"agent", "agents", []string{"spec", "template", "inline", "skills"}, []string{"spec", "template", "inline", "tools"}},
}

func targetOf(kind string) (target, error) {
	for _, t := range targets {
		if t.kind == kind {
			return t, nil
		}
	}
	return target{}, ops.Invalid("kind must be agenttemplate or agent")
}

type loaded struct {
	target
	obj    *unstructured.Unstructured
	tenant string
}

func (t target) key(ns, name string) string { return ns + "/" + name }

func (s *Service) load(ctx context.Context, kind, name string) (loaded, error) {
	t, err := targetOf(kind)
	if err != nil {
		return loaded{}, err
	}
	k, _ := kube.KindByID(t.plural)
	srv, err := s.o.Access.Served(ctx, k)
	if err != nil {
		return loaded{}, kube.Translate(err)
	}
	obj, err := s.o.Access.Get(ctx, srv, s.o.Namespace, name)
	if err != nil {
		return loaded{}, kube.Translate(err)
	}
	tenant, err := s.tenantOf(ctx, t, obj)
	if err != nil {
		return loaded{}, err
	}
	return loaded{t, obj, tenant}, nil
}

func (s *Service) tenantOf(ctx context.Context, t target, o *unstructured.Unstructured) (string, error) {
	users := s.o.Users(t.plural, t.key(o.GetNamespace(), o.GetName()))
	if a, ok := ops.ActorFrom(ctx); ok && a.Kind == ops.ActorAgent {
		project, err := s.o.Project(ctx)
		if err != nil {
			return "", err
		}
		if project == config.GlobalProject {
			return "", ops.Forbidden("a session bound to global changes no template's skills")
		}
		if len(users) == 0 || slices.ContainsFunc(users, func(p string) bool { return p != project }) {
			return "", ops.Forbidden("an agent may change the skills only of a template that only agents of its own project use")
		}
		return project, nil
	}
	if len(users) > 0 && !slices.ContainsFunc(users, func(p string) bool { return p != users[0] }) {
		return users[0], nil
	}
	return config.DefaultProject, nil
}

func (s *Service) closure(ctx context.Context, tenant string, names []string) ([]upstream.ClosureSkill, error) {
	got, err := s.o.Skills.Closure(ctx, tenant, names)
	var status *upstream.StatusError
	switch {
	case errors.As(err, &status) && status.Code == http.StatusUnprocessableEntity:
		return nil, ops.Invalid("%s", kube.Safe(status.Body))
	case errors.As(err, &status) && status.Code == http.StatusNotFound:
		return nil, ops.NotFound("%s", kube.Safe(status.Body))
	case err != nil:
		return nil, ops.Unavailable("any-skills did not answer the closure: %s", kube.Safe(err.Error()))
	}
	return got, nil
}

func entries(o *unstructured.Unstructured, path []string) []map[string]any {
	raw, _, _ := unstructured.NestedSlice(o.Object, path...)
	out := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func nameOf(e map[string]any) string {
	n, _ := e["name"].(string)
	return n
}

func names(es []map[string]any) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = nameOf(e)
	}
	return out
}

func (s *Service) write(ctx context.Context, l loaded, es []map[string]any, resourceVersion string) (string, error) {
	list := make([]any, len(es))
	for i, e := range es {
		list[i] = e
	}
	if err := unstructured.SetNestedSlice(l.obj.Object, list, l.path...); err != nil {
		return "", ops.Invalid("%s", err.Error())
	}
	k, _ := kube.KindByID(l.plural)
	srv, err := s.o.Access.Served(ctx, k)
	if err != nil {
		return "", kube.Translate(err)
	}
	written, err := s.o.Access.Replace(ctx, srv, l.obj, kube.WriteOptions{FieldManager: brand.Name})
	if apierrors.IsConflict(err) {
		return "", ops.Conflict("the object changed since you read it", nil)
	}
	if err != nil {
		return "", kube.Translate(err)
	}
	return written.GetResourceVersion(), nil
}

func (s *Service) TemplateSkillsAdd(ctx context.Context, in contract.TemplateSkillsAddIn) (contract.TemplateSkillsAddOut, error) {
	l, err := s.load(ctx, in.Kind, in.Name)
	if err != nil {
		return contract.TemplateSkillsAddOut{}, err
	}
	if in.ResourceVersion != "" && in.ResourceVersion != l.obj.GetResourceVersion() {
		return contract.TemplateSkillsAddOut{}, ops.Conflict("the object changed since you read it", nil)
	}
	if l.kind == "agent" {
		if _, found, _ := unstructured.NestedMap(l.obj.Object, "spec", "template", "inline"); !found {
			return contract.TemplateSkillsAddOut{}, ops.Invalid("the agent has no inline template")
		}
	}
	requested := slices.Clone(in.Skills)
	for _, c := range in.Categories {
		in, err := s.o.Skills.Published(ctx, l.tenant, c)
		if err != nil {
			return contract.TemplateSkillsAddOut{}, ops.Unavailable("any-skills did not answer: %s", kube.Safe(err.Error()))
		}
		requested = append(requested, in...)
	}
	if len(requested) == 0 {
		return contract.TemplateSkillsAddOut{}, ops.Invalid("name at least one skill, or a category with published skills")
	}
	members, err := s.closure(ctx, l.tenant, requested)
	if err != nil {
		return contract.TemplateSkillsAddOut{}, err
	}
	var unpinned []string
	for _, m := range members {
		if !digestPinned.MatchString(m.Artifact) || m.ArtifactPath == "" {
			unpinned = append(unpinned, m.Name)
		}
	}
	if len(unpinned) > 0 {
		return contract.TemplateSkillsAddOut{}, ops.PreconditionFailed("these skills have no exported bundle yet, try again after the export: %s", strings.Join(unpinned, ", "))
	}

	have := entries(l.obj, l.path)
	merged := slices.Clone(have)
	out := contract.TemplateSkillsAddOut{Added: []contract.AddedSkill{}, Already: []string{}, UnboundTools: []contract.UnboundSkillTools{}, ResourceVersion: l.obj.GetResourceVersion()}
	for _, m := range members {
		if slices.Contains(names(have), m.Name) {
			out.Already = append(out.Already, m.Name)
			continue
		}
		merged = append(merged, map[string]any{"name": m.Name, "source": map[string]any{"oci": m.Artifact, "path": m.ArtifactPath}})
		out.Added = append(out.Added, contract.AddedSkill{Name: m.Name, RequiredBy: append([]string{}, m.RequiredBy...)})
	}
	if len(merged) > MaxSkills {
		return contract.TemplateSkillsAddOut{}, ops.LimitReached("the template would carry %d skills, kagent accepts %d", len(merged), MaxSkills)
	}
	out.UnboundTools = unbound(members, bound(l.obj, l.tools))
	if len(out.Added) == 0 {
		return out, nil
	}
	out.ResourceVersion, err = s.write(ctx, l, merged, l.obj.GetResourceVersion())
	return out, err
}

// needing maps each attached skill to the attached skills that need it. A skill is asked about in the tenant its own bundle
// lives in; an entry that is not an any-skills bundle, or whose skill any-skills no longer has, needs nothing and is needed by nothing.
func (s *Service) needing(ctx context.Context, es []map[string]any) (map[string][]string, error) {
	byTenant := map[string][]string{}
	var tenants []string
	for _, e := range es {
		ref, _, _ := unstructured.NestedString(e, "source", "oci")
		repo, _, _ := strings.Cut(ref, "@")
		rest, ok := strings.CutPrefix(repo, s.o.Prefix+"/")
		if !ok {
			continue
		}
		tenant, _, _ := strings.Cut(rest, "/")
		if _, seen := byTenant[tenant]; !seen {
			tenants = append(tenants, tenant)
		}
		byTenant[tenant] = append(byTenant[tenant], nameOf(e))
	}
	out := map[string][]string{}
	for _, tenant := range tenants {
		members, err := s.closure(ctx, tenant, byTenant[tenant])
		var missing *ops.Error
		if errors.As(err, &missing) && missing.Code == ops.CodeNotFound {
			members, err = s.closureOfEach(ctx, tenant, byTenant[tenant])
		}
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			for _, by := range m.RequiredBy {
				if !slices.Contains(out[m.Name], by) {
					out[m.Name] = append(out[m.Name], by)
				}
			}
		}
	}
	return out, nil
}

// closureOfEach asks per skill, so a skill that any-skills no longer has is a leaf and does not fail the others.
func (s *Service) closureOfEach(ctx context.Context, tenant string, names []string) ([]upstream.ClosureSkill, error) {
	var out []upstream.ClosureSkill
	for _, n := range names {
		members, err := s.closure(ctx, tenant, []string{n})
		var missing *ops.Error
		if errors.As(err, &missing) && missing.Code == ops.CodeNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, members...)
	}
	return out, nil
}

// bound maps a server to the tools the object binds from it; nil means every tool of the server.
func bound(o *unstructured.Unstructured, path []string) map[string][]string {
	raw, _, _ := unstructured.NestedSlice(o.Object, path...)
	out := map[string][]string{}
	for _, r := range raw {
		b, _ := r.(map[string]any)
		server, _, _ := unstructured.NestedString(b, "mcp", "server", "name")
		if server == "" {
			continue
		}
		listed, _, _ := unstructured.NestedStringSlice(b, "mcp", "tools")
		if len(listed) == 0 {
			out[server] = nil
			continue
		}
		if have, all := out[server]; !all || have != nil {
			out[server] = append(out[server], listed...)
		}
	}
	return out
}

func unbound(members []upstream.ClosureSkill, bindings map[string][]string) []contract.UnboundSkillTools {
	out := []contract.UnboundSkillTools{}
	for _, m := range members {
		var missing []string
		for _, tool := range m.Tools {
			server, name, _ := strings.Cut(tool, "/")
			listed, has := bindings[server]
			if !has || (listed != nil && !slices.Contains(listed, name)) {
				missing = append(missing, tool)
			}
		}
		if len(missing) > 0 {
			out = append(out, contract.UnboundSkillTools{Skill: m.Name, Tools: missing})
		}
	}
	return out
}

func (s *Service) TemplateSkillsRemove(ctx context.Context, in contract.TemplateSkillsRemoveIn) (contract.TemplateSkillsRemoveOut, error) {
	l, err := s.load(ctx, in.Kind, in.Name)
	if err != nil {
		return contract.TemplateSkillsRemoveOut{}, err
	}
	if in.ResourceVersion != "" && in.ResourceVersion != l.obj.GetResourceVersion() {
		return contract.TemplateSkillsRemoveOut{}, ops.Conflict("the object changed since you read it", nil)
	}
	have := entries(l.obj, l.path)
	attached := names(have)
	for _, n := range in.Skills {
		if !slices.Contains(attached, n) {
			return contract.TemplateSkillsRemoveOut{}, ops.Invalid("%s is not attached", n)
		}
	}
	needing, err := s.needing(ctx, have)
	if err != nil {
		return contract.TemplateSkillsRemoveOut{}, err
	}
	removed := slices.Clone(in.Skills)
	for i := 0; i < len(removed); i++ {
		for _, d := range needing[removed[i]] {
			if !slices.Contains(removed, d) && slices.Contains(attached, d) {
				removed = append(removed, d)
			}
		}
	}
	if !in.WithDependents && len(removed) > len(in.Skills) {
		return contract.TemplateSkillsRemoveOut{}, ops.PreconditionFailed("%s needed by %s, remove them too with with_dependents", strings.Join(in.Skills, ", "), strings.Join(removed[len(in.Skills):], ", "))
	}
	kept := make([]map[string]any, 0, len(have))
	for _, e := range have {
		if !slices.Contains(removed, nameOf(e)) {
			kept = append(kept, e)
		}
	}
	rv, err := s.write(ctx, l, kept, l.obj.GetResourceVersion())
	return contract.TemplateSkillsRemoveOut{Removed: removed, ResourceVersion: rv}, err
}

func (s *Service) TemplateSkillsList(ctx context.Context, in contract.TemplateSkillsListIn) (ops.List[contract.TemplateSkills], error) {
	out := ops.List[contract.TemplateSkills]{Items: []contract.TemplateSkills{}}
	limit := in.Limit.Or(ops.DefaultLimit)
	for _, t := range targets {
		if in.Kind != "" && in.Kind != t.kind {
			continue
		}
		k, _ := kube.KindByID(t.plural)
		srv, err := s.o.Access.Served(ctx, k)
		if err != nil {
			return out, kube.Translate(err)
		}
		var objs []unstructured.Unstructured
		for cont := ""; ; {
			list, err := s.o.Access.List(ctx, srv, s.o.Namespace, 200, cont)
			if err != nil {
				return out, kube.Translate(err)
			}
			objs = append(objs, list.Items...)
			if cont = list.GetContinue(); cont == "" {
				break
			}
		}
		slices.SortFunc(objs, func(a, b unstructured.Unstructured) int { return strings.Compare(a.GetName(), b.GetName()) })
		for i := range objs {
			o := &objs[i]
			es := entries(o, t.path)
			cursor := t.kind + "/" + o.GetName()
			if cursor <= in.Cursor || (in.Name != "" && o.GetName() != in.Name) || (in.Name == "" && len(es) == 0) {
				continue
			}
			if _, err := s.tenantOf(ctx, t, o); err != nil {
				continue
			}
			if len(out.Items) == limit {
				return out, nil
			}
			out.Items = append(out.Items, s.describe(ctx, t, o, es))
			out.NextCursor = cursor
		}
	}
	out.NextCursor = ""
	return out, nil
}

func (s *Service) describe(ctx context.Context, t target, o *unstructured.Unstructured, es []map[string]any) contract.TemplateSkills {
	d := contract.TemplateSkills{Kind: t.kind, Name: o.GetName(), ResourceVersion: o.GetResourceVersion(), Skills: make([]contract.AttachedSkill, len(es))}
	for i, e := range es {
		src, _, _ := unstructured.NestedString(e, "source", "oci")
		if git, _, _ := unstructured.NestedString(e, "source", "git", "url"); src == "" {
			src = git
		}
		d.Skills[i] = contract.AttachedSkill{Name: nameOf(e), Source: src, RequiredBy: []string{}}
	}
	if len(es) == 0 {
		return d
	}
	needing, err := s.needing(ctx, es)
	if err != nil {
		d.NeedsError = err.Error()
		return d
	}
	for i := range d.Skills {
		d.Skills[i].RequiredBy = append([]string{}, needing[d.Skills[i].Name]...)
	}
	return d
}
