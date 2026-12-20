package webhook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/szymonrychu/any-agents/api/v1alpha1"
)

var (
	headSHA    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	actionName = regexp.MustCompile(`^[a-z_]{1,40}$`)
)

// Normalise turns the headers and the raw body of a delivery into an Event. It
// never trusts a shape: a value of the wrong type is a value the delivery does
// not carry, and a delivery that lacks what an event needs is an IgnoredError.
// The error is another kind only for a provider this package does not know.
func Normalise(provider v1alpha1.Provider, header http.Header, body []byte) (Event, error) {
	root, err := decode(body)
	if err != nil {
		return Event{}, err
	}
	switch provider {
	case v1alpha1.ProviderGitHub:
		return normaliseGitHub(header.Get("X-GitHub-Event"), root)
	case v1alpha1.ProviderGitLab:
		return normaliseGitLab(header.Get("X-Gitlab-Event"), root)
	}
	return Event{}, fmt.Errorf("unknown provider %q", provider)
}

// groupValue is the shape of a Generic group key value: safe text only.
var groupValue = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

// NormaliseGeneric turns a Generic delivery into an Event. The event name is
// already checked by the caller. The raw body is the Body of the event, to
// reach a prompt only as marked text. The group is "generic/<hook>/<value>"
// when the field at the group key path holds safe text or an integer.
func NormaliseGeneric(hook string, src v1alpha1.GenericSource, event string, body []byte) Event {
	ev := Event{Provider: v1alpha1.ProviderGeneric, Name: v1alpha1.EventName(event), Body: strings.ToValidUTF8(string(body), "?")}
	if src.GroupKeyPath == nil && src.StaleAfterPath == nil {
		return ev
	}
	root, err := decode(body)
	if err != nil {
		return ev
	}
	if src.GroupKeyPath != nil {
		value := at(root, strings.Split(*src.GroupKeyPath, ".")...)
		text := str(value)
		if n, ok := integer(value); ok {
			text = strconv.FormatInt(n, 10)
		}
		if groupValue.MatchString(text) {
			ev.Group = "generic/" + hook + "/" + text
		}
	}
	if src.StaleAfterPath != nil {
		if t, err := time.Parse(time.RFC3339, str(at(root, strings.Split(*src.StaleAfterPath, ".")...))); err == nil {
			ev.StaleAfter = &t
		}
	}
	return ev
}

type object = map[string]any

// decode reads one JSON object. Numbers stay json.Number, so an integer is
// told from a fraction and from text.
func decode(body []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, ignored("not JSON")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, ignored("not JSON")
	}
	root, ok := value.(object)
	if !ok {
		return nil, ignored("not a JSON object")
	}
	return root, nil
}

// at walks nested objects; any step that is not an object ends in nil.
func at(v any, path ...string) any {
	for _, key := range path {
		m, ok := v.(object)
		if !ok {
			return nil
		}
		v = m[key]
	}
	return v
}

func obj(v any) (object, bool) {
	m, ok := v.(object)
	return m, ok
}

func text(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

// integer is a JSON number without a fraction or exponent. Text and booleans are not integers.
func integer(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

func boolean(v any) *bool {
	if b, ok := v.(bool); ok {
		return &b
	}
	return nil
}

// truthy follows the rule of the receiver this replaces for the system flag:
// anything but null, false, zero, empty text and empty collections is true.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		f, err := x.Float64()
		return err != nil || f != 0
	case []any:
		return len(x) > 0
	case object:
		return len(x) > 0
	}
	return true
}

// body is the text of a comment: null and absent are empty, anything but text is refused.
func bodyText(v any) (string, bool) {
	if v == nil {
		return "", true
	}
	return text(v)
}

func sha(v any) string {
	if s, ok := text(v); ok && headSHA.MatchString(s) {
		return s
	}
	return ""
}

// cleanAction keeps an action only when it looks like one, so the text of a
// delivery cannot reach a prompt or a log through it.
func cleanAction(s string) string {
	if actionName.MatchString(s) {
		return s
	}
	return ""
}

