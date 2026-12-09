package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/feedback"
)

type Services struct {
	Feedback *feedback.Service
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		Feedback: feedback.New(env.String("FEEDBACK_SCREENSHOT_DISK", "local")),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
