package gitgate

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

const (
	pollEvery  = 10 * time.Second
	cleanEvery = time.Hour
	// maxForwards is how many pushes to forges run at the same time.
	maxForwards = 4
	// maxPushTries is how often a push is tried while the forge does not answer.
	maxPushTries = 10
	// maxNoticeTries is how often a message to a session is tried.
	maxNoticeTries = 20
)

const sentText = " The Git LFS objects were sent to the forge before, and stay there."

var errKilled = errors.New("killed")

// toPush is what forward needs to know of a change.
type toPush struct {
	ID           int64
	State        string
	ApprovalID   *int64
	Agent        string
	SessionID    string
	Repository   string
	RepoURL      string
	Ref          string
	HeadSHA      string
	UpstreamSHA  string
	Force        bool
	PushAttempts int
	PushStarted  bool
}

// outcome of a try to push.
type outcome struct {
	// state is pushed, stale or failed; pushing means "try again".
	state    contract.ChangeState
	reason   string
	upstream string // what the forge has instead, for stale
	// forwarded says that this process pushed the head.
	forwarded bool
}

// forward is the only way to a forge. It pushes the approved commit of a change,
// and nothing else, when the change is approved, and records how that went.
//
// The state goes to pushing before the push and to its end after it. A process
// that dies between the two leaves pushing behind, and the next try looks at the
// forge first: when the commit is there, the push happened. tell is false when
// the caller answers the agent itself.
func (g *Gate) forward(ctx context.Context, id int64, tell bool) (contract.ChangeState, string, error) {
	if !g.claim(id) {
		return "", "", fmt.Errorf("change %d is being pushed already", id)
	}
	defer g.release(id)
	return g.forwardClaimed(ctx, id, tell)
}

func (g *Gate) forwardClaimed(ctx context.Context, id int64, tell bool) (contract.ChangeState, string, error) {
	var c toPush
	err := store.InTx(ctx, g.o.Pool, func(tx pgx.Tx) (err error) {
		c, err = store.One[toPush](ctx, tx, `SELECT id, state, approval_id, agent, session_id, repository, repo_url, ref, head_sha, upstream_sha, force, push_attempts, push_started_at IS NOT NULL AS push_started
			FROM changes WHERE id = $1 AND NOT forge AND state IN ('approved', 'pushing') FOR UPDATE`, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("change %d is not approved", id)
		}
		if err != nil || c.State == string(contract.ChangePushing) {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE changes SET state = 'pushing' WHERE id = $1", id); err != nil {
			return err
		}
		return changeEvent(ctx, tx, store.System, id)
	})
	if err != nil {
		return "", "", err
	}
	tryCtx, cancel := context.WithTimeout(ctx, g.limits.Time)
	defer cancel()
	out, err := g.pushToForge(tryCtx, c)
	if errors.Is(err, errKilled) {
		return "", "", err
	}
	if err != nil {
		g.log.WarnContext(ctx, "push to the forge", "change", id, "error", err)
		out = outcome{state: contract.ChangePushing, reason: cleanText(err.Error(), nil, maxErrorText)}
		if ctx.Err() != nil { // stopped, not failed
			return contract.ChangePushing, "", ctx.Err()
		}
		if c.PushAttempts+1 >= maxPushTries {
			out.state = contract.ChangeFailed
		}
	}
	// What happened at the forge is recorded even when the caller is gone.
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err := g.record(recordCtx, c, out, tell); err != nil {
		return "", "", fmt.Errorf("record push of change %d: %w", id, err)
	}
	g.log.InfoContext(ctx, "change", "change", id, "repository", c.Repository, "ref", c.Ref, "head", c.HeadSHA, "state", string(out.state), "reason", out.reason)
	return out.state, out.reason, nil
}

func (g *Gate) claim(id int64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.inFlight[id] {
		return false
	}
	g.inFlight[id] = true
	return true
}

func (g *Gate) release(id int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.inFlight, id)
}

