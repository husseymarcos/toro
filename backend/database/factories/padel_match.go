package factories

import (
	"go.laravel.com/date"
	"go.laravel.com/factory"

	"app/models"
)

var PadelMatch = factory.New(func(fake *factory.Faker) models.PadelMatch {
	rpe := 7.0
	duration := int64(5400)

	return models.PadelMatch{
		PlayedDate:      date.Date{Year: 2026, Month: 12, Day: 9},
		Status:          models.PadelMatchStatusCompleted,
		DurationSec:     &duration,
		RPE:             &rpe,
		ClientUpdatedAt: fake.Now(),
	}
})
