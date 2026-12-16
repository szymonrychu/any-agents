package gitgate

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/szymonrychu/any-agents/internal/ops"
)

func TestCauseOf(t *testing.T) {
	for want, errs := range map[cause][]error{
		causeRefLock: {&gitError{stderr: "error: cannot lock ref 'refs/heads/a': Unable to create '/x/refs/heads/a.lock': File exists."},
			&gitError{stderr: "fatal: Unable to create '/x/packed-refs.lock': File exists."}, &gitError{stderr: "cannot lock ref 'refs/heads/a': is at 1 but expected 2"}},
		causeNetwork: {&gitError{stderr: "fatal: unable to access 'https://example.com/a/b.git/': The requested URL returned error: 502"},
			&gitError{stderr: "fatal: unable to access 'https://example.com/a.git/': Could not resolve host: example.com"},
			&gitError{stderr: "error: RPC failed; curl 18 transfer closed\nfatal: early EOF"}},
		causeAuth:      {&gitError{stderr: "fatal: could not read Username for 'https://example.com': terminal prompts disabled"}, &gitError{stderr: "The requested URL returned error: 403"}},
		causeNotFound:  {&gitError{stderr: "fatal: repository 'https://example.com/a/b.git/' not found"}},
		causeDisk:      {&gitError{stderr: "fatal: write error: No space left on device"}, &gitError{stderr: "cannot update ref 'refs/heads/a': couldn't write '/x/refs/heads/a.lock'"}, ops.LimitReached("too much")},
		causeSecret:    {fmt.Errorf("%w: gone", errSecret)},
		causeTimeout:   {context.DeadlineExceeded},
		causeCancelled: {fmt.Errorf("x: %w", context.Canceled)},
		causeOther:     {errors.New("what"), &gitError{stderr: "fatal: bad object"}},
	} {
		for _, err := range errs {
			if got := causeOf(err); got != want {
				t.Errorf("%v: %s, want %s", err, got, want)
			}
		}
	}
}