// pushToForge returns an error when it is not known how the push went or when it
// may work later, else the outcome.
func (g *Gate) pushToForge(ctx context.Context, c toPush) (outcome, error) {
	t, err := g.find(ctx, c.RepoURL, c.Agent, c.SessionID)
	if e, ok := errors.AsType[*ops.Error](err); ok && e.Code == ops.CodeNotFound {
		return outcome{state: contract.ChangeFailed, reason: "there is no Repository object any more that lets " + c.Agent + " use it"}, nil
	}
	if err != nil {
		return outcome{}, err
	}
	r := g.repoFor(t.key)
	r.use.RLock()
	defer r.use.RUnlock()
	if err := g.refresh(ctx, t, r); err != nil {
		return outcome{}, err
	}
	if out, err := g.look(ctx, r, c); err != nil || out != nil {
		return deref(out), err
	}
	if c.PushStarted {
		reason := "the result of the earlier push is unknown: the gate stopped, or git lost the forge, while it ran, and the branch is not at the approved commit. " +
			"Look at the forge, then approve again to push or reject"
		if n, err := g.lfsCount(ctx, c.ID); err != nil {
			return outcome{}, err
		} else if n > 0 {
			reason += "." + sentText
		}
		return outcome{state: contract.ChangeFailed, reason: reason}, nil
	}
	// The rules may have changed since the push was held, and so may the default branch.
	branch, err := g.defaultBranch(ctx, r)
	if err != nil {
		return outcome{}, err
	}
	why := g.forbidden(t, branch, refUpdate{Old: c.UpstreamSHA, New: c.HeadSHA, Ref: c.Ref})
	what, ask := action(t.object.Spec.Gate, c.Agent, c.Ref)
	if why == "" && what == v1alpha1.GateRefuse {
		why = "a rule of this repository refuses this branch"
	}
	if why == "" && c.Force && !ask {
		why = "a rule of this repository does not hold force pushes of this branch any more"
	}
	if why == "" && c.Force {
		prot, err := g.protected(ctx, t, c.Ref)
		if err != nil {
			return outcome{}, err
		}
		if prot {
			why = "the forge reports this branch as protected"
		}
	}
	if why != "" {
		return outcome{state: contract.ChangeFailed, reason: why}, nil
	}
	if held, err := g.output(ctx, r.held(), "rev-parse", "--verify", "-q", heldRef(c.ID)); err != nil || held != c.HeadSHA {
		return outcome{state: contract.ChangeFailed, reason: "the gate does not have the approved commit any more"}, nil
	}
	cred, err := g.credential(ctx, t, t.object.Spec.WriteCredentialRef, "push to")
	if err != nil {
		return outcome{}, err
	}

	out, sent, err := g.lfsForward(ctx, t, r, c, cred)
	if err != nil || out != nil {
		return deref(out), err
	}
	if err := g.crashAt("before push"); err != nil {
		return outcome{}, err
	}
	if err := g.markStart(ctx, c.ID, true); err != nil {
		return outcome{}, err
	}
	if err := g.crashAt("started"); err != nil {
		return outcome{}, err
	}
	// The lease makes the forge refuse when the ref is not what it was when the
	// agent pushed; an empty one says that the ref must not exist.
	report, pushErr := g.outputWith(ctx, command{dir: r.held(), cred: cred, args: []string{"push", "--porcelain", "--no-verify", "--no-follow-tags",
		"--recurse-submodules=no", "--force-with-lease=" + c.Ref + ":" + c.UpstreamSHA, t.remote(), c.HeadSHA + ":" + c.Ref}})
	if err := g.crashAt("after push"); err != nil {
		return outcome{}, err
	}
	if pushErr == nil {
		return outcome{state: contract.ChangePushed, forwarded: true}, nil
	}
	if e, ok := errors.AsType[*gitError](pushErr); ok && !reachedForge(e.stderr) {
		if err := g.markStart(ctx, c.ID, false); err != nil {
			return outcome{}, errors.Join(pushErr, err)
		}
	}
	if err := g.refresh(ctx, t, r); err != nil {
		return outcome{}, errors.Join(pushErr, err)
	}
	if out, err := g.look(ctx, r, c); err != nil || out != nil {
		return deref(out), err
	}
	for _, line := range strings.Split(report, "\n") {
		if f := strings.SplitN(line, "\t", 3); len(f) == 3 && f[0] == "!" && strings.HasPrefix(f[2], "[remote rejected]") {
			why := strings.TrimSpace(strings.TrimPrefix(f[2], "[remote rejected]"))
			if e, ok := errors.AsType[*gitError](pushErr); ok {
				why += "\n" + remoteLines(e.stderr)
			}
			if sent {
				why += sentText
			}
			return outcome{state: contract.ChangeFailed, reason: cleanText(why, cred, maxErrorText)}, nil
		}
	}
	if sent {
		pushErr = fmt.Errorf("the Git LFS objects were sent to the forge, the branch push failed: %w", pushErr)
	}
	return outcome{}, pushErr
}

// markStart records that git is about to push, or that it did not get to the forge.
func (g *Gate) markStart(ctx context.Context, id int64, started bool) error {
	_, err := g.o.Pool.Exec(ctx, `UPDATE changes SET push_started_at = CASE WHEN $2 THEN now() END WHERE id = $1 AND state = 'pushing'`, id, started)
	return err
}

