package pluginapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// GitHub endpoints are variables so tests can point them at an httptest server.
var (
	githubWebBase = "https://github.com"
	githubAPIBase = "https://api.github.com"
	repoHTTP      = &http.Client{Timeout: 3 * time.Minute}
)

var (
	repoSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	repoRefPattern     = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// RepoRef identifies a plugin source hosted in a GitHub repository.
type RepoRef struct {
	Owner string
	Repo  string
	Ref   string // branch, tag, or commit; empty means the default branch
}

// String renders the canonical owner/repo[@ref] form.
func (r RepoRef) String() string {
	s := r.Owner + "/" + r.Repo
	if r.Ref != "" {
		s += "@" + r.Ref
	}
	return s
}

// ParseRepoRef accepts a GitHub repository URL or an owner/repo shorthand,
// optionally with a /tree/<ref> or /releases/tag/<tag> suffix. ref is the
// explicit -ref flag value; when both carry a ref they must agree.
func ParseRepoRef(raw, ref string) (RepoRef, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return RepoRef{}, errors.New("repo: empty repository")
	}
	ref = strings.TrimSpace(ref)

	var urlRef string
	switch {
	case strings.HasPrefix(s, "git@github.com:"):
		s = "https://github.com/" + strings.TrimPrefix(s, "git@github.com:")
	case strings.HasPrefix(s, "github.com/"):
		s = "https://" + s
	case strings.HasPrefix(s, "www.github.com/"):
		s = "https://" + s
	case strings.HasPrefix(s, "http://"), strings.HasPrefix(s, "https://"):
	default:
		// owner/repo shorthand; tolerate a trailing .git
	}

	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		u, err := url.Parse(s)
		if err != nil {
			return RepoRef{}, fmt.Errorf("repo: parse %q: %w", raw, err)
		}
		host := strings.ToLower(u.Hostname())
		if host != "github.com" && host != "www.github.com" {
			return RepoRef{}, fmt.Errorf("repo: %q is not a github.com repository", raw)
		}
		if u.RawQuery != "" || u.Fragment != "" {
			return RepoRef{}, fmt.Errorf("repo: %q must not carry a query or fragment", raw)
		}
		parts := splitPath(u.Path)
		if len(parts) < 2 {
			return RepoRef{}, fmt.Errorf("repo: %q is missing owner/repo", raw)
		}
		switch {
		case len(parts) == 2:
		case len(parts) >= 4 && parts[2] == "tree":
			urlRef = strings.Join(parts[3:], "/")
		case len(parts) >= 5 && parts[2] == "releases" && parts[3] == "tag":
			urlRef = strings.Join(parts[4:], "/")
		default:
			return RepoRef{}, fmt.Errorf("repo: unexpected path in %q (want /owner/repo, /tree/<ref>, or /releases/tag/<tag>)", raw)
		}
		return finishRepoRef(parts[0], parts[1], ref, urlRef, raw)
	}

	parts := splitPath(s)
	if len(parts) != 2 {
		return RepoRef{}, fmt.Errorf("repo: invalid %q (want https://github.com/owner/repo or owner/repo)", raw)
	}
	return finishRepoRef(parts[0], parts[1], ref, urlRef, raw)
}

func splitPath(p string) []string {
	var out []string
	for _, seg := range strings.Split(strings.Trim(p, "/"), "/") {
		if seg == "" {
			continue
		}
		out = append(out, seg)
	}
	return out
}

func finishRepoRef(owner, repo, ref, urlRef, raw string) (RepoRef, error) {
	owner = strings.TrimSpace(owner)
	repo = strings.TrimSuffix(strings.TrimSpace(repo), ".git")
	if !validRepoSegment(owner) || !validRepoSegment(repo) {
		return RepoRef{}, fmt.Errorf("repo: invalid owner/repo in %q", raw)
	}
	if ref != "" && urlRef != "" && ref != urlRef {
		return RepoRef{}, fmt.Errorf("repo: -ref %q conflicts with repository URL ref %q", ref, urlRef)
	}
	if ref == "" {
		ref = urlRef
	}
	if ref != "" {
		if !validRepoRef(ref) {
			return RepoRef{}, fmt.Errorf("repo: invalid ref %q", ref)
		}
	}
	return RepoRef{Owner: owner, Repo: repo, Ref: ref}, nil
}

func validRepoSegment(s string) bool {
	if s == "" || s == "." || s == ".." {
		return false
	}
	return repoSegmentPattern.MatchString(s)
}

func validRepoRef(ref string) bool {
	if ref == "" || strings.HasPrefix(ref, "/") || strings.Contains(ref, "//") {
		return false
	}
	for _, seg := range strings.Split(ref, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return repoRefPattern.MatchString(ref)
}

// ArchiveURL returns the download URL for r. Without a token it uses the
// public archive endpoint (not API rate limited); with a token it uses the
// API zipball endpoint so private repositories work.
func (r RepoRef) ArchiveURL(token string) string {
	ref := r.Ref
	if ref == "" {
		ref = "HEAD"
	}
	escapedRef := escapeRef(ref)
	if strings.TrimSpace(token) != "" {
		return fmt.Sprintf("%s/repos/%s/%s/zipball/%s", githubAPIBase, url.PathEscape(r.Owner), url.PathEscape(r.Repo), escapedRef)
	}
	return fmt.Sprintf("%s/%s/%s/archive/%s.zip", githubWebBase, url.PathEscape(r.Owner), url.PathEscape(r.Repo), escapedRef)
}

// escapeRef escapes each path segment of a ref while keeping its slashes.
func escapeRef(ref string) string {
	segs := strings.Split(ref, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	return strings.Join(segs, "/")
}

// DownloadRepoArchive downloads the repository archive for ref into destZip.
func DownloadRepoArchive(ctx context.Context, ref RepoRef, token, destZip string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ref.ArchiveURL(token), nil)
	if err != nil {
		return fmt.Errorf("repo %s: build request: %w", ref, err)
	}
	req.Header.Set("User-Agent", "dragz-assemble-plugin")
	if strings.TrimSpace(token) != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	resp, err := repoHTTP.Do(req)
	if err != nil {
		return fmt.Errorf("repo %s: download: %w", ref, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		hint := ""
		switch resp.StatusCode {
		case http.StatusNotFound:
			hint = " (check owner/repo and ref; private repositories need -token or GITHUB_TOKEN)"
		case http.StatusUnauthorized, http.StatusForbidden:
			hint = " (bad token, or API rate limit; private repositories need a token with repo read access)"
		}
		msg := strings.TrimSpace(string(body))
		if msg != "" {
			msg = ": " + msg
		}
		return fmt.Errorf("repo %s: HTTP %d%s%s", ref, resp.StatusCode, hint, msg)
	}

	out, err := os.OpenFile(destZip, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		out.Close()
		return fmt.Errorf("repo %s: save archive: %w", ref, err)
	}
	return out.Close()
}
