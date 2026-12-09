package feedback

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"uuid"

	"app/models"
)

func urlDecode(raw string) (string, error) { return url.QueryUnescape(raw) }

func mustUUID(t *testing.T, value string) uuid.UUID {
	t.Helper()

	id, err := uuid.Parse(value)
	if err != nil {
		t.Fatalf("parse uuid %q: %v", value, err)
	}

	return id
}

func TestHTTPGitHubClientCreateIssue(t *testing.T) {
	var (
		method      string
		path        string
		auth        string
		contentType string
		payload     createIssueRequest
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		path = r.URL.Path
		auth = r.Header.Get("Authorization")
		contentType = r.Header.Get("Content-Type")
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Errorf("decode request body %q: %v", body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"html_url":"https://github.com/husseymarcos/toro/issues/123"}`))
	}))
	defer server.Close()

	client := NewHTTPGitHubClient("test-token", "husseymarcos/toro", server.Client())
	client.baseURL = server.URL

	url, err := client.CreateIssue(context.Background(), GitHubIssueRequest{
		Title:  "Rest timer freezes",
		Body:   "It froze twice.",
		Labels: []string{"needs-triage", "bug"},
	})
	if err != nil {
		t.Fatalf("CreateIssue: %v", err)
	}
	if url != "https://github.com/husseymarcos/toro/issues/123" {
		t.Errorf("url = %q, want the response html_url", url)
	}
	if method != http.MethodPost {
		t.Errorf("method = %q, want POST", method)
	}
	if path != "/repos/husseymarcos/toro/issues" {
		t.Errorf("path = %q, want /repos/husseymarcos/toro/issues", path)
	}
	if auth != "Bearer test-token" {
		t.Errorf("Authorization = %q, want Bearer test-token", auth)
	}
	if !strings.HasPrefix(contentType, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", contentType)
	}
	if payload.Title != "Rest timer freezes" || payload.Body != "It froze twice." || !slices.Equal(payload.Labels, []string{"needs-triage", "bug"}) {
		t.Errorf("payload = %+v, want the submitted title, body, and labels", payload)
	}
}

func TestHTTPGitHubClientErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Validation Failed"}`))
	}))
	defer server.Close()

	client := NewHTTPGitHubClient("test-token", "husseymarcos/toro", server.Client())
	client.baseURL = server.URL

	url, err := client.CreateIssue(context.Background(), GitHubIssueRequest{Title: "x"})
	if err == nil {
		t.Fatal("CreateIssue with a 422 response returned no error")
	}
	if url != "" {
		t.Errorf("url = %q, want empty on failure", url)
	}
	if !strings.Contains(err.Error(), "422") || !strings.Contains(err.Error(), "Validation Failed") {
		t.Errorf("error = %q, want the status and GitHub body snippet", err)
	}
}

func TestHTTPGitHubClientBadRepo(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer server.Close()

	for _, repo := range []string{"toro", "a/b/c", "/toro", "husseymarcos/"} {
		client := NewHTTPGitHubClient("test-token", repo, server.Client())
		client.baseURL = server.URL

		if _, err := client.CreateIssue(context.Background(), GitHubIssueRequest{Title: "x"}); err == nil || !strings.Contains(err.Error(), "GITHUB_REPO") {
			t.Errorf("repo %q: err = %v, want an owner/name (GITHUB_REPO) error", repo, err)
		}
	}
	if hits != 0 {
		t.Errorf("server hits = %d, want 0 for malformed repos", hits)
	}
}

func TestIssueTitle(t *testing.T) {
	if got := issueTitle("Rest timer freezes on the lock screen."); got != "Rest timer freezes on the lock screen." {
		t.Errorf("short message title = %q, want the message unchanged", got)
	}
	if got := issueTitle("\n\n  First line wins.  \nSecond line explains more."); got != "First line wins." {
		t.Errorf("multiline title = %q, want the first non-empty line trimmed", got)
	}

	long := strings.Repeat("word ", 80)
	got := issueTitle(long)
	if !strings.HasSuffix(got, "…") {
		t.Errorf("long title = %q…, want an ellipsis suffix", got[:20])
	}
	if n := utf8.RuneCountInString(got); n > maxIssueTitleRunes+1 {
		t.Errorf("long title runes = %d, want at most %d", n, maxIssueTitleRunes+1)
	}
	if strings.HasSuffix(got, " …") || strings.Contains(got, "  ") {
		t.Errorf("long title = %q, want a clean word-boundary cut", got)
	}
}

