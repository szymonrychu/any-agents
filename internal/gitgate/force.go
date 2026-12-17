package gitgate

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/contract"
)

const (
	// maxLost is how many lost commits a change lists, maxNamed how many foreign ones its warning names.
	maxLost  = 50
	maxNamed = 5
	// maxRange is how many commits both sides of a range diff may have together: git compares each with each.
	maxRange  = 200
	rangeTime = time.Minute
)

// forceRefusal says why a push whose head does not contain the branch of the
// forge cannot be held, empty when it can. The default branch is refused before.
func (g *Gate) forceRefusal(ctx context.Context, p push, u refUpdate, ask bool) string {
	if !ask {
		return "this is a force push: the branch of the forge is not part of your branch. Merge the branch of the forge into yours and push without --force. " +
			"A rule of the repository can hold force pushes for a person with forcePush: Ask"
	}
	prot, err := g.protected(ctx, p.target, u.Ref)
	switch {
	case err != nil:
		g.log.WarnContext(ctx, "protected branch", "repository", p.target.name, "ref", u.Ref, "error", err)
		return "the forge could not tell whether this branch is protected, so the force push is refused: try again in a moment"
	case prot:
		return "the forge reports this branch as protected, so it cannot be force pushed"
	}
	return ""
}

// lostCommits lists what the branch loses, newest first, and which of it did not
// come through this gate from the agent, and adds the warning.
func (g *Gate) lostCommits(ctx context.Context, p push, u refUpdate, upstream string, a *analysis) error {
	dir := p.repo.held()
	count, err := g.output(ctx, dir, "rev-list", "--count", upstream, "--not", u.New)
	if err != nil {
		return err
	}
	if a.lost.Count, err = strconv.Atoi(count); err != nil {
		return fmt.Errorf("git rev-list: %w", err)
	}
	out, err := g.output(ctx, dir, "log", "-z", "--format=tformat:%H%x00%an%x00%cI%x00%s", "--max-count="+strconv.Itoa(g.limits.Commits), upstream, "--not", u.New)
	if err != nil || out == "" {
		return err
	}
	f := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	if len(f)%4 != 0 {
		return fmt.Errorf("git log: %d fields", len(f))
	}
	shas := make([]string, 0, len(f)/4)
	for i := 0; i < len(f); i += 4 {
		shas = append(shas, f[i])
	}
	own, err := g.ownCommits(ctx, p, shas)
	if err != nil {
		return err
	}
	var named []string
	for i := 0; i < len(f); i += 4 {
		when, err := time.Parse(time.RFC3339, f[i+2])
		if err != nil {
			when = time.Time{}
		}
		c := contract.LostCommit{SHA: f[i], Author: shown(f[i+1]), At: when, Subject: subject(f[i+3]), Foreign: !own[f[i]]}
		if c.Foreign {
			a.lost.Foreign++
			if len(named) < maxNamed {
				named = append(named, fmt.Sprintf("%.7s %q (%s)", c.SHA, c.Subject, c.Author))
			}
		}
		if len(a.lost.Commits) < maxLost {
			a.lost.Commits = append(a.lost.Commits, c)
		}
	}
	msg := fmt.Sprintf("force push: the branch loses %d commits that it has on the forge now (old head %.12s)", a.lost.Count, upstream)
	if a.lost.Foreign > 0 {
		msg += fmt.Sprintf(", %d of them did not come through this gate from this agent, somebody else pushed them: %s", a.lost.Foreign, strings.Join(named, "; "))
		if a.lost.Foreign > len(named) {
			msg += fmt.Sprintf("; and %d more", a.lost.Foreign-len(named))
		}
	}
	a.warnings = append([]contract.ChangeWarning{{Code: contract.WarnForcePush, Message: msg}}, a.warnings...)
	a.totals = append([]contract.WarningTotal{{Code: contract.WarnForcePush, Count: 1}}, a.totals...)
	return nil
}

// ownCommits is those of shas that a change of this agent has pushed to the forge.
func (g *Gate) ownCommits(ctx context.Context, p push, shas []string) (map[string]bool, error) {
	own := map[string]bool{}
	rows, err := g.o.Pool.Query(ctx, `SELECT DISTINCT k->>'sha' FROM changes c, jsonb_array_elements(c.commits) k
		WHERE c.repo_url = $1 AND c.agent = $2 AND c.forwarded AND k->>'sha' = ANY($3)`, p.target.key, p.agent.String(), shas)
	if err != nil {
		return nil, err
	}
	var sha string
	_, err = pgx.ForEachRow(rows, []any{&sha}, func() error { own[sha] = true; return nil })
	return own, err
}
