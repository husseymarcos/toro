package factories

import (
	"time"

	"go.laravel.com/factory"

	"app/models"
)

var ReadinessCheckin = factory.New(func(fake *factory.Faker) models.ReadinessCheckin {
	checkin := models.ReadinessCheckin{
		Date:            fake.PastDate(30 * 24 * time.Hour),
		ClientUpdatedAt: fake.Now(),
	}
	if fake.Boolean(80) {
		checkin.BodyweightKg = ptrTo(fake.Float(60, 100))
	}
	if fake.Boolean(80) {
		checkin.SleepHours = ptrTo(fake.Float(5, 9))
	}
	if fake.Boolean(80) {
		checkin.Soreness15 = ptrTo(int64(fake.Number(1, 5)))
		checkin.Energy15 = ptrTo(int64(fake.Number(1, 5)))
	}
	if fake.Boolean(50) {
		checkin.Notes = ptrTo(fake.Sentence())
	}

	return checkin
})
