package kube

import (
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Ref is a reference from one object to another, or to a Secret. For a Secret, Key names the key
// the object reads; the value is never read here.
type Ref struct {
	Kind      string // a kind id, or SecretsID
	Namespace string // empty for a cluster-scoped target
	Name      string
	Key       string
}

type refMode int

const (
	objRef    refMode = iota // a map with name and an optional namespace
	nameRef                  // a string that is the name of an object in the namespace of the agents
	agentRef                 // like nameRef, in the namespace of the agents
	secretRef                // a map with name and key
	secretStr                // a string that names a Secret; the key is in the sibling field KeyField
)

type refRule struct {
	path     string
	mode     refMode
	target   string // kind id; empty for a Secret
	keyField string // for secretStr: the sibling that holds the key
	// onlyType, when set, is the value that the sibling "type" must have (a ConfigMap is no Secret).
	onlyType string
}

// refRules says, per kind, which fields refer to which kind. The fields are those of the served
// CRDs; a field that is not listed is not a reference, so a rule is added with its kind.
var refRules = map[string][]refRule{
	"agents": {
		{path: "spec.harnessRef", mode: objRef, target: "harnesses"},
		{path: "spec.template.ref", mode: objRef, target: "agenttemplates"},
		{path: "spec.egressPolicyRefs[]", mode: objRef, target: "egresspolicies"},
		{path: "spec.template.inline.modelConfig", mode: objRef, target: "modelconfigs"},
		{path: "spec.template.inline.tools[].mcp.server", mode: objRef, target: "remotemcpservers"},
		{path: "spec.template.inline.tools[].subAgent.templateRef", mode: objRef, target: "agenttemplates"},
	},
	"agenttemplates": {
		{path: "spec.modelConfig", mode: objRef, target: "modelconfigs"},
		{path: "spec.tools[].mcp.server", mode: objRef, target: "remotemcpservers"},
		{path: "spec.tools[].subAgent.templateRef", mode: objRef, target: "agenttemplates"},
	},
	"harnesses": {
		{path: "spec.substrate.workerPoolRef", mode: objRef, target: "workerpools"},
		{path: "spec.kagent.compaction.summarizer.modelConfigRef", mode: objRef, target: "modelconfigs"},
		{path: "spec.kagent.memory.modelConfigRef", mode: objRef, target: "modelconfigs"},
	},
	"modelconfigs": {
		{path: "spec.apiKeySecret", mode: secretStr, keyField: "apiKeySecretKey"},
	},
	"modelproviderconfigs": {
		{path: "spec.discoveryAuth.secretRef", mode: secretRef},
		{path: "spec.modelConfigTemplate.auth.secretRef", mode: secretRef},
	},
	"remotemcpservers": {
		{path: "spec.headersFrom[].valueFrom", mode: secretRef, onlyType: "Secret"},
	},
	"egresspolicies": {
		{path: "spec.destinations[].authentication.secretKeyRef", mode: secretRef},
	},
	"sandboxtemplates": {
		{path: "spec.egressPolicyRefs[]", mode: objRef, target: "egresspolicies"},
		{path: "spec.substrate.workerPoolRef", mode: objRef, target: "workerpools"},
	},
	"workerpools": {
		{path: "spec.sandboxClasses[].configRef", mode: objRef, target: "sandboxconfigs"},
	},
	"webhooks": {
		{path: "spec.signature.secretRef", mode: secretRef},
		{path: "spec.rules[].policyRef", mode: objRef, target: "runpolicies"},
		{path: "spec.rules[].agent", mode: agentRef, target: "agents"},
	},
	"schedules": {
		{path: "spec.agent", mode: agentRef, target: "agents"},
		{path: "spec.policyRef", mode: objRef, target: "runpolicies"},
	},
	"repositories": {
		{path: "spec.readCredentialRef", mode: secretRef},
		{path: "spec.writeCredentialRef", mode: secretRef},
	},
	"matrixconnectors": {
		{path: "spec.defaultAgent", mode: objRef, target: "agents"},
		{path: "spec.agents[]", mode: objRef, target: "agents"},
	},
	"matrixrooms": {
		{path: "spec.agentRef", mode: objRef, target: "agents"},
	},
}

// References lists what the object of a kind refers to. agentNamespace is where the Agents live,
// for the references that name an agent without a namespace. Nothing in the object is trusted: a
// field of the wrong type is skipped.
func References(kind string, o *unstructured.Unstructured, agentNamespace string) []Ref {
	var out []Ref
	for _, r := range refRules[kind] {
		walk(o.Object, strings.Split(r.path, "."), func(parent map[string]any, last string, node any) {
			if ref, ok := r.resolve(parent, last, node, o.GetNamespace(), agentNamespace); ok {
				out = append(out, ref)
			}
		})
	}
	return out
}

func (r refRule) resolve(parent map[string]any, last string, node any, ns, agentNS string) (Ref, bool) {
	switch r.mode {
	case objRef:
		m, ok := node.(map[string]any)
		if !ok {
			return Ref{}, false
		}
		name, _ := m["name"].(string)
		if name == "" {
			return Ref{}, false
		}
		target, _ := KindByID(r.target)
		refNS := ""
		if target.Namespaced {
			refNS = ns
			if v, _ := m["namespace"].(string); v != "" {
				refNS = v
			}
		}
		return Ref{Kind: r.target, Namespace: refNS, Name: name}, true
	case agentRef:
		name, _ := node.(string)
		if name == "" {
			return Ref{}, false
		}
		return Ref{Kind: r.target, Namespace: agentNS, Name: name}, true
	case secretRef:
		m, ok := node.(map[string]any)
		if !ok {
			return Ref{}, false
		}
		if r.onlyType != "" {
			if t, _ := m["type"].(string); t != r.onlyType {
				return Ref{}, false
			}
		}
		name, _ := m["name"].(string)
		key, _ := m["key"].(string)
		if name == "" {
			return Ref{}, false
		}
		return Ref{Kind: SecretsID, Namespace: ns, Name: name, Key: key}, true
	case secretStr:
		name, _ := node.(string)
		if name == "" {
			return Ref{}, false
		}
		key, _ := parent[r.keyField].(string)
		return Ref{Kind: SecretsID, Namespace: ns, Name: name, Key: key}, true
	}
	return Ref{}, false
}

// walk follows a dotted path; a part that ends in [] visits every element of the array. fn gets
// the map that holds the last part, the name of it, and the value.
func walk(node any, parts []string, fn func(parent map[string]any, last string, node any)) {
	m, ok := node.(map[string]any)
	if !ok || len(parts) == 0 {
		return
	}
	part, each := strings.CutSuffix(parts[0], "[]")
	v, ok := m[part]
	if !ok {
		return
	}
	if len(parts) == 1 {
		if !each {
			fn(m, part, v)
			return
		}
		if list, ok := v.([]any); ok {
			for _, e := range list {
				fn(m, part, e)
			}
		}
		return
	}
	if !each {
		walk(v, parts[1:], fn)
		return
	}
	if list, ok := v.([]any); ok {
		for _, e := range list {
			walk(e, parts[1:], fn)
		}
	}
}
