package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/tests"
)

// normalizedEquipmentVocabulary is the equipment vocabulary the
// exercises seeder documents and stores (issue #20): every seeded
// exercise must carry one of these values so gym profiles can filter
// by equipment.
var normalizedEquipmentVocabulary = map[string]bool{
	"barbell":       true,
	"dumbbell":      true,
	"cable":         true,
	"machine":       true,
	"bodyweight":    true,
	"kettlebell":    true,
	"band":          true,
	"smith_machine": true,
	"medicine_ball": true,
	"exercise_ball": true,
	"foam_roll":     true,
	"ez_curl_bar":   true,
	"other":         true,
}

func seedExercises(t *testing.T) []models.Exercise {
	t.Helper()
	client := tests.New(t)
	client.Seed("exercises")

	rows, err := model.Query[models.Exercise]().Get(client.Context())
	if err != nil {
		t.Fatalf("query seeded exercises: %v", err)
	}
	return rows
}

func TestExerciseSeederSeedsOpenLibrary(t *testing.T) {
	rows := seedExercises(t)

	if len(rows) < 300 {
		t.Errorf("seeded exercises = %d, want at least 300", len(rows))
	}

	ids := map[uuid.UUID]bool{}
	for _, row := range rows {
		if ids[row.ID] {
			t.Errorf("duplicate seeded exercise id %s (%s)", row.ID, row.Name)
		}
		ids[row.ID] = true

		if strings.TrimSpace(row.PrimaryMuscle) == "" {
			t.Errorf("exercise %s (%s) has no primary muscle", row.Name, row.ID)
		}
		if row.Equipment == nil || !normalizedEquipmentVocabulary[*row.Equipment] {
			equipment := "<nil>"
			if row.Equipment != nil {
				equipment = *row.Equipment
			}
			t.Errorf("exercise %s has equipment %q, want a normalized vocabulary value", row.Name, equipment)
		}
		if row.IsCustom {
			t.Errorf("seeded exercise %s has is_custom=true, want false", row.Name)
		}
		if row.SecondaryMuscles != nil {
			for _, muscle := range (*row.SecondaryMuscles).V {
				if muscle == row.PrimaryMuscle {
					t.Errorf("exercise %s lists primary muscle %q as secondary too", row.Name, muscle)
				}
			}
		}
	}
}

func TestExerciseSeederNormalizesKnownExercises(t *testing.T) {
	rows := seedExercises(t)
	byName := map[string]models.Exercise{}
	for _, row := range rows {
		byName[row.Name] = row
	}

	bench, ok := byName["Barbell Bench Press - Medium Grip"]
	if !ok {
		t.Fatal("seeded library is missing Barbell Bench Press - Medium Grip")
	}
	if bench.PrimaryMuscle != "Chest" {
		t.Errorf("bench primary_muscle = %q, want Chest", bench.PrimaryMuscle)
	}
	if bench.Equipment == nil || *bench.Equipment != "barbell" {
		t.Errorf("bench equipment = %v, want barbell", bench.Equipment)
	}
	if bench.SecondaryMuscles == nil {
		t.Fatal("bench secondary_muscles is nil, want stored JSON array")
	}
	if got := (*bench.SecondaryMuscles).V; len(got) != 2 || got[0] != "Shoulders" || got[1] != "Triceps" {
		t.Errorf("bench secondary_muscles = %v, want [Shoulders Triceps]", got)
	}
	if bench.CueNotes == nil || !strings.Contains(*bench.CueNotes, "flat bench") {
		t.Errorf("bench cue_notes = %v, want upstream technique cues", bench.CueNotes)
	}

	smith, ok := byName["Smith Machine Bench Press"]
	if !ok {
		t.Fatal("seeded library is missing Smith Machine Bench Press")
	}
	if smith.Equipment == nil || *smith.Equipment != "smith_machine" {
		t.Errorf("smith bench equipment = %v, want smith_machine", smith.Equipment)
	}

	pushUp, ok := byName["Decline Push-Up"]
	if !ok {
		t.Fatal("seeded library is missing Decline Push-Up")
	}
	if pushUp.Equipment == nil || *pushUp.Equipment != "bodyweight" {
		t.Errorf("decline push-up equipment = %v, want bodyweight for a null source equipment", pushUp.Equipment)
	}
	if pushUp.PrimaryMuscle != "Chest" {
		t.Errorf("decline push-up primary_muscle = %q, want Chest", pushUp.PrimaryMuscle)
	}

	invertedRow, ok := byName["Inverted Row"]
	if !ok {
		t.Fatal("seeded library is missing Inverted Row")
	}
	if invertedRow.Equipment == nil || *invertedRow.Equipment != "barbell" {
		t.Errorf("inverted row equipment = %v, want barbell (its instructions position a bar in a rack)", invertedRow.Equipment)
	}

	scapular, ok := byName["Scapular Pull-Up"]
	if !ok {
		t.Fatal("seeded library is missing Scapular Pull-Up")
	}
	if scapular.Equipment == nil || *scapular.Equipment != "other" {
		t.Errorf("scapular pull-up equipment = %v, want other (it hangs from a pull-up bar)", scapular.Equipment)
	}

	halo, ok := byName["Kettlebell Halo with Overhead Extension"]
	if !ok {
		t.Fatal("seeded library is missing Kettlebell Halo with Overhead Extension")
	}
	if halo.Equipment == nil || *halo.Equipment != "kettlebell" {
		t.Errorf("halo equipment = %v, want kettlebell", halo.Equipment)
	}
	if halo.PrimaryMuscle != "Shoulders" {
		t.Errorf("halo primary_muscle = %q, want Shoulders", halo.PrimaryMuscle)
	}
	if halo.SecondaryMuscles == nil || !containsString((*halo.SecondaryMuscles).V, "Triceps") {
		t.Errorf("halo secondary_muscles = %v, want the second source primary muscle demoted to secondary", halo.SecondaryMuscles)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestExerciseSeederIsIdempotent(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	client.Seed("exercises")
	first, err := model.Query[models.Exercise]().Get(ctx)
	if err != nil {
		t.Fatalf("query exercises after first seed: %v", err)
	}
	firstIDs := map[uuid.UUID]string{}
	for _, row := range first {
		firstIDs[row.ID] = row.Name
	}

	// A video URL written after seeding must survive a re-seed:
	// seeded rows carry none, so the upsert must not clear the column.
	videoRow := first[0]
	if err := model.Update(ctx, &videoRow, db.Values{"video_url": "https://example.com/bench-press.mp4"}); err != nil {
		t.Fatalf("set video_url on seeded exercise: %v", err)
	}

	client.Seed("exercises")
	second, err := model.Query[models.Exercise]().Get(ctx)
	if err != nil {
		t.Fatalf("query exercises after second seed: %v", err)
	}

	if len(second) != len(first) {
		t.Fatalf("row count after second seed = %d, want %d from the first seed", len(second), len(first))
	}
	for _, row := range second {
		name, ok := firstIDs[row.ID]
		if !ok {
			t.Errorf("second seed introduced new exercise id %s (%s)", row.ID, row.Name)
			continue
		}
		if name != row.Name {
			t.Errorf("exercise id %s changed name %q -> %q between seeds", row.ID, name, row.Name)
		}
		if row.ID == videoRow.ID && (row.VideoURL == nil || *row.VideoURL != "https://example.com/bench-press.mp4") {
			t.Errorf("re-seed cleared video_url on %s: got %v, want the URL written after the first seed", row.Name, row.VideoURL)
		}
	}
}
