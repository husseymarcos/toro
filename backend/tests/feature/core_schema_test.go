package feature_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"uuid"

	"app/database/factories"
	"app/models"
	"app/tests"
)

// trash soft-deletes m by stamping deleted_at, the way the sync
// endpoints will (model.Delete is a hard delete in Laravel Go).
func trash[T any](t *testing.T, ctx context.Context, m *T) {
	t.Helper()

	now := time.Now().UTC()
	if err := model.Update(ctx, m, db.Values{"deleted_at": &now}); err != nil {
		t.Fatalf("soft-deleting %T: %v", m, err)
	}
}

func TestCoreTablesExistAfterMigrate(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	for _, table := range []string{"training_blocks", "shoes", "workouts", "readiness_checkins", "feedback_items"} {
		exists, err := schema.HasTable(ctx, table)
		if err != nil {
			t.Fatalf("HasTable(%s): %v", table, err)
		}
		if !exists {
			t.Errorf("table %s missing after migrate", table)
		}
		for _, column := range []string{"id", "created_at", "updated_at", "deleted_at", "client_updated_at"} {
			has, err := schema.HasColumn(ctx, table, column)
			if err != nil {
				t.Fatalf("HasColumn(%s.%s): %v", table, column, err)
			}
			if !has {
				t.Errorf("table %s missing sync column %s", table, column)
			}
		}
	}
}

func TestFactoriesCreateEveryCoreModel(t *testing.T) {
	client := tests.New(t)

	block := client.Create(factories.TrainingBlock)
	client.AssertModelExists(&block).AssertDatabaseCount("training_blocks", 1)

	shoe := client.Create(factories.Shoe)
	client.AssertModelExists(&shoe).AssertDatabaseCount("shoes", 1)

	workout := client.Create(factories.Workout)
	client.AssertModelExists(&workout).AssertDatabaseCount("workouts", 1)

	checkin := client.Create(factories.ReadinessCheckin)
	client.AssertModelExists(&checkin).AssertDatabaseCount("readiness_checkins", 1)

	feedback := client.Create(factories.FeedbackItem)
	client.AssertModelExists(&feedback).AssertDatabaseCount("feedback_items", 1)
}

func TestCallerSuppliedUUIDPrimaryKeysAreKept(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	blockID := uuid.New()
	block := client.Make(factories.TrainingBlock, func(b *models.TrainingBlock) { b.ID = blockID })
	if err := model.Create(ctx, &block); err != nil {
		t.Fatalf("Create(TrainingBlock): %v", err)
	}
	if block.ID != blockID {
		t.Errorf("caller UUID overwritten: got %v, want %v", block.ID, blockID)
	}
	foundBlock, err := model.Find[models.TrainingBlock](ctx, blockID)
	if err != nil {
		t.Fatalf("Find(TrainingBlock): %v", err)
	}
	if foundBlock.ID != blockID {
		t.Errorf("Find(TrainingBlock) = %v, want %v", foundBlock.ID, blockID)
	}

	shoeID := uuid.New()
	shoe := client.Make(factories.Shoe, func(s *models.Shoe) { s.ID = shoeID })
	if err := model.Create(ctx, &shoe); err != nil {
		t.Fatalf("Create(Shoe): %v", err)
	}
	if shoe.ID != shoeID {
		t.Errorf("caller UUID overwritten: got %v, want %v", shoe.ID, shoeID)
	}

	workoutID := uuid.New()
	workout := client.Make(factories.Workout, func(w *models.Workout) { w.ID = workoutID })
	if err := model.Create(ctx, &workout); err != nil {
		t.Fatalf("Create(Workout): %v", err)
	}
	if workout.ID != workoutID {
		t.Errorf("caller UUID overwritten: got %v, want %v", workout.ID, workoutID)
	}
	if _, err := model.Find[models.Workout](ctx, workoutID); err != nil {
		t.Fatalf("Find(Workout): %v", err)
	}

	checkinID := uuid.New()
	checkin := client.Make(factories.ReadinessCheckin, func(c *models.ReadinessCheckin) { c.ID = checkinID })
	if err := model.Create(ctx, &checkin); err != nil {
		t.Fatalf("Create(ReadinessCheckin): %v", err)
	}
	if checkin.ID != checkinID {
		t.Errorf("caller UUID overwritten: got %v, want %v", checkin.ID, checkinID)
	}

	feedbackID := uuid.New()
	feedback := client.Make(factories.FeedbackItem, func(f *models.FeedbackItem) { f.ID = feedbackID })
	if err := model.Create(ctx, &feedback); err != nil {
		t.Fatalf("Create(FeedbackItem): %v", err)
	}
	if feedback.ID != feedbackID {
		t.Errorf("caller UUID overwritten: got %v, want %v", feedback.ID, feedbackID)
	}
}

