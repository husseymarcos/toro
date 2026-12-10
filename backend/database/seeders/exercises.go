package seeders

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
)

// exercises seeds the open exercise library from the embedded
// free-exercise-db dataset (exercises.json, next to this file; license
// and provenance in EXERCISES_LICENSE.md). Every seeded row has
// is_custom=false, a primary muscle, and equipment from the normalized
// vocabulary below, so gym profiles can filter exercises by equipment.
//
// Normalized equipment vocabulary (the values stored in
// exercises.equipment, and the values gym_profiles.equipment_json
// should use to match them):
//
//	barbell        dumbbell       cable          machine
//	bodyweight     kettlebell     band           smith_machine
//	medicine_ball  exercise_ball  foam_roll      ez_curl_bar
//	other
//
// Source equipment strings normalize to this vocabulary as follows:
// the source values "barbell", "dumbbell", "cable" and "machine" map to
// themselves; "body only" and a missing (null) equipment map to
// "bodyweight" (null entries upstream are bodyweight movements such
// as stretches or push-ups, except the two source-ID overrides in
// exerciseEquipmentOverrides whose instructions require a bar);
// "kettlebells" and "bands" singularize to
// "kettlebell" and "band"; multi-word values snake_case ("medicine
// ball" -> "medicine_ball", "e-z curl bar" -> "ez_curl_bar"); "other"
// stays "other" (the upstream catch-all for implements with no single
// category, e.g. ab roller or atlas stone). An entry whose name
// contains "Smith" normalizes to "smith_machine" regardless of its
// source equipment. Any other source value fails the seed instead of
// being stored unnormalized.
//
// IDs are deterministic: each row's UUID is derived from its upstream
// source ID (see deterministicExerciseID), so re-seeding yields the
// same IDs. Rows are upserted by ID, so seeding twice yields the same
// row count and repairs drifted fields without touching created_at or
// soft-delete tombstones.
//
//go:embed exercises.json
var exerciseDataset []byte

// exerciseEquipmentOverrides keyed by upstream source ID for entries
// whose source equipment is null but whose instructions require an
// implement: Inverted Row positions a bar in a rack, and Scapular
// Pull-Up hangs from a pull-up bar (no vocabulary token of its own,
// so it falls into "other").
var exerciseEquipmentOverrides = map[string]string{
	"Inverted_Row":     "barbell",
	"Scapular_Pull-Up": "other",
}

var exerciseEquipmentMap = map[string]string{
	"barbell":       "barbell",
	"dumbbell":      "dumbbell",
	"cable":         "cable",
	"machine":       "machine",
	"body only":     "bodyweight",
	"kettlebells":   "kettlebell",
	"bands":         "band",
	"medicine ball": "medicine_ball",
	"exercise ball": "exercise_ball",
	"foam roll":     "foam_roll",
	"e-z curl bar":  "ez_curl_bar",
	"other":         "other",
}

// exerciseSeedClientUpdatedAt is the fixed client_updated_at stamped on
// seeded rows. Seeded library rows are immutable reference data, so a
// fixed time keeps re-seeds byte-stable; a fixed time far in the past
// also means a later client write to the same ID wins under
// last-write-wins.
var exerciseSeedClientUpdatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

type exerciseSource struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Equipment        *string  `json:"equipment"`
	PrimaryMuscles   []string `json:"primaryMuscles"`
	SecondaryMuscles []string `json:"secondaryMuscles"`
	Instructions     []string `json:"instructions"`
}

func exercises(ctx context.Context) error {
	var source []exerciseSource
	if err := json.Unmarshal(exerciseDataset, &source); err != nil {
		return fmt.Errorf("seed exercises: parse embedded dataset: %w", err)
	}

	rows := make([]models.Exercise, 0, len(source))
	seen := make(map[string]bool, len(source))
	for _, entry := range source {
		if seen[entry.ID] {
			return fmt.Errorf("seed exercises: duplicate source id %q", entry.ID)
		}
		seen[entry.ID] = true

		row, err := exerciseRow(entry)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}

	// Upsert in chunks so each statement stays well under driver
	// bound-parameter limits. The update list deliberately excludes
	// deleted_at (re-seeding must not resurrect a soft-deleted row)
	// and video_url (seeded rows carry none; a later write's video
	// must survive a re-seed).
	update := []string{"name", "primary_muscle", "secondary_muscles_json", "equipment", "cue_notes", "is_custom", "client_updated_at"}
	for _, chunk := range chunkSlice(rows, 200) {
		if _, err := model.Upsert(ctx, chunk, []string{"id"}, update...); err != nil {
			return fmt.Errorf("seed exercises: upsert: %w", err)
		}
	}

	return nil
}

