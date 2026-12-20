// Package forgecalls lets an agent open or merge a pull request or merge request only after a person approved
// exactly that call.
//
// The proxy that holds the forge credentials asks Check before it forwards such a call: allow, held (an
// approval of kind forge exists, the agent repeats the call after a person approved it) or refused. An
// approval counts for one call with the same digest of agent, server, tool and canonical arguments, once,
// and while its head commit at the forge is the one the person saw. The gate reads the forge and keeps
// the content of the pull request as a change, which the pages show like a held push.
//
// The caller must call the tool only on HTTP 200 with result allow. Every other answer, every error and every
// answer it cannot read means do not call; errors carry result refused too.
//
// New(Options) returns the Service: Check, Handler (POST /forge/check, for ServiceAccounts that Reviewer
// confirms), Decide (the approval.Decider of kind forge) and Run (expires approvals; run it as a loop of the
// leader). Settings: ServiceAccounts (empty: off), Tools, Expire (default 24h).
package forgecalls

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/approval"
	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/gitgate"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/signin"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

const (
	DefaultExpire = 24 * time.Hour
	maxBody       = 1 << 20
	maxTitle      = 300
	maxText       = 4000
	sweepEvery    = time.Minute
)

// DefaultTools are held when the setting does not say otherwise.
var DefaultTools = []string{"create_pull_request", "merge_pull_request", "create_merge_request", "merge_merge_request"}

// Gate is the part of the push gate that reads the forge.
type Gate interface {
	ForgeHeadGet(ctx context.Context, in gitgate.HeadIn) (gitgate.Head, error)
	ForgeChange(ctx context.Context, in gitgate.ForgeChangeIn) (gitgate.ForgeChangeOut, error)
}

// Reviewer confirms a ServiceAccount token for the audience of this operation and returns the username.
type Reviewer interface {
	Review(ctx context.Context, token string) (username string, err error)
}

type Options struct {
	Pool  *pgxpool.Pool
	Clock *store.Clock
	Gate  Gate
	// Changes ends and decides the content that the gate keeps.
	Changes  *gitgate.Records
	Reviewer Reviewer
	// Actors resolves the actorJwt in the header X-Actor-Token to its agent and session; without it that header is refused.
	Actors signin.AgentResolver
	// ServiceAccounts are the callers, as namespace/name; empty switches the operation off.
	ServiceAccounts []string
	ProjectOf       func(agent string) string
	Tools           []string
	Expire          time.Duration
}

// Request is what the proxy asks.
type Request struct {
	Agent     string          `json:"agent"`
	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Session   string          `json:"-"`
}

// Answer is allow, held (ID, Text for the agent) or refused (Text).
type Answer struct {
	Result string `json:"result"`
	ID     string `json:"id,omitempty"`
	Text   string `json:"text,omitempty"`
}

type Service struct {
	o    Options
	held map[string]bool
}

var _ approval.Decider = (*Service)(nil)

var proxy = store.Actor{Subject: "forge-proxy", Name: "forge proxy", Kind: "system"}

func New(o Options) (*Service, error) {
	if o.Pool == nil || o.Gate == nil || o.Changes == nil {
		return nil, errors.New("forgecalls: Pool, Gate and Changes are required")
	}
	if o.ProjectOf == nil {
		o.ProjectOf = func(string) string { return "default" }
	}
	if len(o.Tools) == 0 {
		o.Tools = DefaultTools
	}
	if o.Expire <= 0 {
		o.Expire = DefaultExpire
	}
	s := &Service{o: o, held: map[string]bool{}}
	for _, t := range o.Tools {
		if _, ok := shapes[t]; !ok {
			return nil, fmt.Errorf("forgecalls: the tool %q has no known shape of arguments", t)
		}
		s.held[t] = true
	}
	return s, nil
}

func (s *Service) Enabled() bool { return len(s.o.ServiceAccounts) > 0 }

func clean(s string, limit int, oneLine bool) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "�")
	if oneLine {
		s = strings.Join(strings.Fields(s), " ")
	}
	s = transcript.Mask(strings.TrimSpace(s))
	if len(s) > limit {
		for limit > 0 && !utf8.RuneStart(s[limit]) {
			limit--
		}
		s = s[:limit]
	}
	return s
}

func refused(format string, a ...any) Answer {
	return Answer{Result: "refused", Text: fmt.Sprintf(format, a...)}
}

type headState struct {
	sha, title, link, base, repository, refusal string
	missing                                     bool
}

type found struct {
	ID         int64
	State      string
	Until      *time.Time `db:"forge_until"`
	HeadSHA    string     `db:"head_sha"`
	Base       string     `db:"base"`
	ChangeID   *int64     `db:"change_id"`
	Comment    string
	Approvable bool
}

