package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "0001_01_01_000003_create_personal_access_tokens_table", Run: createPersonalAccessTokensTable},
	{Name: "2026_12_09_000001_create_training_blocks_table", Run: createTrainingBlocksTable},
	{Name: "2026_12_09_000002_create_shoes_table", Run: createShoesTable},
	{Name: "2026_12_09_000003_create_workouts_table", Run: createWorkoutsTable},
	{Name: "2026_12_09_000004_create_readiness_checkins_table", Run: createReadinessCheckinsTable},
	{Name: "2026_12_09_000005_create_feedback_items_table", Run: createFeedbackItemsTable},
	{Name: "2026_12_09_000006_create_exercises_table", Run: createExercisesTable},
	{Name: "2026_12_09_000007_create_gym_profiles_table", Run: createGymProfilesTable},
	{Name: "2026_12_09_000008_create_workout_exercises_table", Run: createWorkoutExercisesTable},
	{Name: "2026_12_09_000009_create_workout_sets_table", Run: createWorkoutSetsTable},
	{Name: "2026_12_09_000010_create_endurance_steps_table", Run: createEnduranceStepsTable},
	{Name: "2026_12_09_000011_create_endurance_telemetry_table", Run: createEnduranceTelemetryTable},
	{Name: "2026_12_09_000012_add_live_date_unique_index_to_readiness_checkins_table", Run: addLiveDateUniqueIndexToReadinessCheckinsTable},
	{Name: "2026_12_09_000013_add_triathlon_fields_to_workouts_table", Run: addTriathlonFieldsToWorkoutsTable},
	{Name: "2026_12_09_000014_create_brick_legs_table", Run: createBrickLegsTable},
	{Name: "2026_12_09_000015_create_padel_matches_table", Run: createPadelMatchesTable},
	{Name: "2026_12_09_000016_create_step_buckets_table", Run: createStepBucketsTable},
	{Name: "2026_12_09_000017_create_app_settings_table", Run: createAppSettingsTable},
}
