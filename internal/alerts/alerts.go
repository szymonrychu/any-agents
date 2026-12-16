// Package alerts tells the owner in Matrix when something needs a person (contract.Alerts for the
// settings, and the loop that sends).
//
// New(Options) returns the Service. Run(ctx) is the loop; start it only on the leader and give it
// the context the leader gives, so it stops when leadership is lost. Options: Pool and Clock
// (database time), Source (what needs a person now, implemented by the wiring from approvals, runs
// and kagent health), Sender (a *matrix.Client), PublicURL (the public address of the service,
// which the connector's API_ALERT_LINK_PREFIX must prefix), ListPath (default /attention), Interval
// (default 5 s) and Log.
//
// The first new item waits Delay so that a burst is one message; after a message the next one
// waits Pause. Items that are done or seen by a person by then are not sent. A message goes into
// the outbox with its idempotency key before it is sent and stays there until the connector says
// Sent, so a restart, a kill between send and record, or an absent connector sends it once. A 429
// waits for Retry-After; other failures wait 30 s, doubling to 15 minutes. owner_room_unset and
// owner_room_unusable stop new messages (Blocked says why, for the attention list); the message is
// tried again every hour and after AlertSettingsPut. A waiting message is checked against the
// Source before each send: items decided or seen are left out, and with none left it is dropped. The text is a fixed sentence or a number, never
// content of an item.
package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/matrix"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/store"
)

// Item is something that needs a person.
type Item struct {
	ID      string
	Kind    contract.AlertKind
	Created time.Time
	Done    bool
	Seen    bool
	// Path is the page of the item on the service, such as /approvals/42.
	Path string
}

// Source lists what needs a person now.
type Source interface {
	Items(ctx context.Context) ([]Item, error)
}

// Sender posts one alert; *matrix.Client is one.
type Sender interface {
	SendAlert(ctx context.Context, key, text, link string) (string, error)
}

// Options configure New.
type Options struct {
	Pool      *pgxpool.Pool
	Clock     *store.Clock
	Source    Source
	Sender    Sender
	PublicURL string
	ListPath  string
	Interval  time.Duration
	Log       *slog.Logger
}

// Service implements contract.Alerts and runs the loop.
type Service struct {
	o Options
}

var _ contract.Alerts = (*Service)(nil)

const (
	retryDelay   = 30 * time.Second
	retryCeiling = 15 * time.Minute
	refusedDelay = time.Hour
)

func backoff(failures int) time.Duration {
	return min(retryDelay<<min(max(failures-1, 0), 6), retryCeiling)
}

var (
	safePath = regexp.MustCompile(`^/[A-Za-z0-9/_.-]{0,200}$`)
	zero     = contract.AlertSettings{}
)

var sentences = map[contract.AlertKind]string{
	contract.AlertApproval:        "An agent waits for your approval.",
	contract.AlertPushHeld:        "A push waits for your approval.",
	contract.AlertQuestion:        "An agent asks you a question.",
	contract.AlertRunFailed:       "A run failed after its last try.",
	contract.AlertStopUnconfirmed: "A stop was not confirmed.",
	contract.AlertKagentAway:      "kagent has been away for 15 minutes.",
}

// New checks the options.
func New(o Options) (*Service, error) {
	if o.Pool == nil || o.Source == nil || o.Sender == nil {
		return nil, errors.New("alerts: Pool, Source and Sender are required")
	}
	if !strings.HasPrefix(o.PublicURL, "https://") && !strings.HasPrefix(o.PublicURL, "http://") {
		return nil, fmt.Errorf("alerts: public URL %q is not an http(s) address", o.PublicURL)
	}
	o.PublicURL = strings.TrimSuffix(o.PublicURL, "/")
	if o.ListPath == "" {
		o.ListPath = "/attention"
	}
	if !safePath.MatchString(o.ListPath) {
		return nil, fmt.Errorf("alerts: list path %q is not a path", o.ListPath)
	}
	if o.Interval <= 0 {
		o.Interval = 5 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o}, nil
}

