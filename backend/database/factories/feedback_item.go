package factories

import (
	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/models"
)

var FeedbackItem = factory.New(func(fake *factory.Faker) models.FeedbackItem {
	item := models.FeedbackItem{
		Category:        fake.Pick(models.FeedbackCategoryBug, models.FeedbackCategoryUX, models.FeedbackCategoryIdea, models.FeedbackCategoryCoach),
		Message:         fake.Sentence(),
		Status:          fake.Pick(models.FeedbackStatusOpen, models.FeedbackStatusOpen, models.FeedbackStatusInProgress, models.FeedbackStatusDone),
		ClientUpdatedAt: fake.Now(),
	}
	if fake.Boolean(80) {
		item.ScreenName = ptrTo(fake.Word())
	}
	if fake.Boolean(50) {
		item.Context = ptrTo(db.NewJSON(map[string]any{"app_version": "0.1.0"}))
	}

	return item
})