func str(v any) string {
	s, _ := text(v)
	return s
}

func githubActor(v any) Actor {
	var a Actor
	a.Login = str(at(v, "login"))
	a.ID, _ = integer(at(v, "id"))
	return a
}

func gitlabActor(login, id any) Actor {
	var a Actor
	a.Login = str(login)
	a.ID, _ = integer(id)
	return a
}

var errNoNumber = ignored("no number")

func normaliseGitHub(event string, p object) (Event, error) {
	ev := Event{Provider: v1alpha1.ProviderGitHub, Name: v1alpha1.EventName(event), Action: cleanAction(str(p["action"]))}
	if !slices.Contains(eventsOf[v1alpha1.ProviderGitHub], ev.Name) {
		return Event{}, ignored("event")
	}
	repo, ok := text(at(p, "repository", "full_name"))
	if !ok || repo == "" {
		return Event{}, ignored("no repository")
	}
	ev.Repository = repo
	ev.RepositoryID = repo
	ev.Sender = githubActor(p["sender"])

	var pr, note object
	switch ev.Name {
	case v1alpha1.EventPullRequest, v1alpha1.EventPullRequestReviewComment, v1alpha1.EventPullRequestReview:
		var ok bool
		if pr, ok = obj(p["pull_request"]); !ok {
			return Event{}, ignored("no pull request")
		}
		switch ev.Name {
		case v1alpha1.EventPullRequestReviewComment:
			note, ok = obj(p["comment"])
		case v1alpha1.EventPullRequestReview:
			note, ok = obj(p["review"])
		}
		if ev.Name != v1alpha1.EventPullRequest && !ok {
			return Event{}, ignored("no comment")
		}
	case v1alpha1.EventIssueComment:
		issue, ok := obj(p["issue"])
		if !ok {
			return Event{}, ignored("not a pull request")
		}
		if _, onPullRequest := issue["pull_request"]; !onPullRequest {
			return Event{}, ignored("not a pull request")
		}
		pr = issue
		if note, ok = obj(p["comment"]); !ok {
			return Event{}, ignored("no comment")
		}
	default:
		return Event{}, ignored("event")
	}

	number, ok := integer(pr["number"])
	if !ok {
		return Event{}, errNoNumber
	}
	ev.Number = number
	ev.Author = githubActor(pr["user"])
	ev.Title, _ = text(pr["title"])
	ev.Body, _ = text(pr["body"])
	ev.State = githubState(pr)

	if ev.Name != v1alpha1.EventIssueComment {
		ev.Draft = boolean(pr["draft"])
		ev.BaseBranch = str(at(pr, "base", "ref"))
		ev.HeadBranch = str(at(pr, "head", "ref"))
		ev.HeadSHA = sha(at(pr, "head", "sha"))
		headRepo, _ := text(at(pr, "head", "repo", "full_name"))
		fork := headRepo != repo
		ev.Fork = &fork
	}
	if note != nil {
		comment, ok := bodyText(note["body"])
		if !ok {
			return Event{}, ignored("no text")
		}
		ev.Comment = comment
		ev.Commenter = githubActor(note["user"])
		ev.CommentID, _ = integer(note["id"])
		ev.CommentURL = commentURL(note["html_url"], repo)
		if ev.Name == v1alpha1.EventPullRequestReview {
			ev.ReviewState = v1alpha1.ReviewState(strings.ToLower(str(note["state"])))
		}
	}
	return ev, nil
}

func githubState(pr object) v1alpha1.EventState {
	if merged, ok := pr["merged"].(bool); ok && merged {
		return "merged"
	}
	switch str(pr["state"]) {
	case "open":
		return "open"
	case "closed":
		return "closed"
	}
	return ""
}

