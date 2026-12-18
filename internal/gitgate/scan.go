package gitgate

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/szymonrychu/any-agents/internal/contract"
	"github.com/szymonrychu/any-agents/internal/transcript"
)

const (
	// maxWarnings is how many warnings of one kind are listed, and maxPlaces how
	// many hidden parts; all of them are counted.
	maxWarnings = 20
	maxPlaces   = 200
	// maxScanFile and maxScan bound the text that is searched, per file and per push.
	maxScanFile = 1 << 20
	maxScan     = 32 << 20
	// maxPointer is the largest file that git-lfs takes for a pointer.
	maxPointer = 1024
)

// severity is the order in which the kinds of warnings are shown.
var severity = []contract.WarningCode{contract.WarnCI, contract.WarnSecret, contract.WarnBidi, contract.WarnInvisible, contract.WarnOnlyInCommit,
	contract.WarnSymlink, contract.WarnSubmodule, contract.WarnExecutable, contract.WarnNotScanned, contract.WarnTooLarge}

// scan looks at every file version that the push brings, also those that a
// later commit removed again, and at the messages. The objects of Git LFS pointers
// that the gate holds are searched like files.
func (g *Gate) scan(ctx context.Context, p push, a *analysis, entries []entry, blobs []blob, messages []string) error {
	dir := p.repo.held()
	s := &scanner{a: a, inDiff: map[string]bool{}, kinds: map[contract.WarningCode]*kind{}, left: maxScan}
	for i, e := range entries {
		s.inDiff[e.path], s.inDiff[e.oldPath] = true, true
		s.modes(e, a.files[i])
		if e.status != 'D' {
			s.hide(hiddenLines(e.path), contract.HiddenPlace{Path: showPath(e.path)})
		}
	}
	for i, m := range messages {
		for _, f := range findings(m, nil) {
			s.warn(contract.ChangeWarning{Code: f.code, Message: "the message of this commit holds " + f.what, Commit: a.commits[i].SHA})
		}
		s.hide(hiddenLines(m), contract.HiddenPlace{Commit: a.commits[i].SHA})
	}
	var read []blob
	for _, b := range blobs {
		if b.gone && !s.inDiff[b.path] {
			s.lost = append(s.lost, b)
			s.hide(hiddenLines(b.path), contract.HiddenPlace{Path: showPath(b.path), Commit: b.commit})
		}
		if ci(b.path) && !s.inDiff[b.path] {
			s.warn(contract.ChangeWarning{Code: contract.WarnCI, Path: showPath(b.path), Message: "a commit of this push changes a CI file"})
		}
		switch {
		case b.size <= maxPointer:
		case b.size > maxScanFile || b.size > s.left:
			s.warn(contract.ChangeWarning{Code: contract.WarnNotScanned, Path: showPath(b.path), Message: "this file is too large to be searched for secrets and hidden characters"})
			s.place(contract.HiddenPlace{Kind: string(contract.WarnNotScanned), Path: showPath(b.path), Commit: b.commit})
			continue
		}
		s.left -= b.size
		read = append(read, b)
	}
	err := g.readBlobs(ctx, dir, read, func(b blob, text string) error {
		if o, ok := parsePointer(text); ok {
			s.pointers = append(s.pointers, lfsPointer{blob: b, lfsObject: o})
			return nil
		}
		g.scanText(ctx, dir, s, b, text, true)
		return nil
	})
	if err != nil {
		return err
	}
	if err := g.scanObjects(ctx, p, s); err != nil {
		return err
	}
	if a.refuse != "" {
		return nil
	}
	for _, b := range s.lost {
		s.warn(contract.ChangeWarning{Code: contract.WarnOnlyInCommit, Path: showPath(b.path), Commit: b.commit,
			Message: "only a commit of this push holds this file, the final state does not; pushing publishes it all the same"})
	}
	for _, code := range severity {
		if k := s.kinds[code]; k != nil {
			a.warnings = append(a.warnings, k.list...)
			a.totals = append(a.totals, contract.WarningTotal{Code: code, Count: k.count})
		}
	}
	return nil
}

