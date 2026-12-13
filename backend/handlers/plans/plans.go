// Package plans holds the web plan editor: the training-block
// list page (/plans), the week-by-week editor (/plans/new and
// /plans/{id}), and the editor's whole-plan JSON save
// (POST /plans/{id}/save).
//
// Page loads follow the Inertia idiom (props, no client fetching);
// the save is a JSON POST under the session guard because the
// editor edits nested state client-side and needs the guardrail
// verdict (422 with violations) without losing that state to a
// redirect. The save pre-flights the coaching guardrails over the
// whole proposed block before writing anything, so a blocked save
// persists nothing; the per-write service checks then run again
// as the backstop while the block and its workouts persist
// through the same services the REST API and MCP tools use.
package plans

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	exercisesvc "app/services/exercises"
	"app/services/guardrails"
	"app/services/trainingblocks"
	workoutsvc "app/services/workouts"
)

// Index renders the Plans page: every live training block with its
// planned-workout count, ready to open in the editor.
func Index(r *web.Request) *web.Response {
	blocks, err := services.From(r).TrainingBlocks.List(r, nil)
	if err != nil {
		return web.Fail(err)
	}
	workouts, err := services.From(r).Workouts.List(r, workoutsvc.ListFilters{})
	if err != nil {
		return web.Fail(err)
	}

	counts := map[uuid.UUID]int{}
	for _, w := range workouts {
		if w.DeletedAt == nil && w.BlockID != nil {
			counts[*w.BlockID]++
		}
	}

	out := make([]blockListDTO, 0, len(blocks))
	for _, block := range blocks {
		if block.DeletedAt != nil {
			continue
		}
		out = append(out, blockListDTO{blockDTO: blockView(block), WorkoutCount: counts[block.ID]})
	}
	slices.SortFunc(out, func(a, b blockListDTO) int {
		switch {
		case a.StartDate != nil && b.StartDate != nil && a.StartDate.DaysUntil(*b.StartDate) != 0:
			if a.StartDate.Before(*b.StartDate) {
				return -1
			}

			return 1
		case a.StartDate != nil && b.StartDate == nil:
			return -1
		case a.StartDate == nil && b.StartDate != nil:
			return 1
		}

		return strings.Compare(a.Name, b.Name)
	})

	return inertia.Render("Plans", inertia.Props{"blocks": out})
}

// New renders the editor for a blank block. The client generates
// the block UUID and defaults (next Monday, six weeks) so the
// first save creates the row.
func New(r *web.Request) *web.Response {
	exercises, resp := exerciseOptions(r)
	if resp != nil {
		return resp
	}

	return inertia.Render("PlanEditor", inertia.Props{
		"block":     nil,
		"workouts":  []workoutDTO{},
		"exercises": exercises,
	})
}

// Edit renders the editor for one block with its planned
// workouts and the exercise library.
func Edit(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return web.Abort(http.StatusNotFound)
	}

	block, err := services.From(r).TrainingBlocks.Get(r, id)
	if err != nil {
		if errors.Is(err, trainingblocks.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}

		return web.Fail(err)
	}
	if block.DeletedAt != nil {
		return web.Abort(http.StatusNotFound)
	}

	rows, err := services.From(r).Workouts.List(r, workoutsvc.ListFilters{})
	if err != nil {
		return web.Fail(err)
	}

	owned := make([]models.Workout, 0)
	for _, row := range rows {
		if row.DeletedAt == nil && row.BlockID != nil && *row.BlockID == id {
			owned = append(owned, row)
		}
	}
	sortWorkouts(owned)

	exercises, resp := exerciseOptions(r)
	if resp != nil {
		return resp
	}

	return inertia.Render("PlanEditor", inertia.Props{
		"block":     blockView(block),
		"workouts":  workoutViews(owned),
		"exercises": exercises,
	})
}

