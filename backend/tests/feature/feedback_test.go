package feature_test

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
	"uuid"

	"app/database/factories"
	"app/models"
	"app/services"
	feedbacksvc "app/services/feedback"
	"app/tests"
)

type feedbackErrorBody struct {
	Error struct {
		Code    string              `json:"code"`
		Message string              `json:"message"`
		Fields  map[string][]string `json:"fields"`
	} `json:"error"`
}

const (
	feedbackT0 = "2026-12-09T09:00:00Z"
	feedbackT1 = "2026-12-09T09:30:00Z"
	feedbackT2 = "2026-12-09T10:00:00Z"
	feedbackT3 = "2026-12-09T11:00:00Z"
	feedbackT4 = "2026-12-09T12:00:00Z"
)

func feedbackToken(t *testing.T, client *laraveltest.Client) string {
	t.Helper()

	user := createUser(t, client)

	return createToken(t, client, user.ID, "iphone")
}

func feedbackBody(id uuid.UUID, clientUpdatedAt string) map[string]any {
	return map[string]any{
		"id":                id.String(),
		"category":          "ux",
		"message":           "Rest timer does not show remaining seconds on the lock screen.",
		"screen_name":       "ActiveWorkout",
		"context":           map[string]any{"app_version": "0.1.0", "device": "iPhone 17 Pro"},
		"screenshot_path":   nil,
		"status":            "open",
		"github_issue_url":  nil,
		"client_updated_at": clientUpdatedAt,
	}
}

func feedbackPath(id uuid.UUID) string {
	return fmt.Sprintf("/api/feedback-items/%s", id)
}

func putFeedback(t *testing.T, client *laraveltest.Client, token string, id uuid.UUID, clientUpdatedAt string) models.FeedbackItem {
	t.Helper()

	res := client.WithToken(token).PutJSON(feedbackPath(id), feedbackBody(id, clientUpdatedAt))
	res.AssertSuccessful()

	return res.JSON[models.FeedbackItem]()
}

func clientTime(t *testing.T, item models.FeedbackItem) string {
	t.Helper()

	return item.ClientUpdatedAt.UTC().Format(time.RFC3339)
}

func findFeedback(t *testing.T, client *laraveltest.Client, id uuid.UUID) models.FeedbackItem {
	t.Helper()

	item, err := models.FindWithTrashed[models.FeedbackItem](client.Context(), id)
	if err != nil {
		t.Fatalf("load feedback item %s: %v", id, err)
	}

	return item
}

func assertValidationField(t *testing.T, res *webtest.Response, field string) {
	t.Helper()

	body := res.JSON[feedbackErrorBody]()
	if body.Error.Code != "validation_failed" {
		t.Errorf("error code = %q, want validation_failed (body %+v)", body.Error.Code, body.Error)
	}
	if len(body.Error.Fields[field]) == 0 {
		t.Errorf("error fields = %v, want a message for %q", body.Error.Fields, field)
	}
}

func TestFeedbackUpsertCreatesAndReplaysIdempotently(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)
	id := uuid.New()

	res := client.WithToken(token).PutJSON(feedbackPath(id), feedbackBody(id, feedbackT1))
	res.AssertCreated()

	item := res.JSON[models.FeedbackItem]()
	if item.ID != id || item.Category != "ux" || item.Status != "open" {
		t.Errorf("created item = %+v, want the submitted ux/open item %s", item, id)
	}
	if item.ScreenName == nil || *item.ScreenName != "ActiveWorkout" {
		t.Errorf("screen_name = %v, want ActiveWorkout", item.ScreenName)
	}
	if item.Context == nil || item.Context.V["device"] != "iPhone 17 Pro" {
		t.Errorf("context = %+v, want the submitted context object", item.Context)
	}
	if item.DeletedAt != nil {
		t.Errorf("deleted_at = %v, want nil for a live item", item.DeletedAt)
	}
	if item.CreatedAt.IsZero() || item.UpdatedAt.IsZero() {
		t.Errorf("server timestamps = %v/%v, want both set", item.CreatedAt, item.UpdatedAt)
	}
	if got := clientTime(t, item); got != feedbackT1 {
		t.Errorf("client_updated_at = %s, want %s", got, feedbackT1)
	}

	// Replaying the identical request is a no-op: 200, same row, one record.
	replay := client.WithToken(token).PutJSON(feedbackPath(id), feedbackBody(id, feedbackT1))
	replay.AssertOK()
	if again := replay.JSON[models.FeedbackItem](); again.ID != item.ID || clientTime(t, again) != feedbackT1 {
		t.Errorf("replayed item = %+v, want the unchanged %s", again, item.ID)
	}
	client.AssertDatabaseCount("feedback_items", 1)

	// The /api/feedback alias from the issue brief serves the same item.
	alias := client.WithToken(token).GetJSON(fmt.Sprintf("/api/feedback/%s", id))
	alias.AssertOK()
	if got := alias.JSON[models.FeedbackItem](); got.Message != item.Message {
		t.Errorf("alias GET message = %q, want %q", got.Message, item.Message)
	}
}

