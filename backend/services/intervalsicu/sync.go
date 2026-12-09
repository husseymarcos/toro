package intervalsicu

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
)

// ErrDisabled reports a push attempted while neither
// INTERVALS_ICU_API_KEY nor INTERVALS_ICU_ATHLETE_ID is set. The
// scheduled job treats disabled as a no-op instead (see Sync).
var ErrDisabled = errors.New("intervalsicu: INTERVALS_ICU_API_KEY and INTERVALS_ICU_ATHLETE_ID are not set")

// ErrNotFound means no live workout exists with the given id.
var ErrNotFound = errors.New("intervalsicu: no workout with that id")

// ErrNotPushable means the workout cannot be pushed: it is not a
// planned run or bike with a scheduled date and steps.
var ErrNotPushable = errors.New("intervalsicu: workout is not a planned structured run or ride")

// importWindowDays is how far back each scheduled import looks.
// Overlapping windows are safe because the import de-duplicates on
// (external_source, external_id).
const importWindowDays = 14

// pushWindowDays bounds the planning horizon the push sweep
// covers: planned workouts scheduled within the next 30 days.
const pushWindowDays = 30

// ImportResult counts one import run's outcomes.
type ImportResult struct {
	Created     int
	Skipped     int
	Unsupported int
	Disabled    bool
}

// PushResult counts one push sweep's outcomes.
type PushResult struct {
	Pushed   int
	Disabled bool
}

// Service is the Intervals.icu sync behind its Client interface.
// A nil client means the integration is unconfigured: Sync and the
// sweeps no-op, and PushWorkout refuses with ErrDisabled.
type Service struct {
	client Client
}

// New builds the sync service. Pass a nil client from services.New
// when the Intervals.icu env vars are unset.
func New(client Client) *Service {
	return &Service{client: client}
}

// Enabled reports whether the integration is configured.
func (s *Service) Enabled() bool {
	return s != nil && s.client != nil
}

// Sync runs one scheduled pass: import the last importWindowDays,
// then push every planned structured workout in the push horizon.
// Disabled (no client), it logs which settings are missing and
// returns nil, so an unconfigured deploy schedules harmlessly.
func (s *Service) Sync(ctx context.Context) error {
	if !s.Enabled() {
		slog.WarnContext(ctx, "intervalsicu: sync is disabled because INTERVALS_ICU_API_KEY and INTERVALS_ICU_ATHLETE_ID are not set; skipping")

		return nil
	}

	now := date.Now(ctx)
	imported, err := s.ImportActivities(ctx, now.AddDate(0, 0, -importWindowDays), now)
	if err != nil {
		return err
	}

	pushed, err := s.PushPlanned(ctx)
	if err != nil {
		return err
	}

	slog.InfoContext(ctx, "intervalsicu: sync complete",
		"imported", imported.Created, "import_skipped", imported.Skipped, "import_unsupported", imported.Unsupported,
		"pushed", pushed.Pushed)

	return nil
}

// ImportActivities pulls the athlete's activities in [oldest,
// newest] and creates one completed workout with telemetry per new
// activity. An activity whose (external_source, external_id) pair
// is already known — live or tombstoned — is skipped, so
// re-importing a window creates no duplicates and never resurrects
// a workout the client deleted. Unsupported activity types and
// activities without an id or start are counted, not imported.
// Imported rows are history, not plan writes, so guardrails do not
// apply; their client_updated_at is the activity start.
func (s *Service) ImportActivities(ctx context.Context, oldest, newest time.Time) (ImportResult, error) {
	if !s.Enabled() {
		slog.WarnContext(ctx, "intervalsicu: import is disabled because INTERVALS_ICU_API_KEY and INTERVALS_ICU_ATHLETE_ID are not set; skipping")

		return ImportResult{Disabled: true}, nil
	}

	activities, err := s.client.ListActivities(ctx, oldest, newest)
	if err != nil {
		return ImportResult{}, err
	}

	result := ImportResult{}
	for _, activity := range activities {
		discipline, ok := disciplineFor(activity.Type)
		if !ok {
			result.Unsupported++

			continue
		}
		if activity.ID == "" || activity.StartDateLocal.IsZero() {
			result.Skipped++

			continue
		}

		created, err := s.importActivity(ctx, activity, discipline)
		if err != nil {
			return result, err
		}
		if created {
			result.Created++
		} else {
			result.Skipped++
		}
	}

	return result, nil
}

