package contract

import (
	"context"

	"github.com/szymonrychu/any-agents/internal/ops"
)

type TemplateSkillsAddIn struct {
	Kind            string   `json:"kind" jsonschema:"agenttemplate, or agent for the inline template of an Agent"`
	Name            string   `json:"name" jsonschema:"object name in the agent namespace"`
	Skills          []string `json:"skills,omitempty" jsonschema:"skills to attach; the skills they need are attached with them"`
	Categories      []string `json:"categories,omitempty" jsonschema:"categories whose published skills are attached"`
	ResourceVersion string   `json:"resource_version,omitempty" jsonschema:"the resource version you read; a changed object is a conflict"`
	Why
}

type AddedSkill struct {
	Name       string   `json:"name" jsonschema:"skill name"`
	RequiredBy []string `json:"required_by" jsonschema:"the skills of the closure that need this one"`
}

type UnboundSkillTools struct {
	Skill string   `json:"skill" jsonschema:"skill name"`
	Tools []string `json:"tools" jsonschema:"server/name of the tools the skill references that the template does not bind"`
}

type TemplateSkillsAddOut struct {
	Added           []AddedSkill        `json:"added" jsonschema:"skills that were written, dependencies first"`
	Already         []string            `json:"already" jsonschema:"skills of the closure the object already had"`
	UnboundTools    []UnboundSkillTools `json:"unbound_tools" jsonschema:"per skill of the closure, the tools it references that the template does not bind"`
	ResourceVersion string              `json:"resource_version" jsonschema:"the resource version after the write"`
}

type TemplateSkillsRemoveIn struct {
	Kind            string   `json:"kind" jsonschema:"agenttemplate, or agent for the inline template of an Agent"`
	Name            string   `json:"name" jsonschema:"object name in the agent namespace"`
	Skills          []string `json:"skills" jsonschema:"attached skills to remove"`
	WithDependents  bool     `json:"with_dependents,omitempty" jsonschema:"also remove the attached skills that need them; without it a needed skill is refused"`
	ResourceVersion string   `json:"resource_version,omitempty" jsonschema:"the resource version you read; a changed object is a conflict"`
	Why
}

type TemplateSkillsRemoveOut struct {
	Removed         []string `json:"removed" jsonschema:"skills that were removed"`
	ResourceVersion string   `json:"resource_version" jsonschema:"the resource version after the write"`
}

type TemplateSkillsListIn struct {
	ops.Page
	Kind string `json:"kind,omitempty" jsonschema:"agenttemplate or agent; empty for both"`
	Name string `json:"name,omitempty" jsonschema:"one object; empty for all"`
}

type AttachedSkill struct {
	Name       string   `json:"name" jsonschema:"skill name"`
	Source     string   `json:"source" jsonschema:"the pinned artifact, or the git url for a git source"`
	RequiredBy []string `json:"required_by" jsonschema:"attached skills that need this one"`
}

type TemplateSkills struct {
	Kind            string          `json:"kind" jsonschema:"agenttemplate or agent"`
	Name            string          `json:"name" jsonschema:"object name"`
	ResourceVersion string          `json:"resource_version" jsonschema:"resource version as read"`
	Skills          []AttachedSkill `json:"skills" jsonschema:"the skills of the template, in order"`
	NeedsError      string          `json:"needs_error,omitempty" jsonschema:"why required_by could not be computed for this object"`
}

// TemplateSkillsOps serves the skills of AgentTemplates and of the inline templates of Agents.
type TemplateSkillsOps interface {
	TemplateSkillsAdd(ctx context.Context, in TemplateSkillsAddIn) (TemplateSkillsAddOut, error)
	TemplateSkillsRemove(ctx context.Context, in TemplateSkillsRemoveIn) (TemplateSkillsRemoveOut, error)
	TemplateSkillsList(ctx context.Context, in TemplateSkillsListIn) (ops.List[TemplateSkills], error)
}
