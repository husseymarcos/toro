// Package exercises is the exercise-library domain service behind
// the REST endpoints. It owns the ADR-0001 offline-sync rules
// (client-generated UUIDs, last-write-wins on client_updated_at,
// soft-delete tombstones, updated_since delta pulls) in one place,
// plus the library browse filters the logger uses: name search,
// muscle filter, and gym-profile equipment filter.
package exercises

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
)

// ErrNotFound means no exercise exists with the given id.
var ErrNotFound = errors.New("exercises: no exercise with that id")

// ErrGymProfileNotFound means the browse filter named a gym profile
// that does not exist (or is soft-deleted).
var ErrGymProfileNotFound = errors.New("exercises: no gym profile with that id")

// Service persists exercises. It is stateless.
type Service struct{}

// New builds the exercise service.
func New() *Service {
	return &Service{}
}

// Input is a full exercise as written by one sync upsert: every
// writable field plus the client write time that competes
// last-write-wins. Server-managed timestamps never appear here.
type Input struct {
	ID               uuid.UUID
	Name             string
	PrimaryMuscle    string
	SecondaryMuscles []string
	Equipment        *string
	CueNotes         *string
	VideoURL         *string
	IsCustom         bool
	ClientUpdatedAt  time.Time
}

// Filter narrows a List call. UpdatedSince makes it a delta pull
// (every row changed at or after that instant, tombstones
// included). Q, Muscle, and GymProfileID are the library browse
// filters from the issue brief. A browse-only pull (no
// UpdatedSince) returns only live rows, because a search through
// tombstones would offer deleted exercises in the logger; a delta
// pull keeps tombstones even with browse filters (ADR-0001), so a
// client syncing a filtered list still learns about deletions.
type Filter struct {
	UpdatedSince *time.Time
	Q            string
	Muscle       string
	GymProfileID *uuid.UUID
}

// List returns exercises ordered by updated_at, then id, with the
// browse filters applied. Without UpdatedSince it is a full pull.
func (s *Service) List(ctx context.Context, filter Filter) ([]models.Exercise, error) {
	var profile *models.GymProfile
	if filter.GymProfileID != nil {
		row, err := models.Find[models.GymProfile](ctx, *filter.GymProfileID)
		if err != nil {
			if db.IsNotFound(err) {
				return nil, ErrGymProfileNotFound
			}

			return nil, err
		}
		profile = &row
	}

	browse := filter.Q != "" || filter.Muscle != "" || filter.GymProfileID != nil

	q := models.QueryWithTrashed[models.Exercise]()
	if filter.UpdatedSince != nil {
		q = q.WhereGe("updated_at", *filter.UpdatedSince)
	}
	if browse && filter.UpdatedSince == nil {
		q = q.WhereNull("deleted_at")
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]models.Exercise, 0, len(rows))
	for _, row := range rows {
		if matchesFilters(row, filter, profile) {
			out = append(out, row)
		}
	}

	return out, nil
}

// matchesFilters reports whether row passes every browse filter in
// filter. Matching is case-insensitive: muscle and equipment tags
// arrive in the client's own casing, while seeded rows use the
// normalized vocabulary from database/seeders.
func matchesFilters(row models.Exercise, filter Filter, profile *models.GymProfile) bool {
	if filter.Q != "" && !strings.Contains(strings.ToLower(row.Name), strings.ToLower(filter.Q)) {
		return false
	}

	if filter.Muscle != "" {
		match := strings.EqualFold(row.PrimaryMuscle, filter.Muscle)
		for _, muscle := range secondaryMuscles(row) {
			if strings.EqualFold(muscle, filter.Muscle) {
				match = true
			}
		}
		if !match {
			return false
		}
	}

	if profile != nil && !equipmentAvailable(row, profile) {
		return false
	}

	return true
}

// equipmentAvailable reports whether the exercise can be performed
// with the profile's equipment. An exercise with no equipment
// (null) or bodyweight equipment needs nothing, so it is available
// in every profile; any other equipment must be listed, matched
// case-insensitively.
func equipmentAvailable(row models.Exercise, profile *models.GymProfile) bool {
	if row.Equipment == nil || strings.EqualFold(*row.Equipment, "bodyweight") {
		return true
	}
	for _, have := range profileEquipment(*profile) {
		if strings.EqualFold(have, *row.Equipment) {
			return true
		}
	}

	return false
}

func secondaryMuscles(row models.Exercise) []string {
	if row.SecondaryMuscles == nil {
		return nil
	}

	return (*row.SecondaryMuscles).V
}

func profileEquipment(profile models.GymProfile) []string {
	if profile.Equipment == nil {
		return nil
	}

	return (*profile.Equipment).V
}

