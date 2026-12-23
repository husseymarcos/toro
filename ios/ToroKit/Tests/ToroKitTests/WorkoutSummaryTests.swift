import Foundation
import XCTest
import ToroKit

/// `#38` local post-workout summary: the offline mirror of the
/// backend summary service (#32). These tests pin the shared rules
/// (countable sets, weighted muscle sets, Epley estimates, records
/// versus strictly earlier history, ISO-week sets) so the phone
/// renders the server's numbers with no signal.
final class WorkoutSummaryTests: XCTestCase {
    // MARK: - Builders

    private func uuid(_ n: Int) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-4000-8000-%012d", n))!
    }

    private func utcDate(_ year: Int, _ month: Int, _ day: Int, _ hour: Int = 10) -> Date {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        return calendar.date(from: DateComponents(
            year: year, month: month, day: day, hour: hour))!
    }

    private func set(
        _ n: Int, index: Int, type: SetType = .working,
        weight: Double? = nil, reps: Int? = nil,
        completed: Bool = true, deleted: Bool = false, at time: Date
    ) -> WorkoutSetDTO {
        WorkoutSetDTO(
            id: uuid(n), workoutExerciseId: uuid(900 + n), setIndex: index,
            setType: type, weightKg: weight, reps: reps,
            completedAt: completed ? time : nil,
            createdAt: time, updatedAt: time,
            deletedAt: deleted ? time : nil, clientUpdatedAt: time)
    }

    private func slot(
        _ n: Int, workoutId: UUID, exerciseId: UUID,
        sets: [WorkoutSetDTO], at time: Date
    ) -> WorkoutExerciseDTO {
        WorkoutExerciseDTO(
            id: uuid(n), workoutId: workoutId, exerciseId: exerciseId,
            orderIndex: 0, workoutSets: sets,
            createdAt: time, updatedAt: time, clientUpdatedAt: time)
    }

    private func exercise(
        _ n: Int, name: String, primary: String, secondaries: [String]? = nil,
        deleted: Bool = false, at time: Date
    ) -> ExerciseDTO {
        ExerciseDTO(
            id: uuid(n), name: name, primaryMuscle: primary,
            secondaryMuscles: secondaries, isCustom: false,
            createdAt: time, updatedAt: time,
            deletedAt: deleted ? time : nil, clientUpdatedAt: time)
    }

    private func workout(
        _ n: Int, started: Date, ended: Date? = nil, deleted: Bool = false,
        slots: [WorkoutExerciseDTO], at time: Date,
        scheduled: CalendarDay? = nil
    ) -> WorkoutDTO {
        WorkoutDTO(
            id: uuid(n), discipline: .lift, title: "Lift \(n)",
            scheduledDate: scheduled, status: .completed,
            startedAt: started, endedAt: ended ?? started.addingTimeInterval(3600),
            durationSec: 3600, workoutExercises: slots,
            createdAt: time, updatedAt: time,
            deletedAt: deleted ? time : nil, clientUpdatedAt: time)
    }

    private func summary(
        workoutId: UUID, workouts: [WorkoutDTO], exercises: [ExerciseDTO]
    ) -> WorkoutSummaryDTO {
        let result = WorkoutSummaryCalculator.localSummary(
            workoutId: workoutId, workouts: workouts, exercises: exercises)
        return try! XCTUnwrap(result)
    }

    // MARK: - Countable sets

    func testCountsOnlyCompletedWorkingSets() throws {
        let t = utcDate(2026, 12, 23)
        let bench = exercise(51, name: "Bench Press", primary: "Chest", at: t)
        let target = workout(53, started: t, slots: [
            slot(61, workoutId: uuid(53), exerciseId: uuid(51), sets: [
                set(1, index: 0, type: .warmup, weight: 60, reps: 8, at: t),
                set(2, index: 1, weight: 100, reps: 5, at: t),
                set(3, index: 2, weight: 110, reps: 3, completed: false, at: t),
                set(4, index: 3, weight: 120, reps: 2, deleted: true, at: t),
                set(5, index: 4, reps: 10, at: t), // bodyweight: counts, no load
            ], at: t),
        ], at: t)

        let result = summary(
            workoutId: uuid(53), workouts: [target], exercises: [bench])

        XCTAssertEqual(result.totalVolumeKg, 500)
        XCTAssertEqual(result.muscleSets?["Chest"], 2)
    }

    // MARK: - Weighted sets and Epley

    func testWeightedMuscleSetsAndEpleyEstimate() throws {
        let t = utcDate(2026, 12, 23)
        let bench = exercise(
            51, name: "Bench Press", primary: "Chest",
            secondaries: ["Triceps", "Shoulders", "Chest", "Triceps"], at: t)
        let target = workout(53, started: t, slots: [
            slot(61, workoutId: uuid(53), exerciseId: uuid(51), sets: [
                set(1, index: 0, weight: 100, reps: 5, at: t),
                set(2, index: 1, weight: 100, reps: 5, at: t),
            ], at: t),
        ], at: t)

        let result = summary(
            workoutId: uuid(53), workouts: [target], exercises: [bench])

        XCTAssertEqual(result.muscleSets?["Chest"], 2)
        XCTAssertEqual(result.muscleSets?["Triceps"], 1)
        XCTAssertEqual(result.muscleSets?["Shoulders"], 1)
        let estimate = try XCTUnwrap(result.estimatedOneRm?.first)
        XCTAssertEqual(estimate.exerciseName, "Bench Press")
        XCTAssertEqual(estimate.estimated1rmKg, 100 * (1 + 5.0 / 30), accuracy: 0.001)
    }

    // MARK: - Records

    func testPersonalRecordsAgainstPriorHistory() throws {
        let priorDay = utcDate(2026, 12, 16)
        let today = utcDate(2026, 12, 23)
        let bench = exercise(51, name: "Bench Press", primary: "Chest", at: today)
        let squat = exercise(52, name: "Squat", primary: "Quadriceps", at: today)

        let prior = workout(52, started: priorDay, slots: [
            slot(61, workoutId: uuid(52), exerciseId: uuid(51), sets: [
                set(1, index: 0, weight: 100, reps: 5, at: priorDay),
            ], at: priorDay),
            slot(62, workoutId: uuid(52), exerciseId: uuid(52), sets: [
                set(2, index: 0, weight: 140, reps: 5, at: priorDay),
                set(3, index: 1, weight: 140, reps: 5, at: priorDay),
            ], at: priorDay),
        ], at: priorDay)

        let target = workout(53, started: today, slots: [
            slot(63, workoutId: uuid(53), exerciseId: uuid(51), sets: [
                set(4, index: 0, weight: 105, reps: 6, at: today),
                set(5, index: 1, weight: 105, reps: 5, at: today),
            ], at: today),
            slot(64, workoutId: uuid(53), exerciseId: uuid(52), sets: [
                set(6, index: 0, weight: 140, reps: 5, at: today),
                set(7, index: 1, weight: 140, reps: 5, at: today),
            ], at: today),
        ], at: today)

        let result = summary(
            workoutId: uuid(53), workouts: [prior, target], exercises: [bench, squat])

        let prs = result.personalRecords ?? []
        let benchPRs = prs.filter { $0.exerciseId == uuid(51) }
        XCTAssertEqual(
            Set(benchPRs.map(\.metric)),
            ["max_weight_kg", "estimated_one_rm_kg", "total_volume_kg", "max_reps_at_weight"])
        XCTAssertEqual(
            benchPRs.first { $0.metric == "max_weight_kg" }?.value, 105)
        XCTAssertEqual(
            try XCTUnwrap(benchPRs.first { $0.metric == "estimated_one_rm_kg" }?.value),
            105 * (1 + 6.0 / 30), accuracy: 0.001)
        XCTAssertEqual(
            benchPRs.first { $0.metric == "total_volume_kg" }?.value, 1155)
        let repsPR = benchPRs.first { $0.metric == "max_reps_at_weight" }
        XCTAssertEqual(repsPR?.value, 6)
        XCTAssertEqual(repsPR?.weightKg, 105)
        // Squat matched prior exactly: a record must be strict.
        XCTAssertTrue(prs.allSatisfy { $0.exerciseId != uuid(52) })
    }

    func testLaterAndDeletedHistoryNeverBlocksARecord() throws {
        let priorDay = utcDate(2026, 12, 16)
        let today = utcDate(2026, 12, 23)
        let laterDay = utcDate(2026, 12, 30)
        let bench = exercise(51, name: "Bench Press", primary: "Chest", at: today)

        func benchWorkout(_ n: Int, _ day: Date, weight: Double, deleted: Bool = false) -> WorkoutDTO {
            workout(n, started: day, deleted: deleted, slots: [
                slot(600 + n, workoutId: uuid(n), exerciseId: uuid(51), sets: [
                    set(100 + n, index: 0, weight: weight, reps: 5, at: day),
                ], at: day),
            ], at: day)
        }

        let deletedPrior = benchWorkout(52, priorDay, weight: 200, deleted: true)
        let target = benchWorkout(53, today, weight: 105)
        let later = benchWorkout(54, laterDay, weight: 300)

        let result = summary(
            workoutId: uuid(53),
            workouts: [deletedPrior, target, later],
            exercises: [bench])

        XCTAssertEqual(
            result.personalRecords?.first { $0.metric == "max_weight_kg" }?.value, 105)
    }

    func testDeletedExerciseContributesNothing() throws {
        let t = utcDate(2026, 12, 23)
        let bench = exercise(51, name: "Bench Press", primary: "Chest", at: t)
        let retired = exercise(52, name: "Old Lift", primary: "Lats", deleted: true, at: t)
        let target = workout(53, started: t, slots: [
            slot(61, workoutId: uuid(53), exerciseId: uuid(51), sets: [
                set(1, index: 0, weight: 100, reps: 5, at: t),
            ], at: t),
            slot(62, workoutId: uuid(53), exerciseId: uuid(52), sets: [
                set(2, index: 0, weight: 80, reps: 8, at: t),
            ], at: t),
        ], at: t)

        let result = summary(
            workoutId: uuid(53), workouts: [target], exercises: [bench, retired])

        XCTAssertEqual(result.totalVolumeKg, 500)
        XCTAssertNil(result.muscleSets?["Lats"])
    }

    // MARK: - ISO week

    func testWeekMuscleSetsSumTheISOWeekOnly() throws {
        // 2026-12-21 is the Monday of the ISO week containing
        // Wednesday 2026-12-23; 2026-12-14 is the prior Monday.
        let monday = utcDate(2026, 12, 21)
        let wednesday = utcDate(2026, 12, 23)
        let lastMonday = utcDate(2026, 12, 14)
        let bench = exercise(
            51, name: "Bench Press", primary: "Chest",
            secondaries: ["Triceps"], at: wednesday)

        func lift(_ n: Int, _ day: Date, sets: Int) -> WorkoutDTO {
            workout(n, started: day, slots: [
                slot(600 + n, workoutId: uuid(n), exerciseId: uuid(51), sets: (0..<sets).map {
                    set(100 * n + $0, index: $0, weight: 100, reps: 5, at: day)
                }, at: day),
            ], at: day)
        }

        let result = summary(
            workoutId: uuid(53),
            workouts: [lift(52, lastMonday, sets: 4), lift(54, monday, sets: 2), lift(53, wednesday, sets: 3)],
            exercises: [bench])

        XCTAssertEqual(result.muscleSets?["Chest"], 3)
        XCTAssertEqual(result.weekMuscleSets?["Chest"], 5)
        XCTAssertEqual(result.weekMuscleSets?["Triceps"], 2.5)
    }

    // MARK: - Edges

    func testUnknownWorkoutReturnsNil() {
        let t = utcDate(2026, 12, 23)
        XCTAssertNil(WorkoutSummaryCalculator.localSummary(
            workoutId: uuid(99), workouts: [], exercises: []))
        _ = t
    }

}