const lookup = `SELECT id, state, forge_until, coalesce(forge->>'head_sha', '') AS head_sha, coalesce(forge->>'base', '') AS base, change_id, comment, coalesce((forge->>'approvable')::boolean, false) AS approvable
	FROM approvals WHERE kind = 'forge' AND forge_digest = $1 AND forge_used_at IS NULL AND state IN ('pending', 'approved', 'rejected') AND forge_until > $2
	ORDER BY id DESC LIMIT 1 FOR UPDATE`

// Check answers the proxy.
func (s *Service) Check(ctx context.Context, r Request) (Answer, error) {
	if !s.held[r.Tool] {
		return Answer{Result: "allow"}, nil
	}
	ns, name, ok := strings.Cut(r.Agent, "/")
	if !ok || ns == "" || name == "" || strings.Contains(name, "/") {
		return refused("the agent must be namespace/name"), nil
	}
	args, err := decode(r.Arguments)
	if err != nil {
		return refused("%s", err.Error()), nil
	}
	sh := shapes[r.Tool]
	c, err := sh.parse(args)
	if err == nil {
		err = sh.fill(args, &c)
	}
	if err == nil && (len(c.title) > maxTitle || len(c.text) > maxText || len(c.head) > maxTitle || len(c.base) > maxTitle) {
		err = fmt.Errorf("a title or text is longer than what a person is shown (%d and %d bytes)", maxTitle, maxText)
	}
	if err != nil {
		return refused("this call is not in the shape that can be approved: %s", err.Error()), nil
	}
	c.action, c.provider = sh.action, sh.provider
	canonical, _ := json.Marshal(args)
	sum := sha256.Sum256([]byte(strings.Join([]string{r.Agent, r.Server, r.Tool, string(canonical)}, "\x00")))
	digest := hex.EncodeToString(sum[:])

	head := s.readHead(ctx, r.Agent, r.Session, sh.provider, c)
	if head.refusal != "" {
		return refused("%s", head.refusal), nil
	}
	if head.repository != "" {
		c.repository = head.repository
	}
	if c.action == merge {
		c.base = head.base
		switch {
		case head.sha != "" && !strings.EqualFold(c.expect, head.sha):
			return refused("a merge must carry %s with the head commit that a person is shown: send %s=%s", sh.expectKey, sh.expectKey, head.sha), nil
		case head.sha == "" && c.expect == "":
			return refused("a merge must carry %s with the head commit of the %s", sh.expectKey, requestName(sh.provider)), nil
		}
	}
	key := strings.ToLower(strings.Join([]string{r.Agent, sh.provider, c.repository, strconv.FormatInt(c.number, 10), c.head, c.base}, "|"))
	if head.missing {
		if c.action == merge {
			return refused("the forge has no such %s: check the number", requestName(sh.provider)), nil
		}
		return refused("the branch %s is not at the forge: push it and let the push be approved first", c.head), nil
	}
	if c.action == merge && head.title != "" {
		c.title = head.title
	}

	var out Answer
	var todo *created
	err = store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		todo = nil
		if err := store.Lock(ctx, tx, "forge:"+key); err != nil {
			return err
		}
		now, err := s.o.Clock.Now(ctx, tx)
		if err != nil {
			return err
		}
		old, err := store.One[found](ctx, tx, lookup, digest, now)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			moved := old.HeadSHA != head.sha && (c.action == merge || old.HeadSHA != "") || c.action == merge && old.Base != head.base
			switch {
			case old.State == "rejected":
				out = refused("A person refused this call: %s%s", reason(old.Comment), s.comments(ctx, tx, old.ChangeID))
				return nil
			case !moved && old.State == "approved":
				return s.use(ctx, tx, old.ID, &out)
			case !moved:
				out = heldAnswer(old.ID, !old.Approvable)
				if old.ChangeID == nil && old.HeadSHA != "" {
					todo = &created{id: old.ID, call: c, head: head, key: key}
				}
				return nil
			}
			if err := s.void(ctx, tx, old.ID, old.ChangeID, contract.ApprovalSuperseded, contract.ChangeSuperseded); err != nil {
				return err
			}
		}
		id, err := s.create(ctx, tx, r, sh, c, head, digest, key, now)
		if err != nil {
			return err
		}
		out = heldAnswer(id, head.sha == "")
		if head.sha != "" {
			todo = &created{id: id, call: c, head: head, key: key}
		}
		return nil
	})
	if err != nil {
		return Answer{}, err
	}
	if todo != nil {
		s.makeChange(ctx, r.Agent, r.Session, sh.provider, todo)
	}
	return out, nil
}

