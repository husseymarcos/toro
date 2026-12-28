package services

import (
	"context"
	"strconv"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/appsettings"
	"app/services/exercises"
	"app/services/feedback"
	"app/services/guardrails"
	"app/services/gymprofiles"
	"app/services/intervalsicu"
	"app/services/padel"
	"app/services/planauthoring"
	"app/services/progression"
	"app/services/readinesscheckins"
	"app/services/shoes"
	"app/services/steps"
	"app/services/trainingblocks"
	"app/services/workouts"
)

type Services struct {
	AppSettings       *appsettings.Service
	Exercises         *exercises.Service
	Feedback          *feedback.Service
	GymProfiles       *gymprofiles.Service
	IntervalsICU      *intervalsicu.Service
	Padel             *padel.Service
	Progression       *progression.Service
	ReadinessCheckins *readinesscheckins.Service
	Shoes             *shoes.Service
	Steps             *steps.Service
	TrainingBlocks    *trainingblocks.Service
	Workouts          *workouts.Service
	PlanAuthoring     *planauthoring.Service
}

func New(env *config.Env, app *laravel.App) Services {
	// GitHub feedback mirroring is optional: without GITHUB_TOKEN no
	// client is configured and MirrorToGitHub logs that the feature
	// is disabled instead of failing feedback capture.
	var github feedback.GitHubClient
	if token := env.String("GITHUB_TOKEN", ""); token != "" {
		github = feedback.NewHTTPGitHubClient(token, env.String("GITHUB_REPO", "husseymarcos/toro"), nil)
	}

	// Intervals.icu sync is optional: without both env vars no
	// client is configured and every sync entry point logs that
	// the feature is disabled instead of failing (see
	// services/intervalsicu).
	var intervalsClient intervalsicu.Client
	if apiKey, athleteID := env.String("INTERVALS_ICU_API_KEY", ""), env.String("INTERVALS_ICU_ATHLETE_ID", ""); apiKey != "" && athleteID != "" {
		intervalsClient = intervalsicu.NewHTTPClient(athleteID, apiKey, nil)
	}

	// Coaching guardrails configuration: the weekly ramp cap
	// (percent, configurable up to the 15% hard ceiling enforced
	// in the guardrails service) and the hard-run threshold pace
	// (sec/km). See .env.example.
	guardOpts := guardrails.Options{
		MaxRampPercent: env.Value[float64]("GUARDRAILS_MAX_RAMP_PERCENT", guardrails.DefaultMaxRampPercent, func(s string) (float64, error) {
			return strconv.ParseFloat(s, 64)
		}),
		ThresholdPaceSecKm: int64(env.Int("GUARDRAILS_THRESHOLD_PACE_SEC_KM", guardrails.DefaultThresholdPaceSecKm)),
	}

	blocks := trainingblocks.New(guardOpts)
	workoutSvc := workouts.New(guardOpts)

	return Services{
		AppSettings: appsettings.New(),
		Steps:       steps.New(),
		Exercises:   exercises.New(),
		GymProfiles: gymprofiles.New(),
		Shoes:       shoes.New(),
		Feedback: feedback.New(
			env.String("FEEDBACK_SCREENSHOT_DISK", "local"),
			feedback.WithGitHubMirror(github, env.List("FEEDBACK_AUTO_MIRROR_CATEGORIES")),
		),
		// Per-equipment load increments are optional JSON
		// overrides (PROGRESSION_INCREMENTS); empty or
		// malformed values fall back to the defaults.
		Progression: progression.New(progression.ParseIncrements(
			env.String("PROGRESSION_INCREMENTS", ""))),
		ReadinessCheckins: readinesscheckins.New(),
		Padel:             padel.New(),
		IntervalsICU:      intervalsicu.New(intervalsClient),
		TrainingBlocks:    blocks,
		Workouts:          workoutSvc,
		PlanAuthoring:     planauthoring.New(blocks, workoutSvc, guardOpts),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
