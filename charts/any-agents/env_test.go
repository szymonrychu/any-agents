package rbac_test

import (
	"bytes"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/config"
)

func render(t *testing.T, template string, set ...string) []byte {
	t.Helper()
	args := []string{"template", "any-agents", ".", "--namespace", "ns1", "--show-only", "templates/" + template,
		"--set", "database.existingSecret.name=d,kagent.url=http://kagent.example.com:8083,gateKey.existingSecret.name=g"}
	for _, s := range set {
		args = append(args, "--set", s)
	}
	cmd := exec.Command("helm", args...)
	cmd.Env = append(os.Environ(), "HELM_PLUGINS=/nonexistent")
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return bytes.TrimPrefix(raw, []byte("---\n"))
}

func settingsOf(t *testing.T, raw []byte) (corev1.Container, *config.Config) {
	t.Helper()
	var d appsv1.Deployment
	if err := yaml.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	c := d.Spec.Template.Spec.Containers[0]
	var env []string
	for _, e := range c.Env {
		v := e.Value
		if e.ValueFrom != nil {
			v = strings.Repeat("k", 32)
		}
		env = append(env, e.Name+"="+v)
	}
	cfg, err := config.Load(env, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, cfg
}

func TestTheServerTakesTheSettingsOfTheChart(t *testing.T) {
	c, cfg := settingsOf(t, render(t, "deployment-server.yaml",
		"publicUrl=https://agents.example.com,auth.issuer=https://id.example.com,auth.clientId=web,auth.audiences={api,two},auth.adminGroups={admins}",
		"auth.sessionKey.existingSecret.name=s,matrix.url=http://connector.example.com:8082/api/v1,matrix.agents={kagent/a},startPaused=true",
		"owner.issuer=https://id.example.com,owner.subject=o,retention.deliveries=48h"))
	if err := cfg.Require(); err != nil {
		t.Fatal(err)
	}
	if !cfg.OIDC() || len(cfg.Auth.Audiences) != 2 || cfg.Namespace != "ns1" || cfg.AgentNamespace != "kagent" || !cfg.StartPaused || cfg.Retention.Deliveries.Hours() != 48 ||
		cfg.Webhook.Listen != "0.0.0.0:8081" || cfg.Matrix.Agents[0] != "kagent/a" || !strings.HasPrefix(cfg.Matrix.TokenFile, c.VolumeMounts[1].MountPath+"/") ||
		cfg.Gate.URL != "http://any-agents-gate-internal:8084" || cfg.Gate.Key == "" {
		t.Fatalf("config = %+v", cfg)
	}
}

func TestTheGateTakesTheSettingsOfTheChartAndOnlyTheListedPeersReachIt(t *testing.T) {
	c, cfg := settingsOf(t, render(t, "deployment-gate.yaml", "gate.forgeCA=/ca/forge.pem"))
	if err := cfg.RequireGate(); err != nil {
		t.Fatal(err)
	}
	if cfg.Gate.Listen != "0.0.0.0:8082" || cfg.Gate.InternalListen != "0.0.0.0:8084" || cfg.Metrics.Listen != "0.0.0.0:9090" || cfg.Gate.CA != "/ca/forge.pem" || cfg.Namespace != "ns1" ||
		cfg.Gate.Dir != c.VolumeMounts[1].MountPath || cfg.Owner.Subject != "" {
		t.Fatalf("config = %+v", cfg)
	}
	if p := c.ReadinessProbe.HTTPGet; p == nil || p.Path != "/readyz" || p.Port.String() != "metrics" {
		t.Errorf("readiness = %+v", c.ReadinessProbe)
	}

	var gate netv1.NetworkPolicy
	for _, doc := range bytes.Split(render(t, "networkpolicy.yaml", "networkPolicy.ingress.sandboxes[0].podSelector.matchLabels.sandbox=yes"), []byte("\n---\n")) {
		var p netv1.NetworkPolicy
		if err := yaml.Unmarshal(doc, &p); err != nil {
			t.Fatal(err)
		}
		if p.Name == "any-agents-gate" {
			gate = p
		}
	}
	from := map[int32]string{}
	for _, r := range gate.Spec.Ingress {
		if len(r.From) != 1 || len(r.Ports) != 1 {
			t.Fatalf("ingress = %+v", r)
		}
		peer := r.From[0].PodSelector
		if peer == nil {
			peer = r.From[0].NamespaceSelector
		}
		from[r.Ports[0].Port.IntVal] = peer.MatchLabels["sandbox"] + peer.MatchLabels["app.kubernetes.io/component"] + peer.MatchLabels["kubernetes.io/metadata.name"]
	}
	if want := map[int32]string{8082: "yes", 8084: "server", 9090: "monitoring"}; !maps.Equal(from, want) {
		t.Errorf("who reaches the gate = %v, want %v", from, want)
	}
	var to []int32
	for _, r := range gate.Spec.Egress {
		for _, p := range r.Ports {
			to = append(to, p.Port.IntVal)
		}
	}
	slices.Sort(to)
	if want := []int32{53, 443, 5432, 6443, 8083}; !slices.Equal(slices.Compact(to), want) {
		t.Errorf("the gate reaches the ports %v, want %v", to, want)
	}
}

func TestTheForgeCallIsOffByDefaultAndTheChartSwitchesItOn(t *testing.T) {
	_, off := settingsOf(t, render(t, "deployment-server.yaml", "publicUrl=https://agents.example.com,auth.issuer=https://id.example.com,auth.clientId=web,auth.audiences={api},auth.adminGroups={admins},auth.sessionKey.existingSecret.name=s"))
	if len(off.Forge.ServiceAccounts) != 0 {
		t.Fatalf("on by default: %v", off.Forge.ServiceAccounts)
	}
	c, on := settingsOf(t, render(t, "deployment-server.yaml", "forge.serviceAccounts={proxy/mcp-login}", "publicUrl=https://agents.example.com,auth.issuer=https://id.example.com,auth.clientId=web,auth.audiences={api},auth.adminGroups={admins},auth.sessionKey.existingSecret.name=s"))
	if !slices.Equal(on.Forge.ServiceAccounts, []string{"proxy/mcp-login"}) || on.Forge.Listen != "0.0.0.0:8086" || !slices.ContainsFunc(c.Ports, func(p corev1.ContainerPort) bool { return p.ContainerPort == 8086 }) {
		t.Fatalf("forge settings = %+v", on.Forge)
	}
}
