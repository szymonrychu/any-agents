package gatelink

import (
	"errors"
	"net/http"
	"strings"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
)

const Audience = brand.Name + "-git"

type Agents struct{ Resolver signin.AgentResolver }

var errNobody = ops.Unauthenticated("the gate needs the token of a running session")

func (a Agents) Agent(r *http.Request) (gitgate.Agent, error) {
	sent := r.Header.Values("Authorization")
	if len(sent) != 1 {
		return gitgate.Agent{}, errNobody
	}
	token, ok := strings.CutPrefix(sent[0], "Bearer ")
	if !ok {
		return gitgate.Agent{}, errNobody
	}
	id, err := a.Resolver.Resolve(r.Context(), token)
	switch {
	case errors.Is(err, signin.ErrUnknownAgent):
		return gitgate.Agent{}, errNobody
	case err != nil || id.Namespace == "" || id.Name == "" || id.Session == "":
		return gitgate.Agent{}, ops.Unavailable("the identity of the agent cannot be checked right now, try again")
	}
	return gitgate.Agent{Ref: contract.AgentRef{Namespace: id.Namespace, Name: id.Name}, SessionID: id.Session}, nil
}
