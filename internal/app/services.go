// Package app composes the service: one value per area of the contract, the background loops, and
// the single leader that runs them.
//
// Every area package has a New(Options) that returns the type of its interface. The composition
// puts that value into the field of its area; a field that nobody set still answers unavailable
// ("not built yet"), because it starts as contract.Unimplemented.
package app

import "github.com/szymonrychu/any-agents/internal/contract"

// Services is the contract.Service of the process: one field per area.
type Services struct {
	contract.System
	contract.Runs
	contract.Queue
	contract.Agents
	contract.Sessions
	contract.Approvals
	contract.Changes
	contract.Webhooks
	contract.Schedules
	contract.Resources
	contract.Matrix
	contract.Alerts
	contract.AgentToolSettings
	contract.Plugins
	contract.Projects
	contract.TemplateSkillsOps
	contract.ToolCatalogueOps
}

var _ contract.Service = Services{}

// NewServices returns Services in which every area is contract.Unimplemented.
func NewServices() Services {
	u := contract.Unimplemented{}
	return Services{System: u, Runs: u, Queue: u, Agents: u, Sessions: u, Approvals: u, Changes: u,
		Webhooks: u, Schedules: u, Resources: u, Matrix: u, Alerts: u, AgentToolSettings: u, Plugins: u, Projects: u, TemplateSkillsOps: u, ToolCatalogueOps: u}
}
