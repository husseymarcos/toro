package factories

import (
	"time"

	"go.laravel.com/factory"

	"app/models"
)

var TrainingBlock = factory.New(func(fake *factory.Faker) models.TrainingBlock {
	start := fake.PastDate(90 * 24 * time.Hour)
	block := models.TrainingBlock{
		Name:            fake.Sentence(),
		Status:          fake.Pick(models.TrainingBlockStatusActive, models.TrainingBlockStatusPlanned),
		ClientUpdatedAt: fake.Now(),
		StartDate:       ptrTo(start),
		EndDate:         ptrTo(start.AddDays(56)),
	}
	if fake.Boolean(50) {
		block.Goal = ptrTo(fake.Sentence())
	}
	if fake.Boolean(50) {
		block.DisciplineFocus = ptrTo(fake.Pick(
			models.DisciplineLift,
			models.DisciplineRun,
			models.DisciplineBike,
			models.DisciplineSwim,
			models.DisciplineBrick,
		))
	}

	return block
})