// comments are the line comments of the person on the change, for the agent that is refused.
func (s *Service) comments(ctx context.Context, tx pgx.Tx, change *int64) string {
	if change == nil {
		return ""
	}
	list, err := store.Many[struct {
		Path string `db:"path"`
		Line int    `db:"line"`
		Body string `db:"body"`
	}](ctx, tx, "SELECT path, line, body FROM change_comments WHERE change_id = $1 AND deleted_at IS NULL ORDER BY id LIMIT 20", *change)
	if err != nil || len(list) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nReview comments:\n")
	for _, c := range list {
		fmt.Fprintf(&b, "- %s:%d: %s\n", clean(c.Path, 200, true), c.Line, clean(c.Body, 500, true))
	}
	return b.String()
}

func requestName(provider string) string {
	if provider == "gitlab" {
		return "merge request"
	}
	return "pull request"
}

func reason(comment string) string {
	if strings.TrimSpace(comment) == "" {
		return "no reason was given."
	}
	return clean(comment, 1000, false)
}

func heldAnswer(id int64, unapprovable bool) Answer {
	text := fmt.Sprintf("This call waits for a person (approval %d). Do not retry in a loop: tell the person, and repeat exactly this call once it is approved.", id)
	if unapprovable {
		text = fmt.Sprintf("This call is held (approval %d) but cannot be approved yet: the head commit or the content is not known. Repeat the call later.", id)
	}
	return Answer{Result: "held", ID: strconv.FormatInt(id, 10), Text: text}
}

func (s *Service) projectOf(ctx context.Context, agent, session string) string {
	project := s.o.ProjectOf(agent)
	if project != "global" {
		return project
	}
	var bound *string
	if err := s.o.Pool.QueryRow(ctx, "SELECT project_id FROM sessions WHERE id = $1", session).Scan(&bound); err != nil || bound == nil || *bound == "" {
		return "global"
	}
	return *bound
}

func (s *Service) readHead(ctx context.Context, agent, session, provider string, c call) headState {
	in := gitgate.HeadIn{Agent: agent, Session: session, Provider: provider, Repository: c.repository, Number: c.number, Branch: c.head}
	h, err := s.o.Gate.ForgeHeadGet(ctx, in)
	if e, ok := errors.AsType[*ops.Error](err); ok && e.Code == ops.CodeNotFound {
		return headState{refusal: "no Repository object lets this agent use " + clean(c.repository, 200, true) + ": the call is not possible"}
	}
	switch {
	case err != nil:
		return headState{}
	case h.Project != s.projectOf(ctx, agent, session):
		return headState{refusal: "the repository " + clean(c.repository, 200, true) + " is not in the project of this agent"}
	case !h.Found:
		return headState{missing: true}
	}
	return headState{sha: h.SHA, title: h.Title, link: h.Link, base: h.Base, repository: h.Repository}
}

type created struct {
	id   int64
	call call
	head headState
	key  string
}

func (s *Service) create(ctx context.Context, tx pgx.Tx, r Request, sh shape, c call, head headState, digest, key string, now time.Time) (int64, error) {
	siblings, err := store.Many[struct {
		ID       int64  `db:"id"`
		ChangeID *int64 `db:"change_id"`
	}](ctx, tx, `SELECT id, change_id FROM approvals WHERE kind = 'forge' AND forge_key = $1 AND state = 'pending' AND forge_used_at IS NULL FOR UPDATE`, key)
	if err != nil {
		return 0, err
	}
	for _, o := range siblings {
		if err := s.void(ctx, tx, o.ID, o.ChangeID, contract.ApprovalSuperseded, contract.ChangeSuperseded); err != nil {
			return 0, err
		}
	}
	ns, name, _ := strings.Cut(r.Agent, "/")
	approvable, note := true, ""
	if head.sha == "" {
		note = "The head commit is not known: the gate could not read it at the forge."
		approvable = false
	}
	call := &contract.ForgeCall{Agent: contract.AgentRef{Namespace: ns, Name: name}, Server: clean(r.Server, 100, true), Tool: r.Tool, Action: c.action,
		Repository: c.repository, Head: clean(c.head, maxTitle, true), Base: clean(c.base, maxTitle, true), Title: clean(c.title, maxTitle, true),
		Text: clean(c.text, maxText, false), Options: c.options, Link: head.link, HeadSHA: head.sha, Approvable: approvable, Note: note, Checks: "unknown"}
	if c.number > 0 {
		call.Number = strconv.FormatInt(c.number, 10)
	}
	verb := "Open"
	if c.action == merge {
		verb = "Merge"
	}
	what := fmt.Sprintf("%s %s of %s: %s", verb, requestName(shapes[r.Tool].provider), c.repository, call.Title)
	ap, err := approval.Create(ctx, tx, s.o.Clock, proxy, approval.Request{Kind: contract.ApprovalForge, SessionID: s.sessionOf(ctx, tx, r), Title: what, Forge: call})
	if err != nil {
		return 0, err
	}
	id, _ := strconv.ParseInt(ap.ID, 10, 64)
	_, err = tx.Exec(ctx, "UPDATE approvals SET forge_digest = $2, forge_key = $3, forge_until = $4 WHERE id = $1", id, digest, key, now.Add(s.o.Expire))
	return id, err
}

