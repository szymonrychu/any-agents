package kagent

import (
	"context"

	apiv1 "github.com/kagent-dev/kagent/go/api/gen/kagent/api/v1"
)

// AgentInfo describes an agent kagent lists.
type AgentInfo struct {
	Ref         AgentRef
	Description string
	// Ready is the Ready condition of the Agent resource.
	Ready bool
	// Revision is status.latestSuccessfulRevision. An agent with a revision can start sessions on it,
	// also while a newer one is being prepared and the Ready condition is false.
	Revision string
	// Reason is the message of the Ready condition while the agent is not ready.
	Reason   string
	Warnings []string
	Harness  string
	Model    string
}

// Startable says that the agent can take work: a revision was prepared successfully.
func (a AgentInfo) Startable() bool { return a.Revision != "" }

// ListAgents returns every agent the owner can see.
func (c *Client) ListAgents(ctx context.Context) ([]AgentInfo, error) {
	var out []AgentInfo
	token := ""
	for page := 0; page < 1000; page++ {
		res, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.ListAgentsResponse, error) {
			return c.agents.ListAgents(ctx, &apiv1.ListAgentsRequest{Page: &apiv1.PageRequest{Limit: 100, PageToken: token}})
		})
		if err != nil {
			return nil, err
		}
		for _, ag := range res.GetAgents() {
			out = append(out, agentInfo(ag))
		}
		if token = res.GetPage().GetNextPageToken(); token == "" {
			break
		}
	}
	return out, nil
}

// agentInfo reads the description and the Ready condition from the agent resource.
func agentInfo(ag *apiv1.Agent) AgentInfo {
	info := AgentInfo{Ref: AgentRef{Namespace: ag.GetRef().GetNamespace(), Name: ag.GetRef().GetName()}}
	res := ag.GetResource().GetValue().AsMap()
	if spec, ok := res["spec"].(map[string]any); ok {
		if tpl, ok := spec["template"].(map[string]any); ok {
			if inline, ok := tpl["inline"].(map[string]any); ok {
				info.Description, _ = inline["description"].(string)
				if mc, ok := inline["modelConfig"].(map[string]any); ok {
					info.Model, _ = mc["name"].(string)
				}
			}
		}
		if h, ok := spec["harnessRef"].(map[string]any); ok {
			info.Harness, _ = h["name"].(string)
		}
	}
	if st, ok := res["status"].(map[string]any); ok {
		info.Revision, _ = st["latestSuccessfulRevision"].(string)
		for _, w := range asList(st["warnings"]) {
			if text, ok := w.(string); ok {
				info.Warnings = append(info.Warnings, text)
			}
		}
		for _, cd := range asList(st["conditions"]) {
			m, _ := cd.(map[string]any)
			if m["type"] == "Ready" {
				info.Ready = m["status"] == "True"
				info.Reason, _ = m["message"].(string)
			}
		}
	}
	return info
}

// Version is what kagent reports about itself.
type Version struct {
	Version   string
	Commit    string
	BuildDate string
}

// Version returns the version of the kagent controller.
func (c *Client) Version(ctx context.Context) (Version, error) {
	res, err := rpc(c, ctx, func(ctx context.Context) (*apiv1.GetVersionResponse, error) {
		return c.system.GetVersion(ctx, &apiv1.GetVersionRequest{})
	})
	if err != nil {
		return Version{}, err
	}
	return Version{Version: res.GetKagentVersion(), Commit: res.GetGitCommit(), BuildDate: res.GetBuildDate()}, nil
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}
