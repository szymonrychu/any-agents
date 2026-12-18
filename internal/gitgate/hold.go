package gitgate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

// judge decides what happens to one pushed ref. Its objects are stored already.
func (g *Gate) judge(ctx context.Context, p push, u refUpdate) (verdict, error) {
	branch, err := g.defaultBranch(ctx, p.repo)
	if err != nil {
		return verdict{}, err
	}
	if why := g.forbidden(p.target, branch, u); why != "" {
		return refused(u.Ref, "%s", why), nil
	}
	what, ask := action(p.target.object.Spec.Gate, p.agent.String(), u.Ref)
	if what == v1alpha1.GateRefuse {
		return refused(u.Ref, "a rule of this repository refuses this branch"), nil
	}
	upstream, err := g.ref(ctx, p.repo, u.Ref)
	if err != nil {
		return verdict{}, err
	}
	if upstream != u.Old {
		return refused(u.Ref, "fetch first: the branch moved"), nil
	}
	if upstream == u.New {
		return refused(u.Ref, "the forge has this commit already"), nil
	}
	a, err := g.analyse(ctx, p, u, upstream, ask)
	if err != nil {
		return verdict{}, err
	}
	if a.refuse != "" {
		return refused(u.Ref, "%s", a.refuse), nil
	}
	if a.force { // nothing lets a force push pass without a person
		what = v1alpha1.GateHold
	}
	id, why, err := g.store(ctx, p, u, upstream, a, what)
	if err != nil {
		return verdict{}, err
	}
	if why != "" {
		return refused(u.Ref, "%s", why), nil
	}
	if what != v1alpha1.GateAllow {
		return verdict{Ref: u.Ref, Reason: fmt.Sprintf("held for approval: change %d", id), kept: id,
			Note: fmt.Sprintf("Change %d waits for a person. Nothing is wrong: do not push again, end your turn. You get a message when it is decided.", id)}, nil
	}
	state, reason, err := g.forward(ctx, id, false)
	switch {
	case err != nil:
		return verdict{}, err
	case state == contract.ChangePushed:
		return verdict{Ref: u.Ref, OK: true, kept: id}, nil
	case state == contract.ChangeStale:
		return verdict{Ref: u.Ref, Reason: "fetch first: the branch moved", kept: id}, nil
	case state == contract.ChangeFailed:
		return verdict{Ref: u.Ref, Reason: "the forge refused it: " + oneLine(reason), kept: id}, nil
	}
	return verdict{Ref: u.Ref, kept: id,
		Reason: fmt.Sprintf("the forge does not answer, change %d is pushed as soon as it does; you get a message", id)}, nil
}

// waiting is a change of the same ref that has not been decided.
type waiting struct {
	ID          int64
	ApprovalID  *int64
	SessionID   string
	Agent       string
	HeadSHA     string
	UpstreamSHA string
	Version     int
	ThreadID    *int64
}

