package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/controllers"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
	"github.com/szymonrychu/any-agents/internal/transcript"
	"github.com/szymonrychu/any-agents/internal/webhook"
)

type sink struct{ *Service }

// Sink returns the webhook.Sink that stores deliveries and queues their runs.
func (s *Service) Sink() webhook.Sink { return &sink{s} }

var (
	errDuplicate = errors.New("duplicate delivery")
	errBodySeen  = errors.New("body seen under another delivery id")
)

// storedWork is the work of one rule as it is kept for a replay.
type storedWork struct {
	webhook.Work
	Title string
}

// Store keeps an accepted delivery and queues the work of its rules, in one transaction. A
// duplicate (its id or its body seen for the hook) is dropped and answers nil, like a new one.
func (k *sink) Store(ctx context.Context, d webhook.Delivery) error {
	works := make([]storedWork, len(d.Work))
	for i, w := range d.Work {
		works[i] = storedWork{Work: w, Title: runTitle(d.Hook, d.Event)}
	}
	payload, err := json.Marshal(summary(d.Event))
	if err != nil {
		return err
	}
	rawWork, err := json.Marshal(works)
	if err != nil {
		return err
	}
	received := d.ReceivedAt.UTC()
	if received.IsZero() {
		received = time.Now().UTC()
	}
	var delivery contract.Delivery
	err = store.InTx(ctx, k.Pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO deliveries (provider, delivery_id, webhook, event, outcome, payload, received_at, retain_until, group_key, work)
			VALUES ($1, $2, $3, $4, 'accepted', $5, $6, $7, $8, $9) ON CONFLICT (provider, delivery_id) WHERE outcome <> 'ignored' DO NOTHING RETURNING id`,
			strings.ToLower(string(d.Provider)), d.IDKey, d.Hook, d.EventName, string(payload), received, received.Add(k.Retention), firstGroup(works), rawWork).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return errDuplicate
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "INSERT INTO delivery_keys (key, delivery_id) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING", d.BodyKey, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errBodySeen
		}
		run, err := k.enqueue(ctx, tx, store.Actor{Subject: "webhook:" + d.Hook, Name: d.Hook, Kind: "system", Via: "webhook"},
			id, d.Hook, d.IDKey, d.Event.Label(), "", works)
		if err != nil {
			return err
		}
		delivery = contract.Delivery{ID: strconv.FormatInt(id, 10), Webhook: d.Hook, ReceivedAt: received, Event: d.EventName,
			Outcome: contract.DeliveryAccepted, GroupKey: firstGroup(works), RunID: run}
		_, err = store.AppendEvent(ctx, tx, store.NewEvent{Type: "delivery.received", Subject: store.Subject{Kind: "delivery", ID: delivery.ID}, Data: delivery})
		return err
	})
	if errors.Is(err, errDuplicate) {
		return nil
	}
	if errors.Is(err, errBodySeen) {
		return k.ignoreDuplicate(ctx, d, received)
	}
	var refused *ops.Error
	if errors.As(err, &refused) && refused.Code == ops.CodeForbidden {
		return k.Ignore(ctx, webhook.Ignored{Hook: d.Hook, IDKey: d.IDKey, EventName: d.EventName, Provider: d.Provider, Event: d.Event, Reason: refused.Message, ReceivedAt: received})
	}
	if err != nil {
		return err
	}
	k.Queue.Notify(ctx)
	return nil
}

// ignoreDuplicate keeps the row of a body that was seen under another delivery id and names the first.
func (k *sink) ignoreDuplicate(ctx context.Context, d webhook.Delivery, received time.Time) error {
	var first int64
	if err := k.Pool.QueryRow(ctx, "SELECT delivery_id FROM delivery_keys WHERE key = $1", d.BodyKey).Scan(&first); err != nil {
		return err
	}
	return k.Ignore(ctx, webhook.Ignored{Hook: d.Hook, IDKey: d.IDKey, EventName: d.EventName, Provider: d.Provider, Event: d.Event,
		Reason: "same body as delivery " + strconv.FormatInt(first, 10), ReceivedAt: received})
}

const maxReason = 300

// Ignore keeps the row of a delivery that no rule took: one insert, no run, no body key, no payload
// text. It does not hold the delivery id, so the forge sending it again is judged anew; the same id
// with the same reason, or an id that was accepted, adds no row.
func (k *sink) Ignore(ctx context.Context, i webhook.Ignored) error {
	received := i.ReceivedAt.UTC()
	if received.IsZero() {
		received = time.Now().UTC()
	}
	payload := ""
	if i.Event.Repository != "" {
		raw, err := json.Marshal(summary(i.Event))
		if err != nil {
			return err
		}
		payload = string(raw)
	}
	_, err := k.Pool.Exec(ctx, `INSERT INTO deliveries (provider, delivery_id, webhook, event, outcome, reason, payload, received_at, retain_until)
		SELECT $1::text, $2::text, $3::text, $4::text, 'ignored', $5::text, $6::text, $7::timestamptz, $8::timestamptz
		WHERE NOT EXISTS (SELECT 1 FROM deliveries WHERE provider = $1 AND delivery_id = $2 AND outcome <> 'ignored')
		ON CONFLICT DO NOTHING`,
		strings.ToLower(string(i.Provider)), i.IDKey, i.Hook, i.EventName, cleanReason(i.Reason), payload, received, received.Add(k.Retention))
	return err
}

func cleanReason(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, transcript.Mask(s))
	return cutText(s, maxReason)
}

func firstGroup(works []storedWork) string {
	for _, w := range works {
		if w.Group != "" {
			return w.Group
		}
	}
	return ""
}

// enqueue queues the work of a delivery in the transaction and returns the id of the first run.
// The locks of the groups are taken first, in one order, so that two deliveries with the same
// groups in another order cannot wait for each other while one holds the event lock.
func (s *Service) enqueue(ctx context.Context, tx pgx.Tx, actor store.Actor, deliveryID int64, hook, ref, label, why string, works []storedWork) (string, error) {
	for _, w := range works {
		if err := projects.CheckRunProject(s.ProjectOf, s.CanWrite, s.CanBindGlobal, s.AgentNamespace+"/"+w.Agent, w.Project); err != nil {
			return "", err
		}
	}
	var locks []string
	for _, w := range works {
		if w.Group != "" {
			locks = append(locks, "group:"+s.AgentNamespace+"/"+w.Agent+"|"+w.Group)
		}
	}
	slices.Sort(locks)
	for _, l := range locks {
		if err := store.Lock(ctx, tx, l); err != nil {
			return "", err
		}
	}
	first := ""
	for _, w := range works {
		settings := s.Settings.Settings(w.Policy)
		summary := label + " (" + w.Rule + ")"
		if why != "" {
			summary = why + ": " + summary
		}
		res, err := s.Queue.EnqueueTx(ctx, tx, actor, queue.EnqueueInput{
			Title: w.Title, Agent: s.AgentNamespace + "/" + w.Agent, Source: "webhook", SourceRef: hook + "/" + w.Rule,
			GroupKey: w.Group, Prompt: w.Prompt, ProjectID: w.Project, Priority: settings.Priority, Hold: s.hold(settings, w.Window), NotAfter: w.NotAfter,
			Event: &queue.EventRef{Kind: "webhook", Ref: ref, Summary: summary, DeliveryID: &deliveryID},
		})
		if err != nil {
			return "", err
		}
		if first == "" {
			first = strconv.FormatInt(res.Run.ID, 10)
		}
	}
	return first, nil
}

// hold is the grouping window of a run: the window of the rule, else that of its policy, else the
// queue's own. It is nil when neither the rule nor the policy says anything.
func (s *Service) hold(settings controllers.RunSettings, window time.Duration) *queue.HoldPolicy {
	if settings.Hold == nil && window <= 0 {
		return nil
	}
	out := s.Queue.Policy().Hold
	if settings.Hold != nil {
		out = *settings.Hold
	}
	if window > 0 {
		out.Quiet = window
	}
	if out.Max < out.Quiet {
		out.Max = out.Quiet
	}
	return &out
}

// runTitle is the title of a run that a delivery makes: names that the receiver checked, no text of the sender.
func runTitle(hook string, ev webhook.Event) string {
	title := hook + ": " + ev.Label()
	if ev.Repository != "" {
		title += " " + ev.Repository
	}
	if ev.Number != 0 {
		title += "#" + strconv.FormatInt(ev.Number, 10)
	}
	return title
}

const maxSummaryText = 200

// summary is the event as it is shown on a delivery: ids, names and links, no title, body or
// comment text. It stays far below the 4096 bytes the column holds.
func summary(ev webhook.Event) map[string]any {
	m := map[string]any{"provider": string(ev.Provider), "event": ev.Label()}
	set := func(k, v string) {
		if v != "" {
			m[k] = cutText(v, maxSummaryText)
		}
	}
	set("repository", ev.Repository)
	set("repository_id", ev.RepositoryID)
	set("sender", ev.Sender.Login)
	set("author", ev.Author.Login)
	set("commenter", ev.Commenter.Login)
	set("base_branch", ev.BaseBranch)
	set("head_branch", ev.HeadBranch)
	set("head_sha", ev.HeadSHA)
	set("state", string(ev.State))
	set("review_state", string(ev.ReviewState))
	set("comment_url", ev.CommentURL)
	if ev.Number != 0 {
		m["number"] = ev.Number
	}
	if ev.CommentID != 0 {
		m["comment_id"] = ev.CommentID
	}
	if ev.Draft != nil {
		m["draft"] = *ev.Draft
	}
	if ev.Fork != nil {
		m["fork"] = *ev.Fork
	}
	return m
}

func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