func TestFeedbackUpsertLastWriteWins(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)
	id := uuid.New()

	putFeedback(t, client, token, id, feedbackT1)

	// A stale write (older client_updated_at) is accepted but superseded.
	staleBody := feedbackBody(id, feedbackT0)
	staleBody["message"] = "Stale overwrite attempt."
	staleBody["status"] = "done"
	stale := client.WithToken(token).PutJSON(feedbackPath(id), staleBody)
	stale.AssertOK()
	if got := stale.JSON[models.FeedbackItem](); got.Message == "Stale overwrite attempt." || got.Status != "open" {
		t.Errorf("stale PUT returned %+v, want the stored open item", got)
	}
	if got := findFeedback(t, client, id); got.Message == "Stale overwrite attempt." {
		t.Error("stale PUT overwrote the stored message in the database")
	}

	// A strictly newer write replaces the row in full.
	newerBody := feedbackBody(id, feedbackT2)
	newerBody["message"] = "Updated from a newer write."
	newerBody["status"] = "done"
	newer := client.WithToken(token).PutJSON(feedbackPath(id), newerBody)
	newer.AssertOK()
	if got := newer.JSON[models.FeedbackItem](); got.Message != "Updated from a newer write." || got.Status != "done" {
		t.Errorf("newer PUT returned %+v, want the replacement", got)
	}
}

func TestFeedbackUpsertValidation(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)
	id := uuid.New()
	path := feedbackPath(id)

	missingMessage := feedbackBody(id, feedbackT1)
	delete(missingMessage, "message")
	assertValidationField(t, client.WithToken(token).PutJSON(path, missingMessage).
		AssertStatus(http.StatusBadRequest), "message")

	badCategory := feedbackBody(id, feedbackT1)
	badCategory["category"] = "praise"
	assertValidationField(t, client.WithToken(token).PutJSON(path, badCategory).
		AssertStatus(http.StatusBadRequest), "category")

	badStatus := feedbackBody(id, feedbackT1)
	badStatus["status"] = "closed"
	assertValidationField(t, client.WithToken(token).PutJSON(path, badStatus).
		AssertStatus(http.StatusBadRequest), "status")

	missingTime := feedbackBody(id, feedbackT1)
	delete(missingTime, "client_updated_at")
	assertValidationField(t, client.WithToken(token).PutJSON(path, missingTime).
		AssertStatus(http.StatusBadRequest), "client_updated_at")

	badURL := feedbackBody(id, feedbackT1)
	badURL["github_issue_url"] = "not a url"
	assertValidationField(t, client.WithToken(token).PutJSON(path, badURL).
		AssertStatus(http.StatusBadRequest), "github_issue_url")

	// The body id must match the path id.
	mismatched := feedbackBody(uuid.New(), feedbackT1)
	assertValidationField(t, client.WithToken(token).PutJSON(path, mismatched).
		AssertStatus(http.StatusBadRequest), "id")

	client.AssertDatabaseEmpty("feedback_items")

	// A valid github_issue_url is accepted and stored.
	validURL := feedbackBody(id, feedbackT1)
	validURL["github_issue_url"] = "https://github.com/husseymarcos/toro/issues/51"
	created := client.WithToken(token).PutJSON(path, validURL)
	created.AssertCreated()
	if got := created.JSON[models.FeedbackItem](); got.GitHubIssueURL == nil || *got.GitHubIssueURL != "https://github.com/husseymarcos/toro/issues/51" {
		t.Errorf("github_issue_url = %v, want the submitted URL", got.GitHubIssueURL)
	}
}

