import XCTest
import ToroKit

/// Decodes the `openapi.yaml` example payloads into DTOs and asserts
/// the contract's key fields land in the right properties.
final class DTOExampleDecodingTests: XCTestCase {
    func testTrainingBlockDecode() throws {
        let dto = try FixtureLoader.decode(TrainingBlockDTO.self, "getTrainingBlock_response200")
        XCTAssertEqual(dto.name, "Base Building — Hybrid")
        XCTAssertEqual(dto.status, .active)
        XCTAssertEqual(dto.startDate, CalendarDay(year: 2026, month: 12, day: 7))
        XCTAssertEqual(dto.endDate, CalendarDay(year: 2027, month: 2, day: 1))
        XCTAssertNil(dto.disciplineFocus)
        XCTAssertNil(dto.deletedAt)
        XCTAssertEqual(dto.clientUpdatedAt.timeIntervalSince1970,
                       ToroJSONCoding.parseRFC3339("2026-12-09T09:30:00Z")!.timeIntervalSince1970)

        let request = try FixtureLoader.decode(
            TrainingBlockUpsertRequest.self, "upsertTrainingBlock_request")
        XCTAssertEqual(request.id, dto.id)
        XCTAssertEqual(request.status, .active)
    }

    func testExerciseDecode() throws {
        let dto = try FixtureLoader.decode(ExerciseDTO.self, "getExercise_response200")
        XCTAssertEqual(dto.name, "Bench Press")
        XCTAssertEqual(dto.primaryMuscle, "Chest")
        XCTAssertEqual(dto.secondaryMuscles, ["Triceps", "Anterior Deltoid"])
        XCTAssertEqual(dto.videoUrl, nil)
        XCTAssertFalse(dto.isCustom)

        let list = try FixtureLoader.decode([ExerciseDTO].self, "listExercise_response200")
        XCTAssertEqual(list.count, 1)
        XCTAssertEqual(list.first?.id, dto.id)

        let request = try FixtureLoader.decode(
            ExerciseUpsertRequest.self, "upsertExercise_request")
        XCTAssertEqual(request.name, "Bench Press")
        XCTAssertEqual(request.equipment, "Barbell")
    }

    func testGymProfileDecode() throws {
        let dto = try FixtureLoader.decode(GymProfileDTO.self, "getGymProfile_response200")
        XCTAssertEqual(dto.name, "Commercial Gym")
        XCTAssertEqual(dto.equipment, ["barbell", "dumbbell", "cable", "machine"])

        let request = try FixtureLoader.decode(
            GymProfileUpsertRequest.self, "upsertGymProfile_request")
        XCTAssertEqual(request.equipment?.count, 4)
    }

    func testPadelMatchDecode() throws {
        let dto = try FixtureLoader.decode(PadelMatchDTO.self, "getPadelMatch_response200")
        XCTAssertEqual(dto.playedDate, CalendarDay(year: 2026, month: 12, day: 7))
        XCTAssertEqual(dto.status, .completed)
        XCTAssertEqual(dto.durationSec, 5400)
        XCTAssertEqual(dto.rpe, 8)
        XCTAssertEqual(dto.partnerName, "Alex")
        XCTAssertEqual(dto.opponentNames, ["Sam", "Jo"])
        XCTAssertEqual(dto.result, .won)
        XCTAssertEqual(dto.scoreText, "6-3, 6-4")
        XCTAssertNil(dto.notes)
        XCTAssertNil(dto.deletedAt)

        let list = try FixtureLoader.decode([PadelMatchDTO].self, "listPadelMatches_response200")
        XCTAssertEqual(list.count, 1)
        XCTAssertEqual(list.first?.id, dto.id)

        let request = try FixtureLoader.decode(
            PadelMatchUpsertRequest.self, "upsertPadelMatch_request")
        XCTAssertEqual(request.id, dto.id)
        XCTAssertEqual(request.opponentNames, ["Sam", "Jo"])
        XCTAssertEqual(request.result, .won)
    }

