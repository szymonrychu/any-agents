package projectsfeed

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/szymonrychu/any-agents/internal/brand"
	"github.com/szymonrychu/any-agents/internal/forgecalls"
	"github.com/szymonrychu/any-agents/internal/ops"
	"github.com/szymonrychu/any-agents/internal/projects"
)

const Audience = brand.Name + "-projects"

type Source interface {
	Feed(ctx context.Context) (projects.Feed, error)
}

type Options struct {
	Projects        Source
	Reviewer        forgecalls.Reviewer
	ServiceAccounts []string
}

func Handler(o Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /projects", func(w http.ResponseWriter, r *http.Request) {
		if _, refused := forgecalls.Authorize(r, o.Reviewer, o.ServiceAccounts); refused != nil {
			write(w, refused.HTTPStatus(), ops.Envelope(refused))
			return
		}
		feed, err := o.Projects.Feed(r.Context())
		if err != nil {
			e := ops.Unavailable("the projects cannot be read")
			write(w, e.HTTPStatus(), ops.Envelope(e))
			return
		}
		write(w, http.StatusOK, feed)
	})
	return mux
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
