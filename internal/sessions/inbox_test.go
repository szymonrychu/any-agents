package sessions

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/events"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/queue"
	"github.com/szymonrychu/any-agents/internal/store"
)

func inboxFixture(t *testing.T) *Service {
	t.Helper()
	s := searchFixture(t)
	q, err := queue.New(s.o.Pool, new(store.Clock), queue.Policy{}, queue.NoMask)
	if err != nil {
		t.Fatal(err)
	}
	s.o.Queue = q
	s.o.Hub = events.NewHub(s.o.Pool, 50*time.Millisecond, Channel)
	go s.o.Hub.Run(t.Context())
	s.o.InboxTimeout = 300 * time.Millisecond
	s.o.InboxClaimCap = 900 * time.Millisecond
	return s
}

func harness(ctx context.Context, session string) context.Context {
	return ops.WithActor(ctx, ops.Actor{Kind: ops.ActorAgent, Subject: "session:" + session, Name: "agents/a"})
}

func running(t *testing.T, s *Service, id string) {
	t.Helper()
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'working' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
}

func pollNow(t *testing.T, s *Service, id, wait string) []contract.InboxMessage {
	t.Helper()
	out, err := s.SessionInboxPoll(harness(t.Context(), id), contract.SessionInboxPollIn{ID: id, Wait: wait})
	if err != nil {
		t.Fatal(err)
	}
	return out.Messages
}

func inboxState(t *testing.T, s *Service, session string) string {
	t.Helper()
	var st string
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT state FROM session_inbox WHERE session_id = $1 ORDER BY created_at DESC LIMIT 1", session).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

// answer plays the harness: it waits for one message and acks it.
func answer(t *testing.T, s *Service, id, result, reason string) <-chan error {
	done := make(chan error, 1)
	go func() {
		ctx := harness(t.Context(), id)
		out, err := s.SessionInboxPoll(ctx, contract.SessionInboxPollIn{ID: id, Wait: "5s"})
		if err != nil || len(out.Messages) == 0 {
			done <- errors.Join(err, errors.New("no message"))
			return
		}
		_, err = s.SessionInboxAck(ctx, contract.SessionInboxAckIn{ID: id, Msg: out.Messages[0].ID, Result: result, Reason: reason})
		done <- err
	}()
	return done
}

func TestSendToAnIdleSessionIsQueued(t *testing.T) {
	s := inboxFixture(t)
	pollNow(t, s, "a1", "")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestSendToARunningSessionWithoutAPollingHarnessIsQueued(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	start := time.Now()
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend || time.Since(start) > s.o.InboxTimeout {
		t.Fatalf("%+v %v after %v", out, err, time.Since(start))
	}
}

func TestSendIsDeliveredWhenTheHarnessAcks(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "delivered", "")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi", Lane: "interrupt"})
	if err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var runs int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&runs)
	if runs != 0 {
		t.Fatalf("%d runs queued", runs)
	}
}

func TestSendIsQueuedAfterTheTimeoutAndALateAckDoesNotDeliver(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
	if st := inboxState(t, s, "a1"); st != "expired" {
		t.Fatalf("state %s", st)
	}
	var id string
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT id FROM session_inbox").Scan(&id)
	late, err := s.SessionInboxAck(harness(t.Context(), "a1"), contract.SessionInboxAckIn{ID: "a1", Msg: id, Result: "delivered"})
	if err != nil || late.State != "expired" {
		t.Fatalf("%+v %v", late, err)
	}
	if got := pollNow(t, s, "a1", ""); len(got) != 0 {
		t.Fatalf("expired message polled: %+v", got)
	}
}

func TestAnApprovalPendingRefusalIsANoticeAndNotQueued(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "refused", ReasonApprovalPending)
	_, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	var e *ops.Error
	if !errors.As(err, &e) || e.Code != ops.CodeConflict || e.HTTPStatus() != 409 {
		t.Fatalf("%v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var runs int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&runs)
	if runs != 0 {
		t.Fatalf("%d runs queued", runs)
	}
}

func TestAnotherRefusalFallsBackToTheQueue(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "refused", "busy")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAKeyedRetryDoesNotDeliverTwice(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "delivered", "")
	in := contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"}
	if out, err := s.SessionSend(t.Context(), in); err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if out, err := s.SessionSend(t.Context(), in); err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("retry: %+v %v", out, err)
	}
	var n int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM session_inbox").Scan(&n)
	if n != 1 {
		t.Fatalf("%d rows", n)
	}
}