    func testWorkoutLiftDecode() throws {
        let dto = try FixtureLoader.decode(WorkoutDTO.self, "getWorkout_response200")
        XCTAssertEqual(dto.title, "Upper Body Strength")
        XCTAssertEqual(dto.discipline, .lift)
        XCTAssertEqual(dto.scheduledDate, CalendarDay(year: 2026, month: 12, day: 9))
        XCTAssertEqual(dto.durationSec, 3600)
        XCTAssertEqual(dto.rpe, 8)
        XCTAssertEqual(dto.workoutExercises.count, 2)
        XCTAssertEqual(dto.enduranceSteps.count, 0)
        XCTAssertEqual(dto.brickLegs.count, 0)

        let first = try XCTUnwrap(dto.workoutExercises.first)
        XCTAssertEqual(first.orderIndex, 0)
        XCTAssertEqual(first.targetSets, 4)
        XCTAssertEqual(first.workoutSets.count, 4)
        XCTAssertEqual(first.workoutSets[0].setType, .warmup)
        XCTAssertEqual(first.workoutSets[1].weightKg, 60)
        XCTAssertEqual(first.workoutSets[1].reps, 8)
        XCTAssertEqual(first.workoutSets[3].weightKg, 62.5)
        XCTAssertEqual(first.workoutSets[3].rir, 0)

        let request = try FixtureLoader.decode(
            WorkoutUpsertRequest.self, "upsertWorkout_request_liftWorkout")
        XCTAssertEqual(request.workoutExercises.count, 2)
        XCTAssertEqual(request.workoutExercises.first?.workoutSets.count, 4)
    }

    func testWorkoutStructuredRunRequestDecode() throws {
        let request = try FixtureLoader.decode(
            WorkoutUpsertRequest.self, "upsertWorkout_request_structuredRun")
        XCTAssertEqual(request.discipline, .run)
        XCTAssertEqual(request.status, .planned)
        XCTAssertEqual(request.enduranceSteps.count, 11)
        XCTAssertEqual(request.enduranceSteps[1].stepType, .interval)
        XCTAssertEqual(request.enduranceSteps[1].targetType, .distance)
        XCTAssertEqual(request.enduranceSteps[1].targetValue, 1000)
        // Pre-triathlon clients omit brick_legs; nil means untouched.
        XCTAssertNil(request.brickLegs)
    }

    func testWorkoutExerciseAndSetDecode() throws {
        let exercise = try FixtureLoader.decode(
            WorkoutExerciseDTO.self, "getWorkoutExercise_response200")
        XCTAssertEqual(exercise.workoutId,
                       UUID(uuidString: "33333333-3333-4333-8333-333333333333"))
        XCTAssertEqual(exercise.exerciseId,
                       UUID(uuidString: "44444444-4444-4444-8444-444444444444"))
        XCTAssertEqual(exercise.workoutSets.count, 4)

        let set = try FixtureLoader.decode(WorkoutSetDTO.self, "getWorkoutSet_response200")
        XCTAssertEqual(set.setIndex, 1)
        XCTAssertEqual(set.setType, .working)
        XCTAssertEqual(set.weightKg, 60)
        XCTAssertEqual(set.completedAt,
                       ToroJSONCoding.parseRFC3339("2026-12-09T08:15:00Z"))

        let setRequest = try FixtureLoader.decode(
            WorkoutSetUpsertRequest.self, "upsertWorkoutSet_request")
        XCTAssertEqual(setRequest.id, set.id)
    }

    func testEnduranceStepAndBrickLegDecode() throws {
        let step = try FixtureLoader.decode(
            EnduranceStepDTO.self, "getEnduranceStep_response200")
        XCTAssertEqual(step.stepType, .interval)
        XCTAssertEqual(step.paceMinSecKm, 240)
        XCTAssertEqual(step.paceMaxSecKm, 255)

        let leg = try FixtureLoader.decode(BrickLegDTO.self, "getBrickLeg_response200")
        XCTAssertEqual(leg.legIndex, 1)
        XCTAssertEqual(leg.discipline, .run)
        XCTAssertEqual(leg.transitionTimeSec, 120)

        let legRequest = try FixtureLoader.decode(
            BrickLegUpsertRequest.self, "upsertBrickLeg_request")
        XCTAssertEqual(legRequest.id, leg.id)
    }

    func testTelemetryDecode() throws {
        let dto = try FixtureLoader.decode(
            EnduranceTelemetryDTO.self, "getEnduranceTelemetry_response200")
        XCTAssertEqual(dto.distanceM, 10042)
        XCTAssertEqual(dto.avgPaceSecKm, 312)
        XCTAssertEqual(dto.splits?.count, 2)
        XCTAssertEqual(dto.splits?.first?.durationSec, 250)
        XCTAssertEqual(dto.splits?.first?.avgHr, 158)
        XCTAssertNotNil(dto.routePolyline)

        let upload = try FixtureLoader.decode(
            EnduranceTelemetryWorkoutUploadRequest.self, "upsertWorkoutTelemetry_request")
        XCTAssertEqual(upload.id, dto.id)
        XCTAssertNil(upload.workoutId)
    }