// reachedForge is false when git stopped before it sent anything: it asks for
// the refs first, and an error without a failed transfer comes from that.
func reachedForge(stderr string) bool {
	return strings.Contains(stderr, "RPC failed") || !strings.Contains(stderr, "unable to access") && !strings.Contains(stderr, "Authentication failed")
}

func deref(o *outcome) outcome {
	if o == nil {
		return outcome{}
	}
	return *o
}

func (g *Gate) crashAt(point string) error {
	if g.crash == nil {
		return nil
	}
	return g.crash(point)
}

// look compares the fresh mirror with what the change expects. It returns nil
// when the ref is as the agent saw it, so the push can go ahead.
func (g *Gate) look(ctx context.Context, r *repo, c toPush) (*outcome, error) {
	now, err := g.ref(ctx, r, c.Ref)
	if err != nil {
		return nil, err
	}
	if now != zeroSHA {
		there, err := g.yes(ctx, r.held(), "merge-base", "--is-ancestor", c.HeadSHA, now)
		if err != nil {
			return nil, err
		}
		if there {
			return &outcome{state: contract.ChangePushed}, nil
		}
	}
	if now == zeroSHA {
		now = ""
	}
	if now != c.UpstreamSHA {
		return &outcome{state: contract.ChangeStale, reason: "the branch moved on the forge", upstream: now}, nil
	}
	return nil, nil
}

// remoteLines keeps what the forge said of the stderr of git push.
func remoteLines(stderr string) string {
	var out []string
	for _, l := range strings.Split(stderr, "\n") {
		if s, ok := strings.CutPrefix(l, "remote:"); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return strings.Join(out, "\n")
}

// record stores the outcome and the message to the session.
func (g *Gate) record(ctx context.Context, c toPush, out outcome, tell bool) error {
	branch := strings.TrimPrefix(c.Ref, "refs/heads/")
	notice, upstream := "", c.UpstreamSHA
	switch out.state {
	case contract.ChangePushed:
		notice = fmt.Sprintf("Change %d is approved and pushed: %s of %s is at %s now. Go on, for example open the pull request.", c.ID, branch, c.Repository, c.HeadSHA)
	case contract.ChangeStale:
		upstream = out.upstream
		how := "Fetch, merge the branch of the forge into yours (no rebase, no force push) and push again."
		if c.Force {
			how = "Fetch, look at what was added to the branch, and push again."
		}
		notice = fmt.Sprintf("Change %d is approved, but the branch %s of %s moved on the forge since you pushed, so nothing was pushed. %s", c.ID, branch, c.Repository, how)
	}
	if !tell {
		notice = ""
	}
	return store.InTx(ctx, g.o.Pool, func(tx pgx.Tx) error {
		now, err := g.o.Clock.Now(ctx, tx)
		if err != nil {
			return err
		}
		if c.ApprovalID != nil { // before the change, as a decision does it
			if _, err := approval.Lock(ctx, tx, strconv.FormatInt(*c.ApprovalID, 10)); err != nil {
				return err
			}
		}
		var pushedAt, retry, noticeAfter *time.Time
		switch out.state {
		case contract.ChangePushed:
			pushedAt = &now
		case contract.ChangePushing:
			at := now.Add(backoff(c.PushAttempts))
			retry = &at
		}
		if notice != "" {
			noticeAfter = &now
		}
		tag, err := tx.Exec(ctx, `UPDATE changes SET state = $2, updated_at = $3, pushed_at = $4, push_after = $5, push_error = $6, push_attempts = push_attempts + 1, push_started_at = CASE WHEN $2 = 'pushing' THEN push_started_at END,
			upstream_sha = $7, notice = $8, notice_after = $9, forwarded = forwarded OR $10 WHERE id = $1 AND state = 'pushing'`,
			c.ID, string(out.state), now, pushedAt, retry, out.reason, upstream, notice, noticeAfter, out.forwarded)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errors.New("the change is not being pushed any more")
		}
		if out.state == contract.ChangeFailed && c.ApprovalID != nil {
			// A person sees the reason and can approve again once it is fixed, or reject.
			if err := approval.Reopen(ctx, tx, store.System, strconv.FormatInt(*c.ApprovalID, 10)); err != nil {
				return err
			}
		}
		return changeEvent(ctx, tx, store.System, c.ID)
	})
}

// backoff grows from 10 seconds to 5 minutes.
func backoff(tries int) time.Duration {
	return min(10*time.Second<<min(tries, 10), 5*time.Minute)
}

