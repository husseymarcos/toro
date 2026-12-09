// Package shoes holds the REST handlers for shoes. The handlers
// stay thin: they validate input, call the shared shoe service,
// and render the OpenAPI error shape ({error:{code, message,
// fields?}}). Responses are DTOs mirroring the OpenAPI Shoe
// schema, including total_km: the derived mileage (start_km plus
// completed run distances) computed on read, never stored.
package shoes

import (
	"fmt"
	"net/url"
	"time"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
	"uuid"

	"app/models"
	"app/services"
	"app/services/shoes"
)

// List is the delta pull: with updated_since, every row changed at
// or after that instant, tombstones included; without it, a full
// pull, tombstones included. Every shoe carries its computed
// total_km.
func List(r *web.Request) *web.Response {
	updatedSince, resp := queryTime(r.URL.Query(), "updated_since")
	if resp != nil {
		return resp
	}

	rows, err := services.From(r).Shoes.List(r, updatedSince)
	if err != nil {
		return web.Fail(err)
	}

	totals, err := services.From(r).Shoes.Mileages(r, rows)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(shoeListDTO(rows, totals))
}

// Show returns one shoe by id, including soft-deleted rows so
// clients can reconcile local state, with its computed total_km.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, err := services.From(r).Shoes.Get(r, id)
	if err != nil {
		return fail(err)
	}

	dto, resp := shoeDTO(r, row)
	if resp != nil {
		return resp
	}

	return web.JSON(dto)
}

// Upsert creates a shoe or replaces it in full. It answers 201 for
// a newly created row and 200 for a replacement or a superseded
// stale write, which returns the stored row unchanged.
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

	startKM := 0.0
	if form.StartKM != nil {
		startKM = *form.StartKM
	}

	row, created, err := services.From(r).Shoes.Upsert(r, shoes.Input{
		ID:              bodyID,
		Name:            form.Name,
		RetiredAt:       form.RetiredAt,
		StartKM:         startKM,
		ClientUpdatedAt: form.ClientUpdatedAt,
	})
	if err != nil {
		return fail(err)
	}

	dto, resp := shoeDTO(r, row)
	if resp != nil {
		return resp
	}

	if created {
		return web.Created(dto)
	}

	return web.JSON(dto)
}

// Destroy soft-deletes a shoe, last-write-wins on the optional
// client_updated_at query parameter (server receipt time when
// omitted).
func Destroy(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	clientUpdatedAt, resp := queryTime(r.URL.Query(), "client_updated_at")
	if resp != nil {
		return resp
	}

	row, err := services.From(r).Shoes.SoftDelete(r, id, clientUpdatedAt)
	if err != nil {
		return fail(err)
	}

	dto, resp := shoeDTO(r, row)
	if resp != nil {
		return resp
	}

	return web.JSON(dto)
}

// shoeResponse mirrors the OpenAPI Shoe schema. TotalKM is
// computed on read (start_km plus completed run distances) and is
// never accepted on upsert.
type shoeResponse struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	RetiredAt       *time.Time `json:"retired_at"`
	StartKM         float64    `json:"start_km"`
	TotalKM         float64    `json:"total_km"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	DeletedAt       *time.Time `json:"deleted_at"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
}

func shoeDTO(r *web.Request, row models.Shoe) (shoeResponse, *web.Response) {
	totals, err := services.From(r).Shoes.Mileages(r, []models.Shoe{row})
	if err != nil {
		return shoeResponse{}, web.Fail(err)
	}

	return shoeRowDTO(row, totals[row.ID]), nil
}

func shoeRowDTO(row models.Shoe, totalKM float64) shoeResponse {
	return shoeResponse{
		ID:              row.ID,
		Name:            row.Name,
		RetiredAt:       row.RetiredAt,
		StartKM:         row.StartKM,
		TotalKM:         totalKM,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		DeletedAt:       row.DeletedAt,
		ClientUpdatedAt: row.ClientUpdatedAt,
	}
}

func shoeListDTO(rows []models.Shoe, totals map[uuid.UUID]float64) []shoeResponse {
	out := make([]shoeResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, shoeRowDTO(row, totals[row.ID]))
	}

	return out
}

type upsertForm struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	RetiredAt       *time.Time `json:"retired_at"`
	StartKM         *float64   `json:"start_km"`
	ClientUpdatedAt time.Time  `json:"client_updated_at"`
}

func (f *upsertForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.Name, rule.Required),
		rule.Field(&f.StartKM, rule.Min[float64](0)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

var allowedUpsertKeys = map[string]bool{
	"id": true, "name": true, "retired_at": true, "start_km": true,
	"client_updated_at": true,
}

// unknownFields reports JSON body keys outside the upsert contract
// (including server-managed timestamps and the computed total_km)
// so they fail validation instead of being silently ignored.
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