func TestGeneratedUUIDPrimaryKeysWhenCallerOmitsID(t *testing.T) {
	client := tests.New(t)

	workout := client.Create(factories.Workout)
	if workout.ID == uuid.Nil() {
		t.Error("factory-created workout has nil UUID, want a generated key")
	}
}

func TestEnumColumnsRejectInvalidValues(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	t.Run("training_blocks.status", func(t *testing.T) {
		block := client.Make(factories.TrainingBlock, func(b *models.TrainingBlock) { b.Status = "paused" })
		if err := model.Create(ctx, &block); err == nil {
			t.Error("training_blocks accepted status=paused")
		}
	})
	t.Run("training_blocks.discipline_focus", func(t *testing.T) {
		focus := "rowing"
		block := client.Make(factories.TrainingBlock, func(b *models.TrainingBlock) { b.DisciplineFocus = &focus })
		if err := model.Create(ctx, &block); err == nil {
			t.Error("training_blocks accepted discipline_focus=rowing")
		}
	})
	t.Run("workouts.discipline", func(t *testing.T) {
		workout := client.Make(factories.Workout, func(w *models.Workout) { w.Discipline = "rowing" })
		if err := model.Create(ctx, &workout); err == nil {
			t.Error("workouts accepted discipline=rowing")
		}
	})
	t.Run("workouts.status", func(t *testing.T) {
		workout := client.Make(factories.Workout, func(w *models.Workout) { w.Status = "cancelled" })
		if err := model.Create(ctx, &workout); err == nil {
			t.Error("workouts accepted status=cancelled")
		}
	})
	t.Run("feedback_items.category", func(t *testing.T) {
		item := client.Make(factories.FeedbackItem, func(f *models.FeedbackItem) { f.Category = "praise" })
		if err := model.Create(ctx, &item); err == nil {
			t.Error("feedback_items accepted category=praise")
		}
	})
	t.Run("feedback_items.status", func(t *testing.T) {
		item := client.Make(factories.FeedbackItem, func(f *models.FeedbackItem) { f.Status = "closed" })
		if err := model.Create(ctx, &item); err == nil {
			t.Error("feedback_items accepted status=closed")
		}
	})
}

func TestSoftDeletedRowsExcludedByDefaultAndIncludableOnDemand(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	since := time.Now().Add(-time.Hour).UTC()

	alive := client.Create(factories.Workout)
	trashed := client.Create(factories.Workout)
	trash(t, ctx, &trashed)

	rows, err := models.QueryAlive[models.Workout]().Get(ctx)
	if err != nil {
		t.Fatalf("QueryAlive(Workout): %v", err)
	}
	if len(rows) != 1 || rows[0].ID != alive.ID {
		t.Errorf("QueryAlive = %d rows, want only the live workout %v", len(rows), alive.ID)
	}

	rows, err = models.Query[models.Workout]().Get(ctx)
	if err != nil {
		t.Fatalf("Query(Workout): %v", err)
	}
	if len(rows) != 1 || rows[0].ID != alive.ID {
		t.Errorf("Query (default read path) = %d rows, want only the live workout %v", len(rows), alive.ID)
	}

	rows, err = model.Query[models.Workout]().Get(ctx)
	if err != nil {
		t.Fatalf("Query(Workout): %v", err)
	}
	if len(rows) != 2 {
		t.Errorf("plain Query = %d rows, want 2 (trashed included on demand)", len(rows))
	}

	rows, err = model.Query[models.Workout]().Scope(models.OnlyTrashed[models.Workout]).Get(ctx)
	if err != nil {
		t.Fatalf("OnlyTrashed(Workout): %v", err)
	}
	if len(rows) != 1 || rows[0].ID != trashed.ID {
		t.Errorf("OnlyTrashed = %d rows, want only the trashed workout %v", len(rows), trashed.ID)
	}

	// Delta pulls (updated_since) run on the plain query so tombstones
	// reach clients that must learn about the deletion.
	rows, err = model.Query[models.Workout]().WhereGe("updated_at", since).Get(ctx)
	if err != nil {
		t.Fatalf("delta pull (Workout): %v", err)
	}
	if len(rows) != 2 {
		t.Errorf("delta pull = %d rows, want 2 including the tombstone", len(rows))
	}
}