    func testReadinessDecode() throws {
        let dto = try FixtureLoader.decode(
            ReadinessCheckinDTO.self, "getReadinessCheckin_response200")
        XCTAssertEqual(dto.date, CalendarDay(year: 2026, month: 12, day: 9))
        XCTAssertEqual(dto.bodyweightKg, 78.4)
        XCTAssertEqual(dto.sleepHours, 7.5)
        XCTAssertEqual(dto.soreness15, 3)
        XCTAssertEqual(dto.energy15, 4)

        let request = try FixtureLoader.decode(
            ReadinessCheckinUpsertRequest.self, "upsertReadinessCheckin_request")
        XCTAssertEqual(request.soreness15, 3)
        XCTAssertEqual(request.energy15, 4)
    }

    func testFeedbackDecode() throws {
        let dto = try FixtureLoader.decode(
            FeedbackItemDTO.self, "getFeedbackItem_response200")
        XCTAssertEqual(dto.category, .ux)
        XCTAssertEqual(dto.status, .open)
        XCTAssertEqual(dto.screenName, "ActiveWorkout")
        XCTAssertEqual(dto.context?["app_version"], .string("0.1.0"))
        XCTAssertEqual(dto.context?["device"], .string("iPhone 17 Pro"))

        let patch = try FixtureLoader.decode(
            FeedbackItemPatchRequest.self, "patchFeedbackItemStatus_request")
        XCTAssertEqual(patch.status, .inProgress)

        let patched = try FixtureLoader.decode(
            FeedbackItemDTO.self, "patchFeedbackItemStatus_response200")
        XCTAssertEqual(patched.status, .inProgress)
    }

    func testShoeDecode() throws {
        let dto = try FixtureLoader.decode(ShoeDTO.self, "getShoe_response200")
        XCTAssertEqual(dto.name, "Nike Pegasus 41")
        XCTAssertEqual(dto.startKm, 0)
        XCTAssertEqual(dto.totalKm, 0)
        XCTAssertNil(dto.retiredAt)

        let request = try FixtureLoader.decode(ShoeUpsertRequest.self, "upsertShoe_request")
        XCTAssertEqual(request.name, "Nike Pegasus 41")
    }

    func testDerivedDecode() throws {
        let suggestion = try FixtureLoader.decode(
            ProgressionSuggestionDTO.self, "getProgressionSuggestion_response200")
        XCTAssertEqual(suggestion.exerciseName, "Bench Press")
        XCTAssertEqual(suggestion.currentWeightKg, 62.5)
        XCTAssertEqual(suggestion.suggestedWeightKg, 60)
        XCTAssertEqual(suggestion.suggestedRepMin, 8)
        XCTAssertFalse(suggestion.rationale.isEmpty)

        let summary = try FixtureLoader.decode(
            WorkoutSummaryDTO.self, "getWorkoutSummary_response200")
        XCTAssertEqual(summary.discipline, .lift)
        XCTAssertEqual(summary.title, "Upper Body Strength")
        XCTAssertEqual(summary.totalVolumeKg, 1240)
        XCTAssertEqual(summary.muscleGroupVolume?.first?.primaryMuscle, "Chest")
        XCTAssertEqual(summary.muscleGroupVolume?.first?.volumeKg, 1080)
        XCTAssertEqual(summary.personalRecords?.first?.metric, "max_weight_kg")
        XCTAssertEqual(summary.estimatedOneRm?.first?.estimated1rmKg, 75)
        XCTAssertNil(summary.totalDistanceM)
        // Absent in the example payload; must decode as nil, not throw.
        XCTAssertNil(summary.e1rm)
        XCTAssertNil(summary.weekMuscleSets)

        let health = try FixtureLoader.decode(HealthStatusDTO.self, "health_up")
        XCTAssertEqual(health.status, "ok")
    }