func TestHTTPGitHubClientFindIssueByFeedbackID(t *testing.T) {
	var path, rawQuery string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		rawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Query().Get("q"), "missing-id") {
			_, _ = w.Write([]byte(`{"items":[]}`))

			return
		}
		// Decoys first: one carries a suffixed lookalike marker
		// line, one merely mentions the UUID. Only the third,
		// with the exact marker line, may be accepted.
		_, _ = w.Write([]byte(`{"items":[` +
			`{"html_url":"https://github.com/husseymarcos/toro/issues/8","body":"- Feedback item: f2222222-2222-4222-8222-222222222222 (copied from another issue)"},` +
			`{"html_url":"https://github.com/husseymarcos/toro/issues/9","body":"unrelated, mentions f2222222-2222-4222-8222-222222222222"},` +
			`{"html_url":"https://github.com/husseymarcos/toro/issues/77","body":"crash\n\n- Feedback item: f2222222-2222-4222-8222-222222222222"}` +
			`]}`))
	}))
	defer server.Close()

	client := NewHTTPGitHubClient("test-token", "husseymarcos/toro", server.Client())
	client.baseURL = server.URL

	url, found, err := client.FindIssueByFeedbackID(context.Background(), "f2222222-2222-4222-8222-222222222222")
	if err != nil {
		t.Fatalf("FindIssueByFeedbackID: %v", err)
	}
	if !found || url != "https://github.com/husseymarcos/toro/issues/77" {
		t.Errorf("found/url = %v/%q, want true and the first item html_url", found, url)
	}
	if path != "/search/issues" {
		t.Errorf("path = %q, want /search/issues", path)
	}
	if decoded, err := urlDecode(rawQuery); err != nil || !strings.Contains(decoded, "repo:husseymarcos/toro") || !strings.Contains(decoded, "type:issue") || !strings.Contains(decoded, "f2222222-2222-4222-8222-222222222222") {
		t.Errorf("query = %q (decoded %q, err %v), want repo scope, type:issue, plus the feedback id", rawQuery, decoded, err)
	}

	url, found, err = client.FindIssueByFeedbackID(context.Background(), "missing-id")
	if err != nil {
		t.Fatalf("FindIssueByFeedbackID missing: %v", err)
	}
	if found || url != "" {
		t.Errorf("missing lookup = %v/%q, want false and empty", found, url)
	}
}

func TestHTTPGitHubClientFindIssueErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"message":"Bad Gateway"}`))
	}))
	defer server.Close()

	client := NewHTTPGitHubClient("test-token", "husseymarcos/toro", server.Client())
	client.baseURL = server.URL

	url, found, err := client.FindIssueByFeedbackID(context.Background(), "anything")
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("err = %v, want the 502 search failure (url=%q found=%v)", err, url, found)
	}
	if found || url != "" {
		t.Errorf("found/url = %v/%q, want false/empty on error", found, url)
	}
}

func TestIssueBodyScreenshot(t *testing.T) {
	id := "f2222222-2222-4222-8222-222222222222"

	urlPath := "https://example.com/shots/lock-screen.png"
	body := issueBody(models.FeedbackItem{
		ID:             mustUUID(t, id),
		Category:       "bug",
		Message:        "Broken.",
		Status:         "open",
		ScreenshotPath: &urlPath,
	})
	if !strings.Contains(body, "[Screenshot](https://example.com/shots/lock-screen.png)") {
		t.Errorf("URL screenshot body missing the markdown link:\n%s", body)
	}

	diskPath := "feedback/" + id + "/AbC123xYz.png"
	body = issueBody(models.FeedbackItem{
		ID:             mustUUID(t, id),
		Category:       "bug",
		Message:        "Broken.",
		Status:         "open",
		ScreenshotPath: &diskPath,
	})
	if !strings.Contains(body, "`feedback/"+id+"/AbC123xYz.png`") {
		t.Errorf("disk screenshot body missing the backticked path:\n%s", body)
	}
	if strings.Contains(body, "](") {
		t.Errorf("disk screenshot body must not fake a link:\n%s", body)
	}
}

func TestGithubLabels(t *testing.T) {
	if got := githubLabels("bug"); !slices.Equal(got, []string{"needs-triage", "bug"}) {
		t.Errorf("bug labels = %v, want [needs-triage bug]", got)
	}
	for _, category := range []string{"ux", "idea", "coach"} {
		if got := githubLabels(category); !slices.Equal(got, []string{"needs-triage", "enhancement"}) {
			t.Errorf("%s labels = %v, want [needs-triage enhancement]", category, got)
		}
	}
}
