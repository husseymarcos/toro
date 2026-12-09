// Package intervalsicu syncs Toro workouts with Intervals.icu (issue
// #64): it imports watch-recorded activities as completed workouts
// with telemetry, and pushes planned structured runs and rides to
// the Intervals.icu calendar so they reach the Garmin watch.
//
// The sync service depends on the Client interface below; tests
// substitute a fake or serve recorded fixtures (testdata/) over
// httptest. The production implementation is HTTPClient, configured
// from INTERVALS_ICU_ATHLETE_ID and INTERVALS_ICU_API_KEY. When
// either is empty services.New leaves the client nil and every sync
// entry point is disabled (see sync.go).
package intervalsicu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Source is the workouts.external_source value stamped on every row
// this integration creates or links.
const Source = "intervals_icu"

// defaultBaseURL is the Intervals.icu API root.
const defaultBaseURL = "https://intervals.icu/api/v1"

// activityFields narrows the activities list response to the fields
// the import reads. Field names are the API's own.
const activityFields = "id,name,type,start_date_local,description,distance,moving_time,total_elevation_gain,average_heartrate,perceived_exertion"

// Activity is one completed Intervals.icu activity as the import
// consumes it. ID is the activity id in Intervals.icu, kept as a
// string because the API returns numeric ids today but the import
// must not depend on that. Pointer fields are nil when the activity
// did not record them.
type Activity struct {
	ID                string
	Name              string
	Type              string
	StartDateLocal    time.Time
	Description       *string
	Distance          *float64
	MovingTime        *int64
	ElevationGainM    *float64
	AverageHR         *float64
	PerceivedExertion *float64
}

// EventRequest is one calendar event to create (or upsert) on the
// athlete's Intervals.icu calendar: a planned workout whose
// Description carries the structured steps in the API's workout
// syntax, which the server parses into device-syncable steps.
type EventRequest struct {
	UID            string `json:"uid"`
	Name           string `json:"name"`
	Category       string `json:"category"`
	Type           string `json:"type"`
	StartDateLocal string `json:"start_date_local"`
	Description    string `json:"description"`
	MovingTime     *int64 `json:"moving_time,omitempty"`
}

// Event is the calendar event the API returns for a created or
// upserted planned workout. ID is kept as a string for the same
// reason as Activity.ID.
type Event struct {
	ID             string
	UID            string
	Name           string
	Category       string
	Type           string
	StartDateLocal string
	Description    string
	MovingTime     *int64
}

// Client is the Intervals.icu surface the sync service needs.
type Client interface {
	// ListActivities returns the athlete's activities whose local
	// start falls between oldest and newest (inclusive dates).
	ListActivities(ctx context.Context, oldest, newest time.Time) ([]Activity, error)
	// CreateEvent creates the planned workout, or updates the
	// existing event with the same UID (upsertOnUid), and returns
	// the stored event.
	CreateEvent(ctx context.Context, req EventRequest) (Event, error)
}

// HTTPClient is the Intervals.icu REST API implementation of Client.
// Requests authenticate with the API-key header the API documents:
// "Authorization: ApiKey {athlete_id}:{api_key}".
type HTTPClient struct {
	athleteID string
	apiKey    string
	baseURL   string
	http      *http.Client
}

// NewHTTPClient builds a client for the athlete. A nil httpClient
// gets a ten-second timeout.
func NewHTTPClient(athleteID, apiKey string, httpClient *http.Client) *HTTPClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}

	return &HTTPClient{
		athleteID: athleteID,
		apiKey:    apiKey,
		baseURL:   defaultBaseURL,
		http:      httpClient,
	}
}

// ListActivities fetches the activities in the [oldest, newest] date
// window, requesting only the fields the import reads.
func (c *HTTPClient) ListActivities(ctx context.Context, oldest, newest time.Time) ([]Activity, error) {
	query := url.Values{
		"oldest": {oldest.Format("2006-01-02")},
		"newest": {newest.Format("2006-01-02")},
		"fields": {activityFields},
	}
	endpoint := fmt.Sprintf("%s/athlete/%s/activities?%s", c.baseURL, c.athleteID, query.Encode())

	body, err := c.do(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("intervalsicu: list activities: %w", err)
	}

	var wire []wireActivity
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("intervalsicu: decode activities: %w", err)
	}

	activities := make([]Activity, 0, len(wire))
	for _, w := range wire {
		activity, err := w.toActivity()
		if err != nil {
			return nil, err
		}
		activities = append(activities, activity)
	}

	return activities, nil
}

