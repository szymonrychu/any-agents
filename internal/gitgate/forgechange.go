package gitgate

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

// ForgeChangeIn asks for the content of a pull request or merge request to be held for the approval ApprovalID.
type ForgeChangeIn struct {
	Agent      string `json:"agent"`
	Provider   string `json:"provider"`
	Repository string `json:"repository"`
	ApprovalID string `json:"approval_id"`
	SessionID  string `json:"session_id,omitempty"`
	HeadSHA    string `json:"head_sha"`
	Base       string `json:"base"`
	Title      string `json:"title,omitempty"`
}

// ForgeChangeOut is the change that was made, or Reason why it could not be. Checks is passed, failed, running or unknown.
type ForgeChangeOut struct {
	ChangeID string `json:"change_id,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Checks   string `json:"checks"`
}

// ForgeChange analyses what the head commit adds to its base branch, exactly as for a push, and stores it as a
// change of the approval, whose content is kept under refs/held/<id> and read with the change_* operations.
func (g *Gate) ForgeChange(ctx context.Context, in ForgeChangeIn) (ForgeChangeOut, error) {
	t, err := g.findForge(ctx, HeadIn{Agent: in.Agent, Session: in.SessionID, Provider: in.Provider, Repository: in.Repository})
	if err != nil {
		return ForgeChangeOut{}, err
	}
	out := ForgeChangeOut{Checks: g.checks(ctx, t, in.HeadSHA)}
	a, err := g.analyseForge(ctx, t, in)
	if err != nil {
		return out, err
	}
	if a.refuse != "" {
		out.Reason = a.refuse
		return out, nil
	}
	out.ChangeID, out.Reason, err = g.storeForge(ctx, t, in, a)
	return out, err
}

func (g *Gate) analyseForge(ctx context.Context, t *target, in ForgeChangeIn) (*analysis, error) {
	r := g.repoFor(t.key)
	r.use.RLock()
	defer r.use.RUnlock()
	a := &analysis{}
	if err := g.refresh(ctx, t, r); err != nil {
		a.refuse = "the gate cannot read the repository at the forge now"
		return a, nil
	}
	dir := r.held()
	if kind, err := g.output(ctx, dir, "cat-file", "-t", in.HeadSHA); err != nil || kind != "commit" {
		a.refuse = "the head commit is not at the forge any more"
		return a, nil
	}
	tip, err := g.ref(ctx, r, "refs/heads/"+in.Base)
	if err != nil {
		return nil, err
	}
	if tip == zeroSHA {
		a.refuse = "the base branch is not at the forge"
		return a, nil
	}
	a.base, a.target = "", in.Base
	a.notIn = []string{}
	if out, err := g.output(ctx, dir, "merge-base", tip, in.HeadSHA); err == nil {
		a.base, a.notIn = out, []string{"--not", out}
	} else if e, ok := errors.AsType[*gitError](err); !ok || e.code != 1 {
		return nil, err
	}
	messages, err := g.readCommits(ctx, dir, in.HeadSHA, a)
	if err != nil || a.refuse != "" {
		return a, err
	}
	blobs, err := g.newBlobs(ctx, dir, in.HeadSHA, a)
	if err != nil || a.refuse != "" {
		return a, err
	}
	entries, err := g.readFiles(ctx, dir, in.HeadSHA, a)
	if err != nil || a.refuse != "" {
		return a, err
	}
	if err := g.scan(ctx, push{target: t, repo: r, forge: true}, a, entries, blobs, messages); err != nil {
		return nil, err
	}
	return a, nil
}

func (g *Gate) storeForge(ctx context.Context, t *target, in ForgeChangeIn, a *analysis) (changeID, reason string, err error) {
	by := store.Actor{Subject: in.Agent, Name: in.Agent, Kind: string(ops.ActorAgent), Via: string(ops.ViaAPI)}
	var blobs [4][]byte
	for i, v := range []any{nonNil(a.commits), nonNil(a.warnings), nonNil(a.totals), contract.ChangeHidden{Count: a.hidden.Count, Places: nonNil(a.hidden.Places)}} {
		if blobs[i], err = json.Marshal(v); err != nil {
			return "", "", err
		}
	}
	var id int64
	err = store.InTx(ctx, g.o.Pool, func(tx pgx.Tx) error {
		var state string
		var have *int64
		if err := tx.QueryRow(ctx, "SELECT state, change_id FROM approvals WHERE id = $1::bigint AND kind = 'forge' FOR UPDATE", in.ApprovalID).Scan(&state, &have); err != nil {
			return err
		}
		if state != string(contract.ApprovalPending) {
			reason = "the approval ended while the content was read"
			return nil
		}
		if have != nil {
			id = *have
			return nil
		}
		now, err := g.o.Clock.Now(ctx, tx)
		if err != nil {
			return err
		}
		title := cut(maskText(validText(strings.Join(strings.Fields(in.Title), " "))), maxSubject)
		err = tx.QueryRow(ctx, `INSERT INTO changes (session_id, run_id, agent, repository, repo_url, ref, base_sha, head_sha, upstream_sha, state, title,
			commits, warnings, additions, deletions, version, target_branch, created_at, updated_at, warning_totals, hidden, approval_id, forge)
			VALUES ($1, (SELECT id FROM runs WHERE session_id = $1 AND $1 <> '' ORDER BY id DESC LIMIT 1), $2, $3, $4, $5, $6, $7, '', 'pending', $8,
			$9, $10, $11, $12, 1, $13, $14, $14, $15, $16, $17::bigint, true) RETURNING id`,
			in.SessionID, in.Agent, t.name, t.key, "forge/"+in.ApprovalID, a.base, in.HeadSHA, title,
			blobs[0], blobs[1], a.additions, a.deletions, in.Base, now, blobs[2], blobs[3], in.ApprovalID).Scan(&id)
		if err != nil {
			return err
		}
		if err := storeFiles(ctx, tx, id, a.files); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE approvals SET change_id = $2 WHERE id = $1::bigint", in.ApprovalID, id); err != nil {
			return err
		}
		if _, err := g.output(ctx, g.repoFor(t.key).held(), "update-ref", heldRef(id), in.HeadSHA); err != nil {
			return err
		}
		return changeEvent(ctx, tx, by, id)
	})
	if err != nil || reason != "" {
		return "", reason, err
	}
	return strconv.FormatInt(id, 10), "", nil
}

// EndForge ends the change of a forge approval that is voided: superseded when it was replaced, stale when it expired.
func (g *Records) EndForge(ctx context.Context, tx pgx.Tx, by store.Actor, changeID string, state contract.ChangeState) error {
	id := parseID(changeID)
	now, err := g.o.Clock.Now(ctx, tx)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, "UPDATE changes SET state = $2, updated_at = $3 WHERE id = $1 AND forge AND state IN ('pending', 'approved')", id, string(state), now)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return changeEvent(ctx, tx, by, id)
}

// checks is the state of the checks of a commit at the forge, from one call: passed, failed, running or unknown.
func (g *Gate) checks(ctx context.Context, t *target, sha string) string {
	u, err := url.Parse(t.url)
	if err != nil {
		return "unknown"
	}
	cred, err := g.credential(ctx, t, t.object.Spec.ReadCredentialRef, "read")
	if err != nil {
		return "unknown"
	}
	if t.object.Spec.Forge == v1alpha1.ProviderGitLab {
		var c struct {
			Pipeline struct {
				Status string `json:"status"`
			} `json:"last_pipeline"`
		}
		if g.ask(ctx, cred, "https://"+u.Host+"/api/v4/projects/"+url.PathEscape(t.name)+"/repository/commits/"+url.PathEscape(sha), &c) != nil {
			return "unknown"
		}
		switch c.Pipeline.Status {
		case "success":
			return "passed"
		case "failed", "canceled":
			return "failed"
		case "pending", "running", "created", "waiting_for_resource", "preparing", "scheduled":
			return "running"
		}
		return "unknown"
	}
	api := "https://" + u.Host + "/api/v3"
	if u.Host == "github.com" {
		api = "https://api.github.com"
	}
	var c struct {
		State string `json:"state"`
		Total int    `json:"total_count"`
	}
	if g.ask(ctx, cred, api+"/repos/"+t.name+"/commits/"+url.PathEscape(sha)+"/status", &c) != nil || c.Total == 0 {
		return "unknown"
	}
	switch c.State {
	case "success":
		return "passed"
	case "failure", "error":
		return "failed"
	case "pending":
		return "running"
	}
	return "unknown"
}