// importActivity creates the workout and telemetry rows for one
// activity in a single transaction, reporting creation. The row
// ids are deterministic functions of the activity id, so a
// concurrent import of the same activity collides on the primary
// key and counts as a skip instead of a duplicate.
func (s *Service) importActivity(ctx context.Context, activity Activity, discipline string) (bool, error) {
	// Only completed rows dedup an activity: a planned workout's
	// external_id holds a calendar event id (see PushWorkout), a
	// different id space that must never swallow an activity whose
	// id happens to match.
	exists, err := models.QueryWithTrashed[models.Workout]().
		WhereEq("external_source", Source).
		WhereEq("external_id", activity.ID).
		WhereNe("status", models.WorkoutStatusPlanned).
		Exists(ctx)
	if err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}

	start := normalizeTime(ctx, activity.StartDateLocal)
	workout := models.Workout{
		ID:              deterministicID("workout", activity.ID),
		Discipline:      discipline,
		Title:           activityTitle(activity),
		ScheduledDate:   ptr(date.Of(start)),
		Status:          models.WorkoutStatusCompleted,
		StartedAt:       &start,
		DurationSec:     activity.MovingTime,
		RPE:             activityRPE(activity),
		Notes:           activity.Notes(),
		ExternalSource:  ptr(Source),
		ExternalID:      ptr(activity.ID),
		ClientUpdatedAt: start,
	}
	if activity.MovingTime != nil && *activity.MovingTime > 0 {
		ended := start.Add(time.Duration(*activity.MovingTime) * time.Second)
		workout.EndedAt = &ended
	}

	telemetry := models.EnduranceTelemetry{
		ID:              deterministicID("telemetry", activity.ID),
		WorkoutID:       workout.ID,
		DistanceM:       activity.Distance,
		AvgPaceSecKm:    activityAvgPace(activity),
		ElevationGainM:  activity.ElevationGainM,
		AvgHR:           activity.AverageHR,
		ClientUpdatedAt: start,
	}

	created := true
	err = db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &workout); err != nil {
			if db.IsUniqueViolation(err) {
				created = false

				return nil
			}

			return err
		}
		if err := model.Create(ctx, &telemetry); err != nil {
			if db.IsUniqueViolation(err) {
				created = false

				return nil
			}

			return err
		}

		return nil
	})
	if err != nil {
		return false, err
	}

	return created, nil
}

// Notes returns the activity description as workout notes, or nil
// when the activity carries none worth keeping.
func (a Activity) Notes() *string {
	if a.Description == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*a.Description)
	if trimmed == "" {
		return nil
	}

	return &trimmed
}

func activityTitle(activity Activity) string {
	if activity.Name != "" {
		return activity.Name
	}

	return activity.Type + " " + date.Of(activity.StartDateLocal).String()
}

// activityRPE maps the API's perceived exertion (1-10) onto the
// workout RPE column; out-of-range values stay unset.
func activityRPE(activity Activity) *float64 {
	if activity.PerceivedExertion == nil {
		return nil
	}
	if *activity.PerceivedExertion < 1 || *activity.PerceivedExertion > 10 {
		return nil
	}

	return activity.PerceivedExertion
}

// activityAvgPace derives average pace (sec/km) from distance and
// moving time when both were recorded.
func activityAvgPace(activity Activity) *float64 {
	if activity.Distance == nil || activity.MovingTime == nil {
		return nil
	}
	if *activity.Distance <= 0 || *activity.MovingTime <= 0 {
		return nil
	}

	pace := float64(*activity.MovingTime) / *activity.Distance * 1000

	return &pace
}