func TestInboxIsForTheSessionItselfOnly(t *testing.T) {
	s := inboxFixture(t)
	var e *ops.Error
	if _, err := s.SessionInboxPoll(harness(t.Context(), "b1"), contract.SessionInboxPollIn{ID: "a1"}); !errors.As(err, &e) || e.Code != ops.CodeNotFound {
		t.Fatalf("other session: %v", err)
	}
	person := ops.WithActor(t.Context(), ops.Actor{Kind: ops.ActorPerson, Subject: "p"})
	if _, err := s.SessionInboxPoll(person, contract.SessionInboxPollIn{ID: "a1"}); !errors.As(err, &e) || e.Code != ops.CodeForbidden {
		t.Fatalf("person: %v", err)
	}
	if _, err := s.SessionInboxAck(person, contract.SessionInboxAckIn{ID: "a1", Msg: "x", Result: "delivered"}); !errors.As(err, &e) || e.Code != ops.CodeForbidden {
		t.Fatalf("person ack: %v", err)
	}
}

func TestPollWakesOnInsertAndAckIsIdempotent(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	s.o.InboxTimeout = 5 * time.Second
	got := make(chan []contract.InboxMessage, 1)
	go func() { got <- pollNow(t, s, "a1", "10s") }()
	time.Sleep(100 * time.Millisecond)
	go func() { _, _ = s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"}) }()
	var msgs []contract.InboxMessage
	select {
	case msgs = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("poll did not wake")
	}
	if len(msgs) != 1 || msgs[0].Text != "hi" || msgs[0].Lane != "regular" {
		t.Fatalf("%+v", msgs)
	}
	ctx := harness(t.Context(), "a1")
	in := contract.SessionInboxAckIn{ID: "a1", Msg: msgs[0].ID, Result: "delivered"}
	for range 2 {
		if out, err := s.SessionInboxAck(ctx, in); err != nil || out.State != "delivered" {
			t.Fatalf("%+v %v", out, err)
		}
	}
	in.Result = "refused"
	if out, err := s.SessionInboxAck(ctx, in); err != nil || out.State != "delivered" {
		t.Fatalf("second result flipped it: %+v %v", out, err)
	}
}

func runCount(t *testing.T, s *Service) int {
	t.Helper()
	var n int
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM runs").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAPollClaimsWhatItReturnsSoNoMessageIsHandedOutTwice(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	s.o.InboxTimeout = 5 * time.Second
	if _, err := s.o.Pool.Exec(t.Context(), "INSERT INTO session_inbox (id, session_id, text) VALUES ('m1', 'a1', 'one'), ('m2', 'a1', 'two')"); err != nil {
		t.Fatal(err)
	}
	if got := pollNow(t, s, "a1", ""); len(got) != 2 || got[0].ID != "m1" || got[1].ID != "m2" {
		t.Fatalf("first poll: %+v", got)
	}
	if got := pollNow(t, s, "a1", ""); len(got) != 0 {
		t.Fatalf("second poll handed out again: %+v", got)
	}
	var st string
	var claimed bool
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT state, claimed_at IS NOT NULL FROM session_inbox WHERE id = 'm1'").Scan(&st, &claimed); err != nil || st != "claimed" || !claimed {
		t.Fatalf("%s %v %v", st, claimed, err)
	}
}

func TestAClaimedMessageRefusedForAnApprovalIsANotice(t *testing.T) {
	s := inboxFixture(t)
	s.o.InboxTimeout = 2 * time.Second
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "refused", ReasonApprovalPending)
	_, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	var e *ops.Error
	if !errors.As(err, &e) || e.Code != ops.CodeConflict {
		t.Fatalf("%v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := runCount(t, s); n != 0 {
		t.Fatalf("%d runs queued", n)
	}
}

func TestAStalePendingMessageIsExpiredNotHandedOut(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	if _, err := s.o.Pool.Exec(t.Context(), "INSERT INTO session_inbox (id, session_id, text, created_at) VALUES ('old', 'a1', 'x', now() - interval '1 hour')"); err != nil {
		t.Fatal(err)
	}
	if got := pollNow(t, s, "a1", ""); len(got) != 0 {
		t.Fatalf("stale message polled: %+v", got)
	}
	if st := inboxState(t, s, "a1"); st != "expired" {
		t.Fatalf("state %s", st)
	}
}

