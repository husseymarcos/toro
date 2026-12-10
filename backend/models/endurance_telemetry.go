package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"go.laravel.com/model"
	"uuid"
)

// RawJSON is a JSON document stored exactly as supplied, byte for
// byte. Unlike db.JSON, whose Value re-marshals the decoded value
// (compacting whitespace), RawJSON binds and scans the original text.
// Both dialects Toro runs keep that text: SQLite stores it in a text
// column and PostgreSQL in a json column, neither of which reformats
// the document. Use it where a client-owned JSON payload must
// round-trip unchanged.
type RawJSON []byte

// Value validates and returns the document verbatim for storage.
func (j RawJSON) Value() (driver.Value, error) {
	if !json.Valid(j) {
		return nil, fmt.Errorf("models: RawJSON holds invalid JSON: %s", j)
	}

	return string(j), nil
}

// Scan copies the stored document verbatim.
func (j *RawJSON) Scan(src any) error {
	switch src := src.(type) {
	case string:
		*j = append((*j)[:0], src...)
	case []byte:
		*j = append((*j)[:0], src...)
	case nil:
		return fmt.Errorf("models: the column is NULL, which a RawJSON can't hold: declare the field as a *RawJSON")
	default:
		return fmt.Errorf("models: a JSON column holds text, but this one holds a %T", src)
	}

	return nil
}

// MarshalJSON emits the document as-is.
func (j RawJSON) MarshalJSON() ([]byte, error) { return []byte(j), nil }

// UnmarshalJSON keeps the incoming document as-is.
func (j *RawJSON) UnmarshalJSON(data []byte) error {
	*j = append((*j)[:0], data...)

	return nil
}

// Split is one per-split breakdown inside the splits JSON document.
// Nullable fields are absent when the recorder did not capture them.
// Callers may marshal Split values to build a splits payload; the
// stored document is kept verbatim (see EnduranceTelemetry.Splits).
type Split struct {
	Index        int64    `json:"index"`
	DistanceM    *float64 `json:"distance_m"`
	DurationSec  *float64 `json:"duration_sec"`
	AvgPaceSecKm *float64 `json:"avg_pace_sec_km"`
	AvgHR        *float64 `json:"avg_hr" db:"avg_hr"`
}

// EnduranceTelemetry is the recorded post-workout telemetry for an
// endurance workout: distance, average pace, elevation gain, average
// heart rate, per-split breakdowns, and the encoded GPS route. There is
// one telemetry record per workout. Splits is stored as the raw JSON
// document the recorder produced, so it round-trips unchanged: fields
// the recorder omitted stay omitted, and keys outside the Split shape
// are preserved.
//
// The ID is a client-generated UUID per ADR-0001; CreatedAt, UpdatedAt,
// and DeletedAt are server-managed, and ClientUpdatedAt is the
// client-supplied write time used for last-write-wins resolution.
type EnduranceTelemetry struct {
	ID              uuid.UUID  `json:"id"`
	WorkoutID       uuid.UUID  `json:"workout_id"`
	DistanceM       *float64   `json:"distance_m"`
	AvgPaceSecKm    *float64   `json:"avg_pace_sec_km"`
	ElevationGainM  *float64   `json:"elevation_gain_m"`
	AvgHR           *float64   `json:"avg_hr" db:"avg_hr"`
	Splits          *RawJSON   `json:"splits" db:"splits_json"`
	RoutePolyline   *string    `json:"route_polyline"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`

	Workout *Workout `json:"workout,omitzero" model:"belongs_to,scope=Alive"`
}

// TableName overrides the derived plural (endurance_telemetries) with
// the table name from SPEC §4.
func (EnduranceTelemetry) TableName() string { return "endurance_telemetry" }

// Alive constrains q to endurance telemetry that has not been soft-deleted.
func (EnduranceTelemetry) Alive(q *model.Builder[EnduranceTelemetry]) *model.Builder[EnduranceTelemetry] {
	return Alive(q)
}
