package app

import (
	"context"
	"strings"
	"testing"
)

// stepper answers the probe queries of directCheck from a script.
type stepper struct {
	pids  []string
	probe string
	n     int
}

func (s *stepper) value(_ context.Context, sql string) (string, error) {
	switch {
	case strings.Contains(sql, "pg_backend_pid"):
		p := s.pids[min(s.n, len(s.pids)-1)]
		s.n++
		return p, nil
	case strings.Contains(sql, "set_config"):
		return s.probe, nil
	}
	return s.probe, nil
}

func TestDirectCheckAcceptsASessionThatStaysTheSame(t *testing.T) {
	if err := directCheck(t.Context(), &stepper{pids: []string{"7"}, probe: "1"}); err != nil {
		t.Fatal(err)
	}
}

func TestDirectCheckRefusesAPoolerThatChangesTheBackendOrDropsTheSetting(t *testing.T) {
	for name, s := range map[string]*stepper{
		"backend changes between statements": {pids: []string{"7", "8"}, probe: "1"},
		"session setting is lost":            {pids: []string{"7"}, probe: ""},
	} {
		err := directCheck(t.Context(), s)
		if err == nil || !strings.Contains(err.Error(), "direct connection") {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}