func TestASessionWaitingForInputIsNotRunningForTheInbox(t *testing.T) {
	s := inboxFixture(t)
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'waiting_input' WHERE id = 'a1'"); err != nil {
		t.Fatal(err)
	}
	pollNow(t, s, "a1", "")
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
	var n int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM session_inbox").Scan(&n)
	if n != 0 {
		t.Fatalf("%d inbox rows", n)
	}
}

func TestAKeyUsedOnTheQueuePathIsAnsweredFromTheRunWhenTheHarnessPollsLater(t *testing.T) {
	s := inboxFixture(t)
	in := contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"}
	first, err := s.SessionSend(t.Context(), in)
	if err != nil || first.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", first, err)
	}
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	again, err := s.SessionSend(t.Context(), in)
	if err != nil || again.Disposition != contract.QueuedSend || again.RunID != first.RunID {
		t.Fatalf("%+v %v", again, err)
	}
	var n int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM session_inbox").Scan(&n)
	if n != 0 || runCount(t, s) != 1 {
		t.Fatalf("%d inbox rows, %d runs", n, runCount(t, s))
	}
}

func TestAKeyUsedOnTheInboxPathWithAnotherTextIsAConflict(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "delivered", "")
	in := contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"}
	if out, err := s.SessionSend(t.Context(), in); err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	in.Text = "another"
	_, err := s.SessionSend(t.Context(), in)
	var e *ops.Error
	if !errors.As(err, &e) || e.Code != ops.CodeConflict {
		t.Fatalf("%v", err)
	}
}

// claimAndPollAgain plays a harness that takes one message and never acks it; with again it polls once
// more afterwards, as a harness does after it handled a message.
func claimAndPollAgain(t *testing.T, s *Service, id string, again bool, after func()) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		ctx := harness(t.Context(), id)
		out, err := s.SessionInboxPoll(ctx, contract.SessionInboxPollIn{ID: id, Wait: "5s"})
		if err == nil && len(out.Messages) != 1 {
			err = errors.New("no message to claim")
		}
		if err == nil && after != nil {
			after()
		}
		if err == nil && again {
			time.Sleep(20 * time.Millisecond)
			_, err = s.SessionInboxPoll(ctx, contract.SessionInboxPollIn{ID: id})
		}
		done <- err
	}()
	return done
}

func TestAClaimedMessageWithALaterPollIsDeliveredWithoutAnAck(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := claimAndPollAgain(t, s, "a1", true, nil)
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var st, reason string
	if err := s.o.Pool.QueryRow(t.Context(), "SELECT state, reason FROM session_inbox").Scan(&st, &reason); err != nil || st != "delivered" || reason != "no ack" {
		t.Fatalf("%s %s %v", st, reason, err)
	}
	if n := runCount(t, s); n != 0 {
		t.Fatalf("%d runs", n)
	}
}

func TestAClaimedMessageWithoutALaterPollIsExpiredAndQueued(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := claimAndPollAgain(t, s, "a1", false, nil)
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := inboxState(t, s, "a1"); st != "expired" {
		t.Fatalf("state %s", st)
	}
	if n := runCount(t, s); n != 1 {
		t.Fatalf("%d runs", n)
	}
}

// The state is set up directly: the claim, a later poll and an ended turn must all hold when the send
// looks, which racing goroutines cannot guarantee.
func TestAClaimedMessageWithALaterPollIsDeliveredEvenWhenTheTurnEnded(t *testing.T) {
	s := inboxFixture(t)
	pollNow(t, s, "a1", "")
	for _, q := range []string{
		"INSERT INTO session_inbox (id, session_id, text, state, claimed_at) VALUES ('m1', 'a1', 'hi', 'claimed', now() - interval '2 seconds')",
		"UPDATE session_inbox_pollers SET polled_at = now() - interval '1 second' WHERE session_id = 'a1'",
		"UPDATE sessions SET state = 'idle' WHERE id = 'a1'",
	} {
		if _, err := s.o.Pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	r, err := getRow(t.Context(), s.o.Pool, "a1")
	if err != nil {
		t.Fatal(err)
	}
	out, handled, err := s.awaitInbox(t.Context(), r, "m1", "hi", "regular")
	if err != nil || !handled || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v %v", out, handled, err)
	}
	if st := inboxState(t, s, "a1"); st != "delivered" {
		t.Fatalf("state %s", st)
	}
	if n := runCount(t, s); n != 0 {
		t.Fatalf("%d runs", n)
	}
}

