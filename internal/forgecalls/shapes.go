package forgecalls

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	open  = "open"
	merge = "merge"
)

type call struct {
	provider, action, repository string
	number                       int64
	head, base, title, text      string
}

type shape struct {
	provider, action string
	parse            func(args map[string]any) (call, error)
}

var shapes = map[string]shape{
	"create_pull_request": {"github", open, func(a map[string]any) (c call, err error) {
		if c.repository, err = githubRepo(a); err != nil {
			return
		}
		if c.title, c.head, c.base, err = three(a, "title", "head", "base"); err != nil {
			return
		}
		c.text, err = optional(a, "body")
		return
	}},
	"merge_pull_request": {"github", merge, func(a map[string]any) (c call, err error) {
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
	"create_merge_request": {"gitlab", open, func(a map[string]any) (c call, err error) {
		if c.repository, err = gitlabRepo(a); err != nil {
			return
		}
		if c.title, c.head, c.base, err = three(a, "title", "source_branch", "target_branch"); err != nil {
			return
		}
		c.text, err = optional(a, "description")
		return
	}},
	"merge_merge_request": {"gitlab", merge, func(a map[string]any) (c call, err error) {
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
	parts := strings.Split(path, "/")
	if len(parts) < 2 {
		return "", fmt.Errorf("project_id must be the full path of the project, not a number")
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