// PushPlanned pushes every planned run or bike workout scheduled
// in [today, today+pushWindowDays] (inclusive). Each push upserts
// by UID server-side, so sweeping already-pushed workouts is safe
// and carries edits to the watch without duplicates. One workout's
// failure does not stop the sweep; the first error returns after
// the rest are attempted, so the job retries what failed.
func (s *Service) PushPlanned(ctx context.Context) (PushResult, error) {
	if !s.Enabled() {
		slog.WarnContext(ctx, "intervalsicu: push is disabled because INTERVALS_ICU_API_KEY and INTERVALS_ICU_ATHLETE_ID are not set; skipping")

		return PushResult{Disabled: true}, nil
	}

	today := date.Of(date.Now(ctx))
	rows, err := models.Query[models.Workout]().
		WhereEq("status", models.WorkoutStatusPlanned).
		WhereIn("discipline", []string{models.DisciplineRun, models.DisciplineBike}).
		WhereGe("scheduled_date", today).
		WhereLe("scheduled_date", today.AddDays(pushWindowDays)).
		OrderBy("scheduled_date").OrderBy("id").
		Get(ctx)
	if err != nil {
		return PushResult{}, err
	}

	result := PushResult{}
	var firstErr error
	for _, row := range rows {
		if _, err := s.PushWorkout(ctx, row.ID); err != nil {
			if firstErr == nil {
				firstErr = err
			}

			continue
		}
		result.Pushed++
	}

	return result, firstErr
}

// PushWorkout pushes one planned structured workout to the
// Intervals.icu calendar and stores the returned event id on the
// workout (external_source, external_id). The event upserts on
// its UID, so pushing again after an edit updates the same event.
// The stored client_updated_at only advances, following the
// feedback mirror's rule for server-side writes.
func (s *Service) PushWorkout(ctx context.Context, id uuid.UUID) (models.Workout, error) {
	if !s.Enabled() {
		return models.Workout{}, ErrDisabled
	}

	row, err := models.Find[models.Workout](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.Workout{}, ErrNotFound
		}

		return models.Workout{}, err
	}
	if err := model.Load(ctx, &row, "steps"); err != nil {
		return models.Workout{}, err
	}

	if row.Discipline != models.DisciplineRun && row.Discipline != models.DisciplineBike {
		return models.Workout{}, fmt.Errorf("%w: discipline %q is not run or bike", ErrNotPushable, row.Discipline)
	}
	if row.Status != models.WorkoutStatusPlanned {
		return models.Workout{}, fmt.Errorf("%w: status %q is not planned", ErrNotPushable, row.Status)
	}
	if row.ScheduledDate == nil {
		return models.Workout{}, fmt.Errorf("%w: scheduled_date is unset", ErrNotPushable)
	}
	if len(row.Steps) == 0 {
		return models.Workout{}, fmt.Errorf("%w: the workout has no endurance steps", ErrNotPushable)
	}

	eventReq, err := BuildEvent(row, row.Steps)
	if err != nil {
		return models.Workout{}, fmt.Errorf("%w: %w", ErrNotPushable, err)
	}

	event, err := s.client.CreateEvent(ctx, eventReq)
	if err != nil {
		return models.Workout{}, err
	}

	effective := normalizeTime(ctx, date.Now(ctx))
	if row.ClientUpdatedAt.After(effective) {
		effective = row.ClientUpdatedAt
	}
	if err := model.Update(ctx, &row, db.Values{
		"external_source":   Source,
		"external_id":       event.ID,
		"client_updated_at": effective,
	}); err != nil {
		return models.Workout{}, err
	}
	row.ExternalSource = ptr(Source)
	row.ExternalID = ptr(event.ID)
	row.ClientUpdatedAt = effective

	slog.InfoContext(ctx, "intervalsicu: pushed planned workout", "workout_id", id.String(), "event_id", event.ID)

	return row, nil
}

// deterministicID derives a stable UUID from a purpose prefix and
// the external key (SHA-256, version 5 shape), so every import of
// the same activity proposes the same rows.
func deterministicID(purpose, key string) uuid.UUID {
	sum := sha256.Sum256([]byte("intervals_icu:" + purpose + ":" + key))
	b := sum[:16]
	b[6] = (b[6] & 0x0f) | 0x50
	b[8] = (b[8] & 0x3f) | 0x80

	id, err := uuid.Parse(fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]))
	if err != nil {
		// Unreachable: the formatted bytes are always a valid
		// UUID. Panicking beats silently minting a nil id.
		panic(fmt.Sprintf("intervalsicu: deterministic id for %q: %v", key, err))
	}

	return id
}

// normalizeTime truncates t to the connection's timestamp
// precision, so stored client write times compare equal on replay.
func normalizeTime(ctx context.Context, t time.Time) time.Time {
	return t.Truncate(db.From(ctx).TimePrecision())
}

func ptr[T any](v T) *T {
	return &v
}
