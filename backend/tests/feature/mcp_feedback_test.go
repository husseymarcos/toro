package feature_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"uuid"

	"app/models"
)

// Mirror shapes of the list_feedback/update_feedback structured
// output (the server-side types are unexported in routes).
type mcpFeedbackItem struct {
	ID             string         `json:"id"`
	Category       string         `json:"category"`
	Message        string         `json:"message"`
	ScreenName     *string        `json:"screen_name"`
	Context        map[string]any `json:"context"`
	ScreenshotURL  *string        `json:"screenshot_url"`
	Status         string         `json:"status"`
	GitHubIssueURL *string        `json:"github_issue_url"`
}

type mcpListFeedbackOutput struct {
	Items []mcpFeedbackItem `json:"items"`
}

type mcpUpdateFeedbackOutput struct {
	Item mcpFeedbackItem `json:"item"`
}

func mcpFeedbackSession(t *testing.T, ctx context.Context, baseURL, token string) *mcp.ClientSession {
	t.Helper()

	client := mcp.NewClient(&mcp.Implementation{Name: "toro-test", Version: "1.0.0"}, nil)
	transport := &mcp.StreamableClientTransport{
		Endpoint: baseURL + "/mcp",
		HTTPClient: &http.Client{
			Transport: bearerRoundTripper{token: token, base: http.DefaultTransport},
		},
	}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	return session
}

func callMCPTool(t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}

	return result
}

func decodeMCPResult[T any](t *testing.T, result *mcp.CallToolResult) T {
	t.Helper()

	var out T
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}

	return out
}

func mcpToolErrorText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()

	if !result.IsError {
		t.Fatalf("tool result IsError = false, want a tool error (content %+v)", result.Content)
	}
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			return text.Text
		}
	}
	t.Fatalf("tool error result has no text content: %+v", result.Content)

	return ""
}

func triageNotesOf(context map[string]any) []map[string]any {
	raw, _ := context["triage_notes"].([]any)
	notes := []map[string]any{}
	for _, entry := range raw {
		if note, ok := entry.(map[string]any); ok {
			notes = append(notes, note)
		}
	}

	return notes
}

