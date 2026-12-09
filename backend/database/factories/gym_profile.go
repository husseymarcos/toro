package factories

import (
	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/models"
)

var GymProfile = factory.New(func(fake *factory.Faker) models.GymProfile {
	profile := models.GymProfile{
		Name:            fake.Pick("Commercial Gym", "Home", "Travel"),
		ClientUpdatedAt: fake.Now(),
	}
	if fake.Boolean(80) {
		profile.Equipment = ptrTo(db.NewJSON([]string{
			fake.Pick("Barbell", "Squat rack", "Dumbbells", "Cable station"),
			fake.Pick("Bench", "Pull-up bar", "Kettlebell", "Resistance bands"),
		}))
	}

	return profile
})
