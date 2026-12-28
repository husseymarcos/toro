// Package plans holds the web plan editor: the training-block
// list page (/plans), the week-by-week editor (/plans/new and
// /plans/{id}), and the editor's whole-plan JSON save
// (POST /plans/{id}/save).
//
// Page loads follow the Inertia idiom (props, no client fetching);
// the save is a JSON POST under the session guard because the
// editor edits nested state client-side and needs the guardrail
// verdict (422 with violations) without losing that state to a
// redirect. The save itself is one call into the planauthoring
// service, which persists the block, its workouts, and its
// deletions atomically with a single guardrail pass over the
// reconciled block — the same module the REST workout endpoints
// and the MCP write tools use.
package plans

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	exercisesvc "app/services/exercises"
	"app/services/planauthoring"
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

// Save persists the editor's whole-plan payload through the
// planauthoring service: the block, every planned workout in it,
// and the workouts the editor deleted, atomically in one
// transaction. Guardrail errors block the save (422
// guardrail_violation with human-readable messages) and persist
// nothing; with an override_reason the same payload saves and
// the reason is recorded in each written workout's notes.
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

	// Decode errors (dates, UUIDs) accumulate into one
	// validation response, as the cross-checks used to; the
	// module's structural/reference checks run after, in
	// SaveBlock.
	fields := map[string][]string{}
	startDate := parseOptionalDate(form.Block.StartDate, "block.start_date", fields)
	endDate := parseOptionalDate(form.Block.EndDate, "block.end_date", fields)

	overrideReason := ""
	if form.OverrideReason != nil {
		overrideReason = strings.TrimSpace(*form.OverrideReason)
	}

	inputs := make([]workoutsvc.WorkoutInput, 0, len(form.Workouts))
	for i, w := range form.Workouts {
		inputs = append(inputs, workoutServiceInput(w, workoutsPrefix(i), fields))
	}

	deletedIDs := make([]uuid.UUID, 0, len(form.DeletedWorkoutIDs))
	for _, raw := range form.DeletedWorkoutIDs {
		deletedID, err := uuid.Parse(raw)
		if err != nil {
			fields["deleted_workout_ids"] = []string{"The deleted workout ids field must contain valid UUIDs."}

			continue
		}
		deletedIDs = append(deletedIDs, deletedID)
	}
	if len(fields) > 0 {
		return validationFailed(fields)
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

	result, err := services.From(r).PlanAuthoring.SaveBlock(r, planauthoring.BlockSave{
		Block: trainingblocks.Input{
			ID:              id,
			Name:            form.Block.Name,
			Goal:            optionalString(form.Block.Goal),
			DisciplineFocus: optionalString(form.Block.DisciplineFocus),
			StartDate:       startDate,
			EndDate:         endDate,
			Status:          form.Block.Status,
			ClientUpdatedAt: form.Block.ClientUpdatedAt,
		},
		Workouts:       sorted,
		DeletedIDs:     deletedIDs,
		DeleteAt:       &form.Block.ClientUpdatedAt,
		OverrideReason: overrideReason,
	})
	if err != nil {
		return fail(err)
	}

	return web.JSON(saveResponse{
		Block:             blockView(result.Block),
		Created:           result.Created,
		SavedWorkoutIDs:   result.SavedIDs,
		GuardrailWarnings: result.Warnings,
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