func TestFeedbackGetNotFound(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)

	res := client.WithToken(token).GetJSON(feedbackPath(uuid.New()))
	res.AssertNotFound()
	if body := res.JSON[feedbackErrorBody](); body.Error.Code != "not_found" {
		t.Errorf("404 error code = %q, want not_found", body.Error.Code)
	}

	// A malformed id never reaches the handler (route constraint).
	client.WithToken(token).GetJSON("/api/feedback-items/not-a-uuid").AssertNotFound()
}

func TestFeedbackListDeltaPullIncludesTombstones(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)
	ctx := client.Context()

	alive := client.Create(factories.FeedbackItem)
	trashed := client.Create(factories.FeedbackItem)
	trash(t, ctx, &trashed)

	idsOf := func(items []models.FeedbackItem) map[uuid.UUID]models.FeedbackItem {
		byID := make(map[uuid.UUID]models.FeedbackItem, len(items))
		for _, item := range items {
			byID[item.ID] = item
		}

		return byID
	}

	// Full pull (no updated_since) includes the tombstone.
	full := client.WithToken(token).GetJSON("/api/feedback-items")
	full.AssertOK()
	byID := idsOf(full.JSON[[]models.FeedbackItem]())
	if len(byID) != 2 {
		t.Fatalf("full pull = %d items, want 2", len(byID))
	}
	if byID[alive.ID].DeletedAt != nil {
		t.Error("live item has deleted_at set in the full pull")
	}
	if byID[trashed.ID].DeletedAt == nil {
		t.Error("tombstone is missing deleted_at in the full pull")
	}

	// Delta pull at the older row's boundary is inclusive: both rows
	// come back, tombstone included.
	latest := byID[alive.ID].UpdatedAt
	if byID[trashed.ID].UpdatedAt.After(latest) {
		latest = byID[trashed.ID].UpdatedAt
	}
	earliest := byID[alive.ID].UpdatedAt
	if byID[trashed.ID].UpdatedAt.Before(earliest) {
		earliest = byID[trashed.ID].UpdatedAt
	}
	delta := client.WithToken(token).GetJSON("/api/feedback-items?updated_since=" + earliest.UTC().Format(time.RFC3339Nano))
	delta.AssertOK()
	if got := idsOf(delta.JSON[[]models.FeedbackItem]()); len(got) != 2 {
		t.Errorf("delta pull at earliest boundary = %d items, want both rows", len(got))
	}

	// At the newest row's boundary only that row comes back.
	edge := client.WithToken(token).GetJSON("/api/feedback-items?updated_since=" + latest.UTC().Format(time.RFC3339Nano))
	edge.AssertOK()
	if got := idsOf(edge.JSON[[]models.FeedbackItem]()); len(got) != 1 {
		t.Errorf("delta pull at latest boundary = %d items, want 1", len(got))
	}

	// A pull after the last change is empty (still a JSON array).
	after := latest.Add(time.Hour).UTC().Format(time.RFC3339Nano)
	empty := client.WithToken(token).GetJSON("/api/feedback-items?updated_since=" + after)
	empty.AssertOK()
	if got := empty.JSON[[]models.FeedbackItem](); len(got) != 0 {
		t.Errorf("delta pull after last change = %d items, want 0", len(got))
	}

	assertValidationField(t, client.WithToken(token).
		GetJSON("/api/feedback-items?updated_since=banana").
		AssertStatus(http.StatusBadRequest), "updated_since")
}

func TestFeedbackListFiltersByStatusAndCategory(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)

	bugOpen := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Status = models.FeedbackStatusOpen
	})
	client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryUX
		f.Status = models.FeedbackStatusOpen
	})
	client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Category = models.FeedbackCategoryBug
		f.Status = models.FeedbackStatusDone
	})

	res := client.WithToken(token).GetJSON("/api/feedback-items?status=open&category=bug")
	res.AssertOK()
	items := res.JSON[[]models.FeedbackItem]()
	if len(items) != 1 || items[0].ID != bugOpen.ID {
		t.Errorf("status=open&category=bug = %+v, want only %s", items, bugOpen.ID)
	}

	assertValidationField(t, client.WithToken(token).
		GetJSON("/api/feedback-items?status=banana").
		AssertStatus(http.StatusBadRequest), "status")
	assertValidationField(t, client.WithToken(token).
		GetJSON("/api/feedback-items?category=banana").
		AssertStatus(http.StatusBadRequest), "category")
}

func TestFeedbackPatchStatusTransitions(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)
	id := uuid.New()
	putFeedback(t, client, token, id, feedbackT1)

	patch := func(status, at string) *webtest.Response {
		return client.WithToken(token).PatchJSON(feedbackPath(id), map[string]any{
			"status":            status,
			"client_updated_at": at,
		})
	}

	if got := patch("in_progress", feedbackT2).AssertOK().JSON[models.FeedbackItem](); got.Status != "in_progress" {
		t.Errorf("open -> in_progress patch = %+v, want in_progress", got)
	}

	// Backwards (in_progress -> open) is invalid: 422.
	backwards := patch("open", feedbackT3)
	backwards.AssertStatus(http.StatusUnprocessableEntity)
	if body := backwards.JSON[feedbackErrorBody](); body.Error.Code != "invalid_status_transition" || len(body.Error.Fields["status"]) == 0 {
		t.Errorf("in_progress -> open error = %+v, want invalid_status_transition on status", body.Error)
	}
	if got := findFeedback(t, client, id); got.Status != "in_progress" {
		t.Errorf("stored status after invalid patch = %q, want in_progress", got.Status)
	}

	if got := patch("done", feedbackT3).AssertOK().JSON[models.FeedbackItem](); got.Status != "done" {
		t.Errorf("in_progress -> done patch = %+v, want done", got)
	}

	// Out of done is invalid too.
	reborn := patch("open", feedbackT4)
	reborn.AssertStatus(http.StatusUnprocessableEntity)
	if body := reborn.JSON[feedbackErrorBody](); body.Error.Code != "invalid_status_transition" {
		t.Errorf("done -> open error code = %q, want invalid_status_transition", body.Error.Code)
	}

	// Staying in the same status is a no-op success: no timestamp moves.
	if got := patch("done", feedbackT4).AssertOK().JSON[models.FeedbackItem](); got.Status != "done" || clientTime(t, got) != feedbackT3 {
		t.Errorf("done -> done patch = %+v at %s, want done still at %s", got, clientTime(t, got), feedbackT3)
	}

	// open -> done directly is allowed (fresh item).
	directID := uuid.New()
	putFeedback(t, client, token, directID, feedbackT2)
	direct := client.WithToken(token).PatchJSON(feedbackPath(directID), map[string]any{
		"status":            "done",
		"client_updated_at": feedbackT3,
	})
	if got := direct.AssertOK().JSON[models.FeedbackItem](); got.Status != "done" {
		t.Errorf("open -> done patch = %+v, want done", got)
	}

	// A stale patch (older client_updated_at) changes nothing.
	stale := client.WithToken(token).PatchJSON(feedbackPath(directID), map[string]any{
		"status":            "in_progress",
		"client_updated_at": feedbackT1,
	})
	if got := stale.AssertOK().JSON[models.FeedbackItem](); got.Status != "done" {
		t.Errorf("stale patch returned %+v, want the stored done item", got)
	}

	// Unknown status values are validation failures, not transitions.
	assertValidationField(t, client.WithToken(token).PatchJSON(feedbackPath(id), map[string]any{
		"status": "closed",
	}).AssertStatus(http.StatusBadRequest), "status")

	// Missing items are 404.
	client.WithToken(token).PatchJSON(feedbackPath(uuid.New()), map[string]any{
		"status": "done",
	}).AssertNotFound()
}

func TestFeedbackSoftDeleteLifecycle(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)
	id := uuid.New()
	putFeedback(t, client, token, id, feedbackT1)

	deleteAt := func(itemID uuid.UUID, at string) *webtest.Response {
		return client.WithToken(token).DeleteJSON(fmt.Sprintf("%s?client_updated_at=%s", feedbackPath(itemID), at))
	}

	// A stale delete leaves the row live.
	stale := deleteAt(id, feedbackT0).AssertOK().JSON[models.FeedbackItem]()
	if stale.DeletedAt != nil || clientTime(t, stale) != feedbackT1 {
		t.Errorf("stale delete returned %+v, want the unchanged live item", stale)
	}

	// A winning delete tombstones the row.
	deleted := deleteAt(id, feedbackT2).AssertOK().JSON[models.FeedbackItem]()
	if deleted.DeletedAt == nil {
		t.Fatal("winning delete left deleted_at nil")
	}
	if got := clientTime(t, deleted); got != feedbackT2 {
		t.Errorf("client_updated_at after delete = %s, want %s", got, feedbackT2)
	}
	deletedAt := *deleted.DeletedAt

	// A winning repeat delete keeps the original tombstone time.
	repeat := deleteAt(id, feedbackT3).AssertOK().JSON[models.FeedbackItem]()
	if repeat.DeletedAt == nil || !repeat.DeletedAt.UTC().Equal(deletedAt.UTC()) {
		t.Errorf("repeat delete deleted_at = %v, want original %v", repeat.DeletedAt, deletedAt)
	}
	if got := clientTime(t, repeat); got != feedbackT3 {
		t.Errorf("client_updated_at after repeat delete = %s, want %s", got, feedbackT3)
	}

	// The tombstone is still readable by id so clients can reconcile.
	client.WithToken(token).GetJSON(feedbackPath(id)).AssertOK()

	// A write older than the repeat delete cannot restore the row...
	putFeedback(t, client, token, id, feedbackT2)
	if got := findFeedback(t, client, id); got.DeletedAt == nil {
		t.Error("write older than the winning delete restored the tombstone")
	}

	// ...but a strictly newer write does.
	revived := putFeedback(t, client, token, id, feedbackT4)
	if revived.DeletedAt != nil {
		t.Errorf("newer PUT returned deleted_at %v, want restored (nil)", revived.DeletedAt)
	}

	// Omitting client_updated_at uses the server receipt time, which
	// beats a client timestamp from 2020.
	oldID := uuid.New()
	putFeedback(t, client, token, oldID, "2020-01-01T00:00:00Z")
	removed := client.WithToken(token).DeleteJSON(feedbackPath(oldID)).AssertOK().JSON[models.FeedbackItem]()
	if removed.DeletedAt == nil {
		t.Error("delete without client_updated_at left the row live")
	}

	client.WithToken(token).DeleteJSON(feedbackPath(uuid.New())).AssertNotFound()

	assertValidationField(t, client.WithToken(token).
		DeleteJSON(feedbackPath(id)+"?client_updated_at=banana").
		AssertStatus(http.StatusBadRequest), "client_updated_at")
}

func TestFeedbackPatchOnTombstoneIsNotFound(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)
	id := uuid.New()
	putFeedback(t, client, token, id, feedbackT1)
	client.WithToken(token).DeleteJSON(feedbackPath(id) + "?client_updated_at=" + feedbackT2).AssertOK()

	client.WithToken(token).PatchJSON(feedbackPath(id), map[string]any{
		"status":            "in_progress",
		"client_updated_at": feedbackT3,
	}).AssertNotFound()
}

func TestFeedbackScreenshotUploadStoresFile(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("local"))
	token := feedbackToken(t, client)
	id := uuid.New()
	putFeedback(t, client, token, id, feedbackT1)

	path := feedbackPath(id) + "/screenshot"
	png := webtest.FakeImage("screenshot", "lock-screen.png", 4, 4)
	res := client.WithToken(token).Upload(path, nil, png)
	res.AssertOK()

	item := res.JSON[models.FeedbackItem]()
	if item.ScreenshotPath == nil {
		t.Fatal("screenshot upload left screenshot_path nil")
	}
	if !strings.HasPrefix(*item.ScreenshotPath, "feedback/"+id.String()+"/") {
		t.Errorf("screenshot_path = %q, want it under feedback/%s/", *item.ScreenshotPath, id)
	}
	if !strings.HasSuffix(*item.ScreenshotPath, ".png") {
		t.Errorf("screenshot_path = %q, want a .png suffix for PNG content", *item.ScreenshotPath)
	}
	client.Disk("local").AssertExists(*item.ScreenshotPath)
	client.Disk("local").AssertContents(*item.ScreenshotPath, string(png.Content))

	// A JPEG (encoded for real here) is accepted too, and replaces the PNG.
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	previous := *item.ScreenshotPath
	res = client.WithToken(token).Upload(path, nil, webtest.File{
		Field:   "screenshot",
		Name:    "lock-screen.jpg",
		Content: jpegBytes.Bytes(),
	})
	res.AssertOK()

	item = res.JSON[models.FeedbackItem]()
	if item.ScreenshotPath == nil || (!strings.HasSuffix(*item.ScreenshotPath, ".jpg") && !strings.HasSuffix(*item.ScreenshotPath, ".jpeg")) {
		t.Errorf("screenshot_path after JPEG upload = %v, want a .jpg path", item.ScreenshotPath)
	}
	client.Disk("local").AssertExists(*item.ScreenshotPath)
	if *item.ScreenshotPath != previous {
		// The replaced file is left on disk: a client-supplied
		// screenshot_path may not be a file this server owns.
		client.Disk("local").AssertExists(previous)
	}
	if got := findFeedback(t, client, id); got.ScreenshotPath == nil || *got.ScreenshotPath != *item.ScreenshotPath {
		t.Errorf("stored screenshot_path = %v, want the response path %v", got.ScreenshotPath, item.ScreenshotPath)
	}

	// The /api/feedback alias serves the screenshot route as well.
	alias := client.WithToken(token).Upload(fmt.Sprintf("/api/feedback/%s/screenshot", id), nil, png)
	alias.AssertOK()
}

func TestFeedbackScreenshotRejectsOversizedAndWrongType(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("local"))
	token := feedbackToken(t, client)
	id := uuid.New()
	putFeedback(t, client, token, id, feedbackT1)
	path := feedbackPath(id) + "/screenshot"

	// Wrong type: text bytes in a file named .png. Acceptance is
	// decided from the file's contents, not its name.
	wrongType := client.WithToken(token).Upload(path, nil, webtest.File{
		Field:   "screenshot",
		Name:    "notes.png",
		Content: []byte("definitely not a png"),
	})
	wrongType.AssertStatus(http.StatusBadRequest)
	assertValidationField(t, wrongType, "screenshot")

	// Oversized: a real PNG padded past the 5 MiB limit.
	png := webtest.FakeImage("screenshot", "wall-of-text.png", 1, 1)
	oversized := make([]byte, 0, len(png.Content)+6000*1024)
	oversized = append(oversized, png.Content...)
	oversized = append(oversized, make([]byte, 6000*1024)...)
	tooBig := client.WithToken(token).Upload(path, nil, webtest.File{
		Field:   "screenshot",
		Name:    "wall-of-text.png",
		Content: oversized,
	})
	tooBig.AssertStatus(http.StatusBadRequest)
	assertValidationField(t, tooBig, "screenshot")

	// Missing file entirely.
	assertValidationField(t, client.WithToken(token).Upload(path, nil).
		AssertStatus(http.StatusBadRequest), "screenshot")

	// None of the rejected uploads touched the row.
	if got := findFeedback(t, client, id); got.ScreenshotPath != nil {
		t.Errorf("screenshot_path = %q after rejected uploads, want nil", *got.ScreenshotPath)
	}

	// Conversely, PNG bytes under a misleading name are accepted:
	// the decision comes from the contents.
	misnamed := client.WithToken(token).Upload(path, nil, webtest.File{
		Field:   "screenshot",
		Name:    "screenshot.exe",
		Content: png.Content,
	})
	misnamed.AssertOK()
	if got := misnamed.JSON[models.FeedbackItem](); got.ScreenshotPath == nil || !strings.HasSuffix(*got.ScreenshotPath, ".png") {
		t.Errorf("misnamed PNG upload screenshot_path = %v, want a .png path", got.ScreenshotPath)
	}
}

func TestFeedbackEndpointsRequireAuth(t *testing.T) {
	client := tests.New(t)
	createUser(t, client)
	id := uuid.New()

	client.GetJSON("/api/feedback-items").AssertUnauthorized()
	client.PutJSON(feedbackPath(id), feedbackBody(id, feedbackT1)).AssertUnauthorized()
	client.PatchJSON(feedbackPath(id), map[string]any{"status": "done"}).AssertUnauthorized()
	client.DeleteJSON(feedbackPath(id)).AssertUnauthorized()
	client.Upload(feedbackPath(id)+"/screenshot", nil,
		webtest.FakeImage("screenshot", "shot.png", 1, 1)).AssertUnauthorized()

	client.WithToken("toro_invalid").GetJSON("/api/feedback-items").AssertUnauthorized()
}

func TestFeedbackServiceCanBeUsedWithoutHTTP(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	svc := services.From(ctx).Feedback

	when, err := time.Parse(time.RFC3339, feedbackT1)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	row, created, err := svc.Upsert(ctx, feedbacksvc.Input{
		ID:              id,
		Category:        models.FeedbackCategoryBug,
		Message:         "Crash on launch.",
		Status:          models.FeedbackStatusOpen,
		ClientUpdatedAt: when,
	})
	if err != nil || !created {
		t.Fatalf("Upsert = %+v, created=%v, err=%v; want a created row", row, created, err)
	}

	at := func(rfc3339 string) *time.Time {
		parsed, err := time.Parse(time.RFC3339, rfc3339)
		if err != nil {
			t.Fatal(err)
		}

		return &parsed
	}

	row, err = svc.Transition(ctx, id, models.FeedbackStatusInProgress, at(feedbackT2))
	if err != nil || row.Status != "in_progress" {
		t.Fatalf("Transition(open -> in_progress) = %+v, err=%v; want in_progress", row, err)
	}

	_, err = svc.Transition(ctx, id, models.FeedbackStatusOpen, at(feedbackT3))
	if invalid, ok := errors.AsType[*feedbacksvc.InvalidTransitionError](err); !ok || invalid.From != "in_progress" || invalid.To != "open" {
		t.Fatalf("Transition(in_progress -> open) err = %v, want InvalidTransitionError{in_progress, open}", err)
	}

	row, err = svc.SoftDelete(ctx, id, at(feedbackT4))
	if err != nil || row.DeletedAt == nil {
		t.Fatalf("SoftDelete = %+v, err=%v; want a tombstone", row, err)
	}

	row, err = svc.Get(ctx, id)
	if err != nil || row.DeletedAt == nil {
		t.Fatalf("Get(tombstone) = %+v, err=%v; want the tombstone back", row, err)
	}

	items, err := svc.List(ctx, feedbacksvc.ListFilters{UpdatedSince: at("2020-01-01T00:00:00Z")})
	if err != nil || len(items) != 1 || items[0].ID != id {
		t.Fatalf("List(delta) = %+v, err=%v; want just the tombstone", items, err)
	}
}

// A client timestamp finer than the database's timestamp precision
// must still replay as a no-op: the stored form is truncated, so the
// comparison has to truncate too, or every replay looks newer and
// advances updated_at.
func TestFeedbackUpsertReplayWithSubPrecisionTimeIsNoOp(t *testing.T) {
	client := tests.New(t)
	token := feedbackToken(t, client)
	id := uuid.New()

	const fine = "2026-12-09T09:30:00.123456789Z"
	first := client.WithToken(token).PutJSON(feedbackPath(id), feedbackBody(id, fine))
	first.AssertCreated()
	created := first.JSON[models.FeedbackItem]()

	replay := client.WithToken(token).PutJSON(feedbackPath(id), feedbackBody(id, fine))
	replay.AssertOK()
	if got := replay.JSON[models.FeedbackItem](); !got.UpdatedAt.Equal(created.UpdatedAt) {
		t.Errorf("replay updated_at = %v, want unchanged %v", got.UpdatedAt, created.UpdatedAt)
	}
	client.AssertDatabaseCount("feedback_items", 1)
}

// A capturing device whose clock runs ahead of the server must not
// lose its screenshot to a later stale sync write: attaching keeps
// the greater client_updated_at instead of moving it backward to
// the server receipt time.
func TestFeedbackScreenshotPreservesFutureClientTime(t *testing.T) {
	client := tests.New(t, laraveltest.FakeDisk("local"))
	token := feedbackToken(t, client)
	id := uuid.New()

	const future = "2999-01-01T00:00:00Z"
	putFeedback(t, client, token, id, future)

	res := client.WithToken(token).Upload(feedbackPath(id)+"/screenshot", nil,
		webtest.FakeImage("screenshot", "shot.png", 1, 1))
	res.AssertOK()
	item := res.JSON[models.FeedbackItem]()
	if item.ScreenshotPath == nil {
		t.Fatal("screenshot upload left screenshot_path nil")
	}
	if got := clientTime(t, item); got != future {
		t.Errorf("client_updated_at after screenshot = %s, want preserved %s", got, future)
	}

	// A write timestamped before the future time is stale and
	// superseded, so it cannot clear the attachment.
	stale := client.WithToken(token).PutJSON(feedbackPath(id), feedbackBody(id, "2998-01-01T00:00:00Z"))
	stale.AssertOK()
	if got := stale.JSON[models.FeedbackItem](); got.ScreenshotPath == nil {
		t.Error("stale PUT cleared screenshot_path after screenshot upload")
	}
}