func chunkSlice[T any](items []T, size int) [][]T {
	var chunks [][]T
	for start := 0; start < len(items); start += size {
		end := min(start+size, len(items))
		chunks = append(chunks, items[start:end])
	}
	return chunks
}

func exerciseRow(entry exerciseSource) (models.Exercise, error) {
	if entry.ID == "" {
		return models.Exercise{}, fmt.Errorf("seed exercises: entry %q has no source id", entry.Name)
	}
	if len(entry.PrimaryMuscles) == 0 || strings.TrimSpace(entry.PrimaryMuscles[0]) == "" {
		return models.Exercise{}, fmt.Errorf("seed exercises: %s (%s) has no primary muscle", entry.Name, entry.ID)
	}

	primary := normalizeMuscle(entry.PrimaryMuscles[0])

	var secondary []string
	seen := map[string]bool{primary: true}
	for _, muscle := range append(entry.PrimaryMuscles[1:], entry.SecondaryMuscles...) {
		normalized := normalizeMuscle(muscle)
		if normalized == "" || seen[normalized] {
			continue
		}
		seen[normalized] = true
		secondary = append(secondary, normalized)
	}

	equipment, err := normalizeEquipment(entry)
	if err != nil {
		return models.Exercise{}, err
	}

	row := models.Exercise{
		ID:              deterministicExerciseID(entry.ID),
		Name:            entry.Name,
		PrimaryMuscle:   primary,
		Equipment:       ptrTo(equipment),
		IsCustom:        false,
		ClientUpdatedAt: exerciseSeedClientUpdatedAt,
	}
	if len(secondary) > 0 {
		row.SecondaryMuscles = ptrTo(db.NewJSON(secondary))
	}
	if cues := normalizeCues(entry.Instructions); cues != "" {
		row.CueNotes = ptrTo(cues)
	}

	return row, nil
}

func normalizeEquipment(entry exerciseSource) (string, error) {
	if normalized, ok := exerciseEquipmentOverrides[entry.ID]; ok {
		return normalized, nil
	}
	if strings.Contains(strings.ToLower(entry.Name), "smith") {
		return "smith_machine", nil
	}
	if entry.Equipment == nil || strings.TrimSpace(*entry.Equipment) == "" {
		return "bodyweight", nil
	}
	source := strings.ToLower(strings.TrimSpace(*entry.Equipment))
	normalized, ok := exerciseEquipmentMap[source]
	if !ok {
		return "", fmt.Errorf("seed exercises: %s (%s) has unknown equipment %q", entry.Name, entry.ID, source)
	}
	return normalized, nil
}

// normalizeMuscle title-cases a source muscle tag word by word, e.g.
// "middle back" -> "Middle Back".
func normalizeMuscle(muscle string) string {
	words := strings.Fields(strings.ToLower(strings.TrimSpace(muscle)))
	for i, word := range words {
		runes := []rune(word)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

// normalizeCues joins upstream instruction steps into cue notes.
func normalizeCues(instructions []string) string {
	steps := make([]string, 0, len(instructions))
	for _, step := range instructions {
		if trimmed := strings.TrimSpace(step); trimmed != "" {
			steps = append(steps, trimmed)
		}
	}
	return strings.Join(steps, "\n")
}

// deterministicExerciseID derives a stable UUID from an upstream
// source ID: SHA-256 over a Toro-namespaced copy of the ID, first 16
// bytes, with RFC 9562 version 8 layout (the version reserved for
// custom derivations like this SHA-256 one; version 5 would claim a
// SHA-1 name-based UUID) and the RFC 9562 variant bits set. The same
// source ID always yields the same exercise ID.
func deterministicExerciseID(sourceID string) uuid.UUID {
	sum := sha256.Sum256([]byte("toro/exercises/free-exercise-db/v1:" + sourceID))
	var id uuid.UUID
	copy(id[:], sum[:16])
	id[6] = (id[6] & 0x0f) | 0x80
	id[8] = (id[8] & 0x3f) | 0x80
	return id
}

func ptrTo[T any](v T) *T { return &v }
