import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Failure injected inside a commit closure to prove rollback.
private enum CommitProbeError: Error {
    case boom
}

/// The atomic local-write commit seam (`AtomicCommit` /
/// `SyncEngine.commit`) and every flow migrated behind it:
/// row + outbox writes land in ONE save or roll back together,
/// `pendingCount` refreshes without caller choreography, and
/// views/loggers/stores never touch `OutboxWrite`, rollback, or
/// count refreshes themselves.
@MainActor
final class AtomicCommitTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private let day = CalendarDay(year: 2026, month: 12, day: 10)

    // MARK: - Helpers

    private func makeContainer() throws -> ModelContainer {
        try ToroSchema.makeContainer(inMemory: true)
    }

    private func makeEngine(
        container: ModelContainer, api: FakeToroAPI,
        connectivity: FakeConnectivity, clock: FakeClock
    ) -> SyncEngine {
        SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { clock.now }, backoffBase: 1, backoffMax: 60,
            sleeper: { _ in }
        )
    }

    private func exerciseDTO(
        id: UUID = UUID(), name: String, at time: Date
    ) -> ExerciseDTO {
        ExerciseDTO(
            id: id, name: name, primaryMuscle: "Chest",
            secondaryMuscles: [], isCustom: false,
            createdAt: time, updatedAt: time, clientUpdatedAt: time)
    }

    private func fetch<T: PersistentModel>(
        _ type: T.Type, in container: ModelContainer
    ) throws -> [T] {
        try ModelContext(container).fetch(FetchDescriptor<T>())
    }

    private func waitUntil(
        _ condition: @MainActor () -> Bool
    ) async throws {
        for _ in 0..<200 {
            if condition() { return }
            try await Task.sleep(for: .milliseconds(10))
        }
        XCTFail("Condition not met within timeout")
    }

    // MARK: - Seam mechanics

    func testCommitLandsRowAndEntryTogetherAndRefreshesCount() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let engine = makeEngine(
            container: container, api: api, connectivity: connectivity,
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let dto = exerciseDTO(name: "Bench", at: t0)

        try engine.commit(in: context) { context, stager in
            context.insert(Exercise(dto: dto))
            try stager.upsert(dto)
        }

        XCTAssertEqual(try fetch(Exercise.self, in: container).map(\.id), [dto.id])
        XCTAssertEqual(try fetch(OutboxEntry.self, in: container).count, 1)
        XCTAssertEqual(engine.pendingCount, 1, "Count refreshed by the commit itself")

        connectivity.setOnline(true)
        await engine.syncNow()
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(api.serverRow(ExerciseDTO.self, id: dto.id)?.name, "Bench")
    }

    func testCommitRollsBackRowAndEntryWhenMutationThrowsAfterStaging() throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let dto = exerciseDTO(name: "Doomed", at: t0)

        XCTAssertThrowsError(
            try engine.commit(in: context) { context, stager in
                context.insert(Exercise(dto: dto))
                try stager.upsert(dto)
                throw CommitProbeError.boom
            }
        ) { error in
            XCTAssertTrue(error is CommitProbeError)
        }
        XCTAssertTrue(try fetch(Exercise.self, in: container).isEmpty)
        XCTAssertTrue(
            try fetch(OutboxEntry.self, in: container).isEmpty,
            "Staged entry must roll back with the row")
        XCTAssertEqual(engine.pendingCount, 0)

        // The same context stays usable after the rollback.
        try engine.commit(in: context) { context, stager in
            context.insert(Exercise(dto: dto))
            try stager.upsert(dto)
        }
        XCTAssertEqual(try fetch(Exercise.self, in: container).count, 1)
        XCTAssertEqual(engine.pendingCount, 1)
    }

    func testCommitFailureLeavesPreviouslyCommittedDataAndCountIntact() throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let kept = exerciseDTO(name: "Kept", at: t0)
        try engine.commit(in: context) { context, stager in
            context.insert(Exercise(dto: kept))
            try stager.upsert(kept)
        }

        let doomed = exerciseDTO(name: "Doomed", at: t0.addingTimeInterval(60))
        XCTAssertThrowsError(
            try engine.commit(in: context) { context, _ in
                context.insert(Exercise(dto: doomed))
                throw CommitProbeError.boom
            })

        XCTAssertEqual(try fetch(Exercise.self, in: container).map(\.id), [kept.id])
        XCTAssertEqual(engine.pendingCount, 1)
    }

    func testCommitCoalescesRepeatUpsertsAndCountsOnce() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let id = UUID()
        let first = exerciseDTO(id: id, name: "First", at: t0)
        let second = exerciseDTO(id: id, name: "Second", at: t0.addingTimeInterval(60))

        try engine.commit(in: context) { context, stager in
            context.insert(Exercise(dto: first))
            try stager.upsert(first)
        }
        try engine.commit(in: context) { context, stager in
            let stored = try XCTUnwrap(
                try context.fetch(FetchDescriptor<Exercise>()).first)
            stored.apply(dto: second)
            try stager.upsert(second)
        }

        XCTAssertEqual(engine.pendingCount, 1, "Coalesced into one entry")
        await engine.syncNow()
        XCTAssertEqual(api.serverRow(ExerciseDTO.self, id: id)?.name, "Second")
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testCommitTriggerSyncPushesWithoutExplicitSyncNow() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let dto = exerciseDTO(name: "Eager", at: t0)

        try engine.commit(in: context, triggerSync: true) { context, stager in
            context.insert(Exercise(dto: dto))
            try stager.upsert(dto)
        }

        try await waitUntil {
            engine.pendingCount == 0
                && api.serverRow(ExerciseDTO.self, id: dto.id) != nil
        }
    }

    func testLocalOnlyCommitWithoutEngineSavesAndRollsBack() throws {
        let container = try makeContainer()
        let context = ModelContext(container)
        let dto = exerciseDTO(name: "Local", at: t0)

        try AtomicCommit.run(syncEngine: nil, in: context) { context, stager in
            context.insert(Exercise(dto: dto))
            try stager.upsert(dto)
        }
        XCTAssertEqual(try fetch(Exercise.self, in: container).count, 1)
        XCTAssertTrue(
            try fetch(OutboxEntry.self, in: container).isEmpty,
            "No engine, no queued writes")

        let doomed = exerciseDTO(name: "Doomed", at: t0.addingTimeInterval(60))
        XCTAssertThrowsError(
            try AtomicCommit.run(syncEngine: nil, in: context) { context, _ in
                context.insert(Exercise(dto: doomed))
                throw CommitProbeError.boom
            })
        XCTAssertEqual(try fetch(Exercise.self, in: container).map(\.id), [dto.id])
    }

    // MARK: - Migrated flow: padel match save

    func testPadelSaveCommitsAtomicallyAndSyncs() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let dto = PadelMatchDTO(
            id: UUID(), playedDate: day, status: .completed,
            durationSec: 5400, rpe: 7, partnerName: "Ana",
            opponentNames: ["Bo", "Cy"], result: .won, scoreText: "6-3, 6-4",
            notes: nil, createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)

        try engine.commit(in: context, triggerSync: false) { context, stager in
            context.insert(PadelMatch(dto: dto))
            try stager.upsert(dto)
        }
        XCTAssertEqual(try fetch(PadelMatch.self, in: container).map(\.id), [dto.id])
        XCTAssertEqual(engine.pendingCount, 1)

        await engine.syncNow()
        let server = try XCTUnwrap(api.serverRow(PadelMatchDTO.self, id: dto.id))
        XCTAssertEqual(server.partnerName, "Ana")
        XCTAssertEqual(server.result, .won)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testPadelSaveFailureRollsBackSoRetryReusesSameId() throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let dto = PadelMatchDTO(
            id: UUID(), playedDate: day, status: .completed,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)

        XCTAssertThrowsError(
            try engine.commit(in: context) { context, stager in
                context.insert(PadelMatch(dto: dto))
                try stager.upsert(dto)
                throw CommitProbeError.boom
            })
        XCTAssertTrue(try fetch(PadelMatch.self, in: container).isEmpty)
        XCTAssertEqual(engine.pendingCount, 0)

        try engine.commit(in: context) { context, stager in
            context.insert(PadelMatch(dto: dto))
            try stager.upsert(dto)
        }
        XCTAssertEqual(try fetch(PadelMatch.self, in: container).map(\.id), [dto.id])
        XCTAssertEqual(engine.pendingCount, 1)
    }

    // MARK: - Migrated flow: run builder save/edit

    private func sampleRunBuilder() -> RunBuilder {
        var builder = RunBuilder.newRun(scheduledDate: day)
        builder.title = "Tempo Tuesday"
        builder.addStep(RunStepDraft(
            stepType: .steady, targetType: .distance, targetValue: 1000))
        builder.addStep(RunStepDraft(
            stepType: .cooldown, targetType: .time, targetValue: 300))
        return builder
    }

    func testRunBuilderNewRunCommitsAndSyncs() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let workoutID = UUID()
        let dto = sampleRunBuilder().makeWorkout(
            id: workoutID, now: t0, prior: nil)

        try engine.commit(in: context) { context, stager in
            RunBuilderStore.insertNew(dto, in: context)
            try stager.upsert(dto)
        }

        XCTAssertEqual(try fetch(Workout.self, in: container).map(\.id), [workoutID])
        XCTAssertEqual(
            try fetch(EnduranceStepRecord.self, in: container).count,
            dto.enduranceSteps.count)
        XCTAssertEqual(engine.pendingCount, 1)

        await engine.syncNow()
        let server = try XCTUnwrap(api.serverRow(WorkoutDTO.self, id: workoutID))
        XCTAssertEqual(server.title, "Tempo Tuesday")
        XCTAssertEqual(server.enduranceSteps.count, dto.enduranceSteps.count)
    }

    func testRunBuilderEditCommitsAndSyncs() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let workoutID = UUID()
        let original = sampleRunBuilder().makeWorkout(
            id: workoutID, now: t0, prior: nil)
        try engine.commit(in: context) { context, stager in
            RunBuilderStore.insertNew(original, in: context)
            try stager.upsert(original)
        }
        await engine.syncNow()
        XCTAssertEqual(engine.pendingCount, 0)

        var edited = RunBuilder(workout: original)
        edited.title = "Tempo Tuesday (edited)"
        let removedStepID = edited.blocks[1].id
        edited.removeBlocks(at: IndexSet(integer: 1))
        let editDTO = edited.makeWorkout(
            id: workoutID, now: t0.addingTimeInterval(3600), prior: original)

        try engine.commit(in: context) { context, stager in
            try RunBuilderStore.applyEdit(editDTO, in: context)
            try stager.upsert(editDTO)
        }

        let storedSteps = try fetch(EnduranceStepRecord.self, in: container)
        XCTAssertEqual(storedSteps.count, editDTO.enduranceSteps.count)
        XCTAssertFalse(storedSteps.contains { $0.id == removedStepID })
        XCTAssertEqual(engine.pendingCount, 1, "Edit coalesces into one upsert")

        await engine.syncNow()
        let server = try XCTUnwrap(api.serverRow(WorkoutDTO.self, id: workoutID))
        XCTAssertEqual(server.title, "Tempo Tuesday (edited)")
        XCTAssertEqual(
            server.enduranceSteps.map(\.id), editDTO.enduranceSteps.map(\.id))
    }

    func testRunBuilderEditOfMissingWorkoutRollsBack() throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let dto = sampleRunBuilder().makeWorkout(
            id: UUID(), now: t0, prior: nil)

        XCTAssertThrowsError(
            try engine.commit(in: context) { context, stager in
                try RunBuilderStore.applyEdit(dto, in: context)
                try stager.upsert(dto)
            }
        ) { error in
            XCTAssertEqual(
                error as? RunBuilderStoreError, .workoutNotFound)
        }
        XCTAssertTrue(try fetch(Workout.self, in: container).isEmpty)
        XCTAssertTrue(try fetch(OutboxEntry.self, in: container).isEmpty)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    // MARK: - Migrated flow: feedback submit

    func testFeedbackSubmitCommitsAndUploadsScreenshotAfterItem() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let jpeg = Data([0xFF, 0xD8, 0xFF, 0xE0]) + Data(repeating: 7, count: 64)
        let item = FeedbackCaptureContext.makeItem(
            id: UUID(), category: .bug, message: "Rest timer freezes",
            screenName: "Today", activeWorkoutId: nil,
            appVersion: "0.4.2", appBuild: "17",
            deviceModel: "iPhone 17 Pro", iosVersion: "18.0",
            screenshotData: jpeg, now: t0)

        try engine.commit(in: context) { context, stager in
            context.insert(item)
            try stager.upsert(item.dto)
        }
        XCTAssertEqual(try fetch(FeedbackItem.self, in: container).map(\.id), [item.id])
        XCTAssertEqual(engine.pendingCount, 1)

        await engine.syncNow()
        XCTAssertEqual(api.callOrder, ["upsert:feedback-items", "screenshot"])
        XCTAssertEqual(engine.pendingCount, 0)
        let stored = try XCTUnwrap(
            try fetch(FeedbackItem.self, in: container).first)
        XCTAssertNil(stored.screenshotData, "Bytes clear after upload")
    }

    // MARK: - Migrated flow: gym profile CRUD

    func testGymProfileCRUDCommitsAtomically() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let clock = FakeClock(t0)
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: clock)
        defer { engine.stop() }
        let context = ModelContext(container)
        let profileID = UUID()

        let created = try GymProfileStore.createAndSync(
            name: "Commercial", equipment: ["Barbell", "Cable"],
            in: context, syncEngine: engine, now: clock.now,
            makeUUID: { profileID }, triggerSync: false)
        XCTAssertEqual(created.id, profileID)
        XCTAssertEqual(engine.pendingCount, 1)
        await engine.syncNow()
        XCTAssertEqual(
            api.serverRow(GymProfileDTO.self, id: profileID)?.equipment,
            ["barbell", "cable"])

        clock.advance(60)
        try GymProfileStore.updateAndSync(
            created, name: "Commercial Gym",
            equipment: ["barbell", "dumbbell"],
            in: context, syncEngine: engine, now: clock.now,
            triggerSync: false)
        XCTAssertEqual(engine.pendingCount, 1)
        await engine.syncNow()
        XCTAssertEqual(
            api.serverRow(GymProfileDTO.self, id: profileID)?.name,
            "Commercial Gym")

        clock.advance(60)
        try GymProfileStore.deleteAndSync(
            created, in: context, syncEngine: engine, now: clock.now,
            triggerSync: false)
        XCTAssertNotNil(created.deletedAt)
        XCTAssertEqual(engine.pendingCount, 1)
        await engine.syncNow()
        XCTAssertTrue(api.deletes.contains {
            $0.path == "gym-profiles" && $0.id == profileID
        })
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testGymProfileInvalidCreateLeavesNothingBehind() throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)

        XCTAssertThrowsError(
            try GymProfileStore.createAndSync(
                name: "  ", equipment: [], in: context,
                syncEngine: engine, now: t0, triggerSync: false)
        ) { error in
            XCTAssertEqual(error as? GymProfileStoreError, .emptyName)
        }
        XCTAssertTrue(try fetch(GymProfile.self, in: container).isEmpty)
        XCTAssertTrue(try fetch(OutboxEntry.self, in: container).isEmpty)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    // MARK: - Migrated flow: readiness duplicate retirement

    private func seedCheckin(
        id: UUID, at time: Date, sleepHours: Double,
        in context: ModelContext
    ) -> ReadinessCheckin {
        let row = ReadinessCheckin(
            id: id, date: day.date, bodyweightKg: 78,
            sleepHours: sleepHours, soreness15: 3, energy15: 3,
            notes: nil, clientUpdatedAt: time)
        context.insert(row)
        return row
    }

    func testReadinessSaveAndSyncRetiresDuplicatesAtomically() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let serverID = UUID()
        let offlineID = UUID()
        let serverRow = seedCheckin(
            id: serverID, at: t0, sleepHours: 6, in: context)
        _ = seedCheckin(
            id: offlineID, at: t0.addingTimeInterval(300), sleepHours: 5,
            in: context)
        try context.save()
        api.seed(serverRow.dto)

        let saved = try ReadinessCheckinStore.saveAndSync(
            ReadinessCheckinInput(
                bodyweightKg: 79, sleepHours: 8, soreness15: 2,
                energy15: 4, notes: "fresh"),
            for: day, in: context, syncEngine: engine,
            now: t0.addingTimeInterval(3600), triggerSync: false)

        XCTAssertEqual(saved.id, offlineID, "Most recently written duplicate wins")
        let all = try fetch(ReadinessCheckin.self, in: container)
        XCTAssertEqual(
            all.filter { $0.deletedAt == nil }.map(\.id), [offlineID],
            "Day ends with one live row")
        XCTAssertEqual(saved.sleepHours, 8)
        XCTAssertEqual(
            engine.pendingCount, 2, "Retired delete + survivor upsert")

        await engine.syncNow()
        XCTAssertTrue(api.deletes.contains {
            $0.path == "readiness-checkins" && $0.id == serverID
        })
        XCTAssertEqual(
            api.serverRow(ReadinessCheckinDTO.self, id: offlineID)?.sleepHours, 8)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testReadinessDeadLetteredDuplicateLosesToServerKnownRow() throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let serverID = UUID()
        let rejectedID = UUID()
        _ = seedCheckin(id: serverID, at: t0, sleepHours: 6, in: context)
        let rejected = seedCheckin(
            id: rejectedID, at: t0.addingTimeInterval(300), sleepHours: 5,
            in: context)
        context.insert(OutboxEntry(
            resourcePath: ReadinessCheckinDTO.resourcePath,
            resourceId: rejectedID, operation: .upsert, payload: nil,
            clientUpdatedAt: rejected.clientUpdatedAt, sequence: 1,
            enqueuedAt: t0, isFailed: true, lastError: "duplicate date"))
        try context.save()

        let saved = try ReadinessCheckinStore.saveAndSync(
            ReadinessCheckinInput(sleepHours: 7.5),
            for: day, in: context, syncEngine: engine,
            now: t0.addingTimeInterval(3600), triggerSync: false)

        XCTAssertEqual(
            saved.id, serverID,
            "Dead-lettered duplicate loses to the server-known row")
        XCTAssertEqual(saved.sleepHours, 7.5)
        XCTAssertNotNil(rejected.deletedAt)
        XCTAssertEqual(
            engine.pendingCount, 2,
            "Delete coalesces into the failed entry; upsert queues for the winner")
        let entries = try fetch(OutboxEntry.self, in: container)
        XCTAssertTrue(entries.allSatisfy { !$0.isFailed })
    }

    // MARK: - Migrated flows: step goal, step buckets/import

    func testStepGoalSaveAndSyncCommitsAtomically() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)

        let saved = try StepGoalStore.saveAndSync(
            goal: 10000, in: context, syncEngine: engine, now: t0,
            triggerSync: false)
        XCTAssertEqual(saved.dailyStepGoal, 10000)
        XCTAssertEqual(engine.pendingCount, 1)

        await engine.syncNow()
        XCTAssertEqual(
            api.serverRow(
                AppSettingsDTO.self, id: AppSettingsDTO.singletonID)?
                .dailyStepGoal, 10000)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testStepsImportCommitsChangedHoursOnce() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let context = ModelContext(container)
        let store = StubHealthKitSyncStore()
        store.stepSamplesResult = [
            HealthTimedValue(value: 400, date: Date()),
        ]

        try await StepsImport.run(
            in: context, syncEngine: engine, store: store)
        XCTAssertEqual(engine.pendingCount, 0, "Import syncs before returning")
        let bucketUpserts = { api.upserts.filter { $0.path == "step-buckets" } }
        XCTAssertEqual(bucketUpserts().count, 1)
        XCTAssertEqual(
            try fetch(StepBucket.self, in: container).first?.steps, 400)

        // Re-importing unchanged hours queues nothing.
        try await StepsImport.run(
            in: context, syncEngine: engine, store: store)
        XCTAssertEqual(bucketUpserts().count, 1)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    // MARK: - Migrated flow: workout logger

    func testWorkoutLoggerCustomExerciseAndDiscardCommitAtomically() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let clock = FakeClock(t0)
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: clock)
        defer { engine.stop() }
        let context = ModelContext(container)
        let logger = WorkoutLogger(
            syncEngine: engine, now: { clock.now })

        let workout = try logger.startEmptyWorkout(in: context)
        XCTAssertEqual(engine.pendingCount, 1)

        let slot = try logger.createCustomExercise(
            name: "Landmine Press", primaryMuscle: "Shoulders",
            to: workout, in: context)
        XCTAssertEqual(
            engine.pendingCount, 2,
            "Exercise upsert queued beside the coalesced workout upsert")
        let exerciseID = slot.exerciseId

        await engine.syncNow()
        XCTAssertEqual(
            api.serverRow(ExerciseDTO.self, id: exerciseID)?.name,
            "Landmine Press")
        XCTAssertEqual(
            api.serverRow(WorkoutDTO.self, id: workout.id)?
                .workoutExercises.map(\.exerciseId), [exerciseID])

        try logger.discardWorkout(workout, in: context)
        XCTAssertNotNil(workout.deletedAt)
        XCTAssertEqual(engine.pendingCount, 1, "Delete replaces the upsert")
        await engine.syncNow()
        XCTAssertTrue(api.deletes.contains {
            $0.path == "workouts" && $0.id == workout.id
        })
        XCTAssertEqual(engine.pendingCount, 0)
    }

    // MARK: - Migrated flow: finished-run pair on a staging context

    private func sampleRecordedRun() -> RecordedRun {
        RecordedRun(
            samples: [
                RunSample(
                    timestamp: t0, latitude: 0, longitude: 0,
                    horizontalAccuracyMeters: 5),
                RunSample(
                    timestamp: t0.addingTimeInterval(300),
                    latitude: 0.001, longitude: 0,
                    horizontalAccuracyMeters: 5),
            ],
            startedAt: t0, endedAt: t0.addingTimeInterval(300))
    }

    func testRunCompletionPairCommitsOnStagingContextAtomically() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let staging = ModelContext(container)
        let pair = RunCompletion.make(
            prior: nil, workoutID: UUID(), recorded: sampleRecordedRun(),
            rpe: 8, shoeId: nil, telemetryID: UUID(), now: t0)

        try engine.commit(in: staging) { staging, stager in
            let workout = Workout(dto: pair.workout)
            staging.insert(workout)
            for step in workout.enduranceSteps ?? [] { staging.insert(step) }
            let telemetry = EnduranceTelemetry(dto: pair.telemetry)
            telemetry.workout = workout
            workout.telemetry = telemetry
            staging.insert(telemetry)
            try stager.upsert(pair.workout)
            try stager.upsert(pair.telemetry)
        }

        XCTAssertEqual(engine.pendingCount, 2)
        XCTAssertEqual(try fetch(Workout.self, in: container).map(\.id), [pair.workout.id])
        XCTAssertEqual(
            try fetch(EnduranceTelemetry.self, in: container).map(\.id),
            [pair.telemetry.id])

        await engine.syncNow()
        XCTAssertEqual(
            api.serverRow(WorkoutDTO.self, id: pair.workout.id)?.status, .completed)
        XCTAssertEqual(
            api.serverRow(EnduranceTelemetryDTO.self, id: pair.telemetry.id)?.id,
            pair.telemetry.id)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    func testRunCompletionPairFailureLeavesNoPartialRows() throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false),
            clock: FakeClock(t0))
        defer { engine.stop() }
        let staging = ModelContext(container)
        let pair = RunCompletion.make(
            prior: nil, workoutID: UUID(), recorded: sampleRecordedRun(),
            rpe: 8, shoeId: nil, telemetryID: UUID(), now: t0)

        XCTAssertThrowsError(
            try engine.commit(in: staging) { staging, stager in
                staging.insert(Workout(dto: pair.workout))
                staging.insert(EnduranceTelemetry(dto: pair.telemetry))
                try stager.upsert(pair.workout)
                try stager.upsert(pair.telemetry)
                throw CommitProbeError.boom
            })

        XCTAssertTrue(try fetch(Workout.self, in: container).isEmpty)
        XCTAssertTrue(try fetch(EnduranceTelemetry.self, in: container).isEmpty)
        XCTAssertTrue(try fetch(OutboxEntry.self, in: container).isEmpty)
        XCTAssertEqual(engine.pendingCount, 0)
    }
}