// seedFeedback creates one feedback item through the REST upsert, so
// the MCP tools are exercised against rows written by the other
// surface. The client time is deliberately old (2020) so server-time
// MCP writes always win last-write-wins.
func seedFeedback(t *testing.T, baseURL, token string, id uuid.UUID, category, status, screenshotPath string) {
	t.Helper()

	body := map[string]any{
		"id":                id.String(),
		"category":          category,
		"message":           "Seeded MCP feedback " + id.String()[:8],
		"screen_name":       "ActiveWorkout",
		"context":           map[string]any{"app_version": "0.1.0", "device": "iPhone 17 Pro"},
		"screenshot_path":   nil,
		"status":            status,
		"github_issue_url":  nil,
		"client_updated_at": "2020-01-01T00:00:00Z",
	}
	if screenshotPath != "" {
		body["screenshot_path"] = screenshotPath
	}

	req, err := http.NewRequest(http.MethodPut, baseURL+"/api/feedback-items/"+id.String(), bytes.NewReader(mustJSON(t, body)))
	if err != nil {
		t.Fatalf("new seed request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("seed feedback: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed feedback status = %d, want 201", resp.StatusCode)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()

	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}

	return raw
}

func restGetFeedback(t *testing.T, baseURL, token string, id uuid.UUID) models.FeedbackItem {
	t.Helper()

	req, err := http.NewRequest(http.MethodGet, baseURL+"/api/feedback-items/"+id.String(), nil)
	if err != nil {
		t.Fatalf("new get request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get feedback: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get feedback status = %d, want 200", resp.StatusCode)
	}

	var item models.FeedbackItem
	if err := json.NewDecoder(resp.Body).Decode(&item); err != nil {
		t.Fatalf("decode feedback item: %v", err)
	}

	return item
}

func restDeleteFeedback(t *testing.T, baseURL, token string, id uuid.UUID) {
	t.Helper()

	url := fmt.Sprintf("%s/api/feedback-items/%s?client_updated_at=2020-01-02T00:00:00Z", baseURL, id)
	req, err := http.NewRequest(http.MethodDelete, url, nil)
	if err != nil {
		t.Fatalf("new delete request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("delete feedback: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete feedback status = %d, want 200", resp.StatusCode)
	}
}

func listFeedbackIDs(t *testing.T, ctx context.Context, session *mcp.ClientSession, arguments map[string]any) map[string]mcpFeedbackItem {
	t.Helper()

	result := callMCPTool(t, ctx, session, "list_feedback", arguments)
	if result.IsError {
		t.Fatalf("list_feedback %v returned a tool error: %s", arguments, mcpToolErrorText(t, result))
	}
	out := decodeMCPResult[mcpListFeedbackOutput](t, result)

	byID := make(map[string]mcpFeedbackItem, len(out.Items))
	for _, item := range out.Items {
		byID[item.ID] = item
	}

	return byID
}

func TestMCPListFeedbackFiltersByStatusAndCategory(t *testing.T) {
	baseURL, token := newMCPTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	session := mcpFeedbackSession(t, ctx, baseURL, token)

	bugOpen := uuid.New()
	uxOpen := uuid.New()
	bugDone := uuid.New()
	trashed := uuid.New()
	seedFeedback(t, baseURL, token, bugOpen, "bug", "open", "feedback/"+bugOpen.String()+"/shot.png")
	seedFeedback(t, baseURL, token, uxOpen, "ux", "open", "")
	seedFeedback(t, baseURL, token, bugDone, "bug", "done", "")
	seedFeedback(t, baseURL, token, trashed, "coach", "open", "")
	restDeleteFeedback(t, baseURL, token, trashed)

	// Unfiltered: every live item, tombstones excluded, with capture
	// context and the stored screenshot reference.
	all := listFeedbackIDs(t, ctx, session, map[string]any{})
	if len(all) != 3 {
		t.Fatalf("list_feedback = %d items, want the 3 live items (got %v)", len(all), all)
	}
	if _, ok := all[trashed.String()]; ok {
		t.Error("list_feedback includes the soft-deleted item")
	}
	first := all[bugOpen.String()]
	if first.Category != "bug" || first.Status != "open" {
		t.Errorf("bugOpen item = %+v, want bug/open", first)
	}
	if first.Context["device"] != "iPhone 17 Pro" {
		t.Errorf("bugOpen context = %v, want the seeded capture context", first.Context)
	}
	if first.ScreenshotURL == nil || *first.ScreenshotURL != "feedback/"+bugOpen.String()+"/shot.png" {
		t.Errorf("bugOpen screenshot_url = %v, want the stored screenshot path", first.ScreenshotURL)
	}

	byStatus := listFeedbackIDs(t, ctx, session, map[string]any{"status": "open"})
	if len(byStatus) != 2 {
		t.Fatalf("list_feedback status=open = %d items, want 2", len(byStatus))
	}
	if _, ok := byStatus[bugDone.String()]; ok {
		t.Error("status=open includes the done item")
	}

	byCategory := listFeedbackIDs(t, ctx, session, map[string]any{"category": "bug"})
	if len(byCategory) != 2 {
		t.Fatalf("list_feedback category=bug = %d items, want 2", len(byCategory))
	}
	if _, ok := byCategory[uxOpen.String()]; ok {
		t.Error("category=bug includes the ux item")
	}

	combined := listFeedbackIDs(t, ctx, session, map[string]any{"status": "open", "category": "bug"})
	if len(combined) != 1 {
		t.Fatalf("list_feedback status=open&category=bug = %d items, want 1", len(combined))
	}
	if _, ok := combined[bugOpen.String()]; !ok {
		t.Errorf("combined filter = %v, want only %s", combined, bugOpen)
	}

	badStatus := callMCPTool(t, ctx, session, "list_feedback", map[string]any{"status": "banana"})
	if text := mcpToolErrorText(t, badStatus); !strings.Contains(text, "invalid status") {
		t.Errorf("list_feedback status=banana error = %q, want an invalid status tool error", text)
	}
	badCategory := callMCPTool(t, ctx, session, "list_feedback", map[string]any{"category": "banana"})
	if text := mcpToolErrorText(t, badCategory); !strings.Contains(text, "invalid category") {
		t.Errorf("list_feedback category=banana error = %q, want an invalid category tool error", text)
	}
}

func TestMCPListFeedbackWithoutContextOrScreenshot(t *testing.T) {
	baseURL, token := newMCPTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	session := mcpFeedbackSession(t, ctx, baseURL, token)

	id := uuid.New()
	body := map[string]any{
		"id":                id.String(),
		"category":          "idea",
		"message":           "No context captured.",
		"status":            "open",
		"client_updated_at": "2020-01-01T00:00:00Z",
	}
	req, err := http.NewRequest(http.MethodPut, baseURL+"/api/feedback-items/"+id.String(), bytes.NewReader(mustJSON(t, body)))
	if err != nil {
		t.Fatalf("new seed request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("seed feedback: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed feedback status = %d, want 201", resp.StatusCode)
	}

	// Absent capture context must come back as an empty object (the
	// output schema types context as an object) and the absent
	// screenshot as null, not as a tool error.
	items := listFeedbackIDs(t, ctx, session, map[string]any{})
	item, ok := items[id.String()]
	if !ok {
		t.Fatalf("list_feedback = %v, want the seeded item %s", items, id)
	}
	if len(item.Context) != 0 {
		t.Errorf("context = %v, want an empty object", item.Context)
	}
	if item.ScreenshotURL != nil {
		t.Errorf("screenshot_url = %v, want null", item.ScreenshotURL)
	}
	if item.ScreenName != nil || item.GitHubIssueURL != nil {
		t.Errorf("screen_name/github_issue_url = %v/%v, want both null", item.ScreenName, item.GitHubIssueURL)
	}
}

func TestMCPUpdateFeedbackTransitionsAppendsNotesAndLinksIssue(t *testing.T) {
	baseURL, token := newMCPTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	session := mcpFeedbackSession(t, ctx, baseURL, token)

	id := uuid.New()
	seedFeedback(t, baseURL, token, id, "bug", "open", "")

	const issueURL = "https://github.com/husseymarcos/toro/issues/52"
	first := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id":               id.String(),
		"status":           "in_progress",
		"notes":            "Reproduced on iPhone; starting the fix.",
		"github_issue_url": issueURL,
	})
	if first.IsError {
		t.Fatalf("update_feedback open -> in_progress returned a tool error: %s", mcpToolErrorText(t, first))
	}
	updated := decodeMCPResult[mcpUpdateFeedbackOutput](t, first).Item
	if updated.Status != "in_progress" {
		t.Errorf("updated status = %q, want in_progress", updated.Status)
	}
	if updated.GitHubIssueURL == nil || *updated.GitHubIssueURL != issueURL {
		t.Errorf("updated github_issue_url = %v, want %s", updated.GitHubIssueURL, issueURL)
	}
	notes := triageNotesOf(updated.Context)
	if len(notes) != 1 || notes[0]["notes"] != "Reproduced on iPhone; starting the fix." || notes[0]["status"] != "in_progress" {
		t.Errorf("updated triage_notes = %v, want the first note at in_progress", notes)
	}
	if updated.Context["app_version"] != "0.1.0" {
		t.Errorf("updated context = %v, want the seeded capture context preserved", updated.Context)
	}

	// The REST surface sees the same write.
	stored := restGetFeedback(t, baseURL, token, id)
	if stored.Status != "in_progress" {
		t.Errorf("stored status = %q, want in_progress", stored.Status)
	}
	if stored.GitHubIssueURL == nil || *stored.GitHubIssueURL != issueURL {
		t.Errorf("stored github_issue_url = %v, want %s", stored.GitHubIssueURL, issueURL)
	}
	if storedNotes := triageNotesOf(stored.Context.V); len(storedNotes) != 1 {
		t.Errorf("stored triage_notes = %v, want 1 note", storedNotes)
	}

	// A same-status update appends another note and leaves the
	// linked issue untouched.
	second := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id":     id.String(),
		"status": "in_progress",
		"notes":  "Fix is up for review.",
	})
	if second.IsError {
		t.Fatalf("update_feedback same-status note returned a tool error: %s", mcpToolErrorText(t, second))
	}
	again := decodeMCPResult[mcpUpdateFeedbackOutput](t, second).Item
	if again.GitHubIssueURL == nil || *again.GitHubIssueURL != issueURL {
		t.Errorf("second update github_issue_url = %v, want the unchanged %s", again.GitHubIssueURL, issueURL)
	}
	if notes := triageNotesOf(again.Context); len(notes) != 2 || notes[1]["notes"] != "Fix is up for review." {
		t.Errorf("second update triage_notes = %v, want the appended note second", notes)
	}

	done := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id":     id.String(),
		"status": "done",
		"notes":  "Shipped.",
	})
	if done.IsError {
		t.Fatalf("update_feedback in_progress -> done returned a tool error: %s", mcpToolErrorText(t, done))
	}
	finished := decodeMCPResult[mcpUpdateFeedbackOutput](t, done).Item
	if finished.Status != "done" {
		t.Errorf("finished status = %q, want done", finished.Status)
	}
	if notes := triageNotesOf(finished.Context); len(notes) != 3 {
		t.Errorf("finished triage_notes = %v, want all 3 notes appended in order", notes)
	}
	if stored := restGetFeedback(t, baseURL, token, id); stored.Status != "done" {
		t.Errorf("stored final status = %q, want done", stored.Status)
	}
}

