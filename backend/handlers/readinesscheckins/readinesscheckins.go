// Package readinesscheckins implements the readiness check-ins API
// (openapi.yaml, ADR-0001 offline sync contract) for the native app:
// idempotent PUT upserts keyed by client-generated UUID, soft-delete
// tombstones, and updated_since delta pulls that include tombstones.
// Writes resolve last-write-wins on client_updated_at, and at most one
// live check-in exists per date.
package readinesscheckins

import (
	"context"
	"time"
	"uuid"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
)

// upsertForm is the PUT payload: writable fields plus the client's
// write time. Server-managed created_at, updated_at, and deleted_at
// are never accepted; the server sets them.
type upsertForm struct {
	ID              string    `json:"id"`
	Date            string    `json:"date"`
	BodyweightKg    *float64  `json:"bodyweight_kg"`
	SleepHours      *float64  `json:"sleep_hours"`
	Soreness15      *int64    `json:"soreness_1_5"`
	Energy15        *int64    `json:"energy_1_5"`
	Notes           *string   `json:"notes"`
	ClientUpdatedAt time.Time `json:"client_updated_at"`
}

func (f *upsertForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.ID, rule.Required, rule.UUID),
		rule.Field(&f.Date, rule.Required, rule.DateFormat("2006-01-02")),
		rule.Field(&f.BodyweightKg, rule.Func(func(_ context.Context, field validation.Field) error {
			n, ok := field.Number()
			if !ok || n <= 0 {
				return field.Fail("The :attribute field must be greater than 0.")
			}
			return nil
		})),
		rule.Field(&f.SleepHours, rule.Between(0.0, 24.0)),
		rule.Field(&f.Soreness15, rule.Between[int64](1, 5)),
		rule.Field(&f.Energy15, rule.Between[int64](1, 5)),
		rule.Field(&f.ClientUpdatedAt, rule.Required, rule.DateTime),
	)
}

var allowedUpsertKeys = map[string]bool{
	"id":                true,
	"date":              true,
	"bodyweight_kg":     true,
	"sleep_hours":       true,
	"soreness_1_5":      true,
	"energy_1_5":        true,
	"notes":             true,
	"client_updated_at": true,
}

// List returns readiness check-ins for delta pulls: every row changed
// at or after updated_since (inclusive), soft-deleted rows included.
// Omitting updated_since returns all rows. The issue brief also asks
// for listing by date range, so from_date/to_date (aliases
// start_date/end_date, matching training-block field names) filter
// on the check-in date inclusively.
func List(r *web.Request) *web.Response {
	query := models.QueryWithTrashed[models.ReadinessCheckin]().
		OrderBy("updated_at").OrderBy("id")

	if raw := r.URL.Query().Get("updated_since"); raw != "" {
		since, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return validationFailed(map[string][]string{
				"updated_since": {"The updated since field must be a valid RFC 3339 timestamp."},
			})
		}
		query = query.WhereGe("updated_at", since)
	}

	from, present, fail := queryDate(r, "from_date", "start_date")
	if fail != nil {
		return fail
	}
	if present {
		query = query.WhereGe("date", from)
	}

	to, present, fail := queryDate(r, "to_date", "end_date")
	if fail != nil {
		return fail
	}
	if present {
		query = query.WhereLe("date", to)
	}

	rows, err := query.Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(rows)
}

// Show returns one readiness check-in by id, including soft-deleted
// rows so clients can reconcile local state. It is 404 only when no
// row with that id exists.
func Show(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	row, found, fail := findCheckin(r, id)
	if fail != nil {
		return fail
	}
	if !found {
		return notFound()
	}

	return web.JSON(row)
}

