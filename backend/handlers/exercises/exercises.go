// Package exercises holds the REST handlers for the exercise
// library. The handlers stay thin: they validate input, call the
// shared exercise service, and render the OpenAPI error shape
// ({error:{code, message, fields?}}). Responses are DTOs mirroring
// the OpenAPI Exercise schema exactly, so list columns the
// contract declares as arrays (secondary_muscles) are always
// present as arrays, never null.
package exercises

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	"app/services/exercises"
)

// List is the delta pull with library browse filters: with
// updated_since, every row changed at or after that instant,
// tombstones included; without it, a full pull. The brief's
// browse filters narrow the pull further: q searches the name
// (case-insensitive substring), muscle matches the primary or a
// secondary muscle (case-insensitive), and gym_profile_id keeps
// only exercises whose equipment the profile has. When any browse
// filter is present, soft-deleted rows are excluded.
func List(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	var gymProfileID *uuid.UUID
	if raw := strings.TrimSpace(r.URL.Query().Get("gym_profile_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return validationFailed(map[string][]string{
				"gym_profile_id": {"The gym profile id field must be a valid UUID."},
			})
		}
		gymProfileID = &id
	}

	rows, err := services.From(r).Exercises.List(r, exercises.Filter{
		UpdatedSince: updatedSince,
		Q:            strings.TrimSpace(r.URL.Query().Get("q")),
		Muscle:       strings.TrimSpace(r.URL.Query().Get("muscle")),
		GymProfileID: gymProfileID,
	})
	if err != nil {
		return fail(err)
	}

	return web.JSON(exerciseListDTO(rows))
}

// Show returns one exercise by id, including soft-deleted rows so
// clients can reconcile local state.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Exercises.Get(r, id)
	if err != nil {
		return fail(err)
	}

	return web.JSON(exerciseDTO(row))
}

// Upsert creates an exercise or replaces it in full. It answers
// 201 for a newly created row and 200 for a replacement or a
// superseded stale write, which returns the stored row unchanged.
func Upsert(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	form, err := r.Validate[upsertForm]()
	if err != nil {
		return fail(err)
	}
	if fields := unknownFields(r); len(fields) > 0 {
		return validationFailed(fields)
	}

	bodyID, err := uuid.Parse(form.ID)
	if err != nil {
		return validationFailed(map[string][]string{
			"id": {"The id field must be a valid UUID."},
		})
	}
	if bodyID != id {
		return validationFailed(map[string][]string{
			"id": {"The id field must match the id in the path."},
		})
	}

	row, created, err := services.From(r).Exercises.Upsert(r, exercises.Input{
		ID:               bodyID,
		Name:             form.Name,
		PrimaryMuscle:    form.PrimaryMuscle,
		SecondaryMuscles: form.SecondaryMuscles,
		Equipment:        form.Equipment,
		CueNotes:         form.CueNotes,
		VideoURL:         form.VideoURL,
		IsCustom:         *form.IsCustom,
		ClientUpdatedAt:  form.ClientUpdatedAt,
	})
	if err != nil {
		return fail(err)
	}

	if created {
		return web.Created(exerciseDTO(row))
	}

	return web.JSON(exerciseDTO(row))
}

// Destroy soft-deletes an exercise, last-write-wins on the
// optional client_updated_at query parameter (server receipt time
// when omitted).
func Destroy(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryTime(r.URL.Query(), "client_updated_at")
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Exercises.SoftDelete(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	return web.JSON(exerciseDTO(row))
}

// exerciseResponse mirrors the OpenAPI Exercise schema.
type exerciseResponse struct {
	ID               uuid.UUID  `json:"id"`
	Name             string     `json:"name"`
	PrimaryMuscle    string     `json:"primary_muscle"`
	SecondaryMuscles []string   `json:"secondary_muscles"`
	Equipment        *string    `json:"equipment"`
	CueNotes         *string    `json:"cue_notes"`
	VideoURL         *string    `json:"video_url"`
	IsCustom         bool       `json:"is_custom"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	DeletedAt        *time.Time `json:"deleted_at"`
	ClientUpdatedAt  time.Time  `json:"client_updated_at"`
}

func exerciseDTO(row models.Exercise) exerciseResponse {
	secondary := []string{}
	if row.SecondaryMuscles != nil {
		secondary = (*row.SecondaryMuscles).V
		if secondary == nil {
			secondary = []string{}
		}
	}

	return exerciseResponse{
		ID:               row.ID,
		Name:             row.Name,
		PrimaryMuscle:    row.PrimaryMuscle,
		SecondaryMuscles: secondary,
		Equipment:        row.Equipment,
		CueNotes:         row.CueNotes,
		VideoURL:         row.VideoURL,
		IsCustom:         row.IsCustom,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
		DeletedAt:        row.DeletedAt,
		ClientUpdatedAt:  row.ClientUpdatedAt,
	}
}

func exerciseListDTO(rows []models.Exercise) []exerciseResponse {
	out := make([]exerciseResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, exerciseDTO(row))
	}

	return out
}

type upsertForm struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	PrimaryMuscle    string    `json:"primary_muscle"`
	SecondaryMuscles []string  `json:"secondary_muscles"`
	Equipment        *string   `json:"equipment"`
	CueNotes         *string   `json:"cue_notes"`
	VideoURL         *string   `json:"video_url"`
	IsCustom         *bool     `json:"is_custom"`
	ClientUpdatedAt  time.Time `json:"client_updated_at"`
}

func (f *upsertForm) Rules() validation.Rules {
	// is_custom is a pointer so an absent field (a contract
	// violation: the field is required) is distinct from an
	// explicit false on a seeded library row.
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.Name, rule.Required),
		rule.Field(&f.PrimaryMuscle, rule.Required),
		rule.Field(&f.VideoURL, rule.URL),
		rule.Field(&f.IsCustom, rule.Required),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

var allowedUpsertKeys = map[string]bool{
	"id": true, "name": true, "primary_muscle": true, "secondary_muscles": true,
	"equipment": true, "cue_notes": true, "video_url": true, "is_custom": true,
	"client_updated_at": true,
}

// unknownFields reports JSON body keys outside the upsert contract
// (including server-managed timestamps) so they fail validation
// instead of being silently ignored.
func unknownFields(r *web.Request) map[string][]string {
	raw, err := r.JSON[map[string]any]()
	if err != nil {
		return nil
	}

	fields := map[string][]string{}
	for key := range raw {
		if !allowedUpsertKeys[key] {
			fields[key] = []string{"The " + key + " field is not allowed."}
		}
	}

	return fields
}

func pathID(r *web.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))

	return id, err == nil
}

// queryTime parses an optional RFC 3339 query parameter. An absent
// or blank parameter is nil with no response; a malformed one is a
// 400 naming the parameter.
func queryTime(query url.Values, name string) (*time.Time, *web.Response) {
	raw := query.Get(name)
	if raw == "" {
		return nil, nil
	}

	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return nil, validationFailed(map[string][]string{
			name: {fmt.Sprintf("The %s field must be a valid RFC 3339 timestamp.", name)},
		})
	}

	return &parsed, nil
}