type scanner struct {
	a        *analysis
	inDiff   map[string]bool
	lost     []blob
	kinds    map[contract.WarningCode]*kind
	left     int64 // of the text that is searched in one push
	pointers []lfsPointer
}

// lfsPointer is a pointer file of a new file version.
type lfsPointer struct {
	blob
	lfsObject
}

// scanText searches the text of one file, or of one Git LFS object. A file is compared with
// the published version, whose lines are not news.
func (g *Gate) scanText(ctx context.Context, dir string, s *scanner, b blob, text string, compare bool) {
	if isBinary(text) {
		s.place(contract.HiddenPlace{Kind: "binary", Path: showPath(b.path), Commit: b.commit, Size: b.size})
		return
	}
	found, hidden := findings(text, nil), hiddenLines(text)
	if len(found) == 0 && len(hidden) == 0 {
		return
	}
	if compare {
		if before, err := g.output(ctx, dir, "cat-file", "blob", tree(s.a.base)+":"+b.path); err == nil {
			old := map[string]bool{}
			for line := range strings.Lines(before) {
				old[strings.TrimRight(line, "\r\n")] = true
			}
			found = findings(text, old)
			hidden = slices.DeleteFunc(hidden, func(h hiddenLine) bool { return old[h.text] })
		}
	}
	for _, h := range hidden {
		s.place(contract.HiddenPlace{Kind: h.label, Characters: h.chars, Path: showPath(b.path), Line: h.line, Commit: b.onlyIn()})
	}
	for _, f := range found {
		m := "this file holds " + f.what
		if b.gone {
			m = "a commit of this push holds " + f.what + ", a later one removes it; pushing publishes it all the same"
		}
		s.warn(contract.ChangeWarning{Code: f.code, Message: m, Path: showPath(b.path), Line: f.line, Commit: b.onlyIn()})
	}
}

// kind is what there is of one kind of warning. Each has its own limit, so that
// many harmless ones cannot push out one that matters.
type kind struct {
	list  []contract.ChangeWarning
	count int
}

func (s *scanner) warn(w contract.ChangeWarning) {
	k := s.kinds[w.Code]
	if k == nil {
		k = &kind{}
		s.kinds[w.Code] = k
	}
	if k.count++; k.count <= maxWarnings {
		k.list = append(k.list, w)
	}
}

// place records a part of the push that is not shown.
func (s *scanner) place(p contract.HiddenPlace) {
	if s.a.hidden.Count++; s.a.hidden.Count <= maxPlaces {
		s.a.hidden.Places = append(s.a.hidden.Places, p)
	}
}

func (s *scanner) hide(parts []hiddenLine, at contract.HiddenPlace) {
	for _, h := range parts {
		at.Kind, at.Characters = h.label, h.chars
		s.place(at)
	}
}

// modes warns about what a diff of text does not show well.
func (s *scanner) modes(e entry, f contract.ChangeFile) {
	add := func(code contract.WarningCode, message string) {
		s.warn(contract.ChangeWarning{Code: code, Path: f.Path, Message: message})
	}
	if ci(e.path) || ci(e.oldPath) {
		add(contract.WarnCI, "this file controls CI: a push may run it with the secrets of the repository")
	}
	for _, f := range findings(e.path, nil) {
		add(f.code, "the name of this file holds "+f.what)
	}
	switch {
	case e.oldMode == modeSubmodule || e.newMode == modeSubmodule:
		add(contract.WarnSubmodule, "a submodule pointer: what is behind the new commit is not shown here")
	case e.newMode == modeSymlink:
		add(contract.WarnSymlink, "a symbolic link")
	case e.newMode == modeExecutable && e.oldMode != modeExecutable:
		add(contract.WarnExecutable, "this file becomes executable")
	}
	if f.TooLarge {
		add(contract.WarnTooLarge, "the diff of this file is too large to be shown in parts, look at the patch")
	}
}

