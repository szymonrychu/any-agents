package gitgate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/store"
)

const (
	// lfsAskObjects is how many objects one batch request to the forge names.
	lfsAskObjects = 500
	maxRedirects  = 5
)

var errNoObject = errors.New("the forge does not have the object")

// forgeAction and forgeObject are what the batch API of a forge answers.
type forgeAction struct {
	Href   string            `json:"href"`
	Header map[string]string `json:"header"`
}

type forgeObject struct {
	OID     string                 `json:"oid"`
	Size    int64                  `json:"size"`
	Actions map[string]forgeAction `json:"actions"`
	Error   *lfsError              `json:"error"`
}

// forgeStatus is an answer of the forge or of its storage that is no success.
type forgeStatus struct {
	code int
	what string
}

func (e *forgeStatus) Error() string {
	return fmt.Sprintf("%s answered with status %d", e.what, e.code)
}

func isStatus(err error, code int) bool {
	e, ok := errors.AsType[*forgeStatus](err)
	return ok && e.code == code
}

// permanent says that asking again does not help: a refusal, not a failure of the forge.
func permanent(err error) bool {
	e, ok := errors.AsType[*forgeStatus](err)
	return ok && e.code >= 400 && e.code < 500 && e.code != http.StatusRequestTimeout && e.code != http.StatusTooManyRequests
}

// withoutURL drops the address from the error of a request: a link of a storage is signed.
func withoutURL(err error) error {
	if e, ok := errors.AsType[*url.Error](err); ok {
		return e.Err
	}
	return err
}

// lfsAsk sends the batch request to the forge, as git-lfs would: with the credential, if there is one.
func (g *Gate) lfsAsk(ctx context.Context, t *target, cred *credential, operation string, objects []lfsObject) (map[string]forgeObject, error) {
	out := map[string]forgeObject{}
	for len(objects) > 0 {
		n := min(len(objects), lfsAskObjects)
		raw, err := json.Marshal(map[string]any{"operation": operation, "transfers": []string{"basic"}, "objects": objects[:n], "hash_algo": "sha256"})
		if err != nil {
			return nil, err
		}
		objects = objects[n:]
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.remote()+"/info/lfs/objects/batch", bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", lfsContentType)
		req.Header.Set("Accept", lfsContentType)
		if cred != nil {
			req.Header.Set("Authorization", cred.basic())
		}
		res, err := g.api.Do(req)
		if err != nil {
			return nil, fmt.Errorf("ask the forge for LFS objects: %s", cleanText(withoutURL(err).Error(), cred, maxErrorText))
		}
		var answer struct {
			Objects []forgeObject `json:"objects"`
		}
		if res.StatusCode == http.StatusOK {
			err = json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&answer)
		}
		_ = res.Body.Close()
		switch {
		case res.StatusCode != http.StatusOK:
			return nil, &forgeStatus{res.StatusCode, "the LFS API of the forge"}
		case err != nil:
			return nil, errors.New("the LFS answer of the forge cannot be read")
		}
		for _, o := range answer.Objects {
			out[o.OID] = o
		}
	}
	return out, nil
}

// lfsAtForge says which of the objects the forge has.
func (g *Gate) lfsAtForge(ctx context.Context, t *target, cred *credential, objects []lfsObject) (map[string]bool, error) {
	answers, err := g.lfsAsk(ctx, t, cred, "download", objects)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for oid, a := range answers {
		have[oid] = a.Error == nil && a.Actions["download"].Href != ""
	}
	return have, nil
}

// lfsFromForge writes the object to dst, as the forge and its storage give it: the link
// is https, the size is the one asked for, and the sha256 is the oid, or it is an error.
func (g *Gate) lfsFromForge(ctx context.Context, t *target, cred *credential, o lfsObject, dst io.Writer) error {
	answers, err := g.lfsAsk(ctx, t, cred, "download", []lfsObject{o})
	if err != nil {
		return err
	}
	a := answers[o.OID].Actions["download"]
	if answers[o.OID].Error != nil || a.Href == "" {
		return errNoObject
	}
	req, err := g.linkRequest(ctx, t, cred, http.MethodGet, a, nil)
	if err != nil {
		return err
	}
	client, closeIdle := g.linkClient(t, true)
	defer closeIdle()
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch from the storage: %w", withoutURL(err))
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode != http.StatusOK:
		return &forgeStatus{res.StatusCode, "the storage of the forge"}
	case res.ContentLength >= 0 && res.ContentLength != o.Size:
		return fmt.Errorf("the storage says the object has %d bytes, not %d", res.ContentLength, o.Size)
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, sum), io.LimitReader(res.Body, o.Size+1))
	switch {
	case err != nil:
		return fmt.Errorf("fetch from the storage: %w", withoutURL(err))
	case n != o.Size:
		return fmt.Errorf("the storage gave %d bytes, not %d", n, o.Size)
	case hex.EncodeToString(sum.Sum(nil)) != o.OID:
		return errors.New("what the storage gave is not the object: its sha256 is another")
	}
	return nil
}

// linkRequest is a request for a link of a batch answer: https only, with the headers
// of the answer, and the credential only when the link is at the forge itself.
func (g *Gate) linkRequest(ctx context.Context, t *target, cred *credential, method string, a forgeAction, body io.Reader) (*http.Request, error) {
	u, err := url.Parse(a.Href)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, errors.New("the forge named a link that is not https")
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	for k, v := range a.Header {
		switch strings.ToLower(k) {
		case "host", "content-length", "transfer-encoding", "connection":
		default:
			req.Header.Set(k, v)
		}
	}
	if cred != nil && req.Header.Get("Authorization") == "" && hostPort(u.Host) == forgeHost(t) {
		req.Header.Set("Authorization", cred.basic())
	}
	return req, nil
}

