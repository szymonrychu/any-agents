package kagent

import (
	"crypto/x509"
	"net/http"
	"testing"
)

func TestRootCAsReachTheHTTPTransport(t *testing.T) {
	pool := x509.NewCertPool()
	tr, ok := newHTTPClient(pool).Transport.(noteTransport).next.(*http.Transport)
	if !ok || tr.TLSClientConfig == nil || tr.TLSClientConfig.RootCAs != pool {
		t.Fatal("the roots of the configuration are not the roots of the transport")
	}
}