// blob is a file version that the forge does not have.
type blob struct {
	sha, path string
	size      int64
	commit    string // the first commit of the push that has it
	gone      bool   // the pushed head does not have it
}

// onlyIn is the commit that holds the file version when the final state does not.
func (b blob) onlyIn() string {
	if b.gone {
		return b.commit
	}
	return ""
}

// newBlobs lists them, each with one path it has.
func (g *Gate) newBlobs(ctx context.Context, dir, head string, a *analysis) ([]blob, error) {
	objects, err := g.output(ctx, dir, append([]string{"rev-list", "--objects", head}, a.excluding()...)...)
	if err != nil {
		return nil, err
	}
	out := ""
	if objects != "" {
		if out, err = g.outputWith(ctx, command{dir: dir, args: []string{"cat-file", "--batch-check=%(objecttype) %(objectname) %(objectsize) %(rest)"},
			stdin: strings.NewReader(objects + "\n")}); err != nil {
			return nil, err
		}
	}
	var all []blob
	at := map[string]int{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, " ", 4)
		if len(f) != 4 || f[0] != "blob" {
			continue
		}
		size, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("git cat-file: %w", err)
		}
		if size > g.limits.PackBytes {
			a.refuse = fmt.Sprintf("a file is larger than %d MiB: %s", g.limits.PackBytes>>20, cut(showPath(f[3]), maxSubject))
			return nil, nil
		}
		at[f[1]] = len(all)
		all = append(all, blob{sha: f[1], path: f[3], size: size, gone: true})
	}

	// Walk the files of every new commit, oldest first. Trees can refer to each
	// other, so a few objects can stand for billions of files: the count ends that.
	commits := []string{head}
	if len(a.commits) > 0 {
		commits = commits[:0]
		for _, c := range a.commits {
			commits = append(commits, c.SHA)
		}
	}
	for _, commit := range commits {
		many, err := g.walk(ctx, dir, commit, func(sha string) {
			if i, ok := at[sha]; ok {
				if all[i].commit == "" {
					all[i].commit = commit
				}
				all[i].gone = all[i].gone && commit != head
			}
		})
		if err != nil {
			return nil, err
		}
		if many {
			a.refuse = fmt.Sprintf("a commit has too many files, at most %d", g.limits.TreeFiles)
			return nil, nil
		}
	}
	return all, nil
}

// walk calls f with the object of every file of a commit. It stops and reports
// many when there are more than the limit.
func (g *Gate) walk(ctx context.Context, dir, commit string, f func(sha string)) (many bool, err error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	n := 0
	w := &lineWriter{line: func(sha string) {
		if n++; n > g.limits.TreeFiles {
			many = true
			cancel()
			return
		}
		f(sha)
	}}
	err = g.git(ctx, command{dir: dir, args: []string{"ls-tree", "-r", "--format=%(objectname)", commit}, stdout: w})
	if many {
		return true, nil
	}
	return false, err
}

// lineWriter calls line with every line written to it.
type lineWriter struct {
	rest []byte
	line func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.rest = append(w.rest, p...)
	for {
		i := bytes.IndexByte(w.rest, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.line(string(w.rest[:i]))
		w.rest = w.rest[i+1:]
	}
}

// readBlobs calls f with the content of each blob, in order.
func (g *Gate) readBlobs(ctx context.Context, dir string, blobs []blob, f func(blob, string) error) error {
	if len(blobs) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var names strings.Builder
	for _, b := range blobs {
		names.WriteString(b.sha + "\n")
	}
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		err := g.git(ctx, command{dir: dir, args: []string{"cat-file", "--batch"}, stdin: strings.NewReader(names.String()), stdout: pw})
		_ = pw.CloseWithError(err)
	}()
	err := func() error {
		in := bufio.NewReader(pr)
		for _, b := range blobs {
			if _, err := in.ReadString('\n'); err != nil {
				return err
			}
			buf := make([]byte, b.size+1) // a newline follows
			if _, err := io.ReadFull(in, buf); err != nil {
				return err
			}
			if err := f(b, string(buf[:b.size])); err != nil {
				return err
			}
		}
		return nil
	}()
	_ = pr.CloseWithError(err)
	cancel()
	<-done
	return err
}

