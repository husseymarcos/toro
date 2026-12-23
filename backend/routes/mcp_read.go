package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.laravel.com/date"
	"uuid"

	"app/models"
	"app/services"
	readinesssvc "app/services/readinesscheckins"
	workoutsvc "app/services/workouts"
)

// Read tools (issue #48, SPEC §3.5 "Read Context"). Every handler
// here is a thin translation layer over the same services the
// REST API uses (services.From(ctx).Workouts, .TrainingBlocks,
// .Exercises, .ReadinessCheckins): no query lives in this file,
// so MCP and REST can never disagree about what counts as a
// completed lift, a countable set, or a live row. Input problems
// (malformed UUIDs and dates, out-of-range day windows, unknown
// or deleted ids) fail with a plain error, which the SDK returns
// to the caller as a tool error, never a 500.

const (
	defaultReadDays = 7
	maxReadDays     = 365
	maxPlanSpanDays = 366
)

// resolveReadDays reads the optional days input shared by the
// windowed tools: omitted means the default week, an explicit
// value must fall inside the documented bounds.
func resolveReadDays(tool string, days *int64) (int64, error) {
	if days == nil {
		return defaultReadDays, nil
	}
	if *days < 1 || *days > maxReadDays {
		return 0, fmt.Errorf("%s: invalid days %d: want between 1 and %d", tool, *days, maxReadDays)
	}

	return *days, nil
}

func parseToolUUID(tool, field, raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("%s: invalid %s %q: want a UUID", tool, field, raw)
	}

	return id, nil
}

func parseToolDate(tool, field, raw string) (date.Date, error) {
	parsed, err := date.Parse(strings.TrimSpace(raw))
	if err != nil {
		return date.Date{}, fmt.Errorf("%s: invalid %s %q: want a YYYY-MM-DD date", tool, field, raw)
	}

	return parsed, nil
}

func toolDateString(d *date.Date) *string {
	if d == nil {
		return nil
	}
	s := d.Format("2006-01-02")

	return &s
}

func toolUUIDString(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	s := id.String()

	return &s
}

// --- get_training_summary ---

type trainingSummaryInput struct {
	Days *int64 `json:"days,omitempty" jsonschema:"trailing window in days inclusive of today, between 1 and 365, default 7"`
}

type weeklyKmOutput struct {
	WeekStart string  `json:"week_start" jsonschema:"Monday of the ISO week, YYYY-MM-DD"`
	Km        float64 `json:"km" jsonschema:"completed run distance that week, in kilometres (km)"`
}

type dailyLoadOutput struct {
	Date   string  `json:"date" jsonschema:"calendar date, YYYY-MM-DD"`
	Stress float64 `json:"stress" jsonschema:"summed training stress that day on the TSS scale (100 = one hour at threshold effort): recorded TSS when present, else pace TSS, else session RPE x minutes / 6"`
	ATL    float64 `json:"atl" jsonschema:"acute training load: 7-day exponentially weighted moving average of daily stress on this date (fatigue)"`
	CTL    float64 `json:"ctl" jsonschema:"chronic training load: 42-day exponentially weighted moving average of daily stress on this date (fitness)"`
	TSB    float64 `json:"tsb" jsonschema:"training stress balance: CTL minus ATL on this date (form)"`
}

type trainingSummaryOutput struct {
	Days              int64              `json:"days" jsonschema:"window size in days, inclusive of today"`
	FromDate          string             `json:"from_date" jsonschema:"first day of the window, YYYY-MM-DD"`
	ToDate            string             `json:"to_date" jsonschema:"last day of the window (today), YYYY-MM-DD"`
	LiftSessions      int64              `json:"lift_sessions" jsonschema:"completed lift workouts in the window"`
	SetsPerMuscle     map[string]float64 `json:"sets_per_muscle" jsonschema:"weighted sets per muscle: primary muscle 1.0 and each secondary muscle 0.5 per performed non-warm-up set"`
	RunCount          int64              `json:"run_count" jsonschema:"completed run workouts in the window"`
	RunKm             float64            `json:"run_km" jsonschema:"total completed run distance in the window, in kilometres (km)"`
	WeeklyKmTrend     []weeklyKmOutput   `json:"weekly_km_trend" jsonschema:"completed run kilometres per ISO week overlapping the window, oldest week first, in kilometres (km)"`
	AverageReadiness  *float64           `json:"average_readiness" jsonschema:"mean energy_1_5 (1-5 scale) over live readiness check-ins in the window, null when none logged energy"`
	AverageEnergy15   *float64           `json:"average_energy_1_5" jsonschema:"mean energy_1_5 (1-5 scale), null when none logged"`
	AverageSoreness15 *float64           `json:"average_soreness_1_5" jsonschema:"mean soreness_1_5 (1-5 scale), null when none logged"`
	AverageSleepHours *float64           `json:"average_sleep_hours" jsonschema:"mean sleep_hours (hours), null when none logged"`
	ReadinessCheckins int64              `json:"readiness_checkins" jsonschema:"live readiness check-ins counted in the window"`
	ATL               float64            `json:"atl" jsonschema:"acute training load at to_date: 7-day EWMA of daily training stress over all completed history (fatigue), on the TSS scale (100 = one hour at threshold effort)"`
	CTL               float64            `json:"ctl" jsonschema:"chronic training load at to_date: 42-day EWMA of daily training stress over all completed history (fitness), on the TSS scale"`
	TSB               float64            `json:"tsb" jsonschema:"training stress balance at to_date: CTL minus ATL (form), on the TSS scale"`
	DailyTrainingLoad []dailyLoadOutput  `json:"daily_training_load" jsonschema:"one entry per day in the window, oldest first: daily training stress with ATL, CTL, and TSB folded from all prior completed history, so values do not depend on the window start"`
	DailySteps        []dailyStepsOutput `json:"daily_steps" jsonschema:"context only (never feeds ATL/CTL/TSB): one entry per day in the window that recorded step buckets, oldest first, with summed steps and walking distance"`
	TotalSteps        int64              `json:"total_steps" jsonschema:"context only: total recorded steps across the days in daily_steps (0 when none recorded)"`
	AverageDailySteps *float64           `json:"average_daily_steps" jsonschema:"context only: mean steps over the days in daily_steps, null when no day recorded steps"`
	DailyStepGoal     *int64             `json:"daily_step_goal" jsonschema:"the fixed daily step goal from Settings, null when unset; context only, it does not change training load"`
}

