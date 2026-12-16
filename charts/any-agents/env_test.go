package rbac_test

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	"sigs.k8s.io/yaml"

	"github.com/szymonrychu/any-agents/internal/config"
)

func TestTheServerTakesTheSettingsOfTheChart(t *testing.T) {
	cmd := exec.Command("helm", "template", "any-agents", ".", "--namespace", "ns1", "--show-only", "templates/deployment-server.yaml",
		"--set", "publicUrl=https://agents.example.com,auth.issuer=https://id.example.com,auth.clientId=web,auth.audiences={api,two},auth.adminGroups={admins}",
		"--set", "auth.sessionKey.existingSecret.name=s,matrix.url=http://connector.example.com:8082/api/v1,matrix.agents={kagent/a},startPaused=true",
		"--set", "database.existingSecret.name=d,kagent.url=http://kagent.example.com:8083,owner.issuer=https://id.example.com,owner.subject=o,retention.deliveries=48h")
	cmd.Env = append(os.Environ(), "HELM_PLUGINS=/nonexistent")
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var d appsv1.Deployment
	if err := yaml.Unmarshal(bytes.TrimPrefix(raw, []byte("---\n")), &d); err != nil {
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
	if err := cfg.Require(); err != nil {
		t.Fatal(err)
	}
	if !cfg.OIDC() || len(cfg.Auth.Audiences) != 2 || cfg.Namespace != "ns1" || cfg.AgentNamespace != "kagent" || !cfg.StartPaused || cfg.Retention.Deliveries.Hours() != 48 ||
		cfg.Webhook.Listen != "0.0.0.0:8081" || cfg.Matrix.Agents[0] != "kagent/a" || !strings.HasPrefix(cfg.Matrix.TokenFile, c.VolumeMounts[1].MountPath+"/") {
		t.Fatalf("config = %+v", cfg)
	}
}