// Save persists the editor's whole-plan payload: the block, every
// planned workout in it, and the workouts the editor deleted.
// Guardrail errors block the save before anything is written
// (422 guardrail_violation with human-readable messages); with an
// override_reason the same payload saves and the reason rides
// along to each service write, suppressing its backstop check the
// same way it suppressed the pre-flight.
func Save(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[saveForm]()
	if err != nil {
		return fail(err)
	}

	bodyID, parseErr := uuid.Parse(form.Block.ID)
	if parseErr != nil {
		return validationFailed(map[string][]string{
			"block.id": {"The id field must be a valid UUID."},
		})
	}
	if bodyID != id {
		return validationFailed(map[string][]string{
			"block.id": {"The id field must match the id in the path."},
		})
	}

	fields := crossCheckPayload(form, id)

	focus := optionalString(form.Block.DisciplineFocus)
	if focus != nil && !slices.Contains(disciplines, *focus) {
		fields["block.discipline_focus"] = []string{"The selected discipline focus is invalid."}
	}
	startDate := parseOptionalDate(form.Block.StartDate, "block.start_date", fields)
	endDate := parseOptionalDate(form.Block.EndDate, "block.end_date", fields)
	if startDate != nil && endDate != nil && endDate.Before(*startDate) {
		fields["block.end_date"] = []string{"The end date field must be after or on the start date field."}
	}

	overrideReason := ""
	if form.OverrideReason != nil {
		overrideReason = strings.TrimSpace(*form.OverrideReason)
	}

	inputs := make([]workoutsvc.WorkoutInput, 0, len(form.Workouts))
	for i, w := range form.Workouts {
		inputs = append(inputs, workoutServiceInput(w, workoutsPrefix(i), id, overrideReason, fields))
	}
	if len(fields) > 0 {
		return validationFailed(fields)
	}

	// Reference checks run before any write so a bad library or
	// shoe id fails the whole save, not half of it.
	if resp := checkSavedRefs(r, inputs, form.DeletedWorkoutIDs, id); resp != nil {
		return resp
	}

	deletedIDs := make([]uuid.UUID, 0, len(form.DeletedWorkoutIDs))
	for _, raw := range form.DeletedWorkoutIDs {
		deletedID, _ := uuid.Parse(raw)
		deletedIDs = append(deletedIDs, deletedID)
	}

	violations, err := checkProposed(r, inputs, deletedIDs, id, startDate, endDate)
	if err != nil {
		return fail(err)
	}
	if errs := guardrails.Errors(violations); len(errs) > 0 && overrideReason == "" {
		return guardrailViolation(errs)
	}

	blockRow, created, warnings, err := services.From(r).TrainingBlocks.Upsert(r, trainingblocks.Input{
		ID:              id,
		Name:            form.Block.Name,
		Goal:            optionalString(form.Block.Goal),
		DisciplineFocus: focus,
		StartDate:       startDate,
		EndDate:         endDate,
		Status:          form.Block.Status,
		ClientUpdatedAt: form.Block.ClientUpdatedAt,
		OverrideReason:  overrideReason,
	})
	if err != nil {
		return fail(err)
	}

	sorted := slices.Clone(inputs)
	slices.SortFunc(sorted, func(a, b workoutsvc.WorkoutInput) int {
		switch {
		case a.ScheduledDate != nil && b.ScheduledDate != nil && a.ScheduledDate.DaysUntil(*b.ScheduledDate) != 0:
			if a.ScheduledDate.Before(*b.ScheduledDate) {
				return -1
			}

			return 1
		case a.ScheduledDate != nil && b.ScheduledDate == nil:
			return -1
		case a.ScheduledDate == nil && b.ScheduledDate != nil:
			return 1
		}

		return strings.Compare(a.ID.String(), b.ID.String())
	})

	savedIDs := make([]uuid.UUID, 0, len(sorted))
	for _, in := range sorted {
		if _, _, writeWarnings, err := services.From(r).Workouts.UpsertWorkout(r, in); err != nil {
			return fail(err)
		} else {
			warnings = mergeWarnings(warnings, writeWarnings)
		}
		savedIDs = append(savedIDs, in.ID)
	}

	if len(deletedIDs) > 0 {
		at := form.Block.ClientUpdatedAt

		for _, deletedID := range deletedIDs {
			if _, err := services.From(r).Workouts.DeleteWorkout(r, deletedID, &at); err != nil {
				return fail(err)
			}
		}
	}

	if warnings == nil {
		warnings = []guardrails.Violation{}
	}

	return web.JSON(saveResponse{
		Block:             blockView(blockRow),
		Created:           created,
		SavedWorkoutIDs:   savedIDs,
		GuardrailWarnings: warnings,
	})
}

func pathID(r *web.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))

	return id, err == nil
}

// optionalString normalizes an absent or empty editor field to
// nil, so the editor can send "" for "no discipline focus".
func optionalString(raw *string) *string {
	if raw == nil || *raw == "" {
		return nil
	}

	return raw
}

func workoutsPrefix(i int) string {
	return "workouts." + strconv.Itoa(i) + "."
}

