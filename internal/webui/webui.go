package webui

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/szymonrychu/any-agents/internal/ops"
)

//go:embed all:dist
var dist embed.FS

//go:embed placeholder
var placeholder embed.FS

const nonceToken = "__CSP_NONCE__"

var transportPrefixes = []string{"/api", "/mcp", "/auth", "/hooks"}

// Embedded serves the web build that is compiled into the binary, or a placeholder page when
// the binary was built without mise run web:build.
func Embedded() (http.Handler, error) {
	dir := "dist"
	if _, err := fs.Stat(dist, "dist/index.html"); err != nil {
		dir = "placeholder"
	}
	root := placeholder
	if dir == "dist" {
		root = dist
	}
	sub, err := fs.Sub(root, dir)
	if err != nil {
		return nil, err
	}
	return New(sub)
}

// New serves the files of fsys: a file that exists as itself, index.html (with a fresh style nonce
// in place of __CSP_NONCE__) for any other path without a file extension, a JSON 404 under the
// transport prefixes and a plain 404 for a missing file.
func New(fsys fs.FS) (http.Handler, error) {
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return nil, err
	}
	notFound, err := jsonNotFound()
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := path.Clean("/" + r.URL.Path)
		for _, prefix := range transportPrefixes {
			if p == prefix || strings.HasPrefix(p, prefix+"/") {
				h.Set("Content-Type", "application/json")
				h.Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write(notFound)
				return
			}
		}
		name := strings.TrimPrefix(p, "/")
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(fsys, name); err == nil && st.Mode().IsRegular() {
				if strings.HasPrefix(name, "assets/") {
					h.Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					h.Set("Cache-Control", "no-cache")
				}
				http.ServeFileFS(w, r, fsys, name)
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		n := base64.StdEncoding.EncodeToString(nonce)
		h.Set("Content-Security-Policy", policy(n))
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write(bytes.ReplaceAll(index, []byte(nonceToken), []byte(n)))
	}), nil
}

func policy(nonce string) string {
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self' 'nonce-" + nonce + "'",
		"img-src 'self' data:",
		"font-src 'self'",
		"connect-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}

func jsonNotFound() ([]byte, error) {
	return json.Marshal(ops.Envelope(ops.NotFound("not found")))
}