func TestWorkoutBelongsToOptionalBlockAndShoe(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	block := client.Create(factories.TrainingBlock)
	shoe := client.Create(factories.Shoe)
	workout := client.Create(factories.Workout, func(w *models.Workout) {
		w.BlockID = &block.ID
		w.ShoeID = &shoe.ID
	})

	found, err := model.Query[models.Workout]().With("block", "shoe").WhereEq("id", workout.ID).First(ctx)
	if err != nil {
		t.Fatalf("query workout with relations: %v", err)
	}
	if found.Block == nil || found.Block.ID != block.ID {
		t.Errorf("workout.Block = %+v, want block %v", found.Block, block.ID)
	}
	if found.Shoe == nil || found.Shoe.ID != shoe.ID {
		t.Errorf("workout.Shoe = %+v, want shoe %v", found.Shoe, shoe.ID)
	}

	orphan := client.Create(factories.Workout)
	found, err = model.Query[models.Workout]().With("block", "shoe").WhereEq("id", orphan.ID).First(ctx)
	if err != nil {
		t.Fatalf("query workout without relations: %v", err)
	}
	if found.Block != nil || found.Shoe != nil {
		t.Errorf("workout without parents loaded Block=%+v Shoe=%+v, want both nil", found.Block, found.Shoe)
	}
}

func TestWorkoutForeignKeysRejectUnknownParents(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	missing := uuid.New()

	workout := client.Make(factories.Workout, func(w *models.Workout) { w.BlockID = &missing })
	if err := model.Create(ctx, &workout); err == nil {
		t.Error("workouts accepted an unknown block_id")
	}

	workout = client.Make(factories.Workout, func(w *models.Workout) { w.ShoeID = &missing })
	if err := model.Create(ctx, &workout); err == nil {
		t.Error("workouts accepted an unknown shoe_id")
	}
}

func TestTrainingBlockWorkoutsExcludeSoftDeleted(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	block := client.Create(factories.TrainingBlock)
	alive := client.Create(factories.Workout, func(w *models.Workout) { w.BlockID = &block.ID })
	trashed := client.Create(factories.Workout, func(w *models.Workout) { w.BlockID = &block.ID })
	trash(t, ctx, &trashed)

	found, err := model.Query[models.TrainingBlock]().With("workouts").WhereEq("id", block.ID).First(ctx)
	if err != nil {
		t.Fatalf("query block with workouts: %v", err)
	}
	if len(found.Workouts) != 1 || found.Workouts[0].ID != alive.ID {
		t.Errorf("block.Workouts = %d rows, want only the live workout %v", len(found.Workouts), alive.ID)
	}
}

func TestStatusColumnDefaultsApply(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	block := client.Make(factories.TrainingBlock, func(b *models.TrainingBlock) { b.Status = "" })
	if err := model.Create(ctx, &block); err != nil {
		t.Fatalf("Create(TrainingBlock): %v", err)
	}
	found, err := model.Find[models.TrainingBlock](ctx, block.ID)
	if err != nil {
		t.Fatalf("Find(TrainingBlock): %v", err)
	}
	if found.Status != models.TrainingBlockStatusPlanned {
		t.Errorf("status = %q, want database default %q", found.Status, models.TrainingBlockStatusPlanned)
	}
}

func TestFeedbackContextJSONRoundTrips(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	item := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.Context = &db.JSON[map[string]any]{V: map[string]any{
			"app_version":       "0.1.0",
			"device":            "iPhone 17 Pro",
			"active_workout_id": "33333333-3333-4333-8333-333333333333",
		}}
	})

	found, err := model.Find[models.FeedbackItem](ctx, item.ID)
	if err != nil {
		t.Fatalf("Find(FeedbackItem): %v", err)
	}
	if found.Context == nil {
		t.Fatal("feedback context read back nil, want the stored JSON object")
	}
	if got := (*found.Context).V["device"]; got != "iPhone 17 Pro" {
		t.Errorf("context.device = %v, want iPhone 17 Pro", got)
	}

	withoutContext := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) { f.Context = nil })
	found, err = model.Find[models.FeedbackItem](ctx, withoutContext.ID)
	if err != nil {
		t.Fatalf("Find(FeedbackItem): %v", err)
	}
	if found.Context != nil {
		t.Errorf("feedback context = %+v, want nil for a null context_json", found.Context)
	}
}

