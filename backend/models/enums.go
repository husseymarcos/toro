package models

// Enum values for the core schema tables. The migrations enforce these
// lists with check constraints; the constants keep callers (factories,
// validators, handlers) from spelling them differently.
const (
	DisciplineLift  = "lift"
	DisciplineRun   = "run"
	DisciplineBike  = "bike"
	DisciplineSwim  = "swim"
	DisciplineBrick = "brick"
)

const (
	WorkoutStatusPlanned   = "planned"
	WorkoutStatusCompleted = "completed"
	WorkoutStatusSkipped   = "skipped"
)

const (
	TrainingBlockStatusPlanned   = "planned"
	TrainingBlockStatusActive    = "active"
	TrainingBlockStatusCompleted = "completed"
	TrainingBlockStatusArchived  = "archived"
)

const (
	FeedbackCategoryBug   = "bug"
	FeedbackCategoryUX    = "ux"
	FeedbackCategoryIdea  = "idea"
	FeedbackCategoryCoach = "coach"
)

const (
	SetTypeWarmup  = "warmup"
	SetTypeWorking = "working"
	SetTypeDrop    = "drop"
	SetTypePartial = "partial"
)

const (
	StepTypeWarmup   = "warmup"
	StepTypeInterval = "interval"
	StepTypeRecovery = "recovery"
	StepTypeSteady   = "steady"
	StepTypeCooldown = "cooldown"
)

const (
	TargetTypeTime     = "time"
	TargetTypeDistance = "distance"
)

const (
	SwimEnvironmentPool      = "pool"
	SwimEnvironmentOpenWater = "open_water"
)

const (
	BikeEnvironmentIndoor  = "indoor"
	BikeEnvironmentOutdoor = "outdoor"
)

const (
	FeedbackStatusOpen       = "open"
	FeedbackStatusInProgress = "in_progress"
	FeedbackStatusDone       = "done"
)

// Padel matches (issue #79) are their own synced activity, separate
// from the workout disciplines above: they live in padel_matches,
// not in workouts. PadelActivityKey is the load-breakdown key their
// session-RPE load lands under in analytics weekly load.
const (
	PadelActivityKey          = "padel"
	PadelMatchStatusPlanned   = "planned"
	PadelMatchStatusCompleted = "completed"
	PadelMatchStatusSkipped   = "skipped"
	PadelMatchResultWon       = "won"
	PadelMatchResultLost      = "lost"
)
