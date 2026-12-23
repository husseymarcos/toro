import Foundation
import XCTest
import ToroKit

/// `#37` Swift port of the backend auto-progression rules: the
/// same shared case table (`Fixtures/progression-cases.json`) as
/// the Go service tests, plus the logger's offline path from
/// cached DTO history. A rule edit must keep both suites green
/// against the one fixture.
final class ProgressionTests: XCTestCase {
    private struct FixtureFile: Decodable {
        let cases: [FixtureCase]
    }

    private struct FixtureCase: Decodable {
        let name: String
        let prescription: FixturePrescription
        let history: [FixtureSet]
        let expected: FixtureExpected
    }

    private struct FixturePrescription: Decodable {
        let repMin: Int
        let repMax: Int
        let targetRir: Double?
        let equipment: String

        enum CodingKeys: String, CodingKey {
            case repMin = "rep_min"
            case repMax = "rep_max"
            case targetRir = "target_rir"
            case equipment
        }
    }

    private struct FixtureSet: Decodable {
        let setType: String
        let weightKg: Double?
        let reps: Int?
        let rir: Double?

        enum CodingKeys: String, CodingKey {
            case setType = "set_type"
            case weightKg = "weight_kg"
            case reps, rir
        }
    }

    private struct FixtureExpected: Decodable {
        let weightKg: Double?
        let repMin: Int
        let repMax: Int
        let targetRir: Double
        let currentWeightKg: Double?
        let currentReps: Int?
        let hasHistory: Bool
        let reason: String

        enum CodingKeys: String, CodingKey {
            case weightKg = "weight_kg"
            case repMin = "rep_min"
            case repMax = "rep_max"
            case targetRir = "target_rir"
            case currentWeightKg = "current_weight_kg"
            case currentReps = "current_reps"
            case hasHistory = "has_history"
            case reason
        }
    }

    private func loadFixture() throws -> [FixtureCase] {
        let foundURL = Bundle.module.url(
            forResource: "progression-cases", withExtension: "json",
            subdirectory: "Fixtures")
            ?? Bundle.module.url(
                forResource: "progression-cases", withExtension: "json")
        let url = try XCTUnwrap(foundURL)
        let data = try Data(contentsOf: url)
        return try JSONDecoder().decode(FixtureFile.self, from: data).cases
    }

    func testSharedFixtureCases() throws {
        let cases = try loadFixture()
        XCTAssertFalse(cases.isEmpty)
        for fixture in cases {
            let prescription = Progression.Prescription(
                repMin: fixture.prescription.repMin,
                repMax: fixture.prescription.repMax,
                targetRIR: fixture.prescription.targetRir,
                equipment: fixture.prescription.equipment)
            let history = fixture.history.map {
                Progression.HistorySet(
                    setType: $0.setType, weightKg: $0.weightKg,
                    reps: $0.reps, rir: $0.rir)
            }
            let got = Progression.suggest(
                history: history, prescription: prescription)
            let want = fixture.expected
            XCTAssertEqual(got.weightKg, want.weightKg, fixture.name)
            XCTAssertEqual(got.repMin, want.repMin, fixture.name)
            XCTAssertEqual(got.repMax, want.repMax, fixture.name)
            XCTAssertEqual(got.targetRIR, want.targetRir, fixture.name)
            XCTAssertEqual(
                got.currentWeightKg, want.currentWeightKg, fixture.name)
            XCTAssertEqual(got.currentReps, want.currentReps, fixture.name)
            XCTAssertEqual(got.hasHistory, want.hasHistory, fixture.name)
            XCTAssertEqual(got.reason, want.reason, fixture.name)
        }
    }

