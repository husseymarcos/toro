import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Controllable connectivity for `SyncEngineTests`.
final class FakeConnectivity: ConnectivityMonitoring, @unchecked Sendable {
    private let lock = NSLock()
    private var onlineState: Bool
    private var continuation: AsyncStream<Bool>.Continuation?

    init(online: Bool) {
        onlineState = online
    }

    var isOnline: Bool {
        lock.lock()
        defer { lock.unlock() }
        return onlineState
    }

    func setOnline(_ value: Bool) {
        lock.lock()
        onlineState = value
        let consumer = continuation
        lock.unlock()
        consumer?.yield(value)
    }

    func updates() -> AsyncStream<Bool> {
        let (stream, continuation) = AsyncStream<Bool>.makeStream()
        lock.lock()
        self.continuation = continuation
        let current = onlineState
        lock.unlock()
        continuation.yield(current)
        return stream
    }
}

/// Manually advanced clock so backoff tests never really sleep.
final class FakeClock: @unchecked Sendable {
    private let lock = NSLock()
    private var current: Date

    init(_ start: Date) {
        current = start
    }

    var now: Date {
        lock.lock()
        defer { lock.unlock() }
        return current
    }

    func advance(_ seconds: TimeInterval) {
        lock.lock()
        current = current.addingTimeInterval(seconds)
        lock.unlock()
    }
}

