package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

// BrickLeg builds a leg with no parent workout; callers set
// WorkoutID to the workout the leg belongs to.
var BrickLeg = factory.New(func(fake *factory.Faker) models.BrickLeg {
	leg := models.BrickLeg{
		LegIndex:        int64(fake.Number(0, 1)),
		Discipline:      fake.Pick(models.DisciplineBike, models.DisciplineRun),
		ClientUpdatedAt: fake.Now(),
	}
	if leg.LegIndex > 0 && fake.Boolean(50) {
		leg.TransitionTimeSec = ptrTo(int64(fake.Number(30, 300)))
	}

	return leg
})
