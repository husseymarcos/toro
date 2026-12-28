package syncstore_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"uuid"

	"app/models"
	"app/services/syncstore"
	"app/tests"
)

// These tests exercise the generic module directly against a
// concrete synced record (models.Shoe). The resource feature
// tests in tests/feature pin the same rules per endpoint; here
// the module's own contract is the subject.

var errTestNotFound = errors.New("syncstore test: no shoe with that id")

func applyShoe(existing, candidate *models.Shoe) {
	existing.Name = candidate.Name
	existing.StartKM = candidate.StartKM
}

func upsertShoe(t *testing.T, ctx context.Context, id uuid.UUID, name string, km float64, at time.Time) (models.Shoe, bool) {
	t.Helper()

	row, created, err := syncstore.Upsert(ctx, &models.Shoe{
		ID:              id,
		Name:            name,
		StartKM:         km,
		ClientUpdatedAt: at,
	}, applyShoe, syncstore.UpsertOptions[models.Shoe]{})
	if err != nil {
		t.Fatalf("upsert shoe %s at %v: %v", id, at, err)
	}

	return row, created
}

func deleteShoe(t *testing.T, ctx context.Context, id uuid.UUID, at time.Time) models.Shoe {
	t.Helper()

	row, err := syncstore.SoftDelete[models.Shoe, *models.Shoe](ctx, id, &at, errTestNotFound)
	if err != nil {
		t.Fatalf("soft-delete shoe %s at %v: %v", id, at, err)
	}

	return row
}

func getShoe(t *testing.T, ctx context.Context, id uuid.UUID) models.Shoe {
	t.Helper()

	row, err := syncstore.Get[models.Shoe](ctx, id, errTestNotFound)
	if err != nil {
		t.Fatalf("get shoe %s: %v", id, err)
	}

	return row
}

func TestNormalizeTimeTruncatesToConnectionPrecision(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	precision := db.From(ctx).TimePrecision()
	if precision <= 0 {
		t.Fatalf("time precision = %v, want positive", precision)
	}

	in := time.Date(2026, 12, 9, 9, 30, 15, 123456789, time.UTC)
	got := syncstore.NormalizeTime(ctx, in)
	if want := in.Truncate(precision); !got.Equal(want) {
		t.Errorf("NormalizeTime(%v) = %v, want %v (truncated to %v)", in, got, want, precision)
	}
	if got.After(in) || in.Sub(got) >= precision {
		t.Errorf("NormalizeTime(%v) = %v, want within one precision tick (%v) below the input", in, got, precision)
	}
	if again := syncstore.NormalizeTime(ctx, got); !again.Equal(got) {
		t.Errorf("NormalizeTime is not idempotent: NormalizeTime(%v) = %v, want %v", got, again, got)
	}

	if got := syncstore.EffectiveTime(ctx, &in); !got.Equal(in.Truncate(precision)) {
		t.Errorf("EffectiveTime(client time) = %v, want normalized %v", got, in.Truncate(precision))
	}

	// A nil client time resolves to the (normalized) server
	// receipt time.
	before := syncstore.NormalizeTime(ctx, time.Now().Add(-time.Minute))
	got = syncstore.EffectiveTime(ctx, nil)
	after := syncstore.NormalizeTime(ctx, time.Now().Add(time.Minute))
	if got.Before(before) || got.After(after) {
		t.Errorf("EffectiveTime(nil) = %v, want server receipt time within [%v, %v]", got, before, after)
	}
}

func TestUpsertLastWriteWinsTieAndLoss(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	id := uuid.New()
	t0 := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

	row, created := upsertShoe(t, ctx, id, "Alpha", 10, t0)
	if !created {
		t.Fatal("first upsert created = false, want true")
	}
	if row.Name != "Alpha" || row.StartKM != 10 || !row.ClientUpdatedAt.Equal(t0) {
		t.Fatalf("created row = %+v, want Alpha/10 at %v", row, t0)
	}

	// A replay at the same client time ties and is superseded:
	// accepted, stored row back unchanged, not a creation.
	row, created = upsertShoe(t, ctx, id, "ReplayMustLose", 99, t0)
	if created {
		t.Error("tie upsert created = true, want false")
	}
	if row.Name != "Alpha" || row.StartKM != 10 {
		t.Errorf("after tie row = %s/%v, want stored Alpha/10", row.Name, row.StartKM)
	}

	// An older write loses the same way.
	row, created = upsertShoe(t, ctx, id, "StaleMustLose", 1, t0.Add(-time.Hour))
	if created || row.Name != "Alpha" {
		t.Errorf("after stale write created=%v name=%q, want false/Alpha", created, row.Name)
	}

	// A write inside the same precision tick as the stored
	// time normalizes to a tie and also loses.
	if precision := db.From(ctx).TimePrecision(); precision > time.Nanosecond {
		row, created = upsertShoe(t, ctx, id, "SubTickMustLose", 2, t0.Add(precision/2))
		if created || row.Name != "Alpha" {
			t.Errorf("after sub-tick write created=%v name=%q, want false/Alpha", created, row.Name)
		}
	}

	// A strictly newer write wins and replaces in full.
	row, created = upsertShoe(t, ctx, id, "Beta", 42, t0.Add(time.Hour))
	if created {
		t.Error("winning update created = true, want false")
	}
	if row.Name != "Beta" || row.StartKM != 42 || !row.ClientUpdatedAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("after winning write row = %+v, want Beta/42 at %v", row, t0.Add(time.Hour))
	}
	if stored := getShoe(t, ctx, id); stored.Name != "Beta" || stored.StartKM != 42 {
		t.Errorf("stored row = %s/%v, want Beta/42", stored.Name, stored.StartKM)
	}
}