// CreateEvent posts one planned workout with upsertOnUid, so
// re-pushing the same Toro workout updates its existing calendar
// event instead of creating a duplicate.
func (c *HTTPClient) CreateEvent(ctx context.Context, req EventRequest) (Event, error) {
	payload, err := json.Marshal(req)
	if err != nil {
		return Event{}, fmt.Errorf("intervalsicu: encode event: %w", err)
	}

	endpoint := fmt.Sprintf("%s/athlete/%s/events?upsertOnUid=true", c.baseURL, c.athleteID)
	body, err := c.do(ctx, http.MethodPost, endpoint, payload)
	if err != nil {
		return Event{}, fmt.Errorf("intervalsicu: create event: %w", err)
	}

	var wire wireEvent
	if err := json.Unmarshal(body, &wire); err != nil {
		return Event{}, fmt.Errorf("intervalsicu: decode event: %w", err)
	}
	if wire.ID == "" {
		return Event{}, fmt.Errorf("intervalsicu: event response has no id")
	}

	return Event{
		ID:             string(wire.ID),
		UID:            wire.UID,
		Name:           wire.Name,
		Category:       wire.Category,
		Type:           wire.Type,
		StartDateLocal: wire.StartDateLocal,
		Description:    wire.Description,
		MovingTime:     wire.MovingTime,
	}, nil
}

// do runs one authenticated request and returns the response body.
// A non-2xx status fails with the status and a body snippet, so a
// rejected key or payload is diagnosable from the job log.
func (c *HTTPClient) do(ctx context.Context, method, endpoint string, payload []byte) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "ApiKey "+c.athleteID+":"+c.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "toro-intervals-sync")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("status %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}

	return data, nil
}

// flexID decodes an API id that may arrive as a JSON number or a
// JSON string, keeping its text either way.
type flexID string

func (id *flexID) UnmarshalJSON(data []byte) error {
	var text string
	if err := json.Unmarshal(data, &text); err == nil {
		*id = flexID(text)

		return nil
	}

	var number json.Number
	if err := json.Unmarshal(data, &number); err != nil {
		return fmt.Errorf("intervalsicu: id %s is neither string nor number", data)
	}
	*id = flexID(number.String())

	return nil
}

type wireActivity struct {
	ID                 flexID   `json:"id"`
	Name               string   `json:"name"`
	Type               string   `json:"type"`
	StartDateLocal     string   `json:"start_date_local"`
	Description        *string  `json:"description"`
	Distance           *float64 `json:"distance"`
	MovingTime         *int64   `json:"moving_time"`
	TotalElevationGain *float64 `json:"total_elevation_gain"`
	AverageHR          *float64 `json:"average_heartrate"`
	PerceivedExertion  *float64 `json:"perceived_exertion"`
}

func (w wireActivity) toActivity() (Activity, error) {
	start, err := parseStartLocal(w.StartDateLocal)
	if err != nil {
		return Activity{}, fmt.Errorf("intervalsicu: activity %s start_date_local %q: %w", w.ID, w.StartDateLocal, err)
	}

	return Activity{
		ID:                string(w.ID),
		Name:              w.Name,
		Type:              w.Type,
		StartDateLocal:    start,
		Description:       w.Description,
		Distance:          w.Distance,
		MovingTime:        w.MovingTime,
		ElevationGainM:    w.TotalElevationGain,
		AverageHR:         w.AverageHR,
		PerceivedExertion: w.PerceivedExertion,
	}, nil
}

type wireEvent struct {
	ID             flexID `json:"id"`
	UID            string `json:"uid"`
	Name           string `json:"name"`
	Category       string `json:"category"`
	Type           string `json:"type"`
	StartDateLocal string `json:"start_date_local"`
	Description    string `json:"description"`
	MovingTime     *int64 `json:"moving_time"`
}

// parseStartLocal parses the API's local start timestamps
// ("2006-01-02T15:04:05", with or without a zone offset) and plain
// dates. An empty value parses to the zero time so the import can
// skip the activity instead of failing the whole window.
func parseStartLocal(value string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, nil
	}

	for _, layout := range []string{
		"2006-01-02T15:04:05",
		time.RFC3339,
		"2006-01-02T15:04",
		time.DateOnly,
	} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, nil
		}
	}

	// Seconds may carry a fractional part with no zone.
	if parsed, err := time.Parse("2006-01-02T15:04:05.999999999", value); err == nil {
		return parsed, nil
	}

	return time.Time{}, fmt.Errorf("unrecognised timestamp (want YYYY-MM-DDTHH:MM:SS): %s", strconv.Quote(value))
}