type dailyStepsOutput struct {
	Date      string   `json:"date" jsonschema:"calendar date, YYYY-MM-DD"`
	Steps     int64    `json:"steps" jsonschema:"summed step count that day over its hourly buckets"`
	DistanceM *float64 `json:"distance_m" jsonschema:"summed walking distance that day in metres (m), null when no bucket recorded a distance"`
}

// getTrainingSummary aggregates the trailing window through the
// shared workout service (sets, sessions, run kilometres, weekly
// trend) and the readiness service (window averages). Completed
// workouts only; a workout places in the window by its anchor
// date as Summary places it in an ISO week.
func getTrainingSummary(ctx context.Context, _ *mcp.CallToolRequest, in trainingSummaryInput) (*mcp.CallToolResult, trainingSummaryOutput, error) {
	days, err := resolveReadDays("get_training_summary", in.Days)
	if err != nil {
		return nil, trainingSummaryOutput{}, err
	}

	svc := services.From(ctx)
	summary, err := svc.Workouts.TrainingSummary(ctx, days)
	if err != nil {
		return nil, trainingSummaryOutput{}, err
	}
	averages, err := svc.ReadinessCheckins.AveragesSince(ctx, summary.From, summary.To)
	if err != nil {
		return nil, trainingSummaryOutput{}, err
	}
	// Steps are context only (#80): read them alongside the
	// summary, never into the load calculation above.
	stepStats, err := svc.Steps.WindowStats(ctx, summary.From, summary.To)
	if err != nil {
		return nil, trainingSummaryOutput{}, err
	}
	stepGoal, err := svc.AppSettings.DailyStepGoal(ctx)
	if err != nil {
		return nil, trainingSummaryOutput{}, err
	}

	trend := make([]weeklyKmOutput, 0, len(summary.WeeklyKmTrend))
	for _, week := range summary.WeeklyKmTrend {
		trend = append(trend, weeklyKmOutput{
			WeekStart: week.WeekStart.Format("2006-01-02"),
			Km:        week.Km,
		})
	}
	setsPerMuscle := summary.SetsPerMuscle
	if setsPerMuscle == nil {
		setsPerMuscle = map[string]float64{}
	}
	dailySteps := make([]dailyStepsOutput, 0, len(stepStats.Daily))
	for _, day := range stepStats.Daily {
		dailySteps = append(dailySteps, dailyStepsOutput{
			Date:      day.Date.Format("2006-01-02"),
			Steps:     day.Steps,
			DistanceM: day.DistanceM,
		})
	}
	dailyLoad := make([]dailyLoadOutput, 0, len(summary.DailyLoad))
	for _, day := range summary.DailyLoad {
		dailyLoad = append(dailyLoad, dailyLoadOutput{
			Date:   day.Date.Format("2006-01-02"),
			Stress: day.Stress,
			ATL:    day.ATL,
			CTL:    day.CTL,
			TSB:    day.TSB,
		})
	}

	return nil, trainingSummaryOutput{
		Days:              summary.Days,
		FromDate:          summary.From.Format("2006-01-02"),
		ToDate:            summary.To.Format("2006-01-02"),
		LiftSessions:      summary.LiftSessions,
		SetsPerMuscle:     setsPerMuscle,
		RunCount:          summary.RunCount,
		RunKm:             summary.RunKm,
		WeeklyKmTrend:     trend,
		AverageReadiness:  averages.AverageEnergy15,
		AverageEnergy15:   averages.AverageEnergy15,
		AverageSoreness15: averages.AverageSoreness15,
		AverageSleepHours: averages.AverageSleepHours,
		ReadinessCheckins: averages.Count,
		ATL:               summary.ATL,
		CTL:               summary.CTL,
		TSB:               summary.TSB,
		DailyTrainingLoad: dailyLoad,
		DailySteps:        dailySteps,
		TotalSteps:        stepStats.TotalSteps,
		AverageDailySteps: stepStats.AverageDailySteps,
		DailyStepGoal:     stepGoal,
	}, nil
}

// --- get_plan ---

type getPlanInput struct {
	StartDate string `json:"start_date" jsonschema:"first scheduled date to include, YYYY-MM-DD"`
	EndDate   string `json:"end_date" jsonschema:"last scheduled date to include (inclusive), YYYY-MM-DD"`
}

type planWorkoutOutput struct {
	ID            string  `json:"id" jsonschema:"workout UUID"`
	BlockID       *string `json:"block_id" jsonschema:"training block UUID, null when unassigned"`
	Discipline    string  `json:"discipline" jsonschema:"lift, run, bike, swim, or brick"`
	Title         string  `json:"title" jsonschema:"workout title"`
	ScheduledDate *string `json:"scheduled_date" jsonschema:"scheduled date, YYYY-MM-DD, null when unscheduled"`
	Status        string  `json:"status" jsonschema:"planned, completed, or skipped"`
}

