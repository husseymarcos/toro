package factories

import (
	"go.laravel.com/factory"

	"app/models"
)

// EnduranceStep builds a step with no parent workout; callers set
// WorkoutID to the workout the step belongs to.
var EnduranceStep = factory.New(func(fake *factory.Faker) models.EnduranceStep {
	step := models.EnduranceStep{
		StepType: fake.Pick(
			models.StepTypeWarmup,
			models.StepTypeInterval,
			models.StepTypeInterval,
			models.StepTypeRecovery,
			models.StepTypeSteady,
			models.StepTypeCooldown,
		),
		TargetType:      fake.Pick(models.TargetTypeTime, models.TargetTypeDistance),
		ClientUpdatedAt: fake.Now(),
	}
	if step.TargetType == models.TargetTypeDistance {
		step.TargetValue = float64(fake.Number(1, 10) * 1000)
	} else {
		step.TargetValue = float64(fake.Number(60, 3600))
	}
	if fake.Boolean(50) {
		fast := int64(fake.Number(200, 400))
		step.PaceMinSecKm = &fast
		step.PaceMaxSecKm = ptrTo(fast + int64(fake.Number(0, 30)))
	}
	if fake.Boolean(30) {
		step.HRZone = ptrTo(fake.Pick("Z1", "Z2", "Z3", "Z4", "Z5"))
	}

	return step
})
