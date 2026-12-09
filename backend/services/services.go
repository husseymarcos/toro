package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/exercises"
	"app/services/feedback"
	"app/services/gymprofiles"
	"app/services/shoes"
	"app/services/trainingblocks"
	"app/services/workouts"
)

type Services struct {
	Exercises      *exercises.Service
	Feedback       *feedback.Service
	GymProfiles    *gymprofiles.Service
	Shoes          *shoes.Service
	TrainingBlocks *trainingblocks.Service
	Workouts       *workouts.Service
}

func New(env *config.Env, app *laravel.App) Services {
	// GitHub feedback mirroring is optional: without GITHUB_TOKEN no
	// client is configured and MirrorToGitHub logs that the feature
	// is disabled instead of failing feedback capture.
	var github feedback.GitHubClient
	if token := env.String("GITHUB_TOKEN", ""); token != "" {
		github = feedback.NewHTTPGitHubClient(token, env.String("GITHUB_REPO", "husseymarcos/toro"), nil)
	}

	return Services{
		Exercises:   exercises.New(),
		GymProfiles: gymprofiles.New(),
		Shoes:       shoes.New(),
		Feedback: feedback.New(
			env.String("FEEDBACK_SCREENSHOT_DISK", "local"),
			feedback.WithGitHubMirror(github, env.List("FEEDBACK_AUTO_MIRROR_CATEGORIES")),
		),
		TrainingBlocks: trainingblocks.New(),
		Workouts:       workouts.New(),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