func hostPort(host string) string {
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		h, port = host, "443"
	}
	return strings.ToLower(net.JoinHostPort(h, port))
}

func forgeHost(t *target) string {
	u, err := url.Parse(t.url)
	if err != nil {
		return ""
	}
	return hostPort(u.Host)
}

var carrierGrade = netip.MustParsePrefix("100.64.0.0/10")

// outside says that an address is one that no storage of a forge lives at.
func outside(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !carrierGrade.Contains(ip)
}

// linkClient fetches what the forge's batch answer points to. It refuses addresses
// that are not public, whatever name leads there, except for the host of the forge
// itself, and a redirect leaves the headers behind.
func (g *Gate) linkClient(t *target, redirects bool) (*http.Client, func()) {
	own := forgeHost(t)
	plain := &net.Dialer{Timeout: 30 * time.Second}
	guarded := &net.Dialer{Timeout: 30 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if ip, perr := netip.ParseAddr(host); err != nil || perr != nil || !outside(ip) {
			return errors.New("the link leads to an address that is not public")
		}
		return nil
	}}
	tr := &http.Transport{
		TLSClientConfig:       g.linkTLS,
		ResponseHeaderTimeout: time.Minute,
		DisableKeepAlives:     true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if strings.ToLower(addr) == own {
				return plain.DialContext(ctx, network, addr)
			}
			return guarded.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		switch {
		case !redirects:
			return http.ErrUseLastResponse
		case len(via) > maxRedirects:
			return errors.New("too many redirects")
		case req.URL.Scheme != "https":
			return errors.New("a redirect to a link that is not https")
		}
		req.Header = http.Header{}
		return nil
	}}, tr.CloseIdleConnections
}

// newLinkTLS trusts the roots of the system and, for forges of the owner, the bundle.
func newLinkTLS(caFile string) (*tls.Config, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, err
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("%s holds no certificate", caFile)
		}
	}
	return &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}, nil
}

// lfsForward sends the objects that a change holds to the forge, with the write
// credential, before its branch. It returns an outcome when the change cannot go on,
// and an error when the forge may do better later.
func (g *Gate) lfsForward(ctx context.Context, t *target, rp *repo, c toPush, cred *credential) (out *outcome, sent bool, err error) {
	objects, err := store.Many[lfsObject](ctx, g.o.Pool, "SELECT oid, size FROM change_lfs WHERE change_id = $1 ORDER BY oid", c.ID)
	if err != nil || len(objects) == 0 {
		return nil, false, err
	}
	refuse := func(format string, args ...any) *outcome {
		return &outcome{state: contract.ChangeFailed, reason: cleanText(fmt.Sprintf(format, args...), cred, maxErrorText)}
	}
	clean := func(err error) error { return errors.New(cleanText(err.Error(), cred, maxErrorText)) }
	for _, o := range objects {
		if have, err := rp.holds(o); err != nil || !have {
			return refuse("the gate does not have the Git LFS object %.12s any more: push the branch again", o.OID), false, nil
		}
	}
	answers, err := g.lfsAsk(ctx, t, cred, "upload", objects)
	if permanent(err) {
		return refuse("the forge refused the Git LFS objects: %v", err), false, nil
	}
	if err != nil {
		return nil, false, clean(err)
	}
	for _, o := range objects {
		a := answers[o.OID]
		if a.Error != nil {
			if a.Error.Code >= 500 {
				return nil, sent, fmt.Errorf("the forge cannot take the Git LFS object %.12s: %s", o.OID, cleanText(a.Error.Message, cred, 200))
			}
			return refuse("the forge refused the Git LFS object %.12s: %s", o.OID, cleanText(a.Error.Message, cred, 200)), sent, nil
		}
		up := a.Actions["upload"]
		if up.Href == "" {
			continue
		}
		sent = true
		err := g.lfsSend(ctx, t, cred, up, a.Actions["verify"], rp, o)
		if permanent(err) {
			return refuse("the forge refused the Git LFS object %.12s: %v", o.OID, err), sent, nil
		}
		if err != nil {
			return nil, sent, fmt.Errorf("send the Git LFS object %.12s: %w", o.OID, clean(err))
		}
	}
	return nil, true, nil
}

func (g *Gate) lfsCount(ctx context.Context, id int64) (n int, err error) {
	err = g.o.Pool.QueryRow(ctx, "SELECT count(*) FROM change_lfs WHERE change_id = $1", id).Scan(&n)
	return n, err
}

// lfsSend puts one object at the link of the forge and confirms it when the forge asks for that.
func (g *Gate) lfsSend(ctx context.Context, t *target, cred *credential, up, verify forgeAction, rp *repo, o lfsObject) error {
	f, err := os.Open(rp.object(o.OID))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	req, err := g.linkRequest(ctx, t, cred, http.MethodPut, up, f)
	if err != nil {
		return err
	}
	req.ContentLength = o.Size
	if req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	client, closeIdle := g.linkClient(t, false)
	defer closeIdle()
	if err := doLink(client, req); err != nil {
		return err
	}
	if verify.Href == "" {
		return nil
	}
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	req, err = g.linkRequest(ctx, t, cred, http.MethodPost, verify, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", lfsContentType)
	req.Header.Set("Accept", lfsContentType)
	return doLink(client, req)
}

func doLink(client *http.Client, req *http.Request) error {
	res, err := client.Do(req)
	if err != nil {
		return withoutURL(err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	_ = res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return &forgeStatus{res.StatusCode, "the storage of the forge"}
	}
	return nil
}