// rejection is the message that brings a reject back to the session.
func rejection(c contract.Change, comment string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Change %s (%s of %s) is rejected. Nothing was pushed.\n", c.ID, strings.TrimPrefix(c.Ref, "refs/heads/"), c.Repository)
	if comment != "" {
		fmt.Fprintf(&b, "\n%s\n", comment)
	}
	if len(c.Comments) > 0 {
		b.WriteString("\nReview comments:\n")
	}
	for _, r := range c.Comments {
		where := ""
		if r.Side == contract.SideOld {
			where = ", old version"
		}
		if r.Outdated {
			where += ", on your earlier push " + cut(r.HeadSHA, 12)
		}
		fmt.Fprintf(&b, "- %s:%d%s: %s\n", r.Path, r.Line, where, r.Body)
	}
	b.WriteString("\nChange what is asked for, commit on top and push the same branch again.")
	return b.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Run pushes approved changes, delivers messages and cleans up, until ctx ends.
// It starts with what a process that died has left. It returns an error when
// another gate took over.
func (g *Gate) Run(ctx context.Context) error {
	var work sync.WaitGroup
	defer work.Wait()
	slots := make(chan struct{}, maxForwards)
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	var cleaned time.Time
	for {
		if err := g.single.hold(ctx); errors.Is(err, errOther) {
			g.cancel()
			return err
		} else if err != nil {
			if ctx.Err() == nil {
				g.log.ErrorContext(ctx, "the lock of the database", "error", err)
			}
		} else {
			g.round(ctx, &work, slots, &cleaned)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-g.wakeup:
		case <-tick.C:
		}
	}
}

// round does what is due now.
func (g *Gate) round(ctx context.Context, work *sync.WaitGroup, slots chan struct{}, cleaned *time.Time) {
	if err := g.forwardDue(ctx, work, slots); err != nil && ctx.Err() == nil {
		g.log.ErrorContext(ctx, "look for approved changes", "error", err)
	}
	if err := g.notify(ctx); err != nil && ctx.Err() == nil {
		g.log.ErrorContext(ctx, "send messages to sessions", "error", err)
	}
	if time.Since(*cleaned) > cleanEvery || g.anyGarbage() {
		*cleaned = time.Now()
		if err := g.clean(ctx); err != nil && ctx.Err() == nil {
			g.log.ErrorContext(ctx, "clean up", "error", err)
		}
	}
}

func (g *Gate) forwardDue(ctx context.Context, work *sync.WaitGroup, slots chan struct{}) error {
	now, err := g.o.Clock.Now(ctx, g.o.Pool)
	if err != nil {
		return err
	}
	rows, err := g.o.Pool.Query(ctx, `SELECT id FROM changes WHERE NOT forge AND state IN ('approved', 'pushing') AND coalesce(push_after, $1) <= $1 ORDER BY push_after, id LIMIT 100`, now)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if !g.claim(id) {
			continue // in flight
		}
		select {
		case slots <- struct{}{}:
		default:
			g.release(id)
			return nil // all busy; whoever ends wakes the loop
		}
		work.Go(func() {
			_, _, err := g.forwardClaimed(ctx, id, true)
			g.release(id)
			<-slots
			if err == nil {
				g.wake() // for the message, and for changes that had no slot
			} else if ctx.Err() == nil {
				g.log.ErrorContext(ctx, "push an approved change", "change", id, "error", err)
			}
		})
	}
	return nil
}

// notice is a message that is due.
type notice struct {
	ID          int64
	SessionID   string
	State       string
	Notice      string
	NoticeTries int
}

// notify sends the messages that are due.
func (g *Gate) notify(ctx context.Context) error {
	now, err := g.o.Clock.Now(ctx, g.o.Pool)
	if err != nil {
		return err
	}
	due, err := store.Many[notice](ctx, g.o.Pool, `SELECT id, session_id, state, notice, notice_tries FROM changes
		WHERE notice_after <= $1 ORDER BY notice_after, id LIMIT 100`, now)
	if err != nil {
		return err
	}
	for _, n := range due {
		err := g.o.Sessions.Tell(ctx, n.SessionID, fmt.Sprintf("change/%d/%s", n.ID, n.State), n.Notice)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var after *time.Time
		if err != nil {
			g.log.WarnContext(ctx, "message to a session", "change", n.ID, "session", n.SessionID, "error", err)
			e, ok := errors.AsType[*ops.Error](err)
			if n.NoticeTries+1 < maxNoticeTries && (!ok || e.Retryable) {
				at := now.Add(backoff(n.NoticeTries))
				after = &at
			}
		}
		if _, err := g.o.Pool.Exec(ctx, "UPDATE changes SET notice_after = $2, notice_tries = notice_tries + 1 WHERE id = $1", n.ID, after); err != nil {
			return err
		}
	}
	return nil
}
