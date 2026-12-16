package config_test

import (
	"strings"
	"testing"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
)

func TestDefaults(t *testing.T) {
	c, err := config.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8080" || c.Log.Level != "info" || c.Log.Format != "text" || c.Auth.Mode != "" {
		t.Fatalf("defaults = %+v", c)
	}
}

func TestEnvOverridesDefaultsAndFlagsOverrideEnv(t *testing.T) {
	env := []string{
		brand.EnvPrefix + "LISTEN=127.0.0.1:9000",
		brand.EnvPrefix + "LOG_LEVEL=debug",
		"UNRELATED=1",
		brand.EnvPrefix + "NOT_A_KEY=1",
	}
	c, err := config.Load(env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9000" || c.Log.Level != "debug" {
		t.Fatalf("env = %+v", c)
	}
	c, err = config.Load(env, map[string]string{"listen": "127.0.0.1:9100", "log-format": "json"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:9100" || c.Log.Level != "debug" || c.Log.Format != "json" {
		t.Fatalf("flags = %+v", c)
	}
}

func TestInvalidValuesAreRefused(t *testing.T) {
	for name, c := range map[string]struct {
		flags map[string]string
		want  string
	}{
		"listen without a port": {map[string]string{"listen": "localhost"}, "listen"},
		"unknown log level":     {map[string]string{"log-level": "loud"}, "log.level"},
		"unknown log format":    {map[string]string{"log-format": "xml"}, "log.format"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := config.Load(nil, c.flags)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want mention of %q", err, c.want)
			}
		})
	}
	if _, err := config.Load([]string{brand.EnvPrefix + "AUTH_MODE=oidc"}, nil); err == nil || !strings.Contains(err.Error(), "not built yet") {
		t.Fatalf("an auth mode with no implementation must be refused: %v", err)
	}
}