// isBinary decides as git does: a NUL byte near the start.
func isBinary(text string) bool { return strings.IndexByte(text[:min(len(text), 8000)], 0) >= 0 }

// finding is something in a text that a reader would not see, or should not publish.
type finding struct {
	code contract.WarningCode
	what string
	line int // the first one
}

// findings searches a text, line by line, and reports the first line of each
// kind. Lines that are in old too are left out.
func findings(text string, old map[string]bool) []finding {
	var out []finding
	seen := map[contract.WarningCode]bool{}
	n := 0
	for line := range strings.Lines(text) {
		n++
		line = strings.TrimRight(line, "\r\n")
		add := func(code contract.WarningCode, what string) {
			if !seen[code] && !old[line] {
				seen[code] = true
				out = append(out, finding{code, what, n})
			}
		}
		if !ascii(line) {
			bidi, invisible := hiddenIn(line, n == 1)
			if bidi {
				add(contract.WarnBidi, "characters that change the direction of the text, so it reads differently from what it is")
			}
			if invisible {
				add(contract.WarnInvisible, "characters that cannot be seen")
			}
		}
		if strings.ContainsAny(line, "\x1b\b\x7f") || strings.Contains(line, "\r") {
			add(contract.WarnInvisible, "control characters that hide text in a terminal")
		}
		if transcript.Mask(line) != line {
			add(contract.WarnSecret, "text that looks like a secret")
		}
	}
	return out
}

func ascii(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isBidi(r rune) bool {
	return r == 0x061c || r == 0x200e || r == 0x200f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

func isInvisible(r rune) bool {
	switch {
	case r == 0x00ad, r == 0x034f, r == 0x115f, r == 0x1160, r == 0x17b4, r == 0x17b5, r == 0x180e, r == 0x3164, r == 0xfeff, r == 0xffa0,
		r >= 0x200b && r <= 0x200d, r >= 0x2060 && r <= 0x2065, r >= 0x206a && r <= 0x206f,
		r >= 0xfe00 && r <= 0xfe0e, r >= 0xe0000 && r <= 0xe0fff:
		return true
	}
	return r > 0x7f && unicode.IsControl(r)
}

// hidden is a character that must not appear as it is in a path.
func hidden(r rune) bool {
	return unicode.IsControl(r) || isBidi(r) || isInvisible(r) || r == 0x2028 || r == 0x2029
}

// hiddenIn looks for both kinds. A byte order mark at the start of a file and
// the joiner inside an emoji are what they should be.
func hiddenIn(line string, first bool) (bidi, invisible bool) {
	var last rune
	for i, r := range line {
		switch {
		case isBidi(r):
			bidi = true
		case r == 0xfeff && first && i == 0:
		case r == 0x200d && (last == 0xfe0f || last >= 0x1f000 || (last >= 0x2600 && last <= 0x27bf)):
		case isInvisible(r):
			invisible = true
		}
		last = r
	}
	return bidi, invisible
}

// ci reports a file that a forge or a CI system runs by itself.
func ci(p string) bool {
	p = strings.ToLower(p)
	for _, dir := range []string{".github/workflows/", ".github/actions/", ".gitlab/ci/", ".gitlab/agents/", ".circleci/", ".buildkite/",
		".gitea/workflows/", ".forgejo/workflows/", ".woodpecker/", ".tekton/", ".teamcity/"} {
		if strings.HasPrefix(p, dir) || strings.Contains(p, "/"+dir) {
			return true
		}
	}
	base := path.Base(p)
	switch base {
	case "action.yml", "action.yaml", "jenkinsfile", ".travis.yml", "azure-pipelines.yml", "bitbucket-pipelines.yml", ".drone.yml", ".woodpecker.yml", ".cirrus.yml":
		return true
	}
	return strings.HasSuffix(base, ".gitlab-ci.yml") || strings.HasSuffix(base, ".gitlab-ci.yaml")
}