func TestMCPUpdateFeedbackInvalidTransitionIsToolError(t *testing.T) {
	baseURL, token := newMCPTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	session := mcpFeedbackSession(t, ctx, baseURL, token)

	id := uuid.New()
	seedFeedback(t, baseURL, token, id, "ux", "open", "")

	closed := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": id.String(), "status": "done", "notes": "Closing.",
	})
	if closed.IsError {
		t.Fatalf("update_feedback open -> done returned a tool error: %s", mcpToolErrorText(t, closed))
	}

	backwards := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": id.String(), "status": "open", "notes": "Reopen attempt.",
	})
	if text := mcpToolErrorText(t, backwards); !strings.Contains(text, "cannot move status") {
		t.Errorf("update_feedback done -> open error = %q, want a cannot-move-status tool error", text)
	}
	stored := restGetFeedback(t, baseURL, token, id)
	if stored.Status != "done" {
		t.Errorf("stored status after invalid update = %q, want done", stored.Status)
	}
	if notes := triageNotesOf(stored.Context.V); len(notes) != 1 {
		t.Errorf("stored triage_notes after invalid update = %v, want only the closing note", notes)
	}

	// in_progress -> open is invalid too.
	other := uuid.New()
	seedFeedback(t, baseURL, token, other, "idea", "in_progress", "")
	rejected := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": other.String(), "status": "open", "notes": "Backwards.",
	})
	if text := mcpToolErrorText(t, rejected); !strings.Contains(text, "cannot move status") {
		t.Errorf("update_feedback in_progress -> open error = %q, want a cannot-move-status tool error", text)
	}
	if stored := restGetFeedback(t, baseURL, token, other); stored.Status != "in_progress" {
		t.Errorf("stored status after invalid update = %q, want in_progress", stored.Status)
	}
}

