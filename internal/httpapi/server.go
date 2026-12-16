package httpapi

import (
	"net/http"
	"time"
)

// NewServer returns a server for h with the limits on what a client sends before the request is read.
func NewServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, MaxHeaderBytes: 64 << 10, ReadHeaderTimeout: 10 * time.Second}
}
