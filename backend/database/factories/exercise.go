package factories

import (
	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/models"
)

var Exercise = factory.New(func(fake *factory.Faker) models.Exercise {
	exercise := models.Exercise{
		Name: fake.Pick(
			"Bench Press",
			"Back Squat",
			"Deadlift",
			"Overhead Press",
			"Barbell Row",
			"Romanian Deadlift",
		),
		PrimaryMuscle:   fake.Pick("Chest", "Quadriceps", "Glutes", "Shoulders", "Back", "Hamstrings"),
		IsCustom:        fake.Boolean(20),
		ClientUpdatedAt: fake.Now(),
	}
	if fake.Boolean(80) {
		exercise.SecondaryMuscles = ptrTo(db.NewJSON([]string{
			fake.Pick("Triceps", "Anterior Deltoid", "Lats", "Biceps", "Calves"),
		}))
	}
	if fake.Boolean(70) {
		exercise.Equipment = ptrTo(fake.Pick("Barbell", "Dumbbell", "Machine", "Bodyweight"))
	}
	if fake.Boolean(50) {
		exercise.CueNotes = ptrTo(fake.Sentence())
	}

	return exercise
})