// store keeps the pushed head and records the change, with an approval when a
// person has to decide. The same push again returns the change there is; a newer
// one of the same session replaces the change that waits, and one of any other
// session is refused with why. A change that is decided already is left alone.
func (g *Gate) store(ctx context.Context, p push, u refUpdate, upstream string, a *analysis, what v1alpha1.GateAction) (id int64, why string, err error) {
	by := store.Actor{Subject: p.agent.String(), Name: p.agent.String(), Kind: string(ops.ActorAgent), Via: string(ops.ViaAPI)}
	commits, err := json.Marshal(nonNil(a.commits))
	if err != nil {
		return 0, "", err
	}
	warnings, err := json.Marshal(nonNil(a.warnings))
	if err != nil {
		return 0, "", err
	}
	totals, err := json.Marshal(nonNil(a.totals))
	if err != nil {
		return 0, "", err
	}
	hidden, err := json.Marshal(contract.ChangeHidden{Count: a.hidden.Count, Places: nonNil(a.hidden.Places)})
	if err != nil {
		return 0, "", err
	}
	lost, err := json.Marshal(contract.ChangeLost{Count: a.lost.Count, Foreign: a.lost.Foreign, Commits: nonNil(a.lost.Commits)})
	if err != nil {
		return 0, "", err
	}
	seen := upstream
	if seen == zeroSHA {
		seen = ""
	}
	err = store.InTx(ctx, g.o.Pool, func(tx pgx.Tx) error {
		if err := store.Lock(ctx, tx, "push:"+p.target.key+" "+u.Ref); err != nil {
			return err
		}
		now, err := g.o.Clock.Now(ctx, tx)
		if err != nil {
			return err
		}
		old, err := g.waiting(ctx, tx, p.target.key, u.Ref)
		if err != nil {
			return err
		}
		version, thread := 1, (*int64)(nil)
		for _, w := range old {
			if w.SessionID != p.agent.SessionID {
				why = "this branch has a change waiting for approval"
				if w.Agent == p.agent.String() {
					why = fmt.Sprintf("change %d of another session of yours is waiting for approval on this branch, push another branch", w.ID)
				}
				return nil
			}
			if what == v1alpha1.GateHold && w.HeadSHA == u.New && w.UpstreamSHA == seen && len(old) == 1 {
				id = w.ID
				return nil
			}
			version, thread = w.Version+1, w.ThreadID
		}
		state, after := contract.ChangePending, (*time.Time)(nil)
		if what == v1alpha1.GateAllow {
			// The caller pushes it now; Run only takes over when this process dies.
			later := now.Add(g.limits.Time)
			state, after = contract.ChangeApproved, &later
		}
		for _, w := range old {
			if _, err := tx.Exec(ctx, "UPDATE changes SET state = 'superseded', updated_at = $2 WHERE id = $1", w.ID, now); err != nil {
				return err
			}
		}
		err = tx.QueryRow(ctx, `INSERT INTO changes (session_id, run_id, agent, repository, repo_url, ref, base_sha, head_sha, upstream_sha, state, title,
			commits, warnings, additions, deletions, version, thread_id, target_branch, created_at, updated_at, push_after, warning_totals, hidden, force, lost)
			VALUES ($1, (SELECT id FROM runs WHERE session_id = $1 ORDER BY id DESC LIMIT 1), $2, $3, $4, $5, $6, $7, $8, $9, $10,
			$11, $12, $13, $14, $15, $16, $17, $18, $18, $19, $20, $21, $22, $23) RETURNING id`,
			p.agent.SessionID, by.Subject, p.target.name, p.target.key, u.Ref, a.base, u.New, seen, string(state), a.title,
			commits, warnings, a.additions, a.deletions, version, thread, a.target, now, after, totals, hidden, a.force, lost).Scan(&id)
		if err != nil {
			return fmt.Errorf("store change: %w", err)
		}
		if err := storeFiles(ctx, tx, id, a.files); err != nil {
			return err
		}
		if err := storeObjects(ctx, tx, id, filepath.Base(p.repo.dir), a.lfs); err != nil {
			return err
		}
		if what != v1alpha1.GateAllow {
			ap, err := approval.Create(ctx, tx, g.o.Clock, by, approval.Request{Kind: contract.ApprovalPush, SessionID: p.agent.SessionID,
				Title: a.title, ChangeID: strconv.FormatInt(id, 10)})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "UPDATE changes SET approval_id = $2::bigint WHERE id = $1", id, ap.ID); err != nil {
				return err
			}
		}
		// The ref comes before the commit: a change never exists without its content.
		// One that is left without a change is removed by the clean-up.
		if _, err := g.output(ctx, p.repo.held(), "update-ref", heldRef(id), u.New); err != nil {
			return err
		}
		for _, w := range old {
			if w.ApprovalID != nil {
				if err := approval.Close(ctx, tx, g.o.Clock, by, strconv.FormatInt(*w.ApprovalID, 10), contract.ApprovalSuperseded); err != nil {
					return err
				}
			}
			if err := changeEvent(ctx, tx, by, w.ID); err != nil {
				return err
			}
		}
		return changeEvent(ctx, tx, by, id)
	})
	return id, why, err
}

// waiting locks the undecided changes of a ref. Their approvals are locked
// first, as a decision does it: whoever comes second sees what the first one did.
func (g *Gate) waiting(ctx context.Context, tx pgx.Tx, url, ref string) ([]waiting, error) {
	const open = " FROM changes WHERE repo_url = $1 AND ref = $2 AND state IN ('pending', 'failed') AND approval_id IS NOT NULL"
	if _, err := tx.Exec(ctx, "SELECT id FROM approvals WHERE id IN (SELECT approval_id"+open+") ORDER BY id FOR UPDATE", url, ref); err != nil {
		return nil, err
	}
	return store.Many[waiting](ctx, tx, "SELECT id, approval_id, session_id, agent, head_sha, upstream_sha, version, coalesce(thread_id, id) AS thread_id"+open+" ORDER BY id FOR UPDATE", url, ref)
}

func storeFiles(ctx context.Context, tx pgx.Tx, id int64, files []contract.ChangeFile) error {
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"change_files"},
		[]string{"change_id", "position", "path", "old_path", "status", "additions", "deletions", "binary", "generated", "too_large", "lfs_old_size", "lfs_new_size"},
		pgx.CopyFromSlice(len(files), func(i int) ([]any, error) {
			f := files[i]
			sizes := lfsSizes{}
			if f.LFS != nil {
				sizes = lfsSizes{f.LFS.OldSize, f.LFS.NewSize}
			}
			return []any{id, i, f.Path, f.OldPath, string(f.Status), f.Additions, f.Deletions, f.Binary, f.Generated, f.TooLarge, sizes.Old, sizes.New}, nil
		}))
	if err != nil {
		return fmt.Errorf("store files: %w", err)
	}
	return nil
}

