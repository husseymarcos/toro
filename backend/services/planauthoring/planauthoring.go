// Package planauthoring is the deep backend module behind
// whole-block plan authoring and single-workout writes. It owns
// the semantics every transport adapter (the web plan editor, the
// REST workout endpoints, and the MCP coach write tools) used to
// reimplement:
//
//   - the atomic whole-block save: block upsert, workout upserts,
//     and workout soft-deletes in one db.Transaction, with
//     reference checks and a single guardrail pass over the
//     reconciled block before commit;
//   - the partial-workout patch/merge used to reschedule or edit
//     one workout by sending only the fields that change;
//   - canonical structural validation of a workout aggregate
//     (duplicate ids, parent-child id agreement, rep and pace
//     ranges, brick leg ordering, enum membership, numeric
//     ranges), returned as typed per-field errors; and
//   - the guardrail override audit note recorded in each written
//     workout's notes, plus warning deduplication.
//
// Adapters only decode their wire payloads into the typed inputs
// here (string parsing, presence-of-key wire rules), call the
// service, and render responses. Last-write-wins reconciliation
// itself stays in the trainingblocks and workouts services; this
// module composes them inside one transaction and is the only
// place that knows how a whole authoring operation fits together.
package planauthoring

import (
	"context"
	"strings"

	"app/models"
	"app/services/guardrails"
	"app/services/trainingblocks"
	workoutsvc "app/services/workouts"
)

// Canonical enum membership for structural validation. The
// transport form rules repeat these lists from the model constants;
// this copy is the authority for every service-level caller (MCP
// patches, whole-block saves) that has no form layer.
var (
	disciplines      = []string{models.DisciplineLift, models.DisciplineRun, models.DisciplineBike, models.DisciplineSwim, models.DisciplineBrick}
	blockStatuses    = []string{models.TrainingBlockStatusPlanned, models.TrainingBlockStatusActive, models.TrainingBlockStatusCompleted, models.TrainingBlockStatusArchived}
	workoutStatuses  = []string{models.WorkoutStatusPlanned, models.WorkoutStatusCompleted, models.WorkoutStatusSkipped}
	setTypes         = []string{models.SetTypeWarmup, models.SetTypeWorking, models.SetTypeDrop, models.SetTypePartial}
	stepTypes        = []string{models.StepTypeWarmup, models.StepTypeInterval, models.StepTypeRecovery, models.StepTypeSteady, models.StepTypeCooldown}
	targetTypes      = []string{models.TargetTypeTime, models.TargetTypeDistance}
	swimEnvironments = []string{models.SwimEnvironmentPool, models.SwimEnvironmentOpenWater}
	bikeEnvironments = []string{models.BikeEnvironmentIndoor, models.BikeEnvironmentOutdoor}
	legDisciplines   = []string{models.DisciplineBike, models.DisciplineRun}
)

// ValidationError carries per-field structural or reference
// failures. Field paths are rooted at the caller's payload (the
// empty prefix for a single workout, "workouts.{i}." inside a
// block save, "workout." inside an MCP patch). Handlers render it
// as the contract's 400 validation_failed body; the MCP adapter
// renders it as a tool error naming the fields.
type ValidationError struct {
	Fields map[string][]string
}

func (e *ValidationError) Error() string {
	return "planauthoring: validation failed"
}

// Service composes the training-block and workout services. It
// carries the same guardrails options those services were built
// with, for the single whole-block check.
type Service struct {
	blocks     *trainingblocks.Service
	workouts   *workoutsvc.Service
	guardrails guardrails.Options
}

// New builds the plan-authoring service over the block and workout
// services, mirroring their guardrails configuration.
func New(blocks *trainingblocks.Service, workouts *workoutsvc.Service, opts guardrails.Options) *Service {
	return &Service{blocks: blocks, workouts: workouts, guardrails: opts}
}

// WithOverrideNote appends the guardrail-override audit line to a
// workout's notes, returning the notes unchanged when the exact
// line is already present (a replayed write must not duplicate
// it). The reason is trimmed first; a whitespace-only reason
// records nothing.
func WithOverrideNote(notes *string, reason string) *string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return notes
	}
	line := "Guardrail override: " + reason
	if notes == nil || strings.TrimSpace(*notes) == "" {
		return &line
	}
	if strings.Contains(*notes, line) {
		return notes
	}
	combined := *notes + "\n\n" + line

	return &combined
}

// DedupeViolations removes duplicate guardrail findings (same
// rule, severity, message, and workout ids), keeping first-seen
// order. A whole-block save collects warnings from several
// sources; the caller should surface each finding once.
func DedupeViolations(violations []guardrails.Violation) []guardrails.Violation {
	seen := map[string]bool{}
	out := make([]guardrails.Violation, 0, len(violations))
	for _, v := range violations {
		ids := make([]string, 0, len(v.WorkoutIDs))
		for _, id := range v.WorkoutIDs {
			ids = append(ids, id.String())
		}
		key := v.Rule + "|" + v.Severity + "|" + v.Message + "|" + strings.Join(ids, ",")
		if !seen[key] {
			seen[key] = true
			out = append(out, v)
		}
	}

	return out
}

// UpsertWorkout validates one full workout aggregate, records any
// guardrail override reason in its notes, and delegates to the
// workout service (which reconciles last-write-wins and runs its
// own guardrail check inside its transaction). Field paths are
// rooted at the workout itself. The boolean and warnings mirror
// the workout service's.
func (s *Service) UpsertWorkout(ctx context.Context, in workoutsvc.WorkoutInput) (models.Workout, bool, []guardrails.Violation, error) {
	return s.upsertWorkout(ctx, in, "")
}

func (s *Service) upsertWorkout(ctx context.Context, in workoutsvc.WorkoutInput, prefix string) (models.Workout, bool, []guardrails.Violation, error) {
	if fields := ValidateWorkoutAggregate(in, prefix); len(fields) > 0 {
		return models.Workout{}, false, nil, &ValidationError{Fields: fields}
	}

	if reason := strings.TrimSpace(in.OverrideReason); reason != "" {
		in.OverrideReason = reason
		in.Notes = WithOverrideNote(in.Notes, reason)
	}

	return s.workouts.UpsertWorkout(ctx, in)
}
