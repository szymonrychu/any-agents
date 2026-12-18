package forgecalls

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/szymonrychu/any-agents/internal/contract"
)

const (
	open  = "open"
	merge = "merge"
)

type call struct {
	provider, action, repository string
	number                       int64
	head, base, title, text      string
	expect                       string
	options                      []contract.ForgeOption
}

type shape struct {
	provider, action string
	// keys are all the arguments the tool has; any other one is refused. options are shown to the person.
	keys, options []string
	// expectKey is the argument that binds a merge to its head commit.
	expectKey string
	parse     func(args map[string]any) (call, error)
}

const maxOption = 1000

var shapes = map[string]shape{
	"create_pull_request": {provider: "github", action: open,
		keys:    []string{"owner", "repo", "title", "head", "base", "body", "draft", "maintainer_can_modify", "reviewers"},
		options: []string{"draft", "maintainer_can_modify", "reviewers"},
		parse: func(a map[string]any) (c call, err error) {
			if c.repository, err = githubRepo(a); err != nil {
				return
			}
			if c.title, c.head, c.base, err = three(a, "title", "head", "base"); err != nil {
				return
			}
			c.text, err = optional(a, "body")
			return
		}},
	"merge_pull_request": {provider: "github", action: merge, expectKey: "expectedHeadSha",
		keys:    []string{"owner", "repo", "pullNumber", "commit_title", "commit_message", "merge_method", "expectedHeadSha"},
		options: []string{"merge_method"},
		parse: func(a map[string]any) (c call, err error) {
			if c.repository, err = githubRepo(a); err != nil {
				return
			}
			if c.number, err = integer(a, "pullNumber"); err != nil {
				return
			}
			if c.title, err = optional(a, "commit_title"); err != nil {
				return
			}
			c.text, err = optional(a, "commit_message")
			return
		}},
	"create_merge_request": {provider: "gitlab", action: open,
		keys: []string{"project_id", "title", "source_branch", "target_branch", "description", "target_project_id", "assignee_ids", "reviewer_ids", "labels", "draft",
			"allow_collaboration", "remove_source_branch", "squash"},
		options: []string{"assignee_ids", "reviewer_ids", "labels", "draft", "allow_collaboration", "remove_source_branch", "squash"},
		parse: func(a map[string]any) (c call, err error) {
			if c.repository, err = gitlabRepo(a); err != nil {
				return
			}
			if t, ok := a["target_project_id"]; ok && fmt.Sprint(t) != fmt.Sprint(a["project_id"]) {
				return c, fmt.Errorf("target_project_id must be the project itself: a merge request into another project cannot be approved")
			}
			if c.title, c.head, c.base, err = three(a, "title", "source_branch", "target_branch"); err != nil {
				return
			}
			c.text, err = optional(a, "description")
			return
		}},
	"merge_merge_request": {provider: "gitlab", action: merge, expectKey: "sha",
		keys: []string{"project_id", "merge_request_iid", "sha", "auto_merge", "merge_commit_message", "merge_when_pipeline_succeeds", "should_remove_source_branch",
			"squash_commit_message", "squash"},
		options: []string{"auto_merge", "merge_when_pipeline_succeeds", "should_remove_source_branch", "squash_commit_message", "squash"},
		parse: func(a map[string]any) (c call, err error) {
			if c.repository, err = gitlabRepo(a); err != nil {
				return
			}
			if c.number, err = integer(a, "merge_request_iid"); err != nil {
				return
			}
			c.text, err = optional(a, "merge_commit_message")
			return
		}},
}

// fill checks the keys against the list, takes the options and the head commit the agent says it merges.
func (sh shape) fill(a map[string]any, c *call) error {
	for k := range a {
		if !slices.Contains(sh.keys, k) {
			return fmt.Errorf("the argument %q is not one this call may have", k)
		}
	}
	if sh.expectKey != "" {
		c.expect, _ = a[sh.expectKey].(string)
	}
	for _, k := range sh.options {
		v, ok := a[k]
		if !ok || v == nil {
			continue
		}
		text := fmt.Sprint(v)
		if _, scalar := v.(string); !scalar {
			if _, num := v.(json.Number); !num {
				if _, flag := v.(bool); !flag {
					raw, _ := json.Marshal(v)
					text = string(raw)
				}
			}
		}
		if len(text) > maxOption {
			return fmt.Errorf("the argument %s is longer than %d bytes: it cannot be shown to a person", k, maxOption)
		}
		c.options = append(c.options, contract.ForgeOption{Name: k, Value: text})
	}
	slices.SortFunc(c.options, func(x, y contract.ForgeOption) int { return strings.Compare(x.Name, y.Name) })
	return nil
}

var name = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func githubRepo(a map[string]any) (string, error) {
	owner, err := required(a, "owner")
	if err != nil {
		return "", err
	}
	repo, err := required(a, "repo")
	if err != nil {
		return "", err
	}
	if !name.MatchString(owner) || !name.MatchString(repo) {
		return "", fmt.Errorf("owner and repo must be plain names")
	}
	return owner + "/" + repo, nil
}

func gitlabRepo(a map[string]any) (string, error) {
	raw, err := required(a, "project_id")
	if err != nil {
		return "", err
	}
	path, err := url.PathUnescape(raw)
	if err != nil {
		return "", fmt.Errorf("project_id is not a project path")
	}
	if isNumber(path) {
		return path, nil
	}
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return "", fmt.Errorf("project_id must be the full path of the project or its number")
	}
	for _, p := range parts {
		if !name.MatchString(p) {
			return "", fmt.Errorf("project_id is not a project path")
		}
	}
	return path, nil
}

func required(a map[string]any, key string) (string, error) {
	s, ok := a[key].(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("the argument %s must be a text", key)
	}
	return s, nil
}

func optional(a map[string]any, key string) (string, error) {
	v, present := a[key]
	if !present || v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("the argument %s must be a text", key)
	}
	return s, nil
}

func three(a map[string]any, k1, k2, k3 string) (string, string, string, error) {
	var out [3]string
	for i, k := range []string{k1, k2, k3} {
		s, err := required(a, k)
		if err != nil {
			return "", "", "", err
		}
		out[i] = s
	}
	return out[0], out[1], out[2], nil
}

func integer(a map[string]any, key string) (int64, error) {
	var text string
	switch v := a[key].(type) {
	case json.Number:
		text = v.String()
	case string:
		text = v
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("the argument %s must be a number above 0", key)
	}
	return n, nil
}

// decode reads a JSON object, numbers kept as written.
func decode(raw json.RawMessage) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil || dec.More() {
		return nil, fmt.Errorf("the arguments must be one JSON object")
	}
	return m, nil
}

func isNumber(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }
