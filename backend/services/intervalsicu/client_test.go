package intervalsicu

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// recordedFixture serves one testdata response for a path prefix
// and records the request the client sent.
type recordedRequest struct {
	method string
	path   string
	query  string
	auth   string
	body   []byte
}

func fixtureServer(t *testing.T, status int, fixture string, got *recordedRequest) *httptest.Server {
	t.Helper()

	data, err := os.ReadFile("testdata/" + fixture)
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixture, err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		*got = recordedRequest{
			method: r.Method,
			path:   r.URL.Path,
			query:  r.URL.RawQuery,
			auth:   r.Header.Get("Authorization"),
			body:   body,
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)

	return server
}

func testClient(server *httptest.Server) *HTTPClient {
	client := NewHTTPClient("i123456", "test-api-key", server.Client())
	client.baseURL = server.URL

	return client
}

func TestHTTPClientListActivities(t *testing.T) {
	var got recordedRequest
	server := fixtureServer(t, http.StatusOK, "activities.json", &got)
	client := testClient(server)

	oldest := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	newest := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	activities, err := client.ListActivities(context.Background(), oldest, newest)
	if err != nil {
		t.Fatalf("ListActivities: %v", err)
	}

	if got.method != http.MethodGet {
		t.Errorf("method = %q, want GET", got.method)
	}
	if got.path != "/athlete/i123456/activities" {
		t.Errorf("path = %q, want /athlete/i123456/activities", got.path)
	}
	if !strings.Contains(got.auth, "ApiKey i123456:test-api-key") {
		t.Errorf("Authorization = %q, want the ApiKey athlete:key header", got.auth)
	}
	for _, want := range []string{"oldest=2026-12-01", "newest=2026-12-09", "average_heartrate"} {
		if !strings.Contains(got.query, want) {
			t.Errorf("query = %q, want it to contain %q", got.query, want)
		}
	}

	if len(activities) != 4 {
		t.Fatalf("activities = %d, want the 4 recorded rows", len(activities))
	}
	first := activities[0]
	if first.ID != "987654321" || first.Name != "Morning Tempo" || first.Type != "Run" {
		t.Errorf("first activity = %+v, want the recorded Run", first)
	}
	if first.Distance == nil || *first.Distance != 10042 {
		t.Errorf("distance = %v, want 10042", first.Distance)
	}
	if first.MovingTime == nil || *first.MovingTime != 3012 {
		t.Errorf("moving_time = %v, want 3012", first.MovingTime)
	}
	if first.AverageHR == nil || *first.AverageHR != 152 {
		t.Errorf("average_heartrate = %v, want 152", first.AverageHR)
	}
	if want := time.Date(2026, 12, 8, 7, 30, 0, 0, time.UTC); !first.StartDateLocal.Equal(want) {
		t.Errorf("start_date_local = %v, want %v", first.StartDateLocal, want)
	}
}

func TestHTTPClientCreateEvent(t *testing.T) {
	var got recordedRequest
	server := fixtureServer(t, http.StatusCreated, "event_created.json", &got)
	client := testClient(server)

	moving := int64(3120)
	event, err := client.CreateEvent(context.Background(), EventRequest{
		UID:            "toro-workout-11111111-2222-4333-8444-555555555555",
		Name:           "5 x 1000m Intervals",
		Category:       "WORKOUT",
		Type:           "Run",
		StartDateLocal: "2026-12-10T00:00:00",
		Description:    "- Warm up 10m 5:30-6:00/km Pace\n- Interval 1000mtr 4:00-4:10/km Pace\n- Recovery 2m Z1 HR\n- Cool down 15m",
		MovingTime:     &moving,
	})
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}

	if got.method != http.MethodPost {
		t.Errorf("method = %q, want POST", got.method)
	}
	if got.path != "/athlete/i123456/events" {
		t.Errorf("path = %q, want /athlete/i123456/events", got.path)
	}
	if !strings.Contains(got.query, "upsertOnUid=true") {
		t.Errorf("query = %q, want upsertOnUid=true", got.query)
	}

	var sent EventRequest
	if err := json.Unmarshal(got.body, &sent); err != nil {
		t.Fatalf("decode sent event %q: %v", got.body, err)
	}
	if sent.UID == "" || sent.Category != "WORKOUT" || sent.Type != "Run" {
		t.Errorf("sent event = %+v, want a WORKOUT Run with the Toro UID", sent)
	}
	if !strings.Contains(sent.Description, "- Interval 1000mtr 4:00-4:10/km Pace") {
		t.Errorf("sent description = %q, want the interval step line", sent.Description)
	}
	if sent.MovingTime == nil || *sent.MovingTime != 3120 {
		t.Errorf("sent moving_time = %v, want 3120", sent.MovingTime)
	}

	if event.ID != "424242" {
		t.Errorf("event id = %q, want 424242 from the recorded response", event.ID)
	}
	if event.UID == "" || event.Type != "Run" {
		t.Errorf("event = %+v, want the recorded event echoed back", event)
	}
}

func TestHTTPClientErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad api key"}`))
	}))
	defer server.Close()

	client := testClient(server)
	if _, err := client.ListActivities(context.Background(), time.Now(), time.Now()); err == nil ||
		!strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "bad api key") {
		t.Fatalf("ListActivities err = %v, want the 401 status and body snippet", err)
	}
}

func TestActivityStringIDataParses(t *testing.T) {
	// The API returns numeric ids today, but a string id must not
	// fail the import: the decoder accepts both shapes.
	var wire []wireActivity
	body := []byte(`[{"id":"i987654321","type":"Run","start_date_local":"2026-12-08T07:30:00"}]`)
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatalf("decode string-id activity: %v", err)
	}
	activity, err := wire[0].toActivity()
	if err != nil {
		t.Fatalf("toActivity: %v", err)
	}
	if activity.ID != "i987654321" {
		t.Errorf("id = %q, want i987654321", activity.ID)
	}
}