func TestUpsertRestoresTombstoneOnlyWhenStrictlyNewer(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	id := uuid.New()
	t0 := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	t2 := t0.Add(2 * time.Hour)

	upsertShoe(t, ctx, id, "Alpha", 10, t0)
	deleted := deleteShoe(t, ctx, id, t1)
	if deleted.DeletedAt == nil {
		t.Fatal("deleted_at = nil after winning delete, want tombstone")
	}

	// A write older than the delete does not restore.
	row, created := upsertShoe(t, ctx, id, "TooOld", 1, t0.Add(30*time.Minute))
	if created {
		t.Error("stale write against tombstone created = true, want false")
	}
	if row.DeletedAt == nil {
		t.Error("stale write restored the tombstone")
	}
	if row.Name != "Alpha" {
		t.Errorf("stale write changed name to %q, want stored Alpha", row.Name)
	}

	// A strictly newer write restores the row.
	row, _ = upsertShoe(t, ctx, id, "Restored", 20, t2)
	if row.DeletedAt != nil {
		t.Errorf("deleted_at = %v after restoring write, want nil", *row.DeletedAt)
	}
	if row.Name != "Restored" || row.StartKM != 20 {
		t.Errorf("restored row = %s/%v, want Restored/20", row.Name, row.StartKM)
	}
}

func TestSoftDeleteRepeatKeepsOriginalDeletedAt(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	id := uuid.New()
	t0 := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Hour)
	t2 := t0.Add(2 * time.Hour)
	t3 := t0.Add(3 * time.Hour)

	upsertShoe(t, ctx, id, "Alpha", 10, t0)

	// A stale delete leaves the live row untouched.
	row := deleteShoe(t, ctx, id, t0)
	if row.DeletedAt != nil {
		t.Fatal("stale delete tombstoned the row")
	}

	first := deleteShoe(t, ctx, id, t1)
	if first.DeletedAt == nil {
		t.Fatal("deleted_at = nil after winning delete")
	}
	originalDeletedAt := *first.DeletedAt
	if !first.ClientUpdatedAt.Equal(t1) {
		t.Errorf("client_updated_at after delete = %v, want %v", first.ClientUpdatedAt, t1)
	}

	// A stale repeat delete is a no-op.
	again := deleteShoe(t, ctx, id, t1)
	if !again.DeletedAt.Equal(originalDeletedAt) || !again.ClientUpdatedAt.Equal(t1) {
		t.Errorf("stale repeat delete = deleted_at %v client %v, want %v/%v", again.DeletedAt, again.ClientUpdatedAt, originalDeletedAt, t1)
	}

	// A winning repeat delete keeps the original deleted_at
	// while advancing client_updated_at.
	second := deleteShoe(t, ctx, id, t2)
	if !second.DeletedAt.Equal(originalDeletedAt) {
		t.Errorf("repeat delete moved deleted_at to %v, want original %v", *second.DeletedAt, originalDeletedAt)
	}
	if !second.ClientUpdatedAt.Equal(t2) {
		t.Errorf("client_updated_at after repeat delete = %v, want %v", second.ClientUpdatedAt, t2)
	}

	// An intervening write between the deletes cannot restore.
	row, _ = upsertShoe(t, ctx, id, "Intervening", 5, t1.Add(30*time.Minute))
	if row.DeletedAt == nil {
		t.Error("intervening write restored the row after repeat delete")
	}

	// Deleting a missing row reports the caller's sentinel.
	if _, err := syncstore.SoftDelete[models.Shoe, *models.Shoe](ctx, uuid.New(), &t3, errTestNotFound); !errors.Is(err, errTestNotFound) {
		t.Errorf("SoftDelete missing error = %v, want %v", err, errTestNotFound)
	}
}

func TestGetIncludesTombstoneAndReportsMissing(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	id := uuid.New()
	t0 := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

	upsertShoe(t, ctx, id, "Alpha", 10, t0)
	deleteShoe(t, ctx, id, t0.Add(time.Hour))

	row := getShoe(t, ctx, id)
	if row.DeletedAt == nil || row.Name != "Alpha" {
		t.Errorf("Get of tombstone = %+v, want Alpha with deleted_at set", row)
	}

	if _, err := syncstore.Get[models.Shoe](ctx, uuid.New(), errTestNotFound); !errors.Is(err, errTestNotFound) {
		t.Errorf("Get missing error = %v, want %v", err, errTestNotFound)
	}
	if _, err := syncstore.Get[models.Shoe](ctx, uuid.New(), nil); !errors.Is(err, syncstore.ErrNotFound) {
		t.Errorf("Get missing with nil sentinel error = %v, want %v", err, syncstore.ErrNotFound)
	}
}