// Upsert creates or replaces a readiness check-in in full. The path
// id must match the body's id. A write whose client_updated_at is at
// or before the stored one is stale: it is accepted but superseded,
// and the stored row is returned unchanged (replaying a request is a
// no-op). Against a tombstone, only a strictly newer write restores
// the row. A winning write for a date already owned by a different
// live check-in is a 409 conflict.
func Upsert(r *web.Request) *web.Response {
	form, err := r.Validate[upsertForm]()
	if err != nil {
		return validationFailedFrom(err)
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
	if path, ok := pathID(r); !ok || path != bodyID {
		return validationFailed(map[string][]string{
			"id": {"The id field must match the path id."},
		})
	}

	day, err := date.Parse(form.Date)
	if err != nil {
		return validationFailed(map[string][]string{
			"date": {"The date field must be a valid date in YYYY-MM-DD format."},
		})
	}

	existing, found, fail := findCheckin(r, bodyID)
	if fail != nil {
		return fail
	}
	if found && !form.ClientUpdatedAt.After(existing.ClientUpdatedAt) {
		return web.JSON(existing)
	}

	conflict, err := models.Query[models.ReadinessCheckin]().
		WhereEq("date", day).WhereNe("id", bodyID).Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if conflict {
		return dateConflict()
	}

	if !found {
		checkin := models.ReadinessCheckin{
			ID:              bodyID,
			Date:            day,
			BodyweightKg:    form.BodyweightKg,
			SleepHours:      form.SleepHours,
			Soreness15:      form.Soreness15,
			Energy15:        form.Energy15,
			Notes:           form.Notes,
			ClientUpdatedAt: form.ClientUpdatedAt,
		}
		if err := model.Create(r, &checkin); err != nil {
			if !db.IsUniqueViolation(err) {
				return web.Fail(err)
			}
			// A concurrent write won the insert: resolve against
			// the stored row (same UUID) or report the date
			// conflict (different UUID, same live date).
			raced, racedFound, fail := findCheckin(r, bodyID)
			if fail != nil {
				return fail
			}
			if !racedFound {
				return dateConflict()
			}
			existing = raced
			if !form.ClientUpdatedAt.After(existing.ClientUpdatedAt) {
				return web.JSON(existing)
			}
		} else {
			return web.Created(checkin)
		}
	}

	// Compare-and-swap on client_updated_at: the update only lands
	// while the stored write time is still older than this write, so
	// a concurrent newer write can never be overwritten by this one.
	_, err = model.Query[models.ReadinessCheckin]().
		WhereEq("id", bodyID).
		WhereLt("client_updated_at", form.ClientUpdatedAt).
		Update(r, db.Values{
			"date":              day,
			"bodyweight_kg":     valueOrNil(form.BodyweightKg),
			"sleep_hours":       valueOrNil(form.SleepHours),
			"soreness_1_5":      valueOrNil(form.Soreness15),
			"energy_1_5":        valueOrNil(form.Energy15),
			"notes":             valueOrNil(form.Notes),
			"client_updated_at": form.ClientUpdatedAt,
			"deleted_at":        nil,
		})
	if err != nil {
		if db.IsUniqueViolation(err) {
			return dateConflict()
		}
		return web.Fail(err)
	}

	// Whether the swap landed or a concurrent newer write won, the
	// response is the stored row.
	stored, _, fail := findCheckin(r, bodyID)
	if fail != nil {
		return fail
	}

	return web.JSON(stored)
}

// Destroy soft-deletes a readiness check-in. The deletion competes
// last-write-wins on client_updated_at (server receipt time when the
// query parameter is omitted): a winning delete sets the tombstone
// and advances client_updated_at and updated_at, a winning repeat
// delete keeps the original deleted_at, and a stale delete is a
// no-op returning the current row.
func Destroy(r *web.Request) *web.Response {
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}

	mutation := date.Now(r).UTC()
	if raw := r.URL.Query().Get("client_updated_at"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return validationFailed(map[string][]string{
				"client_updated_at": {"The client updated at field must be a valid RFC 3339 timestamp."},
			})
		}
		mutation = parsed
	}

	// Compare-and-swap on client_updated_at alone: the deleted_at
	// column coalesces to the existing tombstone on a repeat delete
	// and takes the receipt time on the first, so one conditional
	// update is correct from either state. A lost race reloads and
	// re-evaluates against the fresh row; the response always
	// reflects the stored row, never a stale load.
	for range 3 {
		row, found, fail := findCheckin(r, id)
		if fail != nil {
			return fail
		}
		if !found {
			return notFound()
		}
		if !mutation.After(row.ClientUpdatedAt) {
			return web.JSON(row)
		}

		now := date.Now(r).UTC()
		affected, err := model.Query[models.ReadinessCheckin]().
			WhereEq("id", id).
			WhereLt("client_updated_at", mutation).
			Update(r, db.Values{
				"client_updated_at": mutation,
				"updated_at":        now,
				"deleted_at":        db.Raw("coalesce(deleted_at, ?)", now),
			})
		if err != nil {
			return web.Fail(err)
		}
		if affected > 0 {
			stored, _, fail := findCheckin(r, id)
			if fail != nil {
				return fail
			}
			return web.JSON(stored)
		}
	}

	stored, found, fail := findCheckin(r, id)
	if fail != nil {
		return fail
	}
	if !found {
		return notFound()
	}

	return web.JSON(stored)
}

func pathID(r *web.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.UUID{}, false
	}

	return id, true
}

// findCheckin loads a row by id whether or not it is soft-deleted.
func findCheckin(r *web.Request, id uuid.UUID) (models.ReadinessCheckin, bool, *web.Response) {
	row, err := models.FindWithTrashed[models.ReadinessCheckin](r, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.ReadinessCheckin{}, false, nil
		}
		return models.ReadinessCheckin{}, false, web.Fail(err)
	}

	return row, true, nil
}

// queryDate reads the first present query parameter among names as a
// YYYY-MM-DD date.
func queryDate(r *web.Request, names ...string) (date.Date, bool, *web.Response) {
	for _, name := range names {
		raw := r.URL.Query().Get(name)
		if raw == "" {
			continue
		}
		parsed, err := date.Parse(raw)
		if err != nil {
			return date.Date{}, false, validationFailed(map[string][]string{
				name: {"The " + name + " field must be a valid date in YYYY-MM-DD format."},
			})
		}
		return parsed, true, nil
	}

	return date.Date{}, false, nil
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

func valueOrNil[T any](v *T) any {
	if v == nil {
		return nil
	}
	return v
}
