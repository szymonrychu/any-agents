package kagent_test

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/szymonrychu/any-agents/internal/kagent"
)

func TestOwnerToken(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	token := kagent.OwnerToken("https://sso.example.com/realms/test", "owner-1", now)
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[2] != "" {
		t.Fatalf("token %q: want three parts, the third empty", token)
	}
	part := func(i int) []byte {
		b, err := base64.RawURLEncoding.DecodeString(parts[i])
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if string(part(0)) != `{"alg":"none","typ":"JWT"}` {
		t.Fatalf("header = %s", part(0))
	}
	var claims struct {
		Iss, Sub string
		Iat, Exp int64
	}
	if err := json.Unmarshal(part(1), &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Iss != "https://sso.example.com/realms/test" || claims.Sub != "owner-1" || claims.Iat != now.Unix() || claims.Exp-claims.Iat != 3600 {
		t.Fatalf("claims = %+v", claims)
	}
}