    func testListAndDeleteFixturesDecode() throws {
        // Every list endpoint returns an array of its response DTO.
        XCTAssertEqual(try FixtureLoader.decode(
            [TrainingBlockDTO].self, "listTrainingBlock_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [WorkoutDTO].self, "listWorkout_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [GymProfileDTO].self, "listGymProfile_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [WorkoutExerciseDTO].self, "listWorkoutExercise_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [WorkoutSetDTO].self, "listWorkoutSet_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [EnduranceStepDTO].self, "listEnduranceStep_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [BrickLegDTO].self, "listBrickLeg_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [EnduranceTelemetryDTO].self, "listEnduranceTelemetry_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [ReadinessCheckinDTO].self, "listReadinessCheckin_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [FeedbackItemDTO].self, "listFeedbackItem_response200").count, 1)
        XCTAssertEqual(try FixtureLoader.decode(
            [ShoeDTO].self, "listShoe_response200").count, 1)

        // Delete responses are tombstones: deleted_at is set.
        let deleted = try FixtureLoader.decode(
            GymProfileDTO.self, "deleteGymProfile_response200")
        XCTAssertNotNil(deleted.deletedAt)
        let deletedShoe = try FixtureLoader.decode(
            ShoeDTO.self, "deleteShoe_response200")
        XCTAssertNotNil(deletedShoe.deletedAt)
    }

    func testEncodingUsesContractKeys() throws {
        let encoder = ToroJSONCoding.makeEncoder()

        let readiness = ReadinessCheckinUpsertRequest(
            id: UUID(), date: CalendarDay(year: 2026, month: 12, day: 9),
            soreness15: 3, energy15: 4,
            clientUpdatedAt: Date(timeIntervalSince1970: 0))
        let readinessJSON = String(data: try encoder.encode(readiness), encoding: .utf8)!
        XCTAssertTrue(readinessJSON.contains("\"soreness_1_5\":3"), readinessJSON)
        XCTAssertTrue(readinessJSON.contains("\"energy_1_5\":4"), readinessJSON)
        XCTAssertFalse(readinessJSON.contains("soreness15"), readinessJSON)

        let oneRM = EstimatedOneRMDTO(
            exerciseId: UUID(), exerciseName: "Bench Press", estimated1rmKg: 75)
        let oneRMJSON = String(data: try encoder.encode(oneRM), encoding: .utf8)!
        XCTAssertTrue(oneRMJSON.contains("\"estimated_1rm_kg\":75"), oneRMJSON)
        XCTAssertTrue(oneRMJSON.contains("\"exercise_id\""), oneRMJSON)

        let workout = WorkoutUpsertRequest(
            id: UUID(), discipline: .swim, title: "Pool", status: .planned,
            swimPaceSecPer100M: 120, clientUpdatedAt: Date(timeIntervalSince1970: 0))
        let workoutJSON = String(data: try encoder.encode(workout), encoding: .utf8)!
        XCTAssertTrue(workoutJSON.contains("\"swim_pace_sec_per_100m\":120"), workoutJSON)
        XCTAssertTrue(workoutJSON.contains("\"workout_exercises\":[]"), workoutJSON)

        let exercise = ExerciseUpsertRequest(
            id: UUID(), name: "Bench Press", primaryMuscle: "Chest",
            videoUrl: nil, isCustom: false,
            clientUpdatedAt: Date(timeIntervalSince1970: 0))
        let exerciseJSON = String(data: try encoder.encode(exercise), encoding: .utf8)!
        XCTAssertFalse(exerciseJSON.contains("video_url"), exerciseJSON)

        let feedback = FeedbackItemUpsertRequest(
            id: UUID(), category: .bug, message: "Broken", status: .open,
            githubIssueUrl: "https://example.com/i/1",
            clientUpdatedAt: Date(timeIntervalSince1970: 0))
        let feedbackJSON = String(data: try encoder.encode(feedback), encoding: .utf8)!
        XCTAssertTrue(feedbackJSON.contains("\"github_issue_url\""), feedbackJSON)
    }

    func testCalendarDayAndDates() throws {
        XCTAssertEqual(CalendarDay(parsing: "2026-12-09"),
                       CalendarDay(year: 2026, month: 12, day: 9))
        XCTAssertNil(CalendarDay(parsing: "2026-13-01"))
        XCTAssertNil(CalendarDay(parsing: "09/12/2026"))
        XCTAssertEqual(CalendarDay(year: 2026, month: 12, day: 9).date,
                       CalendarDay(parsing: "2026-12-09")?.date)
        XCTAssertEqual(ToroJSONCoding.formatRFC3339(Date(timeIntervalSince1970: 0)),
                       "1970-01-01T00:00:00Z")
        let fractional = try XCTUnwrap(
            ToroJSONCoding.parseRFC3339("2026-12-09T09:30:00.123Z")?.timeIntervalSince1970)
        XCTAssertEqual(
            fractional,
            ToroJSONCoding.parseRFC3339("2026-12-09T09:30:00Z")!.timeIntervalSince1970 + 0.123,
            accuracy: 0.001)
    }

    func testJSONValueRoundTrip() throws {
        let value: [String: JSONValue] = [
            "s": .string("x"), "n": .number(1.5), "b": .bool(true),
            "z": .null, "a": .array([.number(1)]), "o": .object(["k": .string("v")]),
        ]
        let data = try ToroJSONCoding.makeEncoder().encode(value)
        let decoded = try ToroJSONCoding.makeDecoder()
            .decode([String: JSONValue].self, from: data)
        XCTAssertEqual(decoded, value)
    }
}
