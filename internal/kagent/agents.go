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
}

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
			}
		}
	}
	if st, ok := res["status"].(map[string]any); ok {
		conds, _ := st["conditions"].([]any)
		for _, cd := range conds {
			m, _ := cd.(map[string]any)
			if m["type"] == "Ready" && m["status"] == "True" {
				info.Ready = true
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
