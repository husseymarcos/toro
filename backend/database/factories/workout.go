package factories

import (
	"time"

	"go.laravel.com/factory"

	"app/models"
)

var Workout = factory.New(func(fake *factory.Faker) models.Workout {
	workout := models.Workout{
		Discipline: fake.Pick(
			models.DisciplineLift,
			models.DisciplineRun,
			models.DisciplineBike,
			models.DisciplineSwim,
			models.DisciplineBrick,
		),
		Title:           fake.Sentence(),
		Status:          fake.Pick(models.WorkoutStatusPlanned, models.WorkoutStatusPlanned, models.WorkoutStatusCompleted),
		ClientUpdatedAt: fake.Now(),
	}
	if fake.Boolean(50) {
		scheduled := fake.FutureDate(30 * 24 * time.Hour)
		workout.ScheduledDate = ptrTo(scheduled)
	}
	if fake.Boolean(50) {
		workout.Notes = ptrTo(fake.Sentence())
	}
	if workout.Status == models.WorkoutStatusCompleted {
		started := fake.Past(2 * time.Hour)
		workout.StartedAt = ptrTo(started)
		workout.EndedAt = ptrTo(started.Add(time.Hour))
		workout.DurationSec = ptrTo(int64(3600))
		workout.RPE = ptrTo(fake.Float(5, 9))
	}

	return workout
})