type planBlockOutput struct {
	ID              string  `json:"id" jsonschema:"training block UUID"`
	Name            string  `json:"name" jsonschema:"block name"`
	Goal            *string `json:"goal" jsonschema:"block goal, null when unset"`
	DisciplineFocus *string `json:"discipline_focus" jsonschema:"lift, run, bike, swim, or brick, null when unset"`
	StartDate       *string `json:"start_date" jsonschema:"block start date, YYYY-MM-DD, null when unset"`
	EndDate         *string `json:"end_date" jsonschema:"block end date, YYYY-MM-DD, null when unset"`
	Status          string  `json:"status" jsonschema:"planned, active, completed, or archived"`
}

type getPlanOutput struct {
	StartDate           string              `json:"start_date" jsonschema:"first date included, YYYY-MM-DD"`
	EndDate             string              `json:"end_date" jsonschema:"last date included, YYYY-MM-DD"`
	Workouts            []planWorkoutOutput `json:"workouts" jsonschema:"live workouts scheduled in the range, ordered by scheduled_date then title"`
	ActiveTrainingBlock *planBlockOutput    `json:"active_training_block" jsonschema:"the active-status live training block overlapping the range (earliest start, then name), null when none overlaps"`
}

// getPlan reads the calendar window through the shared workout
// list (live rows, scheduled_date inside the range) and picks
// the overlapping active block from the shared training-block
// list. Soft-deleted rows never appear: this backs coaching
// context, not offline-sync reconciliation.
func getPlan(ctx context.Context, _ *mcp.CallToolRequest, in getPlanInput) (*mcp.CallToolResult, getPlanOutput, error) {
	start, err := parseToolDate("get_plan", "start_date", in.StartDate)
	if err != nil {
		return nil, getPlanOutput{}, err
	}
	end, err := parseToolDate("get_plan", "end_date", in.EndDate)
	if err != nil {
		return nil, getPlanOutput{}, err
	}
	if end.Before(start) {
		return nil, getPlanOutput{}, fmt.Errorf("get_plan: invalid range %s to %s: end_date is before start_date", in.StartDate, in.EndDate)
	}
	if span := start.DaysUntil(end) + 1; span > maxPlanSpanDays {
		return nil, getPlanOutput{}, fmt.Errorf("get_plan: range of %d days is too wide: want at most %d days", span, maxPlanSpanDays)
	}

	svc := services.From(ctx)
	rows, err := svc.Workouts.List(ctx, workoutsvc.ListFilters{From: &start, To: &end})
	if err != nil {
		return nil, getPlanOutput{}, err
	}

	workouts := make([]planWorkoutOutput, 0, len(rows))
	for _, row := range rows {
		if row.DeletedAt != nil {
			continue
		}
		workouts = append(workouts, planWorkoutOutput{
			ID:            row.ID.String(),
			BlockID:       toolUUIDString(row.BlockID),
			Discipline:    row.Discipline,
			Title:         row.Title,
			ScheduledDate: toolDateString(row.ScheduledDate),
			Status:        row.Status,
		})
	}
	slices.SortFunc(workouts, func(a, b planWorkoutOutput) int {
		if c := strings.Compare(strPtr(a.ScheduledDate), strPtr(b.ScheduledDate)); c != 0 {
			return c
		}
		if c := strings.Compare(a.Title, b.Title); c != 0 {
			return c
		}

		return strings.Compare(a.ID, b.ID)
	})

	blocks, err := svc.TrainingBlocks.List(ctx, nil)
	if err != nil {
		return nil, getPlanOutput{}, err
	}
	var active *planBlockOutput
	for _, block := range blocks {
		if block.DeletedAt != nil || block.Status != models.TrainingBlockStatusActive {
			continue
		}
		if block.StartDate != nil && block.StartDate.After(end) {
			continue
		}
		if block.EndDate != nil && block.EndDate.Before(start) {
			continue
		}
		candidate := planBlockOutput{
			ID:              block.ID.String(),
			Name:            block.Name,
			Goal:            block.Goal,
			DisciplineFocus: block.DisciplineFocus,
			StartDate:       toolDateString(block.StartDate),
			EndDate:         toolDateString(block.EndDate),
			Status:          block.Status,
		}
		if active == nil || blockLess(candidate, *active) {
			copied := candidate
			active = &copied
		}
	}

	return nil, getPlanOutput{
		StartDate:           start.Format("2006-01-02"),
		EndDate:             end.Format("2006-01-02"),
		Workouts:            workouts,
		ActiveTrainingBlock: active,
	}, nil
}

func blockLess(a, b planBlockOutput) bool {
	if c := strings.Compare(strPtr(a.StartDate), strPtr(b.StartDate)); c != 0 {
		return c < 0
	}
	if c := strings.Compare(a.Name, b.Name); c != 0 {
		return c < 0
	}

	return strings.Compare(a.ID, b.ID) < 0
}