@MainActor
final class SyncEngineTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    // MARK: - Helpers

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

    private func makeContainer() throws -> ModelContainer {
        try ToroSchema.makeContainer(inMemory: true)
    }

    private func exerciseDTO(
        id: UUID = UUID(), name: String, at time: Date, updatedAt: Date? = nil
    ) -> ExerciseDTO {
        ExerciseDTO(
            id: id, name: name, primaryMuscle: "Chest",
            secondaryMuscles: [], isCustom: false,
            createdAt: time, updatedAt: updatedAt ?? time,
            clientUpdatedAt: time
        )
    }

    private func insert(_ exercise: Exercise, into container: ModelContainer) throws {
        let context = ModelContext(container)
        context.insert(exercise)
        try context.save()
    }

    private func fetchExercise(
        _ container: ModelContainer, id: UUID
    ) throws -> Exercise? {
        let context = ModelContext(container)
        let descriptor = FetchDescriptor<Exercise>(predicate: #Predicate { $0.id == id })
        return try context.fetch(descriptor).first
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

    // MARK: - Acceptance: offline writes push once online

    func testPadelMatchIsRegisteredForSync() {
        XCTAssertNotNil(SyncResources.byPath["padel-matches"])
        XCTAssertTrue(SyncResources.all.contains { $0.resourcePath == "padel-matches" })
    }

    func testOfflineWritePushesOnceOnline() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let clock = FakeClock(t0)
        let engine = makeEngine(
            container: container, api: api, connectivity: connectivity, clock: clock)
        engine.start()
        defer { engine.stop() }

        let exercise = Exercise(dto: exerciseDTO(name: "Offline Bench", at: t0))
        try insert(exercise, into: container)
        try engine.enqueue(exercise.dto)
        XCTAssertEqual(engine.pendingCount, 1)

        await engine.syncNow()
        XCTAssertTrue(api.upserts.isEmpty, "Nothing may push while offline")
        XCTAssertEqual(engine.pendingCount, 1)
        XCTAssertEqual(engine.status, .offline)

        connectivity.setOnline(true)
        await engine.syncNow()
        XCTAssertEqual(api.upserts.map(\.path), ["exercises"])
        XCTAssertEqual(api.upserts.first?.id, exercise.id)
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(engine.status, .idle)
    }

    func testConnectivityRegainedTriggersSyncAutomatically() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let clock = FakeClock(t0)
        let engine = makeEngine(
            container: container, api: api, connectivity: connectivity, clock: clock)
        engine.start()
        defer { engine.stop() }

        let dto = exerciseDTO(name: "Queued", at: t0)
        try engine.enqueue(dto)
        await engine.syncNow()
        XCTAssertTrue(api.upserts.isEmpty)

        connectivity.setOnline(true) // no manual syncNow: NWPathMonitor path
        try await waitUntil { () in api.upserts.count == 1 }
        try await waitUntil { () in engine.pendingCount == 0 }
        XCTAssertEqual(engine.status, .idle)
    }

    // MARK: - Acceptance: app kill mid-queue loses nothing

    func testAppKillMidQueueLosesNothing() async throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("ToroSyncTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(
            at: directory, withIntermediateDirectories: true)
        defer {
            try? FileManager.default.removeItem(at: directory) // swiftlint:disable:this questionable_filemanager_api
        }
        let storeURL = directory.appendingPathComponent("store.sqlite")

        func fileContainer() throws -> ModelContainer {
            let configuration = ModelConfiguration(
                "Toro", schema: ToroSchema.schema, url: storeURL)
            return try ModelContainer(
                for: ToroSchema.schema, configurations: [configuration])
        }

        let first = exerciseDTO(name: "First", at: t0)
        let second = exerciseDTO(name: "Second", at: t0.addingTimeInterval(1))
        do {
            let containerA = try fileContainer()
            let apiA = FakeToroAPI()
            let engineA = makeEngine(
                container: containerA, api: apiA,
                connectivity: FakeConnectivity(online: false), clock: FakeClock(t0))
            try insert(Exercise(dto: first), into: containerA)
            try insert(Exercise(dto: second), into: containerA)
            try engineA.enqueue(first)
            try engineA.enqueue(second)
            XCTAssertEqual(engineA.pendingCount, 2)
            // Engine and container die here, as on app termination.
        }

        let containerB = try fileContainer()
        let apiB = FakeToroAPI()
        let engineB = makeEngine(
            container: containerB, api: apiB,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))
        engineB.start()
        defer { engineB.stop() }
        XCTAssertEqual(engineB.pendingCount, 2, "The queue must survive relaunches")

        await engineB.syncNow()
        XCTAssertEqual(apiB.upserts.map(\.id), [first.id, second.id])
        XCTAssertEqual(engineB.pendingCount, 0)
        XCTAssertEqual(engineB.status, .idle)
    }

    // MARK: - Acceptance: duplicate pushes are harmless

    func testDuplicatePushesAreHarmless() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))
        engine.start()
        defer { engine.stop() }

        let dto = exerciseDTO(name: "Bench Press", at: t0)
        try engine.enqueue(dto)
        try engine.enqueue(dto) // coalesces into one entry
        XCTAssertEqual(engine.pendingCount, 1)

        await engine.syncNow()
        XCTAssertEqual(api.upserts.count, 1)

        // Replay after a lost acknowledgement: same write again.
        try engine.enqueue(dto)
        await engine.syncNow()
        XCTAssertEqual(api.upserts.map(\.clientUpdatedAt), [t0, t0])
        XCTAssertEqual(api.rowCount(path: "exercises"), 1)
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(engine.status, .idle)
    }

    func testPushOrderPreserved() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        let ids = (0..<3).map { _ in UUID() }
        for (index, id) in ids.enumerated() {
            try engine.enqueue(exerciseDTO(
                id: id, name: "Row \(index)", at: t0.addingTimeInterval(Double(index))))
        }
        await engine.syncNow()
        XCTAssertEqual(api.upserts.map(\.id), ids)
        XCTAssertEqual(engine.pendingCount, 0)
    }

    // MARK: - Acceptance: last-write-wins both ways

    func testNewerServerRowWinsOverOlderLocalOnPull() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        let id = UUID()
        try insert(Exercise(dto: exerciseDTO(
            id: id, name: "Local", at: t0)), into: container)
        api.seed(exerciseDTO(
            id: id, name: "Server", at: t0.addingTimeInterval(60)))

        await engine.syncNow()
        let local = try XCTUnwrap(fetchExercise(container, id: id))
        XCTAssertEqual(local.name, "Server")
        XCTAssertEqual(local.clientUpdatedAt, t0.addingTimeInterval(60))
    }

    func testNewerLocalRowWinsOverOlderServerOnPull() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        let id = UUID()
        try insert(Exercise(dto: exerciseDTO(
            id: id, name: "Local", at: t0.addingTimeInterval(60))), into: container)
        api.seed(exerciseDTO(id: id, name: "Server", at: t0))

        await engine.syncNow()
        let local = try XCTUnwrap(fetchExercise(container, id: id))
        XCTAssertEqual(local.name, "Local")
        XCTAssertEqual(local.clientUpdatedAt, t0.addingTimeInterval(60))
    }

    func testStalePushAdoptsNewerServerEcho() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        let id = UUID()
        let local = Exercise(dto: exerciseDTO(id: id, name: "Old", at: t0))
        try insert(local, into: container)
        api.seed(exerciseDTO(
            id: id, name: "ServerNewer", at: t0.addingTimeInterval(60)))
        try engine.enqueue(local.dto)

        await engine.syncNow()
        XCTAssertEqual(api.upserts.map(\.id), [id])
        let merged = try XCTUnwrap(fetchExercise(container, id: id))
        XCTAssertEqual(merged.name, "ServerNewer")
        XCTAssertEqual(merged.clientUpdatedAt, t0.addingTimeInterval(60))
        XCTAssertEqual(engine.pendingCount, 0)
    }

    // MARK: - Backoff, auth, dead letters

    func testBackoffDefersRetryUntilDue() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let clock = FakeClock(t0)
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: clock)
        engine.start()
        defer { engine.stop() }
        api.upsertErrors = [.transport(URLError(.timedOut))]

        try engine.enqueue(exerciseDTO(name: "Flaky", at: t0))
        await engine.syncNow()
        XCTAssertEqual(api.upserts.count, 1)
        XCTAssertEqual(engine.pendingCount, 1)
        guard case .error = engine.status else {
            return XCTFail("Expected error status, got \(engine.status)")
        }

        let context = ModelContext(container)
        let entry = try XCTUnwrap(try context.fetch(FetchDescriptor<OutboxEntry>()).first)
        XCTAssertEqual(entry.attemptCount, 1)
        XCTAssertEqual(entry.nextAttemptAt, t0.addingTimeInterval(1))

        await engine.syncNow() // not due yet: no second attempt
        XCTAssertEqual(api.upserts.count, 1)

        clock.advance(1)
        await engine.syncNow()
        XCTAssertEqual(api.upserts.count, 2)
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(engine.status, .idle)
    }

    func testUnauthorizedHaltsPushWithoutLosingEntries() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))
        api.upsertErrors = [.unauthorized]

        let first = exerciseDTO(name: "A", at: t0)
        let second = exerciseDTO(name: "B", at: t0.addingTimeInterval(1))
        try engine.enqueue(first)
        try engine.enqueue(second)

        await engine.syncNow()
        XCTAssertEqual(api.upserts.map(\.id), [first.id], "Second entry must not be attempted")
        XCTAssertEqual(engine.pendingCount, 2)
        guard case .error = engine.status else {
            return XCTFail("Expected error status, got \(engine.status)")
        }

        await engine.syncNow() // token fixed in Settings; queue drains
        XCTAssertEqual(api.upserts.map(\.id), [first.id, first.id, second.id])
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(engine.status, .idle)
    }

    func testPermanentRejectionDeadLettersButQueueContinues() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))
        api.upsertErrors = [.apiError(statusCode: 422, serverError: ServerErrorDTO(
            code: "guardrail_violation", message: "Blocked"))]

        let rejected = exerciseDTO(name: "Blocked", at: t0)
        let accepted = exerciseDTO(name: "Accepted", at: t0.addingTimeInterval(1))
        try engine.enqueue(rejected)
        try engine.enqueue(accepted)

        await engine.syncNow()
        XCTAssertEqual(api.upserts.map(\.id), [rejected.id, accepted.id])
        XCTAssertEqual(engine.pendingCount, 1, "Dead-lettered write stays local")
        guard case .error = engine.status else {
            return XCTFail("Expected error status, got \(engine.status)")
        }

        let attempted = api.upserts.count
        await engine.syncNow()
        XCTAssertEqual(api.upserts.count, attempted, "Dead letters are not retried")

        let context = ModelContext(container)
        let entry = try XCTUnwrap(try context.fetch(FetchDescriptor<OutboxEntry>()).first)
        XCTAssertEqual(entry.resourceId, rejected.id)
        XCTAssertTrue(entry.isFailed)
    }

    // MARK: - Pull cursors and deletes

    func testPullCursorAdvancesPerResource() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        let t1 = t0
        let t2 = t0.addingTimeInterval(60)
        let t3 = t0.addingTimeInterval(120)
        api.seed(exerciseDTO(name: "One", at: t0, updatedAt: t1))
        api.seed(exerciseDTO(name: "Two", at: t0, updatedAt: t2))

        await engine.syncNow()
        XCTAssertEqual(api.changesSince(path: "exercises"), [nil])
        let context = ModelContext(container)
        XCTAssertEqual(try context.fetch(FetchDescriptor<Exercise>()).count, 2)

        await engine.syncNow()
        XCTAssertEqual(api.changesSince(path: "exercises"), [nil, t2])

        api.seed(exerciseDTO(name: "Three", at: t0, updatedAt: t3))
        await engine.syncNow()
        XCTAssertEqual(try context.fetch(FetchDescriptor<Exercise>()).count, 3)

        await engine.syncNow()
        XCTAssertEqual(api.changesSince(path: "exercises").last, t3)
    }

    func testSoftDeletePushAndMissingRowDeleteCompletes() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        let shoeDTO = ShoeDTO(
            id: UUID(), name: "Pegasus", startKm: 10,
            createdAt: t0, updatedAt: t0, clientUpdatedAt: t0)
        let shoe = Shoe(dto: shoeDTO)
        let context = ModelContext(container)
        context.insert(shoe)
        try context.save()
        api.seed(shoeDTO)

        let deletedAt = t0.addingTimeInterval(30)
        shoe.deletedAt = deletedAt
        shoe.clientUpdatedAt = deletedAt
        try engine.enqueueDelete(
            ShoeDTO.self, id: shoe.id, clientUpdatedAt: deletedAt)

        await engine.syncNow()
        XCTAssertEqual(api.deletes.map(\.id), [shoe.id])
        XCTAssertEqual(api.deletes.first?.clientUpdatedAt, deletedAt)
        XCTAssertEqual(engine.pendingCount, 0)

        // Create-then-delete before first sync: server 404 = done.
        try engine.enqueueDelete(
            ShoeDTO.self, id: UUID(), clientUpdatedAt: deletedAt)
        await engine.syncNow()
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(engine.status, .idle)
    }

    // MARK: - Workout aggregate

    func testWorkoutPullDeletesOrphanChildren() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        var serverDTO = try FixtureLoader.decode(
            WorkoutDTO.self, "getWorkout_response200")
        XCTAssertFalse(serverDTO.workoutExercises.isEmpty)
        let context = ModelContext(container)
        let local = Workout(dto: serverDTO)
        context.insert(local)
        for exercise in local.workoutExercises ?? [] {
            context.insert(exercise)
            for set in exercise.workoutSets ?? [] {
                context.insert(set)
            }
        }
        try context.save()

        let newer = serverDTO.clientUpdatedAt.addingTimeInterval(3600)
        serverDTO.title = "Updated remotely"
        serverDTO.clientUpdatedAt = newer
        serverDTO.updatedAt = newer
        serverDTO.workoutExercises = []
        api.seed(serverDTO)

        await engine.syncNow()
        let fresh = ModelContext(container)
        let workout = try XCTUnwrap(try fresh.fetch(FetchDescriptor<Workout>()).first)
        XCTAssertEqual(workout.title, "Updated remotely")
        XCTAssertEqual(workout.workoutExercises?.count, 0)
        XCTAssertEqual(try fresh.fetch(FetchDescriptor<WorkoutExercise>()).count, 0)
        XCTAssertEqual(try fresh.fetch(FetchDescriptor<WorkoutSet>()).count, 0)
    }

    // MARK: - Post-workout summary refresh (#38)

    private func liftDTO(id: UUID, at time: Date) -> WorkoutDTO {
        WorkoutDTO(
            id: id, discipline: .lift, title: "Lift", status: .completed,
            startedAt: time, endedAt: time.addingTimeInterval(3600),
            durationSec: 3600,
            createdAt: time, updatedAt: time, clientUpdatedAt: time)
    }

    private func insertWorkout(_ dto: WorkoutDTO, into container: ModelContainer) throws {
        let context = ModelContext(container)
        context.insert(Workout(dto: dto))
        try context.save()
    }

    /// A summary fetched while the finish is still queued would 404
    /// or come back stale, so the refresh syncs first and fetches
    /// only once the workout write is acknowledged.
    func testRefreshedWorkoutSummaryPushesBeforeFetching() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let workoutId = UUID()
        let dto = liftDTO(id: workoutId, at: t0)
        try insertWorkout(dto, into: container)
        api.summaryResponse = WorkoutSummaryDTO(
            workoutId: workoutId, discipline: .lift, title: "Lift",
            totalVolumeKg: 500, muscleGroupVolume: [], muscleSets: [:],
            personalRecords: [], estimatedOneRm: [], e1rm: [:],
            weekMuscleSets: [:])
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))
        try engine.enqueue(dto)

        let summary = await engine.refreshedWorkoutSummary(workoutId: workoutId)

        XCTAssertEqual(summary?.totalVolumeKg, 500)
        XCTAssertEqual(api.summaryCalls, [workoutId])
        let order = api.callOrder
        let pushed = try XCTUnwrap(order.firstIndex(of: "upsert:workouts"))
        let fetched = try XCTUnwrap(order.firstIndex(of: "summary"))
        XCTAssertLessThan(pushed, fetched)
        XCTAssertFalse(engine.hasPendingChange(for: workoutId))
    }

    /// Offline, the refresh stays local: nothing is fetched while
    /// the finished workout is still queued.
    func testRefreshedWorkoutSummaryStaysPendingWhileOffline() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let workoutId = UUID()
        let dto = liftDTO(id: workoutId, at: t0)
        try insertWorkout(dto, into: container)
        api.summaryResponse = WorkoutSummaryDTO(
            workoutId: workoutId, discipline: .lift, title: "Lift")
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: false), clock: FakeClock(t0))
        try engine.enqueue(dto)

        let summary = await engine.refreshedWorkoutSummary(workoutId: workoutId)

        XCTAssertNil(summary)
        XCTAssertTrue(api.summaryCalls.isEmpty)
        XCTAssertTrue(engine.hasPendingChange(for: workoutId))
    }

    /// A workout queued before a custom exercise it references must
    /// not push first: the server validates the aggregate's exercise
    /// references and would reject the workout write.
    func testPushOrdersExercisesBeforeWorkouts() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        let workoutId = UUID()
        let workout = liftDTO(id: workoutId, at: t0)
        try insertWorkout(workout, into: container)
        try engine.enqueue(workout)

        let exercise = exerciseDTO(name: "Home Row", at: t0)
        try insert(Exercise(dto: exercise), into: container)
        try engine.enqueue(exercise)

        await engine.syncNow()

        let order = api.callOrder
        let exercisePush = try XCTUnwrap(order.firstIndex(of: "upsert:exercises"))
        let workoutPush = try XCTUnwrap(order.firstIndex(of: "upsert:workouts"))
        XCTAssertLessThan(exercisePush, workoutPush)
    }
}
