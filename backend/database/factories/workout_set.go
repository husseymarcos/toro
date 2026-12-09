package factories

import (
	"time"

	"go.laravel.com/factory"
	"uuid"

	"app/models"
)

// WorkoutSet fabricates a set with a fresh parent id. Callers
// creating real rows override WorkoutExerciseID with an existing
// workout exercise, as the foreign key requires.
var WorkoutSet = factory.New(func(fake *factory.Faker) models.WorkoutSet {
	set := models.WorkoutSet{
		WorkoutExerciseID: uuid.New(),
		SetIndex:          int64(fake.Number(0, 9)),
		SetType:           fake.Pick(models.SetTypeWorking, models.SetTypeWorking, models.SetTypeWorking, models.SetTypeWarmup),
		ClientUpdatedAt:   fake.Now(),
	}
	if fake.Boolean(85) {
		set.WeightKg = ptrTo(fake.Float(20, 160))
	}
	if fake.Boolean(90) {
		set.Reps = ptrTo(int64(fake.Number(1, 15)))
	}
	if set.SetType == models.SetTypeWorking && fake.Boolean(70) {
		set.RIR = ptrTo(fake.Float(0, 4))
	}
	if fake.Boolean(80) {
		completed := fake.Past(2 * time.Hour)
		set.CompletedAt = ptrTo(completed)
	}

	return set
})