// Get returns the exercise with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.Exercise, error) {
	row, err := models.FindWithTrashed[models.Exercise](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.Exercise{}, ErrNotFound
		}

		return models.Exercise{}, err
	}

	return row, nil
}

// Upsert creates the exercise or replaces it in full. A write whose
// ClientUpdatedAt is not strictly newer than the stored row's is
// accepted but superseded, so the stored row comes back unchanged
// (replaying a request is a no-op). Against a tombstone, a strictly
// newer write restores the row. The boolean reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.Exercise, bool, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	var (
		row     models.Exercise
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			existing, err := lockExercise(ctx, in.ID)
			if err != nil {
				if !db.IsNotFound(err) {
					return err
				}

				row = models.Exercise{
					ID:               in.ID,
					Name:             in.Name,
					PrimaryMuscle:    in.PrimaryMuscle,
					SecondaryMuscles: stringListJSON(in.SecondaryMuscles),
					Equipment:        in.Equipment,
					CueNotes:         in.CueNotes,
					VideoURL:         in.VideoURL,
					IsCustom:         in.IsCustom,
					ClientUpdatedAt:  in.ClientUpdatedAt,
				}
				if err := model.Create(ctx, &row); err != nil {
					if db.IsUniqueViolation(err) && attempt == 0 {
						return errConcurrentInsert
					}

					return err
				}

				created = true

				return nil
			}

			if !in.ClientUpdatedAt.After(existing.ClientUpdatedAt) {
				row = existing

				return nil
			}

			existing.Name = in.Name
			existing.PrimaryMuscle = in.PrimaryMuscle
			existing.SecondaryMuscles = stringListJSON(in.SecondaryMuscles)
			existing.Equipment = in.Equipment
			existing.CueNotes = in.CueNotes
			existing.VideoURL = in.VideoURL
			existing.IsCustom = in.IsCustom
			existing.ClientUpdatedAt = in.ClientUpdatedAt
			existing.DeletedAt = nil
			if err := model.Save(ctx, &existing); err != nil {
				return err
			}

			row = existing

			return nil
		})
		if errors.Is(err, errConcurrentInsert) {
			continue
		}
		if err != nil {
			return models.Exercise{}, false, err
		}

		return row, created, nil
	}
}

// SoftDelete tombstones the exercise with the given id. The delete
// competes last-write-wins on the supplied client time (the server
// receipt time when nil): a stale delete leaves the row untouched,
// and a winning repeat delete against an existing tombstone keeps
// the original deleted_at while advancing client_updated_at, so an
// intervening write cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.Exercise, error) {
	var row models.Exercise

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockExercise(ctx, id)
		if err != nil {
			if db.IsNotFound(err) {
				return ErrNotFound
			}

			return err
		}

		effective := normalizeTime(ctx, date.Now(ctx))
		if clientUpdatedAt != nil {
			effective = normalizeTime(ctx, *clientUpdatedAt)
		}
		if !effective.After(existing.ClientUpdatedAt) {
			row = existing

			return nil
		}

		existing.ClientUpdatedAt = effective
		if existing.DeletedAt == nil {
			now := normalizeTime(ctx, date.Now(ctx))
			existing.DeletedAt = &now
		}
		if err := model.Save(ctx, &existing); err != nil {
			return err
		}

		row = existing

		return nil
	})
	if err != nil {
		return models.Exercise{}, err
	}

	return row, nil
}

// errConcurrentInsert marks a lost insert race in Upsert: another
// transaction created the row first, so the attempt rolls back and
// retries once against the winner.
var errConcurrentInsert = errors.New("exercises: concurrent insert won the row")

// lockExercise reads an exercise for mutation inside a transaction,
// holding a row lock until that transaction ends, so the
// last-write-wins check and the write that follows it are
// serialized. Soft-deleted rows are included.
func lockExercise(ctx context.Context, id uuid.UUID) (models.Exercise, error) {
	return model.Query[models.Exercise]().
		WhereEq("id", id).
		LockForUpdate().
		First(ctx)
}

// stringListJSON wraps a string list for a JSON column. A nil list
// stays NULL; a provided list (even empty) is stored as given.
func stringListJSON(v []string) *db.JSON[[]string] {
	if v == nil {
		return nil
	}

	return &db.JSON[[]string]{V: v}
}

// normalizeTime truncates t to the connection's timestamp precision.
// Bound timestamps are truncated on the way to the database, so an
// untruncated incoming client_updated_at would otherwise compare
// newer than its own stored form on every replay.
func normalizeTime(ctx context.Context, t time.Time) time.Time {
	return t.Truncate(db.From(ctx).TimePrecision())
}
