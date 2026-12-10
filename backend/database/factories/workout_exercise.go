package factories

import (
	"go.laravel.com/factory"
	"uuid"

	"app/models"
)

// WorkoutExercise fabricates a slot with fresh parent ids. Callers
// creating real rows override WorkoutID and ExerciseID with existing
// workouts and exercises, as the foreign keys require.
var WorkoutExercise = factory.New(func(fake *factory.Faker) models.WorkoutExercise {
	slot := models.WorkoutExercise{
		WorkoutID:       uuid.New(),
		ExerciseID:      uuid.New(),
		OrderIndex:      int64(fake.Number(0, 5)),
		ClientUpdatedAt: fake.Now(),
	}
	if fake.Boolean(25) {
		slot.SupersetGroup = ptrTo(fake.Pick("A", "B"))
	}
	if fake.Boolean(80) {
		slot.TargetSets = ptrTo(int64(fake.Number(1, 5)))
	}
	if fake.Boolean(80) {
		repMin := int64(fake.Number(3, 8))
		slot.TargetRepMin = ptrTo(repMin)
		slot.TargetRepMax = ptrTo(repMin + int64(fake.Number(0, 4)))
	}
	if fake.Boolean(60) {
		slot.TargetRIR = ptrTo(fake.Float(0, 4))
	}
	if fake.Boolean(70) {
		slot.RestSec = ptrTo(int64(fake.Number(60, 240)))
	}

	return slot
})
