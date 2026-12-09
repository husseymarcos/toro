package feedback

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// GitHubIssueRequest is one issue to create in the configured
// repository. Labels are applied at creation time.
type GitHubIssueRequest struct {
	Title  string
	Body   string
	Labels []string
}

// GitHubClient creates issues in a GitHub repository. The feedback
// service depends on this interface so tests can substitute a fake;
// the production implementation is HTTPGitHubClient.
type GitHubClient interface {
	// CreateIssue creates one issue and returns its web URL
	// (html_url), which the caller stores on the feedback item.
	CreateIssue(ctx context.Context, issue GitHubIssueRequest) (string, error)
}

// GitHubIssueFinder is an optional GitHubClient capability: locate
// an already-created issue by the feedback item id embedded in its
// body. The mirror flow uses it to reconcile a create whose
// response was lost after GitHub accepted the issue, instead of
// creating a duplicate on retry. GitHub search indexing lags
// briefly, so a not-found answer is best-effort.
type GitHubIssueFinder interface {
	FindIssueByFeedbackID(ctx context.Context, feedbackID string) (url string, found bool, err error)
}

// HTTPGitHubClient is the GitHub REST API implementation of
// GitHubClient. It posts to /repos/{repo}/issues with the bearer
// token from GITHUB_TOKEN.
type HTTPGitHubClient struct {
	token   string
	repo    string
	baseURL string
	http    *http.Client
}

// NewHTTPGitHubClient builds a client for repo in "owner/name" form.
// A nil httpClient gets a ten-second timeout.
func NewHTTPGitHubClient(token, repo string, httpClient *http.Client) *HTTPGitHubClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}

	return &HTTPGitHubClient{
		token:   token,
		repo:    repo,
		baseURL: "https://api.github.com",
		http:    httpClient,
	}
}

type createIssueRequest struct {
	Title  string   `json:"title"`
	Body   string   `json:"body"`
	Labels []string `json:"labels,omitempty"`
}

type createIssueResponse struct {
	HTMLURL string `json:"html_url"`
}

// CreateIssue creates one GitHub issue and returns its html_url.
func (c *HTTPGitHubClient) CreateIssue(ctx context.Context, issue GitHubIssueRequest) (string, error) {
	owner, name, ok := splitRepo(c.repo)
	if !ok {
		return "", fmt.Errorf("feedback: GitHub repository %q must be in owner/name form (GITHUB_REPO)", c.repo)
	}

	payload, err := json.Marshal(createIssueRequest{
		Title:  issue.Title,
		Body:   issue.Body,
		Labels: issue.Labels,
	})
	if err != nil {
		return "", fmt.Errorf("feedback: encode GitHub issue: %w", err)
	}

	url := fmt.Sprintf("%s/repos/%s/%s/issues", c.baseURL, owner, name)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("feedback: build GitHub issue request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "toro-feedback-mirror")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("feedback: create GitHub issue: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("feedback: read GitHub response: %w", err)
	}

	if resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("feedback: GitHub create issue failed with status %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var created createIssueResponse
	if err := json.Unmarshal(body, &created); err != nil {
		return "", fmt.Errorf("feedback: decode GitHub response: %w", err)
	}
	if created.HTMLURL == "" {
		return "", fmt.Errorf("feedback: GitHub response has no html_url")
	}

	return created.HTMLURL, nil
}

type searchIssuesResponse struct {
	Items []struct {
		HTMLURL string `json:"html_url"`
		Body    string `json:"body"`
	} `json:"items"`
}

// hasFeedbackMarker reports whether body carries the exact marker
// line this service writes into every mirrored issue. Whole-line
// equality (after trimming) means a copied or suffixed lookalike
// line cannot pass for the marker.
func hasFeedbackMarker(body, feedbackID string) bool {
	for line := range strings.SplitSeq(body, "\n") {
		if strings.TrimSpace(line) == "- Feedback item: "+feedbackID {
			return true
		}
	}

	return false
}

// FindIssueByFeedbackID searches the configured repository for an
// issue whose body carries the feedback item id (every mirrored
// issue body includes it). A candidate counts only when its body
// carries the exact marker line (see hasFeedbackMarker), so an
// unrelated issue merely mentioning the UUID can never be mistaken
// for the mirror.
func (c *HTTPGitHubClient) FindIssueByFeedbackID(ctx context.Context, feedbackID string) (string, bool, error) {
	owner, name, ok := splitRepo(c.repo)
	if !ok {
		return "", false, fmt.Errorf("feedback: GitHub repository %q must be in owner/name form (GITHUB_REPO)", c.repo)
	}

	query := url.Values{"q": {fmt.Sprintf("repo:%s/%s type:issue %s", owner, name, feedbackID)}}
	searchURL := fmt.Sprintf("%s/search/issues?%s", c.baseURL, query.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, searchURL, nil)
	if err != nil {
		return "", false, fmt.Errorf("feedback: build GitHub search request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "toro-feedback-mirror")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("feedback: search GitHub issues: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", false, fmt.Errorf("feedback: read GitHub search response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", false, fmt.Errorf("feedback: GitHub search failed with status %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var found searchIssuesResponse
	if err := json.Unmarshal(body, &found); err != nil {
		return "", false, fmt.Errorf("feedback: decode GitHub search response: %w", err)
	}
	for _, item := range found.Items {
		if item.HTMLURL != "" && hasFeedbackMarker(item.Body, feedbackID) {
			return item.HTMLURL, true, nil
		}
	}

	return "", false, nil
}

func splitRepo(repo string) (string, string, bool) {
	owner, name, found := strings.Cut(repo, "/")
	if !found || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", false
	}

	return owner, name, true
}
