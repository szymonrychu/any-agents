// Package repourl compares the URLs of repositories: the push gate and the
// controller of Repository objects have to agree on which ones are the same.
package repourl

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var (
	hostRE    = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)
	segmentRE = regexp.MustCompile(`^[A-Za-z0-9_~-][A-Za-z0-9._~-]*$`)
)

// Canonical brings the https URL of a repository into one form: the host in
// lower case, no default port, no .git. path is what follows the host.
func Canonical(raw string) (full, path string, err error) {
	bad := errors.New("not a plain https repository URL")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" {
		return "", "", bad
	}
	host := strings.TrimSuffix(strings.ToLower(u.Host), ":443")
	path = strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".git")
	if !hostRE.MatchString(host) || path == "" {
		return "", "", bad
	}
	for _, s := range strings.Split(path, "/") {
		if !segmentRE.MatchString(s) {
			return "", "", bad
		}
	}
	return "https://" + host + "/" + path, path, nil
}

// Key is equal for two URLs of one repository: GitHub and GitLab do not look at
// the case of a path. It is empty for what is not the URL of a repository.
func Key(raw string) string {
	full, _, err := Canonical(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(full)
}
