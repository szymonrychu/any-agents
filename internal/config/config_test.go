package config_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/config"
)

func TestDefaults(t *testing.T) {
	c, err := config.Load(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen != "127.0.0.1:8080" || c.Log.Level != "info" || c.Log.Format != "text" || c.Auth.Mode != config.ModeLoopback {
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
}

func TestTheNamesOfTheChartReachTheSettings(t *testing.T) {
	env := []string{}
	for k, v := range map[string]string{
		"AUTH_MODE": "oidc", "AUTH_ISSUER": "https://id.example.com", "AUTH_CLIENT_ID": "web", "AUTH_AUDIENCES": "api, other",
		"AUTH_ADMIN_GROUPS": "admins", "AUTH_SESSION_KEY": strings.Repeat("k", 32), "PUBLIC_URL": "https://agents.example.com",
		"START_PAUSED": "true", "AGENT_NAMESPACE": "agents", "MATRIX_TOKEN_FILE": "/token",
	} {
		env = append(env, brand.EnvPrefix+k+"="+v)
	}
	c, err := config.Load(env, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := c.SignIn()
	if len(s.Audiences) != 2 || s.Audiences[1] != "other" || s.ClientID != "web" || s.PublicURL != "https://agents.example.com" ||
		!c.StartPaused || c.AgentNamespace != "agents" || c.Matrix.TokenFile != "/token" {
		t.Fatalf("config = %+v", c)
	}
	if text := fmt.Sprintf("%+v %#v", c, c) + c.Scrub("key "+strings.Repeat("k", 32)); strings.Contains(text, "kkkk") {
		t.Fatal("the session key shows")
	}
}

func TestUsagePricesAreParsedAndANegativeOneIsRefused(t *testing.T) {
	c, err := config.Load([]string{brand.EnvPrefix + `USAGE_PRICES={"m":{"input":3,"output":15,"cacheRead":0.3}}`}, nil)
	if err != nil {
		t.Fatal(err)
	}
	prices, err := c.PriceMap()
	if err != nil || prices["m"] != (config.Price{Input: 3, Output: 15, CacheRead: 0.3}) {
		t.Fatalf("prices = %+v, %v", prices, err)
	}
	if _, err := config.Load([]string{brand.EnvPrefix + `USAGE_PRICES={"m":{"input":-1}}`}, nil); err == nil || !strings.Contains(err.Error(), "usage.prices") {
		t.Fatalf("err = %v, want mention of usage.prices", err)
	}
}

func TestSkillsFollowerNeedsItsIdentityAndTheUpstream(t *testing.T) {
	env := func(extra ...string) []string {
		return append([]string{brand.EnvPrefix + "SKILLS_FOLLOWER_REPOSITORY_PREFIX=harbor.example.com/skills"}, extra...)
	}
	if _, err := config.Load(env(), nil); err == nil || !strings.Contains(err.Error(), "skills_follower") {
		t.Fatalf("err = %v, want mention of skills_follower", err)
	}
	c, err := config.Load(env(brand.EnvPrefix+"UPSTREAMS_SKILLS=http://skills", brand.EnvPrefix+"SKILLS_FOLLOWER_CLIENT_ID=f", brand.EnvPrefix+"SKILLS_FOLLOWER_CLIENT_SECRET=s",
		brand.EnvPrefix+"SKILLS_FOLLOWER_TOKEN_URL=https://id.example.com/token"), nil)
	if err != nil || c.SkillsFollower.Interval != time.Minute {
		t.Fatalf("follower = %+v, err %v", c.SkillsFollower, err)
	}
	if _, err := config.Load(nil, nil); err != nil {
		t.Fatalf("an unset follower is off, got %v", err)
	}
}
