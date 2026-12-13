import Foundation
import SwiftData
import XCTest
import ToroKit

final class ModelMappingTests: XCTestCase {
    private func makeContext() throws -> ModelContext {
        let container = try ToroSchema.makeContainer(inMemory: true)
        return ModelContext(container)
    }

    private func insertGraph(_ workout: Workout, into context: ModelContext) {
        context.insert(workout)
        for exercise in workout.workoutExercises ?? [] {
            context.insert(exercise)
            for set in exercise.workoutSets ?? [] {
                context.insert(set)
            }
        }
        for step in workout.enduranceSteps ?? [] {
            context.insert(step)
        }
        for leg in workout.brickLegs ?? [] {
            context.insert(leg)
        }
        if let telemetry = workout.telemetry {
            context.insert(telemetry)
        }
    }

    func testWorkoutGraphRoundTrip() throws {
        let dto = try FixtureLoader.decode(WorkoutDTO.self, "getWorkout_response200")
        let context = try makeContext()
        let workout = Workout(dto: dto)
        insertGraph(workout, into: context)
        try context.save()

        let id = dto.id
        let descriptor = FetchDescriptor<Workout>(predicate: #Predicate { $0.id == id })
        let fetched = try XCTUnwrap(try context.fetch(descriptor).first)
        XCTAssertEqual(fetched.title, "Upper Body Strength")
        XCTAssertEqual(fetched.scheduledDay, CalendarDay(year: 2026, month: 12, day: 9))
        XCTAssertEqual(fetched.workoutExercises?.count, 2)
        XCTAssertEqual(fetched.enduranceSteps?.count, 0)

        let roundTripped = fetched.dto
        XCTAssertEqual(roundTripped.id, dto.id)
        XCTAssertEqual(roundTripped.workoutExercises.count, 2)
        XCTAssertEqual(roundTripped.workoutExercises.first?.workoutSets.count, 4)
        XCTAssertEqual(roundTripped.workoutExercises.first?.workoutSets[1].weightKg, 60)
        XCTAssertEqual(roundTripped.workoutExercises.first?.workoutSets[3].weightKg, 62.5)
        XCTAssertEqual(roundTripped.createdAt, dto.createdAt)
        XCTAssertEqual(roundTripped.clientUpdatedAt, dto.clientUpdatedAt)
        XCTAssertNil(roundTripped.deletedAt)

        // Upsert request from the model carries the nested children.
        let request = fetched.upsertRequest()
        XCTAssertEqual(request.workoutExercises.count, 2)
        XCTAssertEqual(request.workoutExercises.first?.workoutSets.count, 4)
        XCTAssertEqual(request.brickLegs?.count, 0)
    }

    func testCoreModelsRoundTrip() throws {
        let context = try makeContext()

        let blockDTO = try FixtureLoader.decode(
            TrainingBlockDTO.self, "getTrainingBlock_response200")
        context.insert(TrainingBlock(dto: blockDTO))

        let exerciseDTO = try FixtureLoader.decode(
            ExerciseDTO.self, "getExercise_response200")
        context.insert(Exercise(dto: exerciseDTO))

        let gymDTO = try FixtureLoader.decode(
            GymProfileDTO.self, "getGymProfile_response200")
        context.insert(GymProfile(dto: gymDTO))

        let shoeDTO = try FixtureLoader.decode(ShoeDTO.self, "getShoe_response200")
        context.insert(Shoe(dto: shoeDTO))

        let readinessDTO = try FixtureLoader.decode(
            ReadinessCheckinDTO.self, "getReadinessCheckin_response200")
        context.insert(ReadinessCheckin(dto: readinessDTO))

        let feedbackDTO = try FixtureLoader.decode(
            FeedbackItemDTO.self, "getFeedbackItem_response200")
        context.insert(FeedbackItem(dto: feedbackDTO))

        let telemetryDTO = try FixtureLoader.decode(
            EnduranceTelemetryDTO.self, "getEnduranceTelemetry_response200")
        context.insert(EnduranceTelemetry(dto: telemetryDTO))

        let padelDTO = try FixtureLoader.decode(
            PadelMatchDTO.self, "getPadelMatch_response200")
        context.insert(PadelMatch(dto: padelDTO))
        try context.save()

        let block = try XCTUnwrap(try context.fetch(FetchDescriptor<TrainingBlock>()).first)
        XCTAssertEqual(block.dto.name, blockDTO.name)
        XCTAssertEqual(block.dto.startDate, blockDTO.startDate)
        XCTAssertEqual(block.dto.status, .active)

        let exercise = try XCTUnwrap(try context.fetch(FetchDescriptor<Exercise>()).first)
        XCTAssertEqual(exercise.dto.secondaryMuscles, exerciseDTO.secondaryMuscles ?? [])
        XCTAssertEqual(exercise.dto.isCustom, false)

        let gym = try XCTUnwrap(try context.fetch(FetchDescriptor<GymProfile>()).first)
        XCTAssertEqual(gym.dto.equipment, gymDTO.equipment)

        let shoe = try XCTUnwrap(try context.fetch(FetchDescriptor<Shoe>()).first)
        XCTAssertEqual(shoe.dto.totalKm, shoeDTO.totalKm)

        let readiness = try XCTUnwrap(
            try context.fetch(FetchDescriptor<ReadinessCheckin>()).first)
        XCTAssertEqual(readiness.dto.date, readinessDTO.date)
        XCTAssertEqual(readiness.dto.soreness15, 3)
        XCTAssertEqual(readiness.dto.updatedAt, readinessDTO.updatedAt)

        let feedback = try XCTUnwrap(try context.fetch(FetchDescriptor<FeedbackItem>()).first)
        XCTAssertEqual(feedback.dto.context?["device"], .string("iPhone 17 Pro"))
        XCTAssertEqual(feedback.dto.status, .open)

        let telemetry = try XCTUnwrap(
            try context.fetch(FetchDescriptor<EnduranceTelemetry>()).first)
        XCTAssertEqual(telemetry.dto.splits?.count, 2)
        XCTAssertEqual(telemetry.dto.splits?.last?.avgHr, 161)

        let padel = try XCTUnwrap(
            try context.fetch(FetchDescriptor<PadelMatch>()).first)
        XCTAssertEqual(padel.dto.playedDate, padelDTO.playedDate)
        XCTAssertEqual(padel.dto.status, .completed)
        XCTAssertEqual(padel.dto.opponentNames, ["Sam", "Jo"])
        XCTAssertEqual(padel.dto.result, .won)
        XCTAssertEqual(padel.dto.rpe, 8)
        XCTAssertEqual(padel.upsertRequest().id, padelDTO.id)
    }

    func testApplyUpdatesExistingInstance() throws {
        var dto = try FixtureLoader.decode(ExerciseDTO.self, "getExercise_response200")
        let exercise = Exercise(dto: dto)
        dto.name = "Incline Bench Press"
        dto.clientUpdatedAt = Date(timeIntervalSince1970: 1_800_000_000)
        exercise.apply(dto: dto)
        XCTAssertEqual(exercise.name, "Incline Bench Press")
        XCTAssertEqual(exercise.dto.clientUpdatedAt, dto.clientUpdatedAt)
        XCTAssertEqual(exercise.upsertRequest().name, "Incline Bench Press")
    }

    func testWorkoutApplyReconcilesChildrenById() throws {
        let dto = try FixtureLoader.decode(WorkoutDTO.self, "getWorkout_response200")
        let workout = Workout(dto: dto)
        let originalExercise = workout.workoutExercises?.first

        var updated = dto
        updated.title = "Upper Body Strength (updated)"
        updated.workoutExercises = Array(dto.workoutExercises.dropFirst())
        workout.apply(dto: updated)

        XCTAssertEqual(workout.title, "Upper Body Strength (updated)")
        XCTAssertEqual(workout.workoutExercises?.count, 1)
        XCTAssertEqual(workout.workoutExercises?.first?.id,
                       dto.workoutExercises.last?.id)
        XCTAssertNotEqual(workout.workoutExercises?.first?.id, originalExercise?.id)
    }

    func testStandaloneChildRoundTrip() throws {
        let context = try makeContext()
        let stepDTO = try FixtureLoader.decode(
            EnduranceStepDTO.self, "getEnduranceStep_response200")
        context.insert(EnduranceStepRecord(dto: stepDTO))
        let legDTO = try FixtureLoader.decode(BrickLegDTO.self, "getBrickLeg_response200")
        context.insert(BrickLeg(dto: legDTO))
        let setDTO = try FixtureLoader.decode(WorkoutSetDTO.self, "getWorkoutSet_response200")
        context.insert(WorkoutSet(dto: setDTO))
        try context.save()

        let step = try XCTUnwrap(try context.fetch(FetchDescriptor<EnduranceStepRecord>()).first)
        XCTAssertEqual(step.dto.paceMinSecKm, 240)
        XCTAssertEqual(step.dto.workoutId, stepDTO.workoutId)

        let leg = try XCTUnwrap(try context.fetch(FetchDescriptor<BrickLeg>()).first)
        XCTAssertEqual(leg.dto.discipline, .run)

        let set = try XCTUnwrap(try context.fetch(FetchDescriptor<WorkoutSet>()).first)
        XCTAssertEqual(set.dto.setType, .working)
        XCTAssertEqual(set.dto.workoutExerciseId, setDTO.workoutExerciseId)
    }

    func testLocallyCreatedModelSyncFieldsDefaultToClientTime() throws {
        let at = Date(timeIntervalSince1970: 1_800_000_000)
        let exercise = Exercise(
            id: UUID(), name: "New", primaryMuscle: "Back", isCustom: true,
            clientUpdatedAt: at)
        XCTAssertEqual(exercise.createdAt, at)
        XCTAssertEqual(exercise.updatedAt, at)
        XCTAssertNil(exercise.deletedAt)
    }
}
