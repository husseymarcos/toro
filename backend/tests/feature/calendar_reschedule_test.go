package feature_test

import (
	"net/http"
	"net/url"
	"testing"

	"app/services/guardrails"
)

// REST + web proof for the calendar drag-to-reschedule (#57): the
// reschedule endpoint moves only the scheduled date, surfaces
// guardrail warnings, blocks guardrail errors (unless
// overridden), and refuses completed workouts. Mondays used
// below: 2026-01-05, 01-12, 01-19, 01-26.

const rescheduleTS = "2026-02-01T09:00:00Z"

type rescheduleBody struct {
	ScheduledDate     *string                `json:"scheduled_date"`
	Status            string                 `json:"status"`
	EnduranceSteps    []stepBody             `json:"endurance_steps"`
	GuardrailWarnings []guardrails.Violation `json:"guardrail_warnings"`
}

type calendarRow struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Discipline    string   `json:"discipline"`
	Status        string   `json:"status"`
	ScheduledDate *string  `json:"scheduled_date"`
	BrickLegs     []string `json:"brick_legs"`
}

func reschedulePayload(scheduled string) map[string]any {
	return map[string]any{
		"scheduled_date":    scheduled,
		"client_updated_at": rescheduleTS,
	}
}

// TestReschedulePersistsAndShowsWarnings: dragging a hard run
// next to a heavy lower-body lift lands the move and surfaces
// the lower-body/hard-run warning, leaving the workout's steps
// untouched.
func TestReschedulePersistsAndShowsWarnings(t *testing.T) {
	client, token := workoutsClient(t)
	createMuscleExercise(t, client, guardSquatID, "Barbell Squat", "Quadriceps")

	lift := guardLiftPayload(guardLiftID, guardSlotID, guardSetID, guardSquatID, "2026-01-05", guardTS)
	client.WithToken(token).PutJSON("/api/workouts/"+guardLiftID, lift).AssertCreated()

	run := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-07",
		guardIntervalStep(guardStepID1, guardRunID1, guardTS2), guardTS2)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, run).AssertCreated()

	res := client.WithToken(token).PostJSON("/api/workouts/"+guardRunID1+"/reschedule", reschedulePayload("2026-01-06"))
	res.AssertOK()

	body := res.JSON[rescheduleBody]()
	if body.ScheduledDate == nil || *body.ScheduledDate != "2026-01-06" {
		t.Fatalf("scheduled_date = %v, want 2026-01-06", body.ScheduledDate)
	}
	if len(body.GuardrailWarnings) != 1 {
		t.Fatalf("guardrail_warnings = %v, want one warning", body.GuardrailWarnings)
	}
	w := body.GuardrailWarnings[0]
	if w.Rule != guardrails.RuleLowerBodyHardRun || w.Severity != guardrails.SeverityWarning {
		t.Errorf("warning = %+v, want %s/%s", w, guardrails.RuleLowerBodyHardRun, guardrails.SeverityWarning)
	}

	stored := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID1).JSON[workoutBody]()
	if stored.ScheduledDate == nil || *stored.ScheduledDate != "2026-01-06" {
		t.Fatalf("stored scheduled_date = %v, want persisted 2026-01-06", stored.ScheduledDate)
	}
	if len(stored.EnduranceSteps) != 1 {
		t.Fatalf("stored endurance_steps = %d, want the original step preserved", len(stored.EnduranceSteps))
	}
}

// TestRescheduleGuardrailErrorBlocksUnlessOverridden: moving a
// 12 km run into the week after a 10 km week (+20%) blocks with
// 422 guardrail_violation and persists nothing; an explicit
// override_reason lets the same move land.
func TestRescheduleGuardrailErrorBlocksUnlessOverridden(t *testing.T) {
	client, token := workoutsClient(t)

	week1 := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05",
		guardDistanceStep(guardStepID1, guardRunID1, 10, guardTS), guardTS)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, week1).AssertCreated()

	week4 := guardRunPayload(guardRunID2, guardStepID2, nil, "2026-01-26",
		guardDistanceStep(guardStepID2, guardRunID2, 12, guardTS2), guardTS2)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, week4).AssertCreated()

	blocked := client.WithToken(token).PostJSON("/api/workouts/"+guardRunID2+"/reschedule", reschedulePayload("2026-01-12"))
	blocked.AssertStatus(http.StatusUnprocessableEntity)
	assertGuardrailBlock(t, blocked.JSON[guardrailErrorBody](), guardrails.RuleWeeklyRamp)

	stored := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID2).JSON[workoutBody]()
	if stored.ScheduledDate == nil || *stored.ScheduledDate != "2026-01-26" {
		t.Fatalf("stored scheduled_date = %v, want 2026-01-26 after rollback", stored.ScheduledDate)
	}

	payload := reschedulePayload("2026-01-12")
	payload["override_reason"] = "peak week brought forward"
	res := client.WithToken(token).PostJSON("/api/workouts/"+guardRunID2+"/reschedule", payload)
	res.AssertOK()

	body := res.JSON[rescheduleBody]()
	if body.ScheduledDate == nil || *body.ScheduledDate != "2026-01-12" {
		t.Fatalf("scheduled_date = %v, want 2026-01-12 after override", body.ScheduledDate)
	}
}

