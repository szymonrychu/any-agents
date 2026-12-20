package forgecalls_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"k8s.io/client-go/rest"

	"github.com/szymonrychu/any-agents/internal/forgecalls"
)

func TestATokenOfAnotherAudienceIsNotAccepted(t *testing.T) {
	var asked []string
	answer := func(audiences ...string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Spec struct{ Audiences []string } `json:"spec"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			asked = in.Spec.Audiences
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"apiVersion":"authentication.k8s.io/v1","kind":"TokenReview","status":{"authenticated":true,"user":{"username":"system:serviceaccount:proxy:mcp-login"},"audiences":` + mustJSON(audiences) + `}}`))
		}))
	}
	for audiences, ok := range map[string]bool{forgecalls.Audience: true, "other": false} {
		srv := answer(audiences)
		rv, err := forgecalls.NewKubeReviewer(&rest.Config{Host: srv.URL, ContentConfig: rest.ContentConfig{ContentType: "application/json"}}, forgecalls.Audience)
		if err != nil {
			t.Fatal(err)
		}
		user, err := rv.Review(t.Context(), "token")
		srv.Close()
		if ok != (err == nil) || ok && user != "system:serviceaccount:proxy:mcp-login" {
			t.Errorf("audience %q: user %q, err %v", audiences, user, err)
		}
		if len(asked) != 1 || asked[0] != forgecalls.Audience {
			t.Errorf("the review asked for %v", asked)
		}
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