// commentURL keeps a link only when it is a plain anchor on a pull request or
// issue of this repository, so nothing else can be smuggled into a prompt.
func commentURL(v any, repo string) string {
	s, ok := text(v)
	if !ok {
		return ""
	}
	pattern := regexp.MustCompile(`^` + regexp.QuoteMeta("https://github.com/"+repo+"/") + `(pull|issues)/[0-9]+#[a-z_]+-?[0-9]+$`)
	if pattern.MatchString(s) {
		return s
	}
	return ""
}

func normaliseGitLab(event string, p object) (Event, error) {
	var kind v1alpha1.EventName
	switch event {
	case "Merge Request Hook":
		kind = v1alpha1.EventMergeRequest
	case "Note Hook":
		kind = v1alpha1.EventNote
	default:
		return Event{}, ignored("event")
	}
	if str(p["object_kind"]) != string(kind) {
		return Event{}, ignored("event")
	}
	ev := Event{Provider: v1alpha1.ProviderGitLab, Name: kind}
	project, ok := integer(at(p, "project", "id"))
	if !ok {
		return Event{}, ignored("no project id")
	}
	ev.ProjectID = project
	ev.RepositoryID = strconv.FormatInt(project, 10)
	ev.Sender = gitlabActor(at(p, "user", "username"), at(p, "user", "id"))
	attrs, ok := obj(p["object_attributes"])
	if !ok {
		return Event{}, ignored("no attributes")
	}

	var mr object
	if kind == v1alpha1.EventMergeRequest {
		mr = attrs
		ev.Action = gitlabAction(attrs, p["changes"])
		ev.HeadSHA = sha(at(attrs, "last_commit", "id"))
	} else {
		if str(attrs["noteable_type"]) != "MergeRequest" { //nolint:misspell // GitLab spells the field so
			return Event{}, ignored("not a merge request")
		}
		if truthy(attrs["system"]) {
			return Event{}, ignored("system note")
		}
		if mr, ok = obj(p["merge_request"]); !ok {
			return Event{}, ignored("no merge request")
		}
		comment, ok := bodyText(attrs["note"])
		if !ok {
			return Event{}, ignored("no text")
		}
		ev.Action = "created"
		ev.Comment = comment
		ev.Commenter = gitlabActor(nil, attrs["author_id"])
		ev.CommentID, _ = integer(attrs["id"])
	}
	number, ok := integer(mr["iid"])
	if !ok {
		return Event{}, errNoNumber
	}
	ev.Number = number
	ev.Author = gitlabActor(nil, mr["author_id"])
	ev.Draft = boolean(mr["draft"])
	ev.State = gitlabState(str(mr["state"]))
	ev.BaseBranch = str(mr["target_branch"])
	ev.HeadBranch = str(mr["source_branch"])
	ev.Title, _ = text(mr["title"])
	ev.Body, _ = text(mr["description"])
	source, sourceOK := integer(mr["source_project_id"])
	target, targetOK := integer(mr["target_project_id"])
	fork := !sourceOK || !targetOK || source != project || target != project
	ev.Fork = &fork
	return ev, nil
}

func gitlabState(s string) v1alpha1.EventState {
	switch s {
	case "opened":
		return "open"
	case "closed", "merged", "locked":
		return v1alpha1.EventState(s)
	}
	return ""
}

// gitlabAction maps the merge request actions of GitLab to the names GitHub
// uses, so one rule reads the same on both forges. GitLab has no event for a
// push to the branch or for leaving draft: an "update" that carries oldrev has
// a new commit, and one whose changes turn draft from true to false left draft.
func gitlabAction(attrs object, changes any) string {
	action := cleanAction(str(attrs["action"]))
	switch action {
	case "open":
		return "opened"
	case "reopen":
		return "reopened"
	case "close":
		return "closed"
	case "merge":
		return "merged"
	case "update":
		if oldrev, ok := text(attrs["oldrev"]); ok && oldrev != "" {
			return "synchronize"
		}
		draft := at(changes, "draft")
		previous, current := boolean(at(draft, "previous")), boolean(at(draft, "current"))
		if previous != nil && current != nil && *previous && !*current {
			return "ready_for_review"
		}
		return "updated"
	}
	return action
}