func TestAClaimedMessageOfAnEndedTurnWithoutALaterPollIsExpiredAndQueuedAtOnce(t *testing.T) {
	s := inboxFixture(t)
	s.o.InboxClaimCap = time.Minute
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := claimAndPollAgain(t, s, "a1", false, func() {
		_, _ = s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'idle' WHERE id = 'a1'")
	})
	start := time.Now()
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend || time.Since(start) > 10*time.Second {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := inboxState(t, s, "a1"); st != "expired" {
		t.Fatalf("state %s", st)
	}
}

func TestAClaimedMessageOfAStaleHarnessIsExpiredAndQueued(t *testing.T) {
	s := inboxFixture(t)
	s.o.InboxClaimCap = time.Minute
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := claimAndPollAgain(t, s, "a1", false, func() {
		_, _ = s.o.Pool.Exec(t.Context(), "UPDATE session_inbox_pollers SET polled_at = now() - interval '1 hour'")
	})
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if st := inboxState(t, s, "a1"); st != "expired" {
		t.Fatalf("state %s", st)
	}
}

func TestAClaimedMessageOfARunningTurnWaitsForALaterPoll(t *testing.T) {
	s := inboxFixture(t)
	s.o.InboxClaimCap = time.Minute
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := make(chan error, 1)
	go func() {
		ctx := harness(t.Context(), "a1")
		out, err := s.SessionInboxPoll(ctx, contract.SessionInboxPollIn{ID: "a1", Wait: "5s"})
		if err == nil && len(out.Messages) != 1 {
			err = errors.New("no message to claim")
		}
		// Longer than the inbox timeout: the send must still be waiting.
		time.Sleep(3 * s.o.InboxTimeout)
		if err == nil {
			_, err = s.SessionInboxPoll(ctx, contract.SessionInboxPollIn{ID: "a1"})
		}
		done <- err
	}()
	start := time.Now()
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.Delivered || time.Since(start) < 2*s.o.InboxTimeout {
		t.Fatalf("%+v %v after %s", out, err, time.Since(start))
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := runCount(t, s); n != 0 {
		t.Fatalf("%d runs", n)
	}
}

func TestAKeyedSendOnTheQueuePathDoesNotHang(t *testing.T) {
	s := inboxFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	out, err := s.SessionSend(ctx, contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
	again, err := s.SessionSend(ctx, contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"})
	if err != nil || again.RunID != out.RunID {
		t.Fatalf("%+v %v", again, err)
	}
	if n := runCount(t, s); n != 1 {
		t.Fatalf("%d runs", n)
	}
}

func TestAPollerThatWentStaleStillGetsTheApprovalNotice(t *testing.T) {
	s := inboxFixture(t)
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'waiting_approval' WHERE id = 'a1'"); err != nil {
		t.Fatal(err)
	}
	pollNow(t, s, "a1", "")
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE session_inbox_pollers SET polled_at = now() - interval '1 hour'"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", "k"} {
		_, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: key})
		var e *ops.Error
		if !errors.As(err, &e) || e.Code != ops.CodeConflict {
			t.Fatalf("key %q: %v", key, err)
		}
	}
	if runCount(t, s) != 0 {
		t.Fatal("queued")
	}
}

func TestASessionThatNeverPolledQueuesWhileWaitingForAnApproval(t *testing.T) {
	s := inboxFixture(t)
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'waiting_approval' WHERE id = 'a1'"); err != nil {
		t.Fatal(err)
	}
	out, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi"})
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestASessionWaitingForAnApprovalAnswersTheNoticeWithoutAnInboxRow(t *testing.T) {
	s := inboxFixture(t)
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'waiting_approval' WHERE id = 'a1'"); err != nil {
		t.Fatal(err)
	}
	pollNow(t, s, "a1", "")
	start := time.Now()
	_, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"})
	var e *ops.Error
	if !errors.As(err, &e) || e.Code != ops.CodeConflict || time.Since(start) > s.o.InboxTimeout {
		t.Fatalf("%v", err)
	}
	var n int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM session_inbox").Scan(&n)
	if n != 0 || runCount(t, s) != 0 {
		t.Fatalf("%d inbox rows, %d runs", n, runCount(t, s))
	}
}