func storeObjects(ctx context.Context, tx pgx.Tx, id int64, repo string, objects []lfsObject) error {
	_, err := tx.CopyFrom(ctx, pgx.Identifier{"change_lfs"}, []string{"change_id", "repo", "oid", "size"},
		pgx.CopyFromSlice(len(objects), func(i int) ([]any, error) { return []any{id, repo, objects[i].OID, objects[i].Size}, nil }))
	if err != nil {
		return fmt.Errorf("store LFS objects: %w", err)
	}
	return nil
}

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// Decide implements approval.Decider: it records the decision. Run, or whoever
// comes first, then carries it out from the record.
func (g *Records) Decide(ctx context.Context, tx pgx.Tx, a contract.Approval, in contract.ApprovalDecideIn) error {
	return g.decide(ctx, tx, a, in, false)
}

// DecideForge records the decision on the content of a held pull request or merge request: the same
// checks as for a push, and nothing is ever pushed.
func (g *Records) DecideForge(ctx context.Context, tx pgx.Tx, a contract.Approval, in contract.ApprovalDecideIn) error {
	return g.decide(ctx, tx, a, in, true)
}

func (g *Records) decide(ctx context.Context, tx pgx.Tx, a contract.Approval, in contract.ApprovalDecideIn, forge bool) error {
	actor, _ := ops.ActorFrom(ctx)
	if actor.Kind != ops.ActorPerson && actor.Kind != ops.ActorHelper { // the approval service checked it; a push is worth a second look
		return ops.Forbidden("only a person or their helper may decide a push")
	}
	// The lock comes before the read: a review comment that is being stored is either
	// in what is read here, or it finds a change that is decided. Whoever locks both
	// an approval and its change locks the approval first.
	var waitsSince time.Time
	err := tx.QueryRow(ctx, "SELECT updated_at FROM changes WHERE id = $1::bigint AND approval_id = $2::bigint FOR UPDATE", a.ChangeID, a.ID).Scan(&waitsSince)
	if errors.Is(err, pgx.ErrNoRows) {
		return ops.NotFound("the change of this approval does not exist")
	}
	if err != nil {
		return err
	}
	list, err := load(ctx, tx, actor.Subject, "c.id = $1::bigint", a.ChangeID)
	if err != nil {
		return err
	}
	c := list[0]
	if c.State != contract.ChangePending && c.State != contract.ChangeFailed {
		return ops.Conflict("the change is already "+string(c.State), c)
	}
	now, err := g.o.Clock.Now(ctx, tx)
	if err != nil {
		return err
	}
	if waitsSince.Before(now.Add(-g.o.Retention)) { // the clean-up has not come by yet
		return ops.Conflict("the change expired: nobody decided it in time, the agent has to push again", c)
	}
	approve := in.Decision == contract.DecisionApprove
	if approve && in.ExpectedHead == "" {
		return ops.Invalid("expected_head is required to approve a push: the head_sha you reviewed")
	}
	if in.ExpectedHead != "" && in.ExpectedHead != c.HeadSHA {
		return ops.Conflict("the change has another head than the one you reviewed", c)
	}
	if approve && c.Hidden.Count > 0 && !in.AcknowledgeHidden {
		return ops.Conflict(fmt.Sprintf("parts of this change are hidden (%d), because they look like secrets or are too large to be searched, so nobody can read all that is pushed: "+
			"look at hidden.places, then approve with acknowledge_hidden: true or reject", c.Hidden.Count), c)
	}
	if approve && c.Lost.Count > 0 && !in.AcknowledgeLost {
		return ops.Conflict(fmt.Sprintf("this force push takes %d commits off the branch, %d of them did not come through the gate from the agent: "+
			"look at lost.commits and the range diff, then approve with acknowledge_lost: true or reject", c.Lost.Count, c.Lost.Foreign), c)
	}
	switch {
	case forge && approve:
		_, err = tx.Exec(ctx, `UPDATE changes SET state = 'approved', updated_at = $2 WHERE id = $1::bigint`, c.ID, now)
	case forge:
		_, err = tx.Exec(ctx, `UPDATE changes SET state = 'rejected', updated_at = $2 WHERE id = $1::bigint`, c.ID, now)
	case approve:
		_, err = tx.Exec(ctx, `UPDATE changes SET state = 'approved', updated_at = $2, push_after = $2, push_attempts = 0, push_error = ''
			WHERE id = $1::bigint`, c.ID, now)
	default:
		_, err = tx.Exec(ctx, `UPDATE changes SET state = 'rejected', updated_at = $2, notice = $3, notice_after = $2 WHERE id = $1::bigint`,
			c.ID, now, rejection(c, in.Comment))
	}
	if err != nil {
		return err
	}
	return changeEvent(ctx, tx, approval.StoreActor(actor), parseID(c.ID))
}

// Decided implements approval.Decider.
func (g *Gate) Decided(contract.Approval) { g.wake() }

// parseID returns 0, which no row has, for a text that is not an id.
func parseID(s string) int64 {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// changeEvent writes change.updated with the change as it is in tx.
func changeEvent(ctx context.Context, tx pgx.Tx, by store.Actor, id int64) error {
	list, err := load(ctx, tx, "", "c.id = $1", id)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errors.New("change event: no such change")
	}
	_, err = store.AppendEvent(ctx, tx, store.NewEvent{Type: "change.updated", Subject: store.Subject{Kind: "change", ID: list[0].ID}, Actor: &by, Data: list[0]})
	return err
}