func TestMCPUpdateFeedbackValidationErrors(t *testing.T) {
	baseURL, token := newMCPTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	session := mcpFeedbackSession(t, ctx, baseURL, token)

	id := uuid.New()
	seedFeedback(t, baseURL, token, id, "bug", "open", "")

	missing := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": uuid.New().String(), "status": "done", "notes": "Nobody home.",
	})
	if text := mcpToolErrorText(t, missing); !strings.Contains(text, "no feedback item") {
		t.Errorf("update_feedback unknown id error = %q, want a no-feedback-item tool error", text)
	}

	malformed := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": "not-a-uuid", "status": "done", "notes": "Bad id.",
	})
	if text := mcpToolErrorText(t, malformed); !strings.Contains(text, "invalid id") {
		t.Errorf("update_feedback malformed id error = %q, want an invalid id tool error", text)
	}

	badStatus := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": id.String(), "status": "closed", "notes": "Bad status.",
	})
	if text := mcpToolErrorText(t, badStatus); !strings.Contains(text, "invalid status") {
		t.Errorf("update_feedback status=closed error = %q, want an invalid status tool error", text)
	}

	badURL := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": id.String(), "status": "in_progress", "notes": "Bad link.",
		"github_issue_url": "not a url",
	})
	if text := mcpToolErrorText(t, badURL); !strings.Contains(text, "github_issue_url") {
		t.Errorf("update_feedback bad github_issue_url error = %q, want a github_issue_url tool error", text)
	}

	missingNotes := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": id.String(), "status": "in_progress",
	})
	if !missingNotes.IsError {
		t.Error("update_feedback without notes IsError = false, want the SDK to reject the missing required notes")
	}

	// A future-dated row (capturing device's clock ahead of the
	// server's) beats the server receipt time last-write-wins: the
	// update is refused as a tool error instead of overriding the
	// newer client write.
	futureID := uuid.New()
	futureBody := map[string]any{
		"id":                futureID.String(),
		"category":          "bug",
		"message":           "Seeded with a future client clock.",
		"context":           map[string]any{"app_version": "0.1.0"},
		"status":            "open",
		"client_updated_at": "2999-01-01T00:00:00Z",
	}
	futureReq, err := http.NewRequest(http.MethodPut, baseURL+"/api/feedback-items/"+futureID.String(), bytes.NewReader(mustJSON(t, futureBody)))
	if err != nil {
		t.Fatalf("new future seed request: %v", err)
	}
	futureReq.Header.Set("Authorization", "Bearer "+token)
	futureReq.Header.Set("Content-Type", "application/json")
	futureResp, err := http.DefaultClient.Do(futureReq)
	if err != nil {
		t.Fatalf("seed future feedback: %v", err)
	}
	defer func() { _ = futureResp.Body.Close() }()
	if futureResp.StatusCode != http.StatusCreated {
		t.Fatalf("seed future feedback status = %d, want 201", futureResp.StatusCode)
	}

	stale := callMCPTool(t, ctx, session, "update_feedback", map[string]any{
		"id": futureID.String(), "status": "done", "notes": "Too old to win.",
	})
	if text := mcpToolErrorText(t, stale); !strings.Contains(text, "older") {
		t.Errorf("update_feedback future-dated error = %q, want an older-than-stored tool error", text)
	}
	futureStored := restGetFeedback(t, baseURL, token, futureID)
	if futureStored.Status != "open" {
		t.Errorf("future-dated stored status = %q, want the untouched open", futureStored.Status)
	}
	if notes := triageNotesOf(futureStored.Context.V); len(notes) != 0 {
		t.Errorf("future-dated triage_notes = %v, want none", notes)
	}

	// None of the rejected calls touched the stored item.
	stored := restGetFeedback(t, baseURL, token, id)
	if stored.Status != "open" {
		t.Errorf("stored status = %q, want the untouched open", stored.Status)
	}
	if stored.GitHubIssueURL != nil {
		t.Errorf("stored github_issue_url = %v, want nil", stored.GitHubIssueURL)
	}
	if notes := triageNotesOf(stored.Context.V); len(notes) != 0 {
		t.Errorf("stored triage_notes = %v, want none", notes)
	}
}