    // MARK: - Offline logger path (pure DTOs, no network)

    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func uuid(_ n: Int) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-0000-0000-%012d", n))!
    }

    private func cachedWorkout() -> WorkoutDTO {
        let exerciseId = uuid(900)
        func set(_ n: Int, index: Int) -> WorkoutSetDTO {
            WorkoutSetDTO(
                id: uuid(n), workoutExerciseId: uuid(101), setIndex: index,
                setType: .working, weightKg: 60, reps: 8, rir: 1,
                completedAt: t0, createdAt: t0, updatedAt: t0,
                clientUpdatedAt: t0)
        }
        let slot = WorkoutExerciseDTO(
            id: uuid(101), workoutId: uuid(1), exerciseId: exerciseId,
            orderIndex: 0, targetRepMin: 6, targetRepMax: 8, targetRir: 1,
            workoutSets: [set(1001, index: 0), set(1002, index: 1)],
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        // Back-off slot in the same session: history combines slots.
        // Its set sits below the rep ceiling and has no
        // `completedAt` stamp (the backend still counts it), so
        // dropping this slot would wrongly load up.
        let backOff = WorkoutExerciseDTO(
            id: uuid(102), workoutId: uuid(1), exerciseId: exerciseId,
            orderIndex: 1, workoutSets: [
                WorkoutSetDTO(
                    id: uuid(1003), workoutExerciseId: uuid(102), setIndex: 0,
                    setType: .working, weightKg: 50, reps: 6, rir: 1,
                    createdAt: t0, updatedAt: t0,
                    clientUpdatedAt: t0),
            ],
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        return WorkoutDTO(
            id: uuid(1), discipline: .lift, title: "Lift",
            status: .completed, startedAt: t0, endedAt: t0,
            workoutExercises: [slot, backOff], createdAt: t0, updatedAt: t0,
            clientUpdatedAt: t0)
    }

    /// Newer completed session with only a warm-up: it must not
    /// hide the older performed session (backend session selection).
    private func warmupOnlyWorkout() -> WorkoutDTO {
        let later = t0.addingTimeInterval(100)
        let slot = WorkoutExerciseDTO(
            id: uuid(301), workoutId: uuid(3), exerciseId: uuid(900),
            orderIndex: 0, targetRepMin: 6, targetRepMax: 8, targetRir: 1,
            workoutSets: [
                WorkoutSetDTO(
                    id: uuid(3001), workoutExerciseId: uuid(301), setIndex: 0,
                    setType: .warmup, weightKg: 100, reps: 12, rir: 0,
                    completedAt: later, createdAt: later, updatedAt: later,
                    clientUpdatedAt: later),
            ],
            createdAt: later, updatedAt: later, clientUpdatedAt: later)
        return WorkoutDTO(
            id: uuid(3), discipline: .lift, title: "Lift",
            status: .completed, startedAt: later, endedAt: later,
            workoutExercises: [slot], createdAt: later, updatedAt: later,
            clientUpdatedAt: later)
    }

    private func currentSlot(
        repMin: Int? = nil, repMax: Int? = nil, rir: Double? = nil
    ) -> WorkoutExerciseDTO {
        WorkoutExerciseDTO(
            id: uuid(201), workoutId: uuid(2), exerciseId: uuid(900),
            orderIndex: 0, targetRepMin: repMin, targetRepMax: repMax,
            targetRir: rir, workoutSets: [],
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
    }

    func testOfflineSuggestionFromCachedHistory() {
        // Session selection mirrors the backend: the newer
        // warm-up-only session is skipped, both slots of the older
        // performed session count as history, and that session's
        // prescription (6-8 @ RIR 1) grades the sets — not the
        // upcoming slot's 8-12 @ RIR 2. The back-off set (50x6)
        // missed the ceiling, so the load holds at 60 kg.
        let suggestion = WorkoutLogging.progressionSuggestion(
            exerciseId: uuid(900), excludingWorkoutId: uuid(2),
            currentExercise: currentSlot(repMin: 8, repMax: 12, rir: 2),
            equipment: "barbell",
            workouts: [warmupOnlyWorkout(), cachedWorkout()])
        XCTAssertEqual(suggestion.weightKg, 60)
        XCTAssertEqual(suggestion.repMin, 8)
        XCTAssertEqual(suggestion.repMax, 8)
        XCTAssertEqual(suggestion.targetRIR, 1)
        XCTAssertEqual(suggestion.currentWeightKg, 60)
        XCTAssertEqual(suggestion.currentReps, 8)
        XCTAssertTrue(suggestion.hasHistory)
        XCTAssertEqual(
            WorkoutLogging.targetSummary(suggestion: suggestion),
            "60 kg · 8 reps · RIR 1")
    }

    /// One performed session: a 6-8 @ RIR 1 slot with a single
    /// top-of-range working set at `weight`.
    private func performedWorkout(
        id: Int, started: Date, ended: Date, weight: Double,
        status: WorkoutStatus = .completed
    ) -> WorkoutDTO {
        let slotId = uuid(id * 100 + 1)
        let slot = WorkoutExerciseDTO(
            id: slotId, workoutId: uuid(id), exerciseId: uuid(900),
            orderIndex: 0, targetRepMin: 6, targetRepMax: 8, targetRir: 1,
            workoutSets: [
                WorkoutSetDTO(
                    id: uuid(id * 100 + 2), workoutExerciseId: slotId,
                    setIndex: 0, setType: .working, weightKg: weight,
                    reps: 8, rir: 1, completedAt: started,
                    createdAt: started, updatedAt: started,
                    clientUpdatedAt: started),
            ],
            createdAt: started, updatedAt: started, clientUpdatedAt: started)
        return WorkoutDTO(
            id: uuid(id), discipline: .lift, title: "Lift",
            status: status, startedAt: started, endedAt: ended,
            workoutExercises: [slot], createdAt: started, updatedAt: started,
            clientUpdatedAt: started)
    }

    func testOfflineSuggestionOrdersSessionsByStartTime() {
        // Backend order uses actual start time first: the session
        // that started later wins even though the other ended later.
        let earlierStartLateEnd = performedWorkout(
            id: 11, started: t0, ended: t0.addingTimeInterval(1000),
            weight: 60)
        let laterStartEarlyEnd = performedWorkout(
            id: 12, started: t0.addingTimeInterval(10),
            ended: t0.addingTimeInterval(20), weight: 40)
        let suggestion = WorkoutLogging.progressionSuggestion(
            exerciseId: uuid(900), excludingWorkoutId: uuid(2),
            currentExercise: currentSlot(repMin: 8, repMax: 12, rir: 2),
            equipment: "barbell",
            workouts: [earlierStartLateEnd, laterStartEarlyEnd])
        XCTAssertEqual(suggestion.currentWeightKg, 40)
        XCTAssertEqual(
            WorkoutLogging.targetSummary(suggestion: suggestion),
            "42.5 kg · 6 reps · RIR 1")
    }

    func testOfflineSuggestionCountsPlannedSessionWithLoggedReps() {
        // The backend store accepts any status as history; a
        // newer planned session with logged working reps wins
        // over an older completed one.
        let planned = performedWorkout(
            id: 31, started: t0.addingTimeInterval(500),
            ended: t0.addingTimeInterval(600), weight: 45,
            status: .planned)
        let completed = performedWorkout(
            id: 32, started: t0, ended: t0.addingTimeInterval(10),
            weight: 60)
        let suggestion = WorkoutLogging.progressionSuggestion(
            exerciseId: uuid(900), excludingWorkoutId: uuid(2),
            currentExercise: currentSlot(repMin: 8, repMax: 12, rir: 2),
            equipment: "barbell",
            workouts: [completed, planned])
        XCTAssertEqual(suggestion.currentWeightKg, 45)
        XCTAssertEqual(
            WorkoutLogging.targetSummary(suggestion: suggestion),
            "47.5 kg · 6 reps · RIR 1")
    }

    func testOfflineSuggestionBreaksSlotTiesBySlotId() {
        // Slots sharing an order index are ordered by slot id
        // (backend tiebreak), so the smaller-id slot's 6-8
        // prescription grades the sets even when the cached
        // array lists the 6-12 slot first.
        func tiedSlot(id: Int, repMax: Int) -> WorkoutExerciseDTO {
            WorkoutExerciseDTO(
                id: uuid(id), workoutId: uuid(21), exerciseId: uuid(900),
                orderIndex: 0, targetRepMin: 6, targetRepMax: repMax,
                targetRir: 1,
                workoutSets: [
                    WorkoutSetDTO(
                        id: uuid(id + 1000), workoutExerciseId: uuid(id),
                        setIndex: 0, setType: .working, weightKg: 60,
                        reps: 8, rir: 1, completedAt: t0,
                        createdAt: t0, updatedAt: t0, clientUpdatedAt: t0),
                ],
                createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        }
        let workout = WorkoutDTO(
            id: uuid(21), discipline: .lift, title: "Lift",
            status: .completed, startedAt: t0, endedAt: t0,
            workoutExercises: [tiedSlot(id: 903, repMax: 12),
                               tiedSlot(id: 902, repMax: 8)],
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        let suggestion = WorkoutLogging.progressionSuggestion(
            exerciseId: uuid(900), excludingWorkoutId: uuid(2),
            currentExercise: currentSlot(repMin: 8, repMax: 12, rir: 2),
            equipment: "barbell", workouts: [workout])
        XCTAssertEqual(
            WorkoutLogging.targetSummary(suggestion: suggestion),
            "62.5 kg · 6 reps · RIR 1")
    }

    func testOfflineSuggestionWithoutHistoryUsesCurrentSlot() {
        let suggestion = WorkoutLogging.progressionSuggestion(
            exerciseId: uuid(900), excludingWorkoutId: uuid(2),
            currentExercise: currentSlot(repMin: 6, repMax: 8, rir: 1),
            equipment: "barbell", workouts: [])
        XCTAssertNil(suggestion.weightKg)
        XCTAssertEqual(suggestion.repMin, 6)
        XCTAssertEqual(suggestion.repMax, 8)
        XCTAssertFalse(suggestion.hasHistory)
        XCTAssertEqual(
            WorkoutLogging.targetSummary(suggestion: suggestion),
            "6–8 reps · RIR 1")
    }
}