func TestARunWaitingForInputDoesNotMakeTheSessionRunningForTheInbox(t *testing.T) {
	s := inboxFixture(t)
	if _, err := s.o.Pool.Exec(t.Context(), `INSERT INTO runs (agent, source, state, session_id, continue_session_id, attempt, max_attempts, created_at, queued_at, updated_at)
		VALUES ('agents/a', 'manual', 'waiting_input', 'a1', 'a1', 0, 3, now(), now(), now())`); err != nil {
		t.Fatal(err)
	}
	pollNow(t, s, "a1", "")
	if ok, err := s.harnessReads(t.Context(), s.o.Pool, row{ID: "a1", State: "idle"}); err != nil || ok {
		t.Fatalf("%v %v", ok, err)
	}
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE runs SET state = 'running'"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.harnessReads(t.Context(), s.o.Pool, row{ID: "a1", State: "idle"}); err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if ok, err := s.harnessReads(t.Context(), s.o.Pool, row{ID: "a1", State: "waiting_input"}); err != nil || ok {
		t.Fatalf("%v %v", ok, err)
	}
}

func TestAKeyRefusedForAnApprovalIsOfferedAgainOnRetry(t *testing.T) {
	s := inboxFixture(t)
	s.o.InboxTimeout = 2 * time.Second
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "refused", ReasonApprovalPending)
	in := contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"}
	_, err := s.SessionSend(t.Context(), in)
	var e *ops.Error
	if !errors.As(err, &e) || e.Code != ops.CodeConflict {
		t.Fatalf("%v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	done = answer(t, s, "a1", "delivered", "")
	out, err := s.SessionSend(t.Context(), in)
	if err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// And with no harness reading any more, the retry is queued.
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE session_inbox SET state = 'refused', reason = 'approval_pending'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.o.Pool.Exec(t.Context(), "UPDATE sessions SET state = 'idle'"); err != nil {
		t.Fatal(err)
	}
	out, err = s.SessionSend(t.Context(), in)
	if err != nil || out.Disposition != contract.QueuedSend {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestASendWithAnUnknownLaneIsInvalidAndAKeyedLaneMismatchIsAConflict(t *testing.T) {
	s := inboxFixture(t)
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	var e *ops.Error
	_, err := s.SessionSend(t.Context(), contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k", Lane: "urgent"})
	if !errors.As(err, &e) || e.Code != ops.CodeInvalid {
		t.Fatalf("%v", err)
	}
	done := answer(t, s, "a1", "delivered", "")
	in := contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"}
	if out, err := s.SessionSend(t.Context(), in); err != nil || out.Disposition != contract.Delivered {
		t.Fatalf("%+v %v", out, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	in.Lane = "interrupt"
	_, err = s.SessionSend(t.Context(), in)
	if !errors.As(err, &e) || e.Code != ops.CodeConflict {
		t.Fatalf("%v", err)
	}
}

func TestTwoConcurrentSendsWithOneKeyMakeOneInboxRow(t *testing.T) {
	s := inboxFixture(t)
	s.o.InboxTimeout = 3 * time.Second
	running(t, s, "a1")
	pollNow(t, s, "a1", "")
	done := answer(t, s, "a1", "delivered", "")
	in := contract.SessionSendIn{ID: "a1", Text: "hi", IdempotencyKey: "k"}
	res := make(chan contract.SessionSendOut, 2)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			out, err := s.SessionSend(t.Context(), in)
			res <- out
			errs <- err
		}()
	}
	for range 2 {
		if out, err := <-res, <-errs; err != nil || out.Disposition != contract.Delivered {
			t.Fatalf("%+v %v", out, err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var n int
	_ = s.o.Pool.QueryRow(t.Context(), "SELECT count(*) FROM session_inbox").Scan(&n)
	if n != 1 || runCount(t, s) != 0 {
		t.Fatalf("%d inbox rows, %d runs", n, runCount(t, s))
	}
}