func (s *Service) sessionOf(ctx context.Context, tx pgx.Tx, r Request) string {
	if r.Session != "" {
		return r.Session
	}
	return s.session(ctx, tx, r.Agent)
}

// session is the one running session of the agent, empty when there are none or several.
func (s *Service) session(ctx context.Context, tx pgx.Tx, agent string) string {
	list, err := store.Many[struct {
		Session string `db:"session_id"`
	}](ctx, tx, `SELECT DISTINCT session_id FROM runs WHERE agent = $1 AND session_id <> '' AND state IN ('starting', 'running', 'waiting_approval', 'waiting_input', 'recovering')`, agent)
	if err != nil || len(list) != 1 {
		return ""
	}
	return list[0].Session
}

func (s *Service) void(ctx context.Context, tx pgx.Tx, id int64, change *int64, state contract.ApprovalState, changeState contract.ChangeState) error {
	if err := approval.Void(ctx, tx, s.o.Clock, proxy, strconv.FormatInt(id, 10), state); err != nil {
		return err
	}
	if change == nil {
		return nil
	}
	return s.o.Changes.EndForge(ctx, tx, proxy, strconv.FormatInt(*change, 10), changeState)
}

// use takes the approval for this one call.
func (s *Service) use(ctx context.Context, tx pgx.Tx, id int64, out *Answer) error {
	now, err := s.o.Clock.Now(ctx, tx)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, "UPDATE approvals SET forge_used_at = $2 WHERE id = $1 AND state = 'approved' AND forge_used_at IS NULL", id, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		*out = heldAnswer(id, false)
		return nil
	}
	a, err := approval.Lock(ctx, tx, strconv.FormatInt(id, 10))
	if err != nil {
		return err
	}
	if _, err := store.AppendEvent(ctx, tx, store.NewEvent{Type: "approval.decided", Subject: store.Subject{Kind: "approval", ID: a.ID}, Actor: &proxy, Data: a}); err != nil {
		return err
	}
	*out = Answer{Result: "allow"}
	return nil
}

// makeChange has the gate keep the content of the pull request; what it says goes on the approval.
func (s *Service) makeChange(ctx context.Context, agent, session, provider string, m *created) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	base := m.call.base
	if m.call.action == merge {
		base = m.head.base
	}
	res, err := s.o.Gate.ForgeChange(ctx, gitgate.ForgeChangeIn{Agent: agent, SessionID: session, Provider: provider, Repository: m.call.repository, ApprovalID: strconv.FormatInt(m.id, 10),
		HeadSHA: m.head.sha, Base: base, Title: m.call.title})
	note := ""
	switch {
	case err != nil:
		note = "The content of the " + requestName(provider) + " could not be read: the gate did not answer."
	case res.Reason != "":
		note = "The content of the " + requestName(provider) + " cannot be shown: " + clean(res.Reason, 300, true) + "."
	}
	checks := res.Checks
	if checks == "" {
		checks = "unknown"
	}
	_, _ = s.o.Pool.Exec(ctx, `UPDATE approvals SET forge = forge || jsonb_build_object('checks', $2::text, 'note', $3::text,
		'approvable', (forge->>'approvable')::boolean AND ($4 OR $3 = '')) WHERE id = $1 AND state = 'pending'`, m.id, checks, note, m.call.action != merge)
}

