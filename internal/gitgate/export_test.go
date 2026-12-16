package gitgate

// SetCrash makes f run at the named points of a push to the forge; an error
// from it stops the push there, as a kill of the process would: nothing is written.
func (g *Gate) SetCrash(f func(point string) error) { g.crash = f }

// Clean runs the retention once.
func (g *Gate) Clean() error { return g.clean(g.ctx) }

// ErrKilled stands for a kill.
var ErrKilled = errKilled