// exerciseOptions loads the live exercise library for the slot
// picker, ordered by name.
func exerciseOptions(r *web.Request) ([]exerciseOptionDTO, *web.Response) {
	rows, err := services.From(r).Exercises.List(r, exercisesvc.Filter{})
	if err != nil {
		return nil, web.Fail(err)
	}

	out := make([]exerciseOptionDTO, 0, len(rows))
	for _, row := range rows {
		if row.DeletedAt != nil {
			continue
		}
		out = append(out, exerciseOptionDTO{ID: row.ID, Name: row.Name, PrimaryMuscle: row.PrimaryMuscle})
	}
	slices.SortFunc(out, func(a, b exerciseOptionDTO) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	return out, nil
}

func sortWorkouts(rows []models.Workout) {
	slices.SortFunc(rows, func(a, b models.Workout) int {
		switch {
		case a.ScheduledDate != nil && b.ScheduledDate != nil && a.ScheduledDate.DaysUntil(*b.ScheduledDate) != 0:
			if a.ScheduledDate.Before(*b.ScheduledDate) {
				return -1
			}

			return 1
		case a.ScheduledDate != nil && b.ScheduledDate == nil:
			return -1
		case a.ScheduledDate == nil && b.ScheduledDate != nil:
			return 1
		}

		return strings.Compare(a.Title, b.Title)
	})
}

// checkSavedRefs verifies every foreign reference in the payload
// names a real row (and deletions belong to this block) before
// the save writes anything. It returns a 400 response on failure.
func checkSavedRefs(r *web.Request, inputs []workoutsvc.WorkoutInput, deletedRaw []string, blockID uuid.UUID) *web.Response {
	fields := map[string][]string{}

	for i, in := range inputs {
		for j, ex := range in.Exercises {
			if _, err := services.From(r).Exercises.Get(r, ex.ExerciseID); err != nil {
				fields[workoutsPrefix(i)+"workout_exercises."+strconv.Itoa(j)+".exercise_id"] =
					[]string{"The selected exercise id is invalid."}
			}
		}
		if in.ShoeID != nil {
			if _, err := services.From(r).Shoes.Get(r, *in.ShoeID); err != nil {
				fields[workoutsPrefix(i)+"shoe_id"] = []string{"The selected shoe id is invalid."}
			}
		}
	}

	for _, raw := range deletedRaw {
		deletedID, err := uuid.Parse(raw)
		if err != nil {
			continue // crossCheckPayload already reported it.
		}
		row, err := services.From(r).Workouts.Get(r, deletedID)
		if err != nil {
			fields["deleted_workout_ids"] = []string{"The selected deleted workout id is invalid."}

			continue
		}
		if row.BlockID == nil || *row.BlockID != blockID {
			fields["deleted_workout_ids"] = []string{"The selected deleted workout id does not belong to this block."}
		}
	}

	if len(fields) > 0 {
		return validationFailed(fields)
	}

	return nil
}

// checkProposed runs the guardrails pre-flight over the proposed
// block plan converted from the save inputs.
func checkProposed(r *web.Request, inputs []workoutsvc.WorkoutInput, deletedIDs []uuid.UUID, blockID uuid.UUID, startDate, endDate *date.Date) ([]guardrails.Violation, error) {
	ids := make([]uuid.UUID, 0)
	for _, in := range inputs {
		for _, ex := range in.Exercises {
			ids = append(ids, ex.ExerciseID)
		}
	}
	muscles, err := guardrails.ExerciseMuscles(r, ids)
	if err != nil {
		return nil, err
	}

	plan := make([]guardrails.Workout, 0, len(inputs))
	for _, in := range inputs {
		steps := make([]guardrails.Step, 0, len(in.Steps))
		for _, step := range in.Steps {
			steps = append(steps, guardrails.Step{
				ID:           step.ID,
				StepType:     step.StepType,
				TargetType:   step.TargetType,
				TargetValue:  step.TargetValue,
				PaceMinSecKm: step.PaceMinSecKm,
				PaceMaxSecKm: step.PaceMaxSecKm,
			})
		}
		exercises := make([]guardrails.Exercise, 0, len(in.Exercises))
		for _, ex := range in.Exercises {
			dto := guardrails.Exercise{SlotID: ex.ID, TargetSets: ex.TargetSets, SetCount: len(ex.Sets)}
			if library, ok := muscles[ex.ExerciseID]; ok {
				dto.PrimaryMuscle = library.PrimaryMuscle
				if library.SecondaryMuscles != nil {
					dto.SecondaryMuscles = library.SecondaryMuscles.V
				}
			}
			exercises = append(exercises, dto)
		}
		plan = append(plan, guardrails.Workout{
			ID:            in.ID,
			BlockID:       &blockID,
			Discipline:    in.Discipline,
			ScheduledDate: in.ScheduledDate,
			Steps:         steps,
			Exercises:     exercises,
		})
	}

	return services.From(r).TrainingBlocks.CheckProposedBlock(r, blockID, startDate, endDate, plan, deletedIDs)
}

func mergeWarnings(dst, src []guardrails.Violation) []guardrails.Violation {
	seen := map[string]bool{}
	for _, v := range dst {
		seen[warningKey(v)] = true
	}
	for _, v := range src {
		if !seen[warningKey(v)] {
			seen[warningKey(v)] = true
			dst = append(dst, v)
		}
	}

	return dst
}

func warningKey(v guardrails.Violation) string {
	ids := make([]string, 0, len(v.WorkoutIDs))
	for _, id := range v.WorkoutIDs {
		ids = append(ids, id.String())
	}

	return v.Rule + "|" + v.Severity + "|" + v.Message + "|" + strings.Join(ids, ",")
}