func TestListUpdatedSinceBoundaryOrderAndTombstones(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	base := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	var rows []models.Shoe
	for i, id := range ids {
		client.TravelTo(base.Add(time.Duration(i) * time.Hour))
		row, created := upsertShoe(t, ctx, id, "Shoe", float64(i), base.Add(time.Duration(i)*time.Hour))
		if !created {
			t.Fatalf("upsert %d created = false, want true", i)
		}
		rows = append(rows, row)
	}

	all, err := syncstore.List[models.Shoe](ctx, nil)
	if err != nil {
		t.Fatalf("List all: %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("List all = %d rows, want 3", len(all))
	}
	for i, id := range ids {
		if all[i].ID != id {
			t.Errorf("List all order[%d] = %s, want %s (updated_at, id order)", i, all[i].ID, id)
		}
	}

	// The boundary is inclusive: updated_since at a row's
	// updated_at includes that row.
	since := rows[1].UpdatedAt
	delta, err := syncstore.List[models.Shoe](ctx, &since)
	if err != nil {
		t.Fatalf("List delta: %v", err)
	}
	if len(delta) != 2 || delta[0].ID != ids[1] || delta[1].ID != ids[2] {
		t.Errorf("List since second row = %+v, want rows 2 and 3", delta)
	}

	// Tombstones ride along in delta pulls.
	client.TravelTo(base.Add(4 * time.Hour))
	deleteShoe(t, ctx, ids[1], base.Add(4*time.Hour))
	delta, err = syncstore.List[models.Shoe](ctx, &since)
	if err != nil {
		t.Fatalf("List delta after delete: %v", err)
	}
	if len(delta) != 2 || delta[0].ID != ids[2] || delta[1].ID != ids[1] || delta[1].DeletedAt == nil {
		t.Errorf("List delta after delete = %+v, want row 3 then the tombstone (ordered by updated_at)", delta)
	}

	// A future boundary yields an empty, non-nil slice.
	future := base.Add(48 * time.Hour)
	empty, err := syncstore.List[models.Shoe](ctx, &future)
	if err != nil {
		t.Fatalf("List future: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Errorf("List future = %v, want empty non-nil slice", empty)
	}
}

func TestUpsertConcurrentInsertRetry(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	id := uuid.New()
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)

	// Simulate the lost insert race deterministically: on the
	// first attempt the BeforeWrite hook inserts a competing
	// row with the same id inside the transaction, so the
	// candidate insert unique-violates, the attempt rolls
	// back, and Upsert retries against the (now rolled-back,
	// hence absent) row and succeeds as a creation.
	attempts := 0
	candidate := &models.Shoe{ID: id, Name: "Mine", StartKM: 7, ClientUpdatedAt: at}
	row, created, err := syncstore.Upsert(ctx, candidate, applyShoe, syncstore.UpsertOptions[models.Shoe]{
		BeforeWrite: func(ctx context.Context) error {
			attempts++
			if attempts == 1 {
				competitor := models.Shoe{ID: id, Name: "Competitor", ClientUpdatedAt: at}

				return model.Create(ctx, &competitor)
			}

			return nil
		},
	})
	if err != nil {
		t.Fatalf("upsert after simulated race: %v", err)
	}
	if attempts != 2 {
		t.Errorf("BeforeWrite ran %d times, want 2 (one lost race, one retry)", attempts)
	}
	if !created {
		t.Error("created = false after retry, want true")
	}
	if row.Name != "Mine" {
		t.Errorf("row name = %q, want Mine (competitor rolled back)", row.Name)
	}
	if stored := getShoe(t, ctx, id); stored.Name != "Mine" || stored.StartKM != 7 {
		t.Errorf("stored row = %s/%v, want Mine/7", stored.Name, stored.StartKM)
	}
}

func TestUpsertAfterWriteErrorRollsBack(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	id := uuid.New()
	at := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	errHook := errors.New("syncstore test: after-write refusal")

	_, _, err := syncstore.Upsert(ctx, &models.Shoe{ID: id, Name: "Doomed", ClientUpdatedAt: at}, applyShoe, syncstore.UpsertOptions[models.Shoe]{
		AfterWrite: func(_ context.Context, _ *models.Shoe, _ bool) error {
			return errHook
		},
	})
	if !errors.Is(err, errHook) {
		t.Fatalf("Upsert error = %v, want %v", err, errHook)
	}
	if _, err := syncstore.Get[models.Shoe](ctx, id, errTestNotFound); !errors.Is(err, errTestNotFound) {
		t.Errorf("row survived a rolled-back upsert: Get error = %v, want not found", err)
	}
}