func strPtr(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

// --- get_workout_detail ---

type getWorkoutDetailInput struct {
	WorkoutID string `json:"workout_id" jsonschema:"workout UUID"`
}

type detailSetOutput struct {
	ID                string     `json:"id" jsonschema:"set UUID"`
	WorkoutExerciseID string     `json:"workout_exercise_id" jsonschema:"parent workout-exercise UUID"`
	SetIndex          int64      `json:"set_index" jsonschema:"set order within the exercise slot"`
	SetType           string     `json:"set_type" jsonschema:"warmup, working, drop, or partial"`
	WeightKg          *float64   `json:"weight_kg" jsonschema:"load in kilograms (kg), null for bodyweight sets"`
	Reps              *int64     `json:"reps" jsonschema:"repetitions performed, null when unperformed"`
	RIR               *float64   `json:"rir" jsonschema:"reps in reserve, null when not logged"`
	CompletedAt       *time.Time `json:"completed_at" jsonschema:"when the set was performed, null when planned only"`
}

type detailExerciseOutput struct {
	ID            string            `json:"id" jsonschema:"workout-exercise slot UUID"`
	ExerciseID    string            `json:"exercise_id" jsonschema:"exercise library UUID"`
	ExerciseName  *string           `json:"exercise_name" jsonschema:"exercise library name, null when the library row is gone"`
	OrderIndex    int64             `json:"order_index" jsonschema:"slot order within the workout"`
	SupersetGroup *string           `json:"superset_group" jsonschema:"superset group label, null when not in a superset"`
	TargetSets    *int64            `json:"target_sets" jsonschema:"planned working sets, null when unset"`
	TargetRepMin  *int64            `json:"target_rep_min" jsonschema:"planned rep range minimum, null when unset"`
	TargetRepMax  *int64            `json:"target_rep_max" jsonschema:"planned rep range maximum, null when unset"`
	TargetRIR     *float64          `json:"target_rir" jsonschema:"planned reps in reserve, null when unset"`
	RestSec       *int64            `json:"rest_sec" jsonschema:"prescribed rest in seconds, null when unset"`
	WorkoutSets   []detailSetOutput `json:"workout_sets" jsonschema:"logged sets in set_index order"`
}

type detailStepOutput struct {
	ID           string  `json:"id" jsonschema:"endurance step UUID"`
	StepIndex    int64   `json:"step_index" jsonschema:"step order within the workout"`
	StepType     string  `json:"step_type" jsonschema:"warmup, interval, recovery, steady, or cooldown"`
	TargetType   string  `json:"target_type" jsonschema:"time (target_value in seconds) or distance (target_value in metres)"`
	TargetValue  float64 `json:"target_value" jsonschema:"target in seconds when target_type is time, in metres when target_type is distance"`
	PaceMinSecKm *int64  `json:"pace_min_sec_km" jsonschema:"fastest target pace in seconds per kilometre (sec/km), null when unstructured"`
	PaceMaxSecKm *int64  `json:"pace_max_sec_km" jsonschema:"slowest target pace in seconds per kilometre (sec/km), null when unstructured"`
	HRZone       *string `json:"hr_zone" jsonschema:"heart-rate zone label, null when unset"`
}

type detailLegOutput struct {
	ID                string `json:"id" jsonschema:"brick leg UUID"`
	LegIndex          int64  `json:"leg_index" jsonschema:"leg order within the brick workout"`
	Discipline        string `json:"discipline" jsonschema:"bike or run"`
	TransitionTimeSec *int64 `json:"transition_time_sec" jsonschema:"transition into this leg in seconds, null when not recorded"`
}

type detailTelemetryOutput struct {
	DistanceM      *float64 `json:"distance_m" jsonschema:"recorded distance in metres (m), null when not captured"`
	AvgPaceSecKm   *float64 `json:"avg_pace_sec_km" jsonschema:"average pace in seconds per kilometre (sec/km), null when not captured"`
	ElevationGainM *float64 `json:"elevation_gain_m" jsonschema:"elevation gain in metres (m), null when not captured"`
	AvgHR          *float64 `json:"avg_hr" jsonschema:"average heart rate in beats per minute, null when not captured"`
	Splits         any      `json:"splits" jsonschema:"per-split breakdowns exactly as recorded (distance in metres, pace in sec/km where present), null when none recorded"`
	RoutePolyline  *string  `json:"route_polyline" jsonschema:"encoded GPS route, null when none recorded"`
}

type muscleGroupVolumeOutput struct {
	PrimaryMuscle string  `json:"primary_muscle" jsonschema:"primary muscle group"`
	VolumeKg      float64 `json:"volume_kg" jsonschema:"performed volume for the muscle in kilograms (kg)"`
	Sets          int64   `json:"sets" jsonschema:"performed non-warm-up sets for the muscle"`
}

type personalRecordOutput struct {
	ExerciseID   string   `json:"exercise_id" jsonschema:"exercise library UUID"`
	ExerciseName string   `json:"exercise_name" jsonschema:"exercise library name"`
	Metric       string   `json:"metric" jsonschema:"max_weight_kg, estimated_one_rm_kg, total_volume_kg, or max_reps_at_weight (weights and volumes in kg, reps as a count)"`
	Value        float64  `json:"value" jsonschema:"record value: kilograms (kg) for weight, estimated-1RM, and volume metrics; a rep count for max_reps_at_weight"`
	WeightKg     *float64 `json:"weight_kg" jsonschema:"load in kilograms (kg) the record repetitions were performed at, only for max_reps_at_weight"`
}

type estimatedOneRMOutput struct {
	ExerciseID     string  `json:"exercise_id" jsonschema:"exercise library UUID"`
	ExerciseName   string  `json:"exercise_name" jsonschema:"exercise library name"`
	Estimated1RMKg float64 `json:"estimated_1rm_kg" jsonschema:"best Epley estimated one-rep maximum in kilograms (kg)"`
}

type detailSummaryOutput struct {
	TotalVolumeKg     *float64                  `json:"total_volume_kg" jsonschema:"total performed volume in kilograms (kg), null for non-lift workouts"`
	MuscleGroupVolume []muscleGroupVolumeOutput `json:"muscle_group_volume" jsonschema:"performed volume per primary muscle, in kg"`
	MuscleSets        map[string]float64        `json:"muscle_sets" jsonschema:"weighted sets per muscle (primary 1.0, secondary 0.5 per performed non-warm-up set)"`
	PersonalRecords   []personalRecordOutput    `json:"personal_records" jsonschema:"records this workout set versus all prior performed history"`
	EstimatedOneRM    []estimatedOneRMOutput    `json:"estimated_one_rm" jsonschema:"per-exercise best estimated 1RM in kg"`
	WeekMuscleSets    map[string]float64        `json:"week_muscle_sets" jsonschema:"weighted sets per muscle across the workout ISO week"`
	TotalDistanceM    *float64                  `json:"total_distance_m" jsonschema:"recorded distance in metres (m) for endurance workouts, null without telemetry"`
	AvgPaceSecKm      *float64                  `json:"avg_pace_sec_km" jsonschema:"average pace in seconds per kilometre (sec/km) for endurance workouts, null without telemetry"`
}

type getWorkoutDetailOutput struct {
	ID                   string                 `json:"id" jsonschema:"workout UUID"`
	BlockID              *string                `json:"block_id" jsonschema:"training block UUID, null when unassigned"`
	Discipline           string                 `json:"discipline" jsonschema:"lift, run, bike, swim, or brick"`
	Title                string                 `json:"title" jsonschema:"workout title"`
	ScheduledDate        *string                `json:"scheduled_date" jsonschema:"scheduled date, YYYY-MM-DD, null when unscheduled"`
	Status               string                 `json:"status" jsonschema:"planned, completed, or skipped"`
	StartedAt            *time.Time             `json:"started_at" jsonschema:"when the workout started, null when not recorded"`
	EndedAt              *time.Time             `json:"ended_at" jsonschema:"when the workout ended, null when not recorded"`
	DurationSec          *int64                 `json:"duration_sec" jsonschema:"duration in seconds, null when not recorded"`
	RPE                  *float64               `json:"rpe" jsonschema:"session rating of perceived exertion, null when not recorded"`
	Notes                *string                `json:"notes" jsonschema:"workout notes, null when none"`
	FuelingNotes         *string                `json:"fueling_notes" jsonschema:"fueling notes, null when none"`
	SwimPoolLengthM      *float64               `json:"swim_pool_length_m" jsonschema:"swim pool length in metres (m), null for open water or non-swim"`
	SwimEnvironment      *string                `json:"swim_environment" jsonschema:"pool or open_water, null when not recorded"`
	SwimPaceSecPer100m   *float64               `json:"swim_pace_sec_per_100m" jsonschema:"swim pace in seconds per 100 metres (sec/100m), null when not recorded"`
	BikeAvgPowerW        *float64               `json:"bike_avg_power_w" jsonschema:"average bike power in watts, null when not recorded"`
	BikeNormalizedPowerW *float64               `json:"bike_normalized_power_w" jsonschema:"normalized bike power in watts, null when not recorded"`
	BikeAvgCadenceRpm    *float64               `json:"bike_avg_cadence_rpm" jsonschema:"average bike cadence in rpm, null when not recorded"`
	BikeEnvironment      *string                `json:"bike_environment" jsonschema:"indoor or outdoor, null when not recorded"`
	BikeTSS              *float64               `json:"bike_tss" jsonschema:"bike training stress score (TSS), null when not recorded"`
	WorkoutExercises     []detailExerciseOutput `json:"workout_exercises" jsonschema:"exercise slots with their logged sets, in slot order (empty for endurance workouts)"`
	EnduranceSteps       []detailStepOutput     `json:"endurance_steps" jsonschema:"structured endurance steps in order (empty for lift workouts)"`
	BrickLegs            []detailLegOutput      `json:"brick_legs" jsonschema:"brick legs in order (empty unless the workout is a brick)"`
	Telemetry            *detailTelemetryOutput `json:"telemetry" jsonschema:"recorded endurance telemetry, null when none was captured"`
	Summary              detailSummaryOutput    `json:"summary" jsonschema:"derived post-workout summary through the same service as REST GET /api/workouts/{id}/summary"`
}

// getWorkoutDetail reads one live workout through the shared
// service (sets, steps, legs), its recorded telemetry, and the
// derived summary. A soft-deleted workout is reported not found:
// MCP context must not present a deleted session as current.
func getWorkoutDetail(ctx context.Context, _ *mcp.CallToolRequest, in getWorkoutDetailInput) (*mcp.CallToolResult, getWorkoutDetailOutput, error) {
	id, err := parseToolUUID("get_workout_detail", "workout_id", in.WorkoutID)
	if err != nil {
		return nil, getWorkoutDetailOutput{}, err
	}

	svc := services.From(ctx)
	detail, err := svc.Workouts.Detail(ctx, id)
	if err != nil {
		return nil, getWorkoutDetailOutput{}, fmt.Errorf("get_workout_detail: %w", err)
	}
	row := detail.Workout
	if row.DeletedAt != nil {
		return nil, getWorkoutDetailOutput{}, fmt.Errorf("get_workout_detail: workout %s not found", id)
	}
	summary := detail.Summary

	exercises := make([]detailExerciseOutput, 0, len(row.WorkoutExercises))
	for _, slot := range row.WorkoutExercises {
		var name *string
		if library, err := svc.Exercises.Get(ctx, slot.ExerciseID); err == nil {
			name = &library.Name
		}
		sets := make([]detailSetOutput, 0, len(slot.WorkoutSets))
		for _, set := range slot.WorkoutSets {
			sets = append(sets, detailSetOutput{
				ID:                set.ID.String(),
				WorkoutExerciseID: set.WorkoutExerciseID.String(),
				SetIndex:          set.SetIndex,
				SetType:           set.SetType,
				WeightKg:          set.WeightKg,
				Reps:              set.Reps,
				RIR:               set.RIR,
				CompletedAt:       set.CompletedAt,
			})
		}
		exercises = append(exercises, detailExerciseOutput{
			ID:            slot.ID.String(),
			ExerciseID:    slot.ExerciseID.String(),
			ExerciseName:  name,
			OrderIndex:    slot.OrderIndex,
			SupersetGroup: slot.SupersetGroup,
			TargetSets:    slot.TargetSets,
			TargetRepMin:  slot.TargetRepMin,
			TargetRepMax:  slot.TargetRepMax,
			TargetRIR:     slot.TargetRIR,
			RestSec:       slot.RestSec,
			WorkoutSets:   sets,
		})
	}

	steps := make([]detailStepOutput, 0, len(row.Steps))
	for _, step := range row.Steps {
		steps = append(steps, detailStepOutput{
			ID:           step.ID.String(),
			StepIndex:    step.StepIndex,
			StepType:     step.StepType,
			TargetType:   step.TargetType,
			TargetValue:  step.TargetValue,
			PaceMinSecKm: step.PaceMinSecKm,
			PaceMaxSecKm: step.PaceMaxSecKm,
			HRZone:       step.HRZone,
		})
	}

	legs := make([]detailLegOutput, 0, len(row.BrickLegs))
	for _, leg := range row.BrickLegs {
		legs = append(legs, detailLegOutput{
			ID:                leg.ID.String(),
			LegIndex:          leg.LegIndex,
			Discipline:        leg.Discipline,
			TransitionTimeSec: leg.TransitionTimeSec,
		})
	}

	var telemetry *detailTelemetryOutput
	record := detail.Telemetry
	if record != nil {
		telemetry = &detailTelemetryOutput{
			DistanceM:      record.DistanceM,
			AvgPaceSecKm:   record.AvgPaceSecKm,
			ElevationGainM: record.ElevationGainM,
			AvgHR:          record.AvgHR,
			RoutePolyline:  record.RoutePolyline,
		}
		if record.Splits != nil {
			var splits any
			if err := json.Unmarshal(*record.Splits, &splits); err == nil {
				telemetry.Splits = splits
			} else {
				telemetry.Splits = string(*record.Splits)
			}
		}
	}

	return nil, getWorkoutDetailOutput{
		ID:                   row.ID.String(),
		BlockID:              toolUUIDString(row.BlockID),
		Discipline:           row.Discipline,
		Title:                row.Title,
		ScheduledDate:        toolDateString(row.ScheduledDate),
		Status:               row.Status,
		StartedAt:            row.StartedAt,
		EndedAt:              row.EndedAt,
		DurationSec:          row.DurationSec,
		RPE:                  row.RPE,
		Notes:                row.Notes,
		FuelingNotes:         row.FuelingNotes,
		SwimPoolLengthM:      row.SwimPoolLengthM,
		SwimEnvironment:      row.SwimEnvironment,
		SwimPaceSecPer100m:   row.SwimPaceSecPer100m,
		BikeAvgPowerW:        row.BikeAvgPowerW,
		BikeNormalizedPowerW: row.BikeNormalizedPowerW,
		BikeAvgCadenceRpm:    row.BikeAvgCadenceRpm,
		BikeEnvironment:      row.BikeEnvironment,
		BikeTSS:              row.BikeTSS,
		WorkoutExercises:     exercises,
		EnduranceSteps:       steps,
		BrickLegs:            legs,
		Telemetry:            telemetry,
		Summary:              detailSummaryView(summary),
	}, nil
}

func detailSummaryView(summary workoutsvc.Summary) detailSummaryOutput {
	volumes := make([]muscleGroupVolumeOutput, 0, len(summary.MuscleGroupVolume))
	for _, group := range summary.MuscleGroupVolume {
		volumes = append(volumes, muscleGroupVolumeOutput{
			PrimaryMuscle: group.PrimaryMuscle,
			VolumeKg:      group.VolumeKg,
			Sets:          group.Sets,
		})
	}
	records := make([]personalRecordOutput, 0, len(summary.PRs))
	for _, pr := range summary.PRs {
		records = append(records, personalRecordOutput{
			ExerciseID:   pr.ExerciseID.String(),
			ExerciseName: pr.ExerciseName,
			Metric:       pr.Metric,
			Value:        pr.Value,
			WeightKg:     pr.WeightKg,
		})
	}
	estimates := make([]estimatedOneRMOutput, 0, len(summary.EstimatedOneRM))
	for _, estimate := range summary.EstimatedOneRM {
		estimates = append(estimates, estimatedOneRMOutput{
			ExerciseID:     estimate.ExerciseID.String(),
			ExerciseName:   estimate.ExerciseName,
			Estimated1RMKg: estimate.Estimated1RMKg,
		})
	}
	muscleSets := summary.MuscleSets
	if muscleSets == nil {
		muscleSets = map[string]float64{}
	}
	weekSets := summary.WeekMuscleSets
	if weekSets == nil {
		weekSets = map[string]float64{}
	}

	return detailSummaryOutput{
		TotalVolumeKg:     summary.TotalVolumeKg,
		MuscleGroupVolume: volumes,
		MuscleSets:        muscleSets,
		PersonalRecords:   records,
		EstimatedOneRM:    estimates,
		WeekMuscleSets:    weekSets,
		TotalDistanceM:    summary.TotalDistanceM,
		AvgPaceSecKm:      summary.AvgPaceSecKm,
	}
}

// --- get_exercise_history ---

type getExerciseHistoryInput struct {
	ExerciseID string `json:"exercise_id" jsonschema:"exercise library UUID"`
}

type exerciseViewOutput struct {
	ID               string   `json:"id" jsonschema:"exercise library UUID"`
	Name             string   `json:"name" jsonschema:"exercise name"`
	PrimaryMuscle    string   `json:"primary_muscle" jsonschema:"primary muscle group"`
	SecondaryMuscles []string `json:"secondary_muscles" jsonschema:"secondary muscle groups, empty when none"`
	Equipment        *string  `json:"equipment" jsonschema:"equipment label, null when unset"`
	IsCustom         bool     `json:"is_custom" jsonschema:"true for a user-created exercise, false for a seeded library exercise"`
}

type historySetOutput struct {
	ID                string     `json:"id" jsonschema:"set UUID"`
	WorkoutExerciseID string     `json:"workout_exercise_id" jsonschema:"parent workout-exercise UUID"`
	SetIndex          int64      `json:"set_index" jsonschema:"set order within the exercise slot"`
	SetType           string     `json:"set_type" jsonschema:"warmup, working, drop, or partial"`
	WeightKg          *float64   `json:"weight_kg" jsonschema:"load in kilograms (kg), null for bodyweight sets"`
	Reps              *int64     `json:"reps" jsonschema:"repetitions performed, null when unperformed"`
	RIR               *float64   `json:"rir" jsonschema:"reps in reserve, null when not logged"`
	CompletedAt       *time.Time `json:"completed_at" jsonschema:"when the set was performed, null when planned only"`
}

type historySessionOutput struct {
	WorkoutID          string             `json:"workout_id" jsonschema:"workout UUID"`
	Title              string             `json:"title" jsonschema:"workout title"`
	ScheduledDate      *string            `json:"scheduled_date" jsonschema:"scheduled date, YYYY-MM-DD, null when unscheduled"`
	StartedAt          *time.Time         `json:"started_at" jsonschema:"when the workout started, null when not recorded"`
	EndedAt            *time.Time         `json:"ended_at" jsonschema:"when the workout ended, null when not recorded"`
	PerformedAt        time.Time          `json:"performed_at" jsonschema:"session instant used for ordering (start, else end, else scheduled date, else creation)"`
	Sets               []historySetOutput `json:"sets" jsonschema:"every logged set for this exercise in the session, in set order"`
	VolumeKg           float64            `json:"volume_kg" jsonschema:"performed non-warm-up volume in kilograms (kg): sum of weight_kg x reps over countable sets"`
	BestWeightKg       *float64           `json:"best_weight_kg" jsonschema:"heaviest countable set load in the session in kilograms (kg), null for bodyweight-only sessions"`
	BestEstimated1RMKg *float64           `json:"best_estimated_1rm_kg" jsonschema:"best Epley estimated one-rep maximum in the session in kilograms (kg), null when no loaded set qualifies"`
}

type trendPointOutput struct {
	WorkoutID      string    `json:"workout_id" jsonschema:"workout UUID"`
	PerformedAt    time.Time `json:"performed_at" jsonschema:"session instant, chronological trend order"`
	Estimated1RMKg float64   `json:"estimated_1rm_kg" jsonschema:"best Epley estimated one-rep maximum that session in kilograms (kg)"`
}

type getExerciseHistoryOutput struct {
	Exercise          exerciseViewOutput     `json:"exercise" jsonschema:"the exercise library row"`
	Sessions          []historySessionOutput `json:"sessions" jsonschema:"performed sessions oldest first, each with its logged sets and kg aggregates"`
	PersonalRecords   []personalRecordOutput `json:"personal_records" jsonschema:"all-time records over performed history (weights and volumes in kg)"`
	Estimated1RMTrend []trendPointOutput     `json:"estimated_1rm_trend" jsonschema:"per-session best estimated 1RM in kg, oldest first"`
}

// getExerciseHistory reads one live exercise through the shared
// library service, then its performed history through the
// shared workout service. Unknown or soft-deleted exercises are
// tool errors; an exercise with no performed history returns
// empty sessions, records, and trend.
func getExerciseHistory(ctx context.Context, _ *mcp.CallToolRequest, in getExerciseHistoryInput) (*mcp.CallToolResult, getExerciseHistoryOutput, error) {
	id, err := parseToolUUID("get_exercise_history", "exercise_id", in.ExerciseID)
	if err != nil {
		return nil, getExerciseHistoryOutput{}, err
	}

	svc := services.From(ctx)
	exercise, err := svc.Exercises.Get(ctx, id)
	if err != nil {
		return nil, getExerciseHistoryOutput{}, fmt.Errorf("get_exercise_history: %w", err)
	}
	if exercise.DeletedAt != nil {
		return nil, getExerciseHistoryOutput{}, fmt.Errorf("get_exercise_history: exercise %s not found", id)
	}

	history, err := svc.Workouts.ExerciseHistory(ctx, id)
	if err != nil {
		return nil, getExerciseHistoryOutput{}, fmt.Errorf("get_exercise_history: %w", err)
	}

	secondaries := []string{}
	if exercise.SecondaryMuscles != nil {
		secondaries = exercise.SecondaryMuscles.V
	}

	sessions := make([]historySessionOutput, 0, len(history.Sessions))
	for _, session := range history.Sessions {
		sets := make([]historySetOutput, 0, len(session.Sets))
		for _, set := range session.Sets {
			sets = append(sets, historySetOutput{
				ID:                set.ID.String(),
				WorkoutExerciseID: set.WorkoutExerciseID.String(),
				SetIndex:          set.SetIndex,
				SetType:           set.SetType,
				WeightKg:          set.WeightKg,
				Reps:              set.Reps,
				RIR:               set.RIR,
				CompletedAt:       set.CompletedAt,
			})
		}
		sessions = append(sessions, historySessionOutput{
			WorkoutID:          session.WorkoutID.String(),
			Title:              session.Title,
			ScheduledDate:      toolDateString(session.ScheduledDate),
			StartedAt:          session.StartedAt,
			EndedAt:            session.EndedAt,
			PerformedAt:        session.PerformedAt,
			Sets:               sets,
			VolumeKg:           session.VolumeKg,
			BestWeightKg:       session.BestWeightKg,
			BestEstimated1RMKg: session.BestEstimated1RMKg,
		})
	}

	records := make([]personalRecordOutput, 0, len(history.PersonalRecords))
	for _, pr := range history.PersonalRecords {
		records = append(records, personalRecordOutput{
			ExerciseID:   pr.ExerciseID.String(),
			ExerciseName: pr.ExerciseName,
			Metric:       pr.Metric,
			Value:        pr.Value,
			WeightKg:     pr.WeightKg,
		})
	}

	trend := make([]trendPointOutput, 0, len(history.Trend))
	for _, point := range history.Trend {
		trend = append(trend, trendPointOutput{
			WorkoutID:      point.WorkoutID.String(),
			PerformedAt:    point.PerformedAt,
			Estimated1RMKg: point.Estimated1RMKg,
		})
	}

	return nil, getExerciseHistoryOutput{
		Exercise: exerciseViewOutput{
			ID:               exercise.ID.String(),
			Name:             exercise.Name,
			PrimaryMuscle:    exercise.PrimaryMuscle,
			SecondaryMuscles: secondaries,
			Equipment:        exercise.Equipment,
			IsCustom:         exercise.IsCustom,
		},
		Sessions:          sessions,
		PersonalRecords:   records,
		Estimated1RMTrend: trend,
	}, nil
}

// --- get_readiness_log ---

type getReadinessLogInput struct {
	Days *int64 `json:"days,omitempty" jsonschema:"trailing window in days inclusive of today, between 1 and 365, default 7"`
}

type readinessEntryOutput struct {
	ID           string   `json:"id" jsonschema:"readiness check-in UUID"`
	Date         string   `json:"date" jsonschema:"check-in date, YYYY-MM-DD"`
	BodyweightKg *float64 `json:"bodyweight_kg" jsonschema:"bodyweight in kilograms (kg), null when not logged"`
	SleepHours   *float64 `json:"sleep_hours" jsonschema:"sleep in hours, null when not logged"`
	Soreness15   *int64   `json:"soreness_1_5" jsonschema:"soreness on the 1-5 scale, null when not logged"`
	Energy15     *int64   `json:"energy_1_5" jsonschema:"energy on the 1-5 scale, null when not logged"`
	Notes        *string  `json:"notes" jsonschema:"check-in notes, null when none"`
}

type getReadinessLogOutput struct {
	Days     int64                  `json:"days" jsonschema:"window size in days, inclusive of today"`
	FromDate string                 `json:"from_date" jsonschema:"first day of the window, YYYY-MM-DD"`
	ToDate   string                 `json:"to_date" jsonschema:"last day of the window (today), YYYY-MM-DD"`
	Count    int64                  `json:"count" jsonschema:"live check-ins returned"`
	Checkins []readinessEntryOutput `json:"checkins" jsonschema:"live daily check-ins in the window, oldest date first"`
}

// getReadinessLog reads the trailing window through the shared
// readiness service and presents live check-ins in date order.
// Soft-deleted check-ins are excluded: this is a coaching log,
// not a sync delta pull.
func getReadinessLog(ctx context.Context, _ *mcp.CallToolRequest, in getReadinessLogInput) (*mcp.CallToolResult, getReadinessLogOutput, error) {
	days, err := resolveReadDays("get_readiness_log", in.Days)
	if err != nil {
		return nil, getReadinessLogOutput{}, err
	}

	to := date.Today(ctx)
	from := to
	if days > 1 {
		from = to.AddDays(-int(days - 1))
	}

	rows, err := services.From(ctx).ReadinessCheckins.List(ctx, readinesssvc.ListFilters{From: &from, To: &to})
	if err != nil {
		return nil, getReadinessLogOutput{}, err
	}

	checkins := make([]readinessEntryOutput, 0, len(rows))
	for _, row := range rows {
		if row.DeletedAt != nil {
			continue
		}
		checkins = append(checkins, readinessEntryOutput{
			ID:           row.ID.String(),
			Date:         row.Date.Format("2006-01-02"),
			BodyweightKg: row.BodyweightKg,
			SleepHours:   row.SleepHours,
			Soreness15:   row.Soreness15,
			Energy15:     row.Energy15,
			Notes:        row.Notes,
		})
	}
	slices.SortFunc(checkins, func(a, b readinessEntryOutput) int {
		if c := strings.Compare(a.Date, b.Date); c != 0 {
			return c
		}

		return strings.Compare(a.ID, b.ID)
	})

	return nil, getReadinessLogOutput{
		Days:     days,
		FromDate: from.Format("2006-01-02"),
		ToDate:   to.Format("2006-01-02"),
		Count:    int64(len(checkins)),
		Checkins: checkins,
	}, nil
}
