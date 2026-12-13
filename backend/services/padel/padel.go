// Package padel is the padel-match domain service behind the REST
// endpoints (issue #79). It owns the ADR-0001 offline-sync rules
// (client-generated UUIDs, last-write-wins on client_updated_at,
// soft-delete tombstones, updated_since delta pulls) in one place.
// Padel matches are their own synced activity, separate from the
// workout disciplines; completed matches feed the unified training
// load model in the workouts service.
package padel

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
)

// ErrNotFound means no padel match exists with the given id.
var ErrNotFound = errors.New("padel: no padel match with that id")

// Service persists padel matches. It is stateless.
type Service struct{}

// New builds the padel service.
func New() *Service {
	return &Service{}
}

// Input is a full padel match as written by one sync upsert: every
// writable field plus the client write time that competes
// last-write-wins. Server-managed timestamps never appear here.
type Input struct {
	ID              uuid.UUID
	PlayedDate      date.Date
	Status          string
	DurationSec     *int64
	RPE             *float64
	PartnerName     *string
	OpponentNames   []string
	Result          *string
	ScoreText       *string
	Notes           *string
	ClientUpdatedAt time.Time
}

// List returns padel matches ordered by updated_at, then id. With
// UpdatedSince set it is a delta pull: every row changed at or after
// that instant, soft-deleted rows included. Without it, it is a
// full pull, tombstones included.
func (s *Service) List(ctx context.Context, updatedSince *time.Time) ([]models.PadelMatch, error) {
	q := models.QueryWithTrashed[models.PadelMatch]()
	if updatedSince != nil {
		q = q.WhereGe("updated_at", *updatedSince)
	}

	rows, err := q.OrderBy("updated_at").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []models.PadelMatch{}
	}

	return rows, nil
}

// Get returns the padel match with the given id, including a
// soft-deleted row, so clients can reconcile local state.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (models.PadelMatch, error) {
	row, err := models.FindWithTrashed[models.PadelMatch](ctx, id)
	if err != nil {
		if db.IsNotFound(err) {
			return models.PadelMatch{}, ErrNotFound
		}

		return models.PadelMatch{}, err
	}

	return row, nil
}

// Upsert creates the padel match or replaces it in full. A write whose
// ClientUpdatedAt is not strictly newer than the stored row's is
// accepted but superseded, so the stored row comes back unchanged
// (replaying a request is a no-op). Against a tombstone, a strictly
// newer write restores the row. The boolean reports creation.
func (s *Service) Upsert(ctx context.Context, in Input) (models.PadelMatch, bool, error) {
	in.ClientUpdatedAt = normalizeTime(ctx, in.ClientUpdatedAt)

	var (
		row     models.PadelMatch
		created bool
	)

	for attempt := 0; ; attempt++ {
		created = false
		err := db.Transaction(ctx, func(ctx context.Context) error {
			existing, err := lockMatch(ctx, in.ID)
			if err != nil {
				if !db.IsNotFound(err) {
					return err
				}

				row = models.PadelMatch{
					ID:              in.ID,
					PlayedDate:      in.PlayedDate,
					Status:          in.Status,
					DurationSec:     in.DurationSec,
					RPE:             in.RPE,
					PartnerName:     in.PartnerName,
					OpponentNames:   stringListJSON(in.OpponentNames),
					Result:          in.Result,
					ScoreText:       in.ScoreText,
					Notes:           in.Notes,
					ClientUpdatedAt: in.ClientUpdatedAt,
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

			existing.PlayedDate = in.PlayedDate
			existing.Status = in.Status
			existing.DurationSec = in.DurationSec
			existing.RPE = in.RPE
			existing.PartnerName = in.PartnerName
			existing.OpponentNames = stringListJSON(in.OpponentNames)
			existing.Result = in.Result
			existing.ScoreText = in.ScoreText
			existing.Notes = in.Notes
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
			return models.PadelMatch{}, false, err
		}

		return row, created, nil
	}
}

// SoftDelete tombstones the padel match with the given id. The delete
// competes last-write-wins on the supplied client time (the server
// receipt time when nil): a stale delete leaves the row untouched,
// and a winning repeat delete against an existing tombstone keeps
// the original deleted_at while advancing client_updated_at, so an
// intervening write cannot restore the row.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, clientUpdatedAt *time.Time) (models.PadelMatch, error) {
	var row models.PadelMatch

	err := db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := lockMatch(ctx, id)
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
		return models.PadelMatch{}, err
	}

	return row, nil
}

// errConcurrentInsert marks a lost insert race in Upsert: another
// transaction created the row first, so the attempt rolls back and
// retries once against the winner.
var errConcurrentInsert = errors.New("padel: concurrent insert won the row")

// lockMatch reads a padel match for mutation inside a transaction,
// holding a row lock until that transaction ends, so the
// last-write-wins check and the write that follows it are serialized.
// Soft-deleted rows are included.
func lockMatch(ctx context.Context, id uuid.UUID) (models.PadelMatch, error) {
	return model.Query[models.PadelMatch]().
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