// TestRescheduleRefusesCompletedWorkouts: a completed session is
// history — rescheduling it is a 409 and the date stays put. A
// stale client_updated_at is likewise superseded without moving
// a planned workout.
func TestRescheduleRefusesCompletedWorkouts(t *testing.T) {
	client, token := workoutsClient(t)

	done := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05",
		guardDistanceStep(guardStepID1, guardRunID1, 10, guardTS), guardTS)
	done["status"] = "completed"
	done["started_at"] = "2026-01-05T08:00:00Z"
	done["ended_at"] = "2026-01-05T09:00:00Z"
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, done).AssertCreated()

	res := client.WithToken(token).PostJSON("/api/workouts/"+guardRunID1+"/reschedule", reschedulePayload("2026-01-06"))
	res.AssertStatus(http.StatusConflict)

	errBody := res.JSON[guardrailErrorBody]()
	if errBody.Error.Code != "not_reschedulable" {
		t.Fatalf("error code = %q, want not_reschedulable (body %+v)", errBody.Error.Code, errBody.Error)
	}

	stored := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID1).JSON[workoutBody]()
	if stored.ScheduledDate == nil || *stored.ScheduledDate != "2026-01-05" {
		t.Fatalf("stored scheduled_date = %v, want 2026-01-05 unchanged", stored.ScheduledDate)
	}

	planned := guardRunPayload(guardRunID2, guardStepID2, nil, "2026-01-07",
		guardDistanceStep(guardStepID2, guardRunID2, 5, guardTS2), guardTS2)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, planned).AssertCreated()

	stale := map[string]any{
		"scheduled_date":    "2026-01-08",
		"client_updated_at": "2025-12-31T09:00:00Z",
	}
	res = client.WithToken(token).PostJSON("/api/workouts/"+guardRunID2+"/reschedule", stale)
	res.AssertOK()
	if got := res.JSON[rescheduleBody](); got.ScheduledDate == nil || *got.ScheduledDate != "2026-01-07" {
		t.Fatalf("scheduled_date = %v, want stale write superseded (2026-01-07)", got.ScheduledDate)
	}
}

// TestCalendarPageAndWebReschedule: the session calendar loads
// the visible range as props, and the web reschedule endpoint
// moves a planned workout and flashes the moved outcome (with
// the new day) back to the same view.
func TestCalendarPageAndWebReschedule(t *testing.T) {
	client, token := workoutsClient(t)

	run := guardRunPayload(guardRunID1, guardStepID1, nil, "2026-01-05",
		guardDistanceStep(guardStepID1, guardRunID1, 10, guardTS), guardTS)
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID1, run).AssertCreated()

	client.WithoutRedirects().
		Post("/login", loginForm("toro@example.com", "password")).
		AssertRedirect("/dashboard")

	page := client.Get("/calendar?view=week&date=2026-01-05")
	page.AssertOK().AssertInertia("Calendar").
		AssertProp("view", "week").
		AssertProp("date", "2026-01-05")

	rows := page.Prop[[]calendarRow]("workouts")
	if len(rows) != 1 || rows[0].ID != guardRunID1 || rows[0].Discipline != "run" {
		t.Fatalf("workouts prop = %+v, want the Jan 5 run", rows)
	}
	if rows[0].ScheduledDate == nil || *rows[0].ScheduledDate != "2026-01-05" {
		t.Fatalf("workout scheduled_date = %v, want 2026-01-05", rows[0].ScheduledDate)
	}

	form := url.Values{
		"scheduled_date": {"2026-01-07"},
		"view":           {"week"},
		"date":           {"2026-01-05"},
	}
	moved := client.Post("/calendar/workouts/"+guardRunID1+"/reschedule", form)
	moved.AssertOK().AssertInertia("Calendar").
		AssertFlash("reschedule.status", "moved").
		AssertFlash("reschedule.scheduled_date", "2026-01-07")

	stored := client.WithToken(token).GetJSON("/api/workouts/" + guardRunID1).JSON[workoutBody]()
	if stored.ScheduledDate == nil || *stored.ScheduledDate != "2026-01-07" {
		t.Fatalf("stored scheduled_date = %v, want web move persisted as 2026-01-07", stored.ScheduledDate)
	}

	// Completed workouts refuse the web move too, flashing the
	// reason and leaving the stored date alone.
	done := guardRunPayload(guardRunID2, guardStepID2, nil, "2026-01-08",
		guardDistanceStep(guardStepID2, guardRunID2, 5, guardTS2), guardTS2)
	done["status"] = "completed"
	done["started_at"] = "2026-01-08T08:00:00Z"
	done["ended_at"] = "2026-01-08T09:00:00Z"
	client.WithToken(token).PutJSON("/api/workouts/"+guardRunID2, done).AssertCreated()

	form.Set("scheduled_date", "2026-01-09")
	refused := client.Post("/calendar/workouts/"+guardRunID2+"/reschedule", form)
	refused.AssertOK().AssertInertia("Calendar").
		AssertFlash("reschedule.status", "error")

	stored = client.WithToken(token).GetJSON("/api/workouts/" + guardRunID2).JSON[workoutBody]()
	if stored.ScheduledDate == nil || *stored.ScheduledDate != "2026-01-08" {
		t.Fatalf("stored scheduled_date = %v, want completed workout unmoved at 2026-01-08", stored.ScheduledDate)
	}
}
