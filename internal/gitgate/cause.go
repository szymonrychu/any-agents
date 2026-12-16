package gitgate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/ops"
)

// cause is the class of a failure to read a forge, for the log and the metric.
type cause string

const (
	causeRefLock   cause = "ref_lock"
	causeNetwork   cause = "network" // also a forge that answers 5xx or 429
	causeTimeout   cause = "timeout"
	causeAuth      cause = "auth"
	causeNotFound  cause = "not_found"
	causeDisk      cause = "disk"
	causeSecret    cause = "secret" // the token cannot be read
	causeCancelled cause = "cancelled"
	causeOther     cause = "other"
)

var errSecret = errors.New("no token for the forge")

// gitCauses are what git says, the first that matches.
var gitCauses = []struct {
	cause cause
	re    *regexp.Regexp
}{
	{causeDisk, regexp.MustCompile(`(?i)no space left|disk quota|file too large|couldn.t write|write error`)},
	{causeRefLock, regexp.MustCompile(`(?i)cannot lock ref|\.lock'|unable to lock|but expected`)},
	{causeAuth, regexp.MustCompile(`(?i)could not read (username|password)|authentication failed|returned error: 40[13]`)},
	{causeNotFound, regexp.MustCompile(`(?i)repository '.*' not found|returned error: 404`)},
	{causeNetwork, regexp.MustCompile(`(?i)returned error: (5|429)|could not resolve|failed to connect|couldn't connect|connection (refused|reset|timed out)|rpc failed|early eof|unexpected disconnect|hung up|operation (too slow|timed out)|empty reply|(ssl|tls)[ _]|unable to access`)},
}

func causeOf(err error) cause {
	switch {
	case errors.Is(err, context.Canceled):
		return causeCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return causeTimeout
	case errors.Is(err, errSecret):
		return causeSecret
	}
	if e, ok := errors.AsType[*ops.Error](err); ok && e.Code == ops.CodeLimitReached {
		return causeDisk
	}
	if e, ok := errors.AsType[*gitError](err); ok {
		for _, c := range gitCauses {
			if c.re.MatchString(e.stderr) {
				return c.cause
			}
		}
	}
	return causeOther
}

// counter counts failures by cause.
type counter struct {
	mu sync.Mutex
	n  map[cause]int
}

func (c *counter) add(of cause) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n == nil {
		c.n = map[cause]int{}
	}
	c.n[of]++
}

// WriteMetrics writes the metrics of the gate in the text format of Prometheus.
func (g *Gate) WriteMetrics(w io.Writer) error {
	name := strings.ToLower(brand.EnvPrefix) + "gate_refresh_failures_total"
	var b strings.Builder
	fmt.Fprintf(&b, "# HELP %s Failed tries to bring a mirror to the state of its forge, by cause.\n# TYPE %s counter\n", name, name)
	g.failures.mu.Lock()
	for _, c := range slices.Sorted(maps.Keys(g.failures.n)) {
		fmt.Fprintf(&b, "%s{cause=%q} %d\n", name, string(c), g.failures.n[c])
	}
	g.failures.mu.Unlock()
	_, err := io.WriteString(w, b.String())
	return err
}

// removeLocks removes the lock files of refs that a killed git left in a
// repository. The caller makes sure that nothing writes these refs; those of
// held pushes are left alone, because pushes run at the same time.
func removeLocks(dir string) error {
	for _, name := range []string{"packed-refs.lock", "HEAD.lock"} {
		if err := ignoreGone(os.Remove(filepath.Join(dir, name))); err != nil {
			return err
		}
	}
	held := filepath.Join(dir, "refs", "held")
	return ignoreGone(filepath.WalkDir(filepath.Join(dir, "refs"), func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return ignoreGone(err)
		case p == held:
			return filepath.SkipDir
		case !d.IsDir() && strings.HasSuffix(p, ".lock"):
			return ignoreGone(os.Remove(p))
		}
		return nil
	}))
}
