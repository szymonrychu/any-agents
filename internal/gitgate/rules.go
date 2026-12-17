package gitgate

import (
	"regexp"
	"slices"
	"strings"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

// maxRef is the longest ref that may be pushed.
const maxRef = 200

// branchRE is what a branch name may be made of: no character that a shell, a
// terminal or a reader can take for something else.
var branchRE = regexp.MustCompile(`^refs/heads(/[A-Za-z0-9_][A-Za-z0-9._+=@-]*)+$`)

// forbidden says why a ref can never be pushed, whatever the rules of the
// repository say; empty when it can.
func (g *Gate) forbidden(t *target, defaultBranch string, u refUpdate) string {
	switch {
	case t.object.Spec.WriteCredentialRef == nil:
		return "this repository is read only here"
	case !strings.HasPrefix(u.Ref, "refs/heads/"):
		return "only branches can be pushed here"
	case u.Ref == defaultBranch, u.Ref == "refs/heads/main", u.Ref == "refs/heads/master":
		return "the default branch cannot be pushed, push another branch and open a pull request"
	case !branchRE.MatchString(u.Ref), len(u.Ref) > maxRef, strings.Contains(u.Ref, ".."), strings.Contains(u.Ref, "@{"),
		strings.Contains(u.Ref, "/refs/"), strings.HasSuffix(u.Ref, "/HEAD"):
		return "this branch name is not allowed, use letters, digits, dots, dashes and slashes"
	case u.New == zeroSHA:
		return "deleting a branch is not allowed here"
	case !slices.ContainsFunc(g.o.AllowedRefs, func(p string) bool { return matches(p, u.Ref) }):
		return "this branch is outside of what may be pushed here"
	}
	return ""
}

// action is what the rules of the repository say to a push of agent, which is
// namespace/name: the first that matches, else hold. ask says that the rule holds
// a force push for a person; without it a force push is refused.
func action(gate []v1alpha1.GateRule, agent, ref string) (what v1alpha1.GateAction, ask bool) {
	for _, rule := range gate {
		if len(rule.RequesterAgents) > 0 && !slices.Contains(rule.RequesterAgents, agent) {
			continue
		}
		if !slices.ContainsFunc(rule.Refs, func(p string) bool { return matches(p, ref) }) {
			continue
		}
		ask = rule.ForcePush != nil && *rule.ForcePush == v1alpha1.ForcePushAsk
		if rule.Action != nil && (*rule.Action == v1alpha1.GateAllow || *rule.Action == v1alpha1.GateRefuse) {
			return *rule.Action, ask
		}
		return v1alpha1.GateHold, ask
	}
	return v1alpha1.GateHold, false
}

// matches reports whether a pattern, in which a star is any run of characters,
// slashes too, matches the whole name.
func matches(pattern, name string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == name
	}
	rest, ok := strings.CutPrefix(name, parts[0])
	if !ok {
		return false
	}
	last := len(parts) - 1
	for _, p := range parts[1:last] {
		i := strings.Index(rest, p)
		if i < 0 {
			return false
		}
		rest = rest[i+len(p):]
	}
	return strings.HasSuffix(rest, parts[last])
}