func TestFindAliveExcludesSoftDeletedRows(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	workout := client.Create(factories.Workout)
	if _, err := models.FindAlive[models.Workout](ctx, workout.ID); err != nil {
		t.Fatalf("FindAlive(live workout): %v", err)
	}

	trash(t, ctx, &workout)

	if _, err := models.FindAlive[models.Workout](ctx, workout.ID); err == nil {
		t.Error("FindAlive returned a soft-deleted workout")
	} else if !db.IsNotFound(err) {
		t.Errorf("FindAlive(trashed workout) error = %v, want not-found", err)
	}

	// The default lookup excludes the tombstone the same way.
	if _, err := models.Find[models.Workout](ctx, workout.ID); err == nil {
		t.Error("models.Find returned a soft-deleted workout")
	} else if !db.IsNotFound(err) {
		t.Errorf("models.Find(trashed workout) error = %v, want not-found", err)
	}

	// The tombstone-inclusive lookup still resolves the row on demand.
	if _, err := models.FindWithTrashed[models.Workout](ctx, workout.ID); err != nil {
		t.Errorf("FindWithTrashed(trashed workout): %v", err)
	}
	if _, err := model.Find[models.Workout](ctx, workout.ID); err != nil {
		t.Errorf("Find(trashed workout): %v", err)
	}
	rows, err := models.QueryWithTrashed[models.Workout]().Get(ctx)
	if err != nil {
		t.Fatalf("QueryWithTrashed(Workout): %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("QueryWithTrashed = %d rows, want the 1 trashed workout", len(rows))
	}
}

func TestWorkoutEagerLoadExcludesSoftDeletedParents(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	block := client.Create(factories.TrainingBlock)
	shoe := client.Create(factories.Shoe)
	workout := client.Create(factories.Workout, func(w *models.Workout) {
		w.BlockID = &block.ID
		w.ShoeID = &shoe.ID
	})
	trash(t, ctx, &block)
	trash(t, ctx, &shoe)

	found, err := models.QueryAlive[models.Workout]().With("block", "shoe").WhereEq("id", workout.ID).First(ctx)
	if err != nil {
		t.Fatalf("query live workout with trashed parents: %v", err)
	}
	if found.Block != nil {
		t.Errorf("workout.Block = %+v, want nil for a soft-deleted block", found.Block)
	}
	if found.Shoe != nil {
		t.Errorf("workout.Shoe = %+v, want nil for a soft-deleted shoe", found.Shoe)
	}
}

func TestLongFreeTextRoundTrips(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	goal := strings.Repeat("base building ", 25)
	block := client.Create(factories.TrainingBlock, func(b *models.TrainingBlock) { b.Goal = &goal })
	foundBlock, err := model.Find[models.TrainingBlock](ctx, block.ID)
	if err != nil {
		t.Fatalf("Find(TrainingBlock): %v", err)
	}
	if foundBlock.Goal == nil || *foundBlock.Goal != goal {
		t.Errorf("goal did not round-trip at %d characters", len(goal))
	}

	issueURL := "https://github.com/husseymarcos/toro/issues/17?comment=" + strings.Repeat("long-segment-", 30)
	item := client.Create(factories.FeedbackItem, func(f *models.FeedbackItem) {
		f.GitHubIssueURL = &issueURL
		f.ScreenshotPath = &issueURL
	})
	foundItem, err := model.Find[models.FeedbackItem](ctx, item.ID)
	if err != nil {
		t.Fatalf("Find(FeedbackItem): %v", err)
	}
	if foundItem.GitHubIssueURL == nil || *foundItem.GitHubIssueURL != issueURL {
		t.Errorf("github_issue_url did not round-trip at %d characters", len(issueURL))
	}
	if foundItem.ScreenshotPath == nil || *foundItem.ScreenshotPath != issueURL {
		t.Errorf("screenshot_path did not round-trip at %d characters", len(issueURL))
	}
}

func TestNumericChecksRejectOutOfRangeValues(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	rpe := 11.0
	workout := client.Make(factories.Workout, func(w *models.Workout) { w.RPE = &rpe })
	if err := model.Create(ctx, &workout); err == nil {
		t.Error("workouts accepted rpe=11")
	}

	soreness := int64(6)
	checkin := client.Make(factories.ReadinessCheckin, func(c *models.ReadinessCheckin) { c.Soreness15 = &soreness })
	if err := model.Create(ctx, &checkin); err == nil {
		t.Error("readiness_checkins accepted soreness_1_5=6")
	}
}