// Run steps until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(s.o.Interval)
	defer t.Stop()
	for {
		if err := s.Step(ctx); err != nil && ctx.Err() == nil {
			s.o.Log.ErrorContext(ctx, "alerts step failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Step composes the next message if it is time, then sends what is due in the outbox.
func (s *Service) Step(ctx context.Context) error {
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return err
	}
	set, err := s.settings(ctx)
	if err != nil {
		return err
	}
	if err := s.compose(ctx, now, set); err != nil {
		return err
	}
	return s.flush(ctx, now)
}

type outboxRow struct {
	ID       int64
	Key      string
	Text     string
	Link     string
	Items    []string
	State    string
	Attempts int
}

func (s *Service) flush(ctx context.Context, now time.Time) error {
	rows, err := store.Many[outboxRow](ctx, s.o.Pool, "SELECT id, key, text, link, items, state, attempts FROM alert_outbox WHERE state IN ('pending', 'refused') AND next_try <= $1 ORDER BY id", now)
	if err != nil || len(rows) == 0 {
		return err
	}
	items, err := s.o.Source.Items(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r, err = s.recheck(ctx, r, items); err != nil {
			return err
		}
		if r.ID == 0 {
			continue
		}
		state, err := s.o.Sender.SendAlert(ctx, r.Key, r.Text, r.Link)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		fail := now.Add(backoff(r.Attempts + 1))
		var limited *matrix.RateLimitedError
		switch {
		case err == nil && state == matrix.AlertSent:
			_, err = s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET state = 'sent', sent_at = $2, reason = '' WHERE id = $1", r.ID, now)
		case err == nil && state == matrix.AlertFailed:
			_, err = s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET key = $2, attempts = attempts + 1, next_try = $3 WHERE id = $1", r.ID, newKey(), fail)
		case err == nil:
			_, err = s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET attempts = attempts + 1, next_try = $2 WHERE id = $1", r.ID, fail)
		case errors.As(err, &limited):
			_, err = s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET attempts = attempts + 1, next_try = $2 WHERE id = $1", r.ID, now.Add(min(limited.After, time.Hour)))
		case errors.Is(err, matrix.ErrOwnerRoomUnset):
			_, err = s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET state = 'refused', reason = 'owner_room_unset', next_try = $2 WHERE id = $1", r.ID, now.Add(refusedDelay))
		case errors.Is(err, matrix.ErrOwnerRoomUnusable):
			_, err = s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET state = 'refused', reason = 'owner_room_unusable', next_try = $2 WHERE id = $1", r.ID, now.Add(refusedDelay))
		default:
			s.o.Log.WarnContext(ctx, "an alert was not sent, it is tried again", "attempts", r.Attempts+1)
			_, err = s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET attempts = attempts + 1, next_try = $2 WHERE id = $1", r.ID, fail)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// recheck looks at the items of a waiting message again: with none left it is dropped (ID 0
// comes back); with fewer the text is made again, under a new key because the old one may have
// been used for the old text.
func (s *Service) recheck(ctx context.Context, r outboxRow, items []Item) (outboxRow, error) {
	mine := map[string]bool{}
	for _, k := range r.Items {
		mine[k] = true
	}
	var open []Item
	for _, it := range items {
		if mine[itemKey(it)] && !it.Done && !it.Seen && sentences[it.Kind] != "" {
			open = append(open, it)
		}
	}
	if len(open) == 0 {
		_, err := s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET state = 'dropped', reason = '' WHERE id = $1", r.ID)
		return outboxRow{}, err
	}
	text, path := s.message(open)
	link := s.o.PublicURL + path
	if text == r.Text && link == r.Link {
		return r, nil
	}
	r.Text, r.Link, r.Key = text, link, newKey()
	_, err := s.o.Pool.Exec(ctx, "UPDATE alert_outbox SET key = $2, text = $3, link = $4 WHERE id = $1", r.ID, r.Key, r.Text, r.Link)
	return r, err
}

func (s *Service) compose(ctx context.Context, now time.Time, set contract.AlertSettings) error {
	if !set.Enabled || inQuiet(set, now) {
		return nil
	}
	items, err := s.o.Source.Items(ctx)
	if err != nil {
		return err
	}
	return store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		if err := store.Lock(ctx, tx, "alerts"); err != nil {
			return err
		}
		var open int
		var last *time.Time
		if err := tx.QueryRow(ctx, "SELECT count(*) FILTER (WHERE state IN ('pending', 'refused')), max(sent_at) FROM alert_outbox").Scan(&open, &last); err != nil {
			return err
		}
		if open > 0 || (last != nil && now.Before(last.Add(time.Duration(set.PauseSeconds)*time.Second))) {
			return nil
		}
		told, err := store.Many[struct{ Item string }](ctx, tx, "SELECT unnest(items) AS item FROM alert_outbox")
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, t := range told {
			known[t.Item] = true
		}
		var fresh []Item
		for _, it := range items {
			k := itemKey(it)
			if it.Done || it.Seen || known[k] || sentences[it.Kind] == "" || !slices.Contains(set.Kinds, it.Kind) {
				continue
			}
			known[k] = true
			fresh = append(fresh, it)
		}
		if len(fresh) == 0 {
			return nil
		}
		oldest := slices.MinFunc(fresh, func(a, b Item) int { return a.Created.Compare(b.Created) })
		if now.Before(oldest.Created.Add(time.Duration(set.DelaySeconds) * time.Second)) {
			return nil
		}
		text, path := s.message(fresh)
		keys := make([]string, len(fresh))
		for i, it := range fresh {
			keys[i] = itemKey(it)
		}
		_, err = tx.Exec(ctx, "INSERT INTO alert_outbox (key, text, link, items, state, next_try, created_at) VALUES ($1, $2, $3, $4, 'pending', $5, $5)",
			newKey(), text, s.o.PublicURL+path, keys, now)
		return err
	})
}

func (s *Service) message(fresh []Item) (text, path string) {
	if len(fresh) == 1 {
		path = fresh[0].Path
		if !safePath.MatchString(path) {
			path = s.o.ListPath
		}
		return sentences[fresh[0].Kind], path
	}
	return fmt.Sprintf("%d things need you.", len(fresh)), s.o.ListPath
}

func itemKey(it Item) string { return string(it.Kind) + "/" + it.ID }

func newKey() string { return "alert-" + uuid.NewString() }

// Blocked says why the loop sends nothing: owner_room_unset or owner_room_unusable.
func (s *Service) Blocked(ctx context.Context) (string, bool) {
	var reason string
	err := s.o.Pool.QueryRow(ctx, "SELECT reason FROM alert_outbox WHERE state = 'refused' ORDER BY id LIMIT 1").Scan(&reason)
	return reason, err == nil
}

func inQuiet(set contract.AlertSettings, now time.Time) bool {
	if set.QuietFrom == "" {
		return false
	}
	loc, err := time.LoadLocation(set.TimeZone)
	if err != nil {
		return false
	}
	from, _ := time.Parse("15:04", set.QuietFrom)
	to, _ := time.Parse("15:04", set.QuietTo)
	l := now.In(loc)
	m := l.Hour()*60 + l.Minute()
	f, t := from.Hour()*60+from.Minute(), to.Hour()*60+to.Minute()
	if f <= t {
		return m >= f && m < t
	}
	return m >= f || m < t
}

func (s *Service) settings(ctx context.Context) (contract.AlertSettings, error) {
	var raw []byte
	err := s.o.Pool.QueryRow(ctx, "SELECT settings FROM alert_settings").Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaults(), nil
	}
	if err != nil {
		return zero, err
	}
	var set contract.AlertSettings
	return set, json.Unmarshal(raw, &set)
}

func defaults() contract.AlertSettings {
	kinds := make([]contract.AlertKind, 0, len(sentences))
	for k := range sentences {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	return contract.AlertSettings{Enabled: true, Kinds: kinds, DelaySeconds: 60, PauseSeconds: 15 * 60}
}

// AlertSettingsGet implements contract.Alerts.
func (s *Service) AlertSettingsGet(ctx context.Context, _ contract.None) (contract.AlertSettings, error) {
	set, err := s.settings(ctx)
	if err != nil {
		s.o.Log.ErrorContext(ctx, "reading the alert settings failed", "error", err)
		return zero, ops.Unavailable("the alert settings cannot be read")
	}
	return set, nil
}

// AlertSettingsPut implements contract.Alerts. A message the connector refused is tried again.
func (s *Service) AlertSettingsPut(ctx context.Context, in contract.AlertSettingsPutIn) (contract.AlertSettings, error) {
	set := in.AlertSettings
	if err := validate(&set); err != nil {
		return zero, err
	}
	raw, _ := json.Marshal(set)
	now, err := s.o.Clock.Now(ctx, s.o.Pool)
	if err != nil {
		return zero, ops.Unavailable("the alert settings cannot be saved")
	}
	err = store.InTx(ctx, s.o.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO alert_settings (settings) VALUES ($1) ON CONFLICT (id) DO UPDATE SET settings = $1, updated_at = now()", raw); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE alert_outbox SET state = 'pending', reason = '', next_try = $1 WHERE state = 'refused'", now); err != nil {
			return err
		}
		_, err := store.AppendEvent(ctx, tx, store.NewEvent{Type: "alerts.updated", Subject: store.Subject{Kind: "alerts", ID: "settings"}, Actor: actorOf(ctx), Data: set})
		return err
	})
	if err != nil {
		s.o.Log.ErrorContext(ctx, "saving the alert settings failed", "error", err)
		return zero, ops.Unavailable("the alert settings cannot be saved")
	}
	return set, nil
}

func actorOf(ctx context.Context) *store.Actor {
	a, ok := ops.ActorFrom(ctx)
	if !ok {
		return &store.System
	}
	return &store.Actor{Subject: a.Subject, Name: a.Name, Kind: string(a.Kind), Via: string(a.Via), Client: a.Client}
}

func validate(set *contract.AlertSettings) error {
	seen := map[contract.AlertKind]bool{}
	kinds := make([]contract.AlertKind, 0, len(set.Kinds))
	for _, k := range set.Kinds {
		if sentences[k] == "" {
			return ops.Invalid("kinds: %q is not an alert kind", k)
		}
		if !seen[k] {
			seen[k] = true
			kinds = append(kinds, k)
		}
	}
	set.Kinds = kinds
	for name, v := range map[string]int{"delay_seconds": set.DelaySeconds, "pause_seconds": set.PauseSeconds} {
		if v < 0 || v > 86400 {
			return ops.Invalid("%s must be 0 to 86400", name)
		}
	}
	if set.QuietFrom == "" && set.QuietTo == "" && set.TimeZone == "" {
		return nil
	}
	for name, v := range map[string]string{"quiet_from": set.QuietFrom, "quiet_to": set.QuietTo} {
		if _, err := time.Parse("15:04", v); err != nil {
			return ops.Invalid("%s must be HH:MM", name)
		}
	}
	if _, err := time.LoadLocation(set.TimeZone); err != nil || set.TimeZone == "" {
		return ops.Invalid("time_zone must be an IANA time zone")
	}
	return nil
}