// Decide implements approval.Decider.
func (s *Service) Decide(ctx context.Context, tx pgx.Tx, a contract.Approval, in contract.ApprovalDecideIn) error {
	f := a.Forge
	if f == nil {
		return ops.Invalid("this approval holds no call")
	}
	now, err := s.o.Clock.Now(ctx, tx)
	if err != nil {
		return err
	}
	if f.ExpiresAt != nil && !f.ExpiresAt.After(now) {
		return ops.Conflict("the approval expired: the agent has to ask again", a)
	}
	approve := in.Decision == contract.DecisionApprove
	if approve && (!f.Approvable || f.Action == merge && a.ChangeID == "") {
		return ops.Conflict("this call cannot be approved: "+orDefault(f.Note, "the content of the merge is not known yet"), a)
	}
	if a.ChangeID != "" {
		if err := s.o.Changes.DecideForge(ctx, tx, a, in); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "UPDATE approvals SET forge_until = $2 WHERE id = $1::bigint", a.ID, now.Add(s.o.Expire))
	return err
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func (s *Service) Decided(contract.Approval) {}

// Run expires approvals that nobody used in time, until ctx ends.
func (s *Service) Run(ctx context.Context) error {
	for {
		if err := s.sweep(ctx); err != nil && ctx.Err() == nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(sweepEvery):
		}
	}
}

func (s *Service) sweep(ctx context.Context) error {
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return err
	}
	old, err := store.Many[struct {
		ID       int64  `db:"id"`
		ChangeID *int64 `db:"change_id"`
	}](ctx, s.o.Pool, `SELECT id, change_id FROM approvals WHERE kind = 'forge' AND state IN ('pending', 'approved') AND forge_used_at IS NULL AND forge_until <= $1`, now)
	if err != nil {
		return err
	}
	for _, o := range old {
		if err := store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
			return s.void(ctx, tx, o.ID, o.ChangeID, contract.ApprovalExpired, contract.ChangeStale)
		}); err != nil {
			return err
		}
	}
	return nil
}

// Handler serves POST /forge/check for the ServiceAccounts of the setting.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /forge/check", func(w http.ResponseWriter, r *http.Request) {
		if err := s.caller(r); err != nil {
			write(w, err.HTTPStatus(), refusal(err))
			return
		}
		actor, aerr := s.actor(r)
		if aerr != nil {
			write(w, aerr.HTTPStatus(), refusal(aerr))
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		var req Request
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.DisallowUnknownFields()
		if err != nil || dec.Decode(&req) != nil || len(req.Arguments) == 0 {
			write(w, http.StatusBadRequest, refusal(ops.Invalid("the request must be {agent, server, tool, arguments}")))
			return
		}
		if actor != nil {
			if actor.Namespace+"/"+actor.Name != req.Agent {
				write(w, http.StatusForbidden, refusal(ops.Forbidden("the actor token belongs to another agent")))
				return
			}
			req.Session = actor.Session
		}
		ans, err := s.Check(r.Context(), req)
		if err != nil {
			e, _ := ops.FromError(err)
			write(w, e.HTTPStatus(), refusal(e))
			return
		}
		write(w, http.StatusOK, ans)
	})
	return mux
}

func (s *Service) actor(r *http.Request) (*signin.AgentIdentity, *ops.Error) {
	token := r.Header.Get("X-Actor-Token")
	if token == "" {
		return nil, nil
	}
	if s.o.Actors == nil {
		return nil, ops.Forbidden("actor tokens are not accepted here")
	}
	id, err := s.o.Actors.Resolve(r.Context(), token)
	switch {
	case errors.Is(err, signin.ErrUnknownAgent):
		return nil, ops.Unauthenticated("the actor token is not valid")
	case err != nil || id.Session == "":
		return nil, ops.Unavailable("the actor token cannot be checked")
	}
	return &id, nil
}

func (s *Service) caller(r *http.Request) *ops.Error {
	if !s.Enabled() {
		return ops.Forbidden("this operation is switched off")
	}
	_, err := Authorize(r, s.o.Reviewer, s.o.ServiceAccounts)
	return err
}

// Authorize reviews the bearer token of r and returns its ServiceAccount (namespace/name) when accounts lists it.
func Authorize(r *http.Request, rv Reviewer, accounts []string) (string, *ops.Error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		return "", ops.Unauthenticated("a ServiceAccount token is needed")
	}
	user, err := rv.Review(r.Context(), token)
	if err != nil {
		e, _ := ops.FromError(err)
		if e.Code == ops.CodeUnavailable {
			return "", e
		}
		return "", ops.Unauthenticated("the token is not accepted")
	}
	rest, ok := strings.CutPrefix(user, "system:serviceaccount:")
	ns, name, _ := strings.Cut(rest, ":")
	if !ok || !slices.Contains(accounts, ns+"/"+name) {
		return "", ops.Forbidden("this caller may not use the operation")
	}
	return ns + "/" + name, nil
}

// refusal is the body of every error: it says refused, so that nothing but an explicit allow can be read as one.
func refusal(e *ops.Error) Answer { return Answer{Result: "refused", Text: e.Message} }

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
