package gitgate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/ops"
)

const (
	lfsContentType = "application/vnd.git-lfs+json"
	lfsMarker      = "/info/lfs/"
	// maxLFSBatch and maxLFSBody bound one batch request.
	maxLFSBatch = 1000
	maxLFSBody  = 4 << 20
	// lfsLink is how long the links of a batch answer are good, in seconds.
	lfsLink = 3600
	// lfsGrace keeps an object that no change needs for a while: an agent may be about to push it.
	lfsGrace = 10 * time.Minute
	// lfsPending is how long an uploaded object that no change names is kept.
	lfsPending = 24 * time.Hour
	lfsTmpAge  = time.Hour
	// maxMissing is how many missing objects a refusal names.
	maxMissing = 5
	// maxRepoObjects is how many objects the gate holds for one repository.
	maxRepoObjects = 20000
	// lfsIdle is how long a transfer may send nothing.
	lfsIdle = 30 * time.Second
)

var oidRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// lfsObject is an object of Git LFS as the batch API and a pointer name it.
type lfsObject struct {
	OID  string `json:"oid"`
	Size int64  `json:"size"`
}

// parsePointer reads a pointer file; text that is not one is an ordinary file.
func parsePointer(text string) (lfsObject, bool) {
	var o lfsObject
	if len(text) > maxPointer || !strings.HasPrefix(text, "version https://git-lfs.github.com/spec/") && !strings.HasPrefix(text, "version https://hawser.github.com/spec/") {
		return o, false
	}
	for line := range strings.Lines(text) {
		key, value, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		switch key {
		case "oid":
			if hash, ok := strings.CutPrefix(value, "sha256:"); ok && oidRE.MatchString(hash) {
				o.OID = hash
			}
		case "size":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n > 0 {
				o.Size = n
			}
		}
	}
	return o, o.OID != "" && o.Size > 0
}

func (r *repo) lfs() string              { return filepath.Join(r.dir, "lfs") }
func (r *repo) lfsTmp() string           { return filepath.Join(r.lfs(), "tmp") }
func (r *repo) object(oid string) string { return filepath.Join(r.lfs(), oid[:2], oid) }

// holds reports whether the gate keeps the object of this repository, and refreshes its age.
func (r *repo) holds(o lfsObject) (bool, error) {
	st, err := os.Stat(r.object(o.OID))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if st.Size() != o.Size {
		return false, fmt.Errorf("the object %.12s has %d bytes at the gate, not %d", o.OID, st.Size(), o.Size)
	}
	now := time.Now()
	_ = os.Chtimes(r.object(o.OID), now, now)
	return true, nil
}

// lfsBytes is what the gate keeps of LFS objects for the repository, also what is being written, and how many objects.
func (r *repo) lfsBytes() (size int64, objects int, err error) {
	err = filepath.WalkDir(r.lfs(), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return ignoreGone(err)
		}
		info, err := d.Info()
		if err == nil {
			size += info.Size()
			if filepath.Base(filepath.Dir(path)) != "tmp" {
				objects++
			}
		}
		return ignoreGone(err)
	})
	return size, objects, err
}

// reserve makes room for size bytes, or says why there is none; done gives the room back.
// kept says that the bytes stay as an object of the gate: they count to the limit of LFS objects too.
// Of what is in flight, a session may hold at most what a push may bring, so that one session
// that sends nothing cannot take the room of all others.
func (g *Gate) reserve(r *repo, session string, size int64, kept bool) (done func(), err error) {
	r.lfsMu.Lock()
	defer r.lfsMu.Unlock()
	used, objects, err := r.lfsBytes()
	if err != nil {
		return nil, err
	}
	if kept && objects >= maxRepoObjects {
		return nil, ops.LimitReached("the gate holds %d Git LFS objects of this repository and takes no more", objects)
	}
	g.mu.Lock()
	if session != "" && g.flight[session]+size > g.limits.LFSPushBytes {
		g.mu.Unlock()
		return nil, ops.LimitReached("this session has transfers going that need %d MiB, at most %d MiB at the same time", g.flight[session]>>20, g.limits.LFSPushBytes>>20)
	}
	g.mu.Unlock()
	if kept && used+r.lfsReserved+size > g.limits.LFSRepoBytes {
		return nil, ops.LimitReached("the gate holds %d MiB of LFS objects of this repository and takes at most %d MiB: ask for the pending changes to be decided", used>>20, g.limits.LFSRepoBytes>>20)
	}
	disk, err := dirBytes(r.dir)
	if err != nil {
		return nil, err
	}
	if disk+r.lfsReserved+size > g.limits.DiskBytes {
		return nil, ops.LimitReached("the gate holds too much data of this repository (%d MiB), try again later", disk>>20)
	}
	r.lfsReserved += size
	g.mu.Lock()
	g.flight[session] += size
	g.mu.Unlock()
	return func() {
		r.lfsMu.Lock()
		defer r.lfsMu.Unlock()
		r.lfsReserved -= size
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.flight[session] -= size; g.flight[session] <= 0 {
			delete(g.flight, session)
		}
	}, nil
}

func lfsReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", lfsContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func lfsMessage(w http.ResponseWriter, status int, format string, args ...any) {
	lfsReply(w, status, map[string]string{"message": fmt.Sprintf(format, args...)})
}

// isLFS tells the requests for the LFS API of a repository.
func isLFS(r *http.Request) bool { return strings.Contains(r.URL.Path, lfsMarker) }

// serveLFS answers the LFS API under <repository>.git/info/lfs. The objects of a
// repository are kept apart from those of every other: nothing here tells whether an
// object exists anywhere but in the repository that is asked.
func (g *Gate) serveLFS(w http.ResponseWriter, r *http.Request) {
	if r.URL.RawPath != "" {
		lfsMessage(w, http.StatusNotFound, "not found")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	i := strings.LastIndex(path, lfsMarker)
	prefix, tail := path[:i], path[i+len(lfsMarker):]
	agent, err := g.agentOf(r)
	if err != nil {
		g.fail(w, r, err, ops.Unauthenticated("the agent behind this request is not known"))
		return
	}
	if tail == "locks" || strings.HasPrefix(tail, "locks/") {
		lfsMessage(w, http.StatusNotImplemented, "locking is not supported by the push gate")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), g.limits.Time)
	defer cancel()
	defer context.AfterFunc(g.ctx, cancel)()
	rc := http.NewResponseController(w)
	deadline := time.Now().Add(g.limits.Time)
	_ = rc.SetReadDeadline(deadline)
	_ = rc.SetWriteDeadline(deadline.Add(10 * time.Second))

	t, err := g.find(ctx, "https://"+strings.TrimSuffix(prefix, ".git"), agent.String(), agent.SessionID)
	if err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	rp := g.repoFor(t.key)
	rp.use.RLock()
	defer rp.use.RUnlock()
	if !g.exists(rp) {
		lfsMessage(w, http.StatusConflict, "fetch first")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	oid, isObject := strings.CutPrefix(tail, "objects/")
	switch {
	case tail == "objects/batch" && r.Method == http.MethodPost:
		g.lfsBatch(ctx, w, r, t, rp, "/"+prefix+lfsMarker+"objects/")
	case isObject && oidRE.MatchString(oid) && r.Method == http.MethodGet:
		g.lfsDownload(ctx, w, r, t, rp, agent.SessionID, oid)
	case isObject && oidRE.MatchString(oid) && r.Method == http.MethodPut:
		g.lfsUpload(ctx, w, r, rp, agent.SessionID, oid)
	default:
		lfsMessage(w, http.StatusNotFound, "not found")
	}
}

type lfsAction struct {
	Href      string `json:"href"`
	ExpiresIn int    `json:"expires_in"`
}

type lfsError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type lfsResult struct {
	lfsObject
	Actions map[string]lfsAction `json:"actions,omitempty"`
	Error   *lfsError            `json:"error,omitempty"`
}

func (o *lfsResult) fail(code int, format string, args ...any) {
	o.Error = &lfsError{Code: code, Message: fmt.Sprintf(format, args...)}
}

func (o *lfsResult) action(name, href string) {
	o.Actions = map[string]lfsAction{name: {Href: href, ExpiresIn: lfsLink}}
}

// lfsBatch answers the batch API. Links lead to this gate only: what the forge's
// storage says never goes to the agent.
func (g *Gate) lfsBatch(ctx context.Context, w http.ResponseWriter, r *http.Request, t *target, rp *repo, objects string) {
	var in struct {
		Operation string      `json:"operation"`
		Transfers []string    `json:"transfers"`
		Objects   []lfsObject `json:"objects"`
		HashAlgo  string      `json:"hash_algo"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLFSBody)).Decode(&in); err != nil {
		lfsMessage(w, http.StatusUnprocessableEntity, "the body is not a batch request")
		return
	}
	switch {
	case in.Operation != "download" && in.Operation != "upload":
		lfsMessage(w, http.StatusUnprocessableEntity, "operation must be download or upload")
		return
	case len(in.Transfers) > 0 && !contains(in.Transfers, "basic"):
		lfsMessage(w, http.StatusUnprocessableEntity, "the gate knows the basic transfer only")
		return
	case in.HashAlgo != "" && in.HashAlgo != "sha256":
		lfsMessage(w, http.StatusUnprocessableEntity, "the gate knows sha256 only")
		return
	case len(in.Objects) > maxLFSBatch:
		lfsMessage(w, http.StatusRequestEntityTooLarge, "at most %d objects in one batch", maxLFSBatch)
		return
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	base := scheme + "://" + r.Host + objects
	results := make([]lfsResult, len(in.Objects))
	var valid []int
	for i, o := range in.Objects {
		results[i].lfsObject = o
		switch {
		case !oidRE.MatchString(o.OID) || o.Size <= 0:
			results[i].fail(http.StatusUnprocessableEntity, "the oid must be a sha256 in lower case hex and the size above 0")
		case o.Size > g.objectLimit():
			results[i].fail(http.StatusUnprocessableEntity, "this object is larger than the %d MiB that the gate takes", g.objectLimit()>>20)
		default:
			valid = append(valid, i)
		}
	}
	link := func(o lfsObject) string { return base + o.OID + "?size=" + strconv.FormatInt(o.Size, 10) }
	var err error
	if in.Operation == "download" {
		err = g.planDownload(ctx, t, results, valid, link)
	} else {
		err = g.planUpload(rp, results, valid, link)
	}
	if err != nil {
		g.lfsFail(w, r, err)
		return
	}
	lfsReply(w, http.StatusOK, map[string]any{"transfer": "basic", "objects": results, "hash_algo": "sha256"})
}

// lfsFail answers an error of the LFS API with the status the spec names for it.
func (g *Gate) lfsFail(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := errors.AsType[*lfsHTTPError](err); ok {
		lfsMessage(w, e.status, "%s", e.message)
		return
	}
	if e, ok := errors.AsType[*ops.Error](err); ok && e.Code == ops.CodeLimitReached {
		lfsMessage(w, http.StatusInsufficientStorage, "%s", e.Message)
		return
	}
	g.fail(w, r, err, ops.Unavailable("the forge cannot be asked right now, try again"))
}

type lfsHTTPError struct {
	status  int
	message string
}

func (e *lfsHTTPError) Error() string { return e.message }

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}

// planDownload asks the forge, with the read credential, and gives a link of the gate to what it has.
func (g *Gate) planDownload(ctx context.Context, t *target, results []lfsResult, valid []int, link func(lfsObject) string) error {
	if len(valid) == 0 {
		return nil
	}
	asked := make([]lfsObject, len(valid))
	for n, i := range valid {
		asked[n] = results[i].lfsObject
	}
	cred, err := g.credential(ctx, t, t.object.Spec.ReadCredentialRef, "read")
	if err != nil {
		return err
	}
	answers, err := g.lfsAsk(ctx, t, cred, "download", asked)
	for _, i := range valid {
		o := &results[i]
		a, found := answers[o.OID]
		switch {
		case isStatus(err, http.StatusNotFound) || err == nil && (!found || a.Error == nil && a.Actions["download"].Href == ""):
			o.fail(http.StatusNotFound, "the forge does not have this object")
		case err == nil && a.Error != nil:
			o.fail(clampCode(a.Error.Code), "%s", cleanText(a.Error.Message, cred, 200))
		case err == nil:
			o.action("download", link(o.lfsObject))
		}
	}
	if err != nil && !isStatus(err, http.StatusNotFound) {
		return err
	}
	return nil
}

// planUpload gives upload actions to the gate itself for what it does not hold yet.
// Every object gets one, whether the gate holds it or not: what other sessions uploaded is not told.
func (g *Gate) planUpload(rp *repo, results []lfsResult, valid []int, link func(lfsObject) string) error {
	var fresh int64
	for _, i := range valid {
		fresh += results[i].Size
	}
	if fresh > g.limits.LFSPushBytes {
		return &lfsHTTPError{http.StatusRequestEntityTooLarge, fmt.Sprintf("this batch is %d MiB, a push may bring at most %d MiB of LFS objects", fresh>>20, g.limits.LFSPushBytes>>20)}
	}
	if fresh > 0 {
		done, err := g.reserve(rp, "", fresh, true)
		if err != nil {
			return err
		}
		done()
	}
	for _, i := range valid {
		results[i].action("upload", link(results[i].lfsObject))
	}
	return nil
}

func clampCode(code int) int {
	if code < 400 || code > 599 {
		return http.StatusNotFound
	}
	return code
}

// lfsSize reads the size that the link of a batch answer carries.
func (g *Gate) lfsSize(r *http.Request) (int64, bool) {
	n, err := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
	return n, err == nil && n > 0 && n <= g.objectLimit()
}

// objectLimit is the largest object: no more than a push may bring either.
func (g *Gate) objectLimit() int64 { return min(g.limits.LFSObjectBytes, g.limits.LFSPushBytes) }

// idleReader ends a transfer that sends nothing for lfsIdle.
type idleReader struct {
	io.Reader
	rc *http.ResponseController
}

func (r idleReader) Read(p []byte) (int, error) {
	_ = r.rc.SetReadDeadline(time.Now().Add(lfsIdle))
	return r.Reader.Read(p)
}

// lfsUpload takes one object: size and sha256 are checked while it is written, and
// it is kept only when both are right.
func (g *Gate) lfsUpload(ctx context.Context, w http.ResponseWriter, r *http.Request, rp *repo, session, oid string) {
	size, ok := g.lfsSize(r)
	if !ok {
		lfsMessage(w, http.StatusUnprocessableEntity, "the link carries no size that the gate takes, ask the batch API again")
		return
	}
	if r.ContentLength != size {
		lfsMessage(w, http.StatusUnprocessableEntity, "the body has %d bytes, the batch said %d", r.ContentLength, size)
		return
	}
	o := lfsObject{OID: oid, Size: size}
	body := idleReader{r.Body, http.NewResponseController(w)}
	if have, _ := rp.holds(o); have {
		_, _ = io.Copy(io.Discard, io.LimitReader(body, size))
		return
	}
	done, err := g.reserve(rp, session, size, true)
	if err != nil {
		g.lfsFail(w, r, err)
		return
	}
	defer done()
	if err := os.MkdirAll(rp.lfsTmp(), 0o700); err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	tmp, err := os.CreateTemp(rp.lfsTmp(), "put-*")
	if err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(body, size+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		g.log.DebugContext(ctx, "lfs upload", "error", err)
		lfsMessage(w, http.StatusBadRequest, "the body could not be read")
	case n != size:
		lfsMessage(w, http.StatusUnprocessableEntity, "the body has %d bytes, the batch said %d", n, size)
	case hex.EncodeToString(sum.Sum(nil)) != oid:
		lfsMessage(w, http.StatusUnprocessableEntity, "the sha256 of the body is not %s", oid)
	default:
		err := os.MkdirAll(filepath.Dir(rp.object(oid)), 0o700)
		if err == nil {
			err = os.Rename(tmp.Name(), rp.object(oid))
		}
		if err != nil {
			g.fail(w, r, err, ops.Internal())
		}
	}
}

// lfsDownload gives an object that the forge has: the gate fetches it with what the
// forge's batch answer says, checks it, and sends it on. Objects that are only held
// for a change are never given out.
func (g *Gate) lfsDownload(ctx context.Context, w http.ResponseWriter, r *http.Request, t *target, rp *repo, session, oid string) {
	size, ok := g.lfsSize(r)
	if !ok {
		lfsMessage(w, http.StatusUnprocessableEntity, "the link carries no size that the gate takes, ask the batch API again")
		return
	}
	o := lfsObject{OID: oid, Size: size}
	cred, err := g.credential(ctx, t, t.object.Spec.ReadCredentialRef, "read")
	if err != nil {
		g.fail(w, r, err, ops.Unavailable("the gate cannot reach its credentials right now, try again"))
		return
	}
	done, err := g.reserve(rp, session, size, false)
	if err != nil {
		g.lfsFail(w, r, err)
		return
	}
	defer done()
	if err := os.MkdirAll(rp.lfsTmp(), 0o700); err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	tmp, err := os.CreateTemp(rp.lfsTmp(), "get-*")
	if err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	if err := g.lfsFromForge(ctx, t, cred, o, tmp); err != nil {
		if isStatus(err, http.StatusNotFound) || errors.Is(err, errNoObject) {
			lfsMessage(w, http.StatusNotFound, "the forge does not have this object")
			return
		}
		g.log.WarnContext(ctx, "fetch an LFS object", "repository", t.name, "oid", oid, "error", err)
		lfsMessage(w, http.StatusBadGateway, "the gate could not fetch the object from the forge: %s", cleanText(err.Error(), cred, 200))
		return
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		g.fail(w, r, err, ops.Internal())
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	_, _ = io.Copy(w, tmp)
}

// dirBytes is the size of the files below dir; a directory that is not there has none.
func dirBytes(dir string) (int64, error) {
	var size int64
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return ignoreGone(err)
		}
		info, err := d.Info()
		if err == nil {
			size += info.Size()
		}
		return ignoreGone(err)
	})
	return size, err
}

// scanObjects decides what a push needs of Git LFS: every object it names must be at the gate
// or at the forge, else the push is refused with the missing ones named. The objects at the
// gate are what the forge does not have yet; they are searched like files.
func (g *Gate) scanObjects(ctx context.Context, p push, s *scanner) error {
	var first []lfsPointer
	seen := map[string]bool{}
	for _, ptr := range s.pointers {
		if !seen[ptr.OID] {
			seen[ptr.OID] = true
			first = append(first, ptr)
		}
	}
	var held []lfsPointer
	var away []lfsObject
	for _, ptr := range first {
		if p.forge {
			continue
		}
		have, err := p.repo.holds(ptr.lfsObject)
		switch {
		case err != nil:
			s.a.refuse = fmt.Sprintf("the pointer of %s names the object %.12s with %d bytes, but the gate holds another one with that id", showPath(ptr.path), ptr.OID, ptr.Size)
			return nil
		case have:
			held = append(held, ptr)
		default:
			away = append(away, ptr.lfsObject)
		}
	}
	if len(away) > 0 {
		cred, err := g.credential(ctx, p.target, p.target.object.Spec.ReadCredentialRef, "read")
		if err != nil {
			return err
		}
		have, err := g.lfsAtForge(ctx, p.target, cred, away)
		if err != nil {
			return err
		}
		var missing []string
		for _, ptr := range first {
			if slicesHas(held, ptr.OID) || have[ptr.OID] {
				continue
			}
			missing = append(missing, fmt.Sprintf("%s (%.12s)", cut(showPath(ptr.path), 120), ptr.OID))
		}
		if len(missing) > 0 {
			more := ""
			if len(missing) > maxMissing {
				more, missing = fmt.Sprintf(" and %d more", len(missing)-maxMissing), missing[:maxMissing]
			}
			s.a.refuse = "this push needs Git LFS objects that neither the gate nor the forge has: " + strings.Join(missing, ", ") + more +
				". Upload them first (git lfs push), then push again"
			return nil
		}
	}
	for _, ptr := range s.pointers {
		if !slicesHas(held, ptr.OID) {
			s.warn(contract.ChangeWarning{Code: contract.WarnNotScanned, Path: showPath(ptr.path), Commit: ptr.onlyIn(),
				Message: "this Git LFS object is at the forge already, its content is not checked here"})
		}
	}
	var total int64
	for _, ptr := range held {
		total += ptr.Size
		s.a.lfs = append(s.a.lfs, ptr.lfsObject)
	}
	if total > g.limits.LFSPushBytes {
		s.a.refuse = fmt.Sprintf("this push brings %d MiB of Git LFS objects, at most %d MiB", total>>20, g.limits.LFSPushBytes>>20)
		return nil
	}
	for _, ptr := range held {
		b := ptr.blob
		b.size = ptr.Size
		if ptr.Size > maxScanFile || ptr.Size > s.left {
			s.warn(contract.ChangeWarning{Code: contract.WarnNotScanned, Path: showPath(b.path), Message: "this Git LFS object is too large to be searched for secrets and hidden characters"})
			s.place(contract.HiddenPlace{Kind: string(contract.WarnNotScanned), Path: showPath(b.path), Commit: b.commit})
			continue
		}
		s.left -= ptr.Size
		text, err := os.ReadFile(p.repo.object(ptr.OID))
		if err != nil {
			return err
		}
		g.scanText(ctx, p.repo.held(), s, b, string(text), false)
	}
	return nil
}

func slicesHas(list []lfsPointer, oid string) bool {
	for _, p := range list {
		if p.OID == oid {
			return true
		}
	}
	return false
}

// pointersOf reads the pointers among the file versions of a diff, by the id of the blob.
func (g *Gate) pointersOf(ctx context.Context, dir string, entries []entry) (map[string]lfsObject, error) {
	var names strings.Builder
	seen := map[string]bool{}
	for _, e := range entries {
		for _, sha := range []string{e.oldSHA, e.newSHA} {
			if sha != zeroSHA && !seen[sha] {
				seen[sha] = true
				names.WriteString(sha + "\n")
			}
		}
	}
	found := map[string]lfsObject{}
	if names.Len() == 0 {
		return found, nil
	}
	out, err := g.outputWith(ctx, command{dir: dir, args: []string{"cat-file", "--batch-check=%(objecttype) %(objectname) %(objectsize)"}, stdin: strings.NewReader(names.String())})
	if err != nil {
		return nil, err
	}
	var small []blob
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[0] != "blob" {
			continue
		}
		if size, err := strconv.ParseInt(f[2], 10, 64); err == nil && size <= maxPointer {
			small = append(small, blob{sha: f[1], size: size})
		}
	}
	err = g.readBlobs(ctx, dir, small, func(b blob, text string) error {
		if o, ok := parsePointer(text); ok {
			found[b.sha] = o
		}
		return nil
	})
	return found, err
}

// lfsContent is the object of a pointer for a reviewer: from the gate, or else from the forge.
func (g *Gate) lfsContent(ctx context.Context, c changeRow, o lfsObject) (string, error) {
	if o.Size > maxBlob {
		return "", ops.LimitReached("this Git LFS object has %d bytes, more than the %d that are shown here", o.Size, maxBlob)
	}
	if b, err := os.ReadFile(g.repoFor(c.RepoURL).object(o.OID)); err == nil && int64(len(b)) == o.Size {
		return string(b), nil
	}
	gone := ops.NotFound("this Git LFS object is not kept at the gate, and the forge does not have it")
	t, err := g.find(ctx, c.RepoURL, c.Agent, c.SessionID)
	if err != nil {
		return "", gone
	}
	cred, err := g.credential(ctx, t, t.object.Spec.ReadCredentialRef, "read")
	if err != nil {
		return "", ops.Unavailable("the gate cannot reach its credentials right now, try again")
	}
	var buf bytes.Buffer
	switch err := g.lfsFromForge(ctx, t, cred, o, &buf); {
	case errors.Is(err, errNoObject) || isStatus(err, http.StatusNotFound):
		return "", gone
	case err != nil:
		g.log.WarnContext(ctx, "read an LFS object", "repository", t.name, "oid", o.OID, "error", err)
		return "", ops.Unavailable("the forge cannot be asked for this Git LFS object right now")
	}
	return buf.String(), nil
}

// sweepLFS removes the objects that no change needs any more, after a short grace, and
// those that no change ever named once they are a day old.
func (g *Gate) sweepLFS(ctx context.Context, r *repo) error {
	dirs, err := os.ReadDir(r.lfs())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := g.o.Pool.Query(ctx, `SELECT l.oid, bool_or(c.state IN ('pending', 'failed', 'approved', 'pushing')) FROM change_lfs l JOIN changes c ON c.id = l.change_id
		WHERE l.repo = $1 GROUP BY l.oid`, filepath.Base(r.dir))
	if err != nil {
		return err
	}
	needed := map[string]bool{}
	for rows.Next() {
		var oid string
		var need bool
		if err := rows.Scan(&oid, &need); err != nil {
			rows.Close()
			return err
		}
		needed[oid] = need
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	now := time.Now()
	for _, d := range dirs {
		files, err := os.ReadDir(filepath.Join(r.lfs(), d.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			info, err := f.Info()
			if err != nil {
				continue
			}
			age, path := now.Sub(info.ModTime()), filepath.Join(r.lfs(), d.Name(), f.Name())
			need, named := needed[f.Name()]
			switch {
			case d.Name() == "tmp":
				if age > lfsTmpAge {
					_ = os.Remove(path)
				}
			case need:
			case named && age > lfsGrace, !named && age > lfsPending:
				_ = os.Remove(path)
			}
		}
	}
	return nil
}
