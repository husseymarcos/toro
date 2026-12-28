import Foundation
import SwiftData
import XCTest
import ToroKit
@testable import ToroApp

private struct StubHealthStoreError: Error {}

/// In-memory `HealthKitSyncStore` double for the save-flow
/// tests: records HR queries and exported workouts, can fail
/// the export, and can hold the HR import at a gate so a test
/// can prove the single-flight guard while one save is
/// suspended mid-import.
private final class StubRunHealthStore: HealthKitSyncStore, @unchecked Sendable {
    private let lock = NSLock()
    private var saved: [HealthWorkoutExport] = []
    private var heartRateQueries = 0
    private var gateArmed = false
    private var gateContinuation: CheckedContinuation<Void, Never>?

    var available = true
    var heartRateSamplesResult: [HealthTimedValue] = []
    var saveWorkoutError: Error?

    var savedWorkouts: [HealthWorkoutExport] {
        lock.withLock { saved }
    }

    var recordedHeartRateQueryCount: Int {
        lock.withLock { heartRateQueries }
    }

    func armHeartRateGate() {
        lock.withLock { gateArmed = true }
    }

    func releaseHeartRateGate() {
        let continuation = lock.withLock { gateContinuation }
        lock.withLock { gateContinuation = nil }
        continuation?.resume()
    }

    func isAvailable() async -> Bool { available }

    func requestAuthorization(_ request: HealthAuthorizationRequest) async throws {}

    func savedWorkoutExists(toroWorkoutID: UUID) async throws -> Bool {
        lock.withLock { saved.contains { $0.toroWorkoutID == toroWorkoutID } }
    }

    func saveWorkout(_ workout: HealthWorkoutExport) async throws {
        if let saveWorkoutError { throw saveWorkoutError }
        lock.withLock { saved.append(workout) }
    }

    func latestBodyweightKg(atOrBefore date: Date) async throws -> Double? { nil }

    func sleepIntervals(from start: Date, to end: Date) async throws -> [HealthSleepInterval] { [] }

    func heartRateSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue] {
        let gated = lock.withLock {
            heartRateQueries += 1
            return gateArmed
        }
        if gated {
            await withCheckedContinuation {
                (continuation: CheckedContinuation<Void, Never>) in
                lock.withLock { gateContinuation = continuation }
            }
        }
        return heartRateSamplesResult
    }

    func stepSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue] { [] }

    func walkingDistanceSamples(from start: Date, to end: Date) async throws -> [HealthTimedValue] { [] }
}

/// End-to-end wiring proof for #45: recorder samples drive the
/// engine, voice coach, and Live Activity through `RunSession`
/// (the session owns the engine and is the single consumer of
/// the recorder's stream and state); finishing saves the
/// completed workout with telemetry into the offline outbox;
/// discarding persists nothing and leaves the planned workout
/// (and its queued sync) untouched. The save tests also cover
/// the Health lifecycle `RunSession.save` owns: average-HR
/// import, best-effort Health export, and the single-flight
/// guard.
@MainActor
final class RunSessionTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 0)

    private func fix(at seconds: TimeInterval, latitude: Double) -> RunSample {
        RunSample(
            timestamp: epoch.addingTimeInterval(seconds),
            latitude: latitude, longitude: 0, horizontalAccuracyMeters: 5
        )
    }

    private func waitUntil(
        _ condition: () -> Bool, timeout: TimeInterval = 3
    ) async -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if condition() { return true }
            try? await Task.sleep(for: .milliseconds(10))
        }
        return condition()
    }

    private func plannedWorkout(id: UUID) -> WorkoutDTO {
        let drafts: [(StepType, TargetType, Double, Int?, Int?)] = [
            (.warmup, .time, 60, 290, 330),
            (.interval, .distance, 400, 240, 260),
            (.cooldown, .time, 60, 320, 360),
        ]
        let steps = drafts.enumerated().map { index, draft in
            EnduranceStepDTO(
                id: UUID(), workoutId: id, stepIndex: index,
                stepType: draft.0, targetType: draft.1, targetValue: draft.2,
                paceMinSecKm: draft.3, paceMaxSecKm: draft.4,
                createdAt: epoch, updatedAt: epoch, clientUpdatedAt: epoch
            )
        }
        return WorkoutDTO(
            id: id, discipline: .run, title: "Track night", status: .planned,
            enduranceSteps: steps,
            createdAt: epoch, updatedAt: epoch, clientUpdatedAt: epoch
        )
    }

    private func makeSession(
        workout: WorkoutDTO?,
        backend: FakeRunActivityBackend
    ) -> (session: RunSession<FakeRunActivityBackend>, recorder: RunRecorder,
          speaker: VoiceCoachSpeaker) {
        let recorder = RunRecorder()
        let speaker = VoiceCoachSpeaker()
        let session = RunSession(
            workout: workout, recorder: recorder, speaker: speaker,
            controller: RunLiveActivityController(backend: backend),
            voiceSettings: { VoiceCoachSettings() }
        )
        return (session, recorder, speaker)
    }

    /// Records two fixes and finishes, leaving `session` ready
    /// for a save. The recording window is the recorder's wall
    /// clock span, so HR fixtures hang off `recordedRun`'s dates.
    private func finishedFreeRunSession(
        backend: FakeRunActivityBackend
    ) -> RunSession<FakeRunActivityBackend> {
        let (session, recorder, _) = makeSession(workout: nil, backend: backend)
        session.prepare()
        recorder.beginRecording()
        recorder.ingest(fix(at: 0, latitude: 0))
        recorder.ingest(fix(at: 10, latitude: 0.001))
        _ = session.finish()
        return session
    }

    private func saveRun(
        _ session: RunSession<FakeRunActivityBackend>,
        rpe: Double, shoeId: UUID? = nil,
        context: ModelContext, sync: SyncEngine,
        healthStore: StubRunHealthStore,
        importEnabled: Bool = false, exportEnabled: Bool = false
    ) async throws -> (workout: WorkoutDTO, telemetry: EnduranceTelemetryDTO) {
        try await session.save(
            rpe: rpe, shoeId: shoeId, context: context, sync: sync,
            healthStore: healthStore,
            healthImportEnabled: importEnabled,
            healthExportEnabled: exportEnabled)
    }

    func testStructuredRunWiresEngineVoiceLiveActivityAndSaves() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let workoutID = UUID()
        let planned = plannedWorkout(id: workoutID)
        let stored = Workout(dto: planned)
        context.insert(stored)
        for step in stored.enduranceSteps ?? [] { context.insert(step) }
        try context.save()

        let backend = FakeRunActivityBackend()
        let (session, recorder, speaker) = makeSession(workout: planned, backend: backend)
        session.prepare()
        recorder.beginRecording()
        // Feed the whole timeline before any await: 10 s samples,
        // 0.001° apart. The batch must still attribute each sample
        // its own cumulative distance: with the recorder's final
        // total stamped on every sample the 400 m interval never
        // completes.
        for index in 0...17 {
            recorder.ingest(fix(
                at: TimeInterval(index * 10), latitude: Double(index) * 0.001))
        }

        let started = await waitUntil { backend.starts.count == 1 }
        XCTAssertTrue(started)
        XCTAssertEqual(backend.starts.first?.0.title, "Track night")

        // The burst transits through steps 1 and 2 faster than
        // polling can observe, so assert on the accumulated Live
        // Activity updates and the engine's finished flag instead.
        let stepped = await waitUntil {
            backend.updates.contains { $0.stepIndex == 1 }
        }
        XCTAssertTrue(stepped, "engine advanced past the 60 s warmup")
        let intervalDone = await waitUntil {
            backend.updates.contains { $0.stepIndex == 2 }
        }
        XCTAssertTrue(intervalDone, "400 m interval completed into the cooldown")
        let finished = await waitUntil { session.engineFinished }
        XCTAssertTrue(finished, "cooldown completed by the end of the batch")
        XCTAssertGreaterThan(session.content.distanceMeters, 1000)
        XCTAssertNotNil(session.content.paceSecPerKm)

        let speaking = await waitUntil { speaker.isDuckingSessionActive }
        XCTAssertTrue(speaking, "engine events reached the voice coach")

        session.pause()
        XCTAssertEqual(session.phase, .paused)
        XCTAssertFalse(speaker.isDuckingSessionActive, "pause stops speech")
        let pausedSeen = await waitUntil { backend.updates.last?.isPaused == true }
        XCTAssertTrue(pausedSeen, "pause reaches the Live Activity at once")
        session.resume()
        XCTAssertEqual(session.phase, .running)

        let recorded = session.finish()
        XCTAssertEqual(session.phase, .finished)
        XCTAssertGreaterThan(recorded.totalDistanceMeters, 1000)

        let ended = await waitUntil { backend.ends.count == 1 }
        XCTAssertTrue(ended, "Live Activity ended on finish")
        XCTAssertEqual(backend.ends.first?.1, false, "finish lingers briefly")

        let sync = SyncEngine(container: container, apiProvider: { nil })
        let shoeID = UUID()
        let pair = try await saveRun(
            session, rpe: 8, shoeId: shoeID, context: context, sync: sync,
            healthStore: StubRunHealthStore())
        XCTAssertEqual(session.phase, .saved)
        XCTAssertEqual(pair.workout.id, workoutID)
        XCTAssertEqual(pair.workout.status, .completed)
        XCTAssertEqual(pair.workout.rpe, 8)
        XCTAssertEqual(pair.workout.shoeId, shoeID)
        XCTAssertEqual(pair.workout.enduranceSteps.count, 3)
        XCTAssertEqual(pair.telemetry.workoutId, workoutID)
        XCTAssertEqual(pair.telemetry.distanceM ?? 0, recorded.totalDistanceMeters, accuracy: 0.001)
        XCTAssertFalse(pair.telemetry.routePolyline?.isEmpty ?? true)

        let local = try XCTUnwrap(try context.fetch(FetchDescriptor<Workout>(
            predicate: #Predicate { $0.id == workoutID })).first)
        XCTAssertEqual(local.status, .completed)
        XCTAssertEqual(local.rpe, 8)
        XCTAssertEqual(sync.pendingCount, 2, "workout + telemetry wait in the outbox")
    }

    func testDiscardDeletesNothingSyncedOrQueued() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let workoutID = UUID()
        let planned = plannedWorkout(id: workoutID)
        let stored = Workout(dto: planned)
        context.insert(stored)
        for step in stored.enduranceSteps ?? [] { context.insert(step) }
        try context.save()

        let sync = SyncEngine(container: container, apiProvider: { nil })
        try sync.enqueue(planned)
        XCTAssertEqual(sync.pendingCount, 1)

        let backend = FakeRunActivityBackend()
        let (session, recorder, speaker) = makeSession(workout: planned, backend: backend)
        session.prepare()
        recorder.beginRecording()
        for index in 0...3 {
            recorder.ingest(fix(
                at: TimeInterval(index * 10), latitude: Double(index) * 0.001))
        }
        _ = await waitUntil { backend.starts.count == 1 }

        session.discard()
        XCTAssertEqual(session.phase, .discarded)
        XCTAssertNil(session.recordedRun)
        XCTAssertFalse(speaker.isDuckingSessionActive)

        let ended = await waitUntil { backend.ends.count == 1 }
        XCTAssertTrue(ended)
        XCTAssertEqual(backend.ends.first?.1, true, "discard dismisses the activity at once")

        let local = try XCTUnwrap(try context.fetch(FetchDescriptor<Workout>(
            predicate: #Predicate { $0.id == workoutID })).first)
        XCTAssertEqual(local.status, .planned, "planned workout survives a discarded run")
        XCTAssertNil(local.deletedAt)
        XCTAssertEqual(sync.pendingCount, 1, "discard enqueues nothing new")
        let telemetryCount = try context.fetchCount(FetchDescriptor<EnduranceTelemetry>())
        XCTAssertEqual(telemetryCount, 0, "discard writes no telemetry")
    }

    func testSaveRejectsEmptyRecording() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let backend = FakeRunActivityBackend()
        let (session, recorder, _) = makeSession(workout: nil, backend: backend)
        session.prepare()
        recorder.beginRecording()
        session.finish()

        let sync = SyncEngine(container: container, apiProvider: { nil })
        do {
            _ = try await saveRun(
                session, rpe: 5, context: context, sync: sync,
                healthStore: StubRunHealthStore())
            XCTFail("an empty recording must not save")
        } catch {
            XCTAssertEqual(error as? RunSessionError, .emptyRecording)
        }
        XCTAssertNotEqual(session.phase, .saved)
        XCTAssertFalse(session.isSaving)
        XCTAssertEqual(sync.pendingCount, 0)
        let count = try context.fetchCount(FetchDescriptor<Workout>())
        XCTAssertEqual(count, 0, "an empty recording writes no workout")
    }

    func testSimulatedDurationFollowsSampleTimeline() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let backend = FakeRunActivityBackend()
        let (session, recorder, _) = makeSession(
            workout: plannedWorkout(id: UUID()), backend: backend)
        XCTAssertEqual(session.authorizationStatus, recorder.authorizationStatus)
        session.prepare()
        recorder.beginRecording()
        let samples = (0...15).map {
            fix(at: TimeInterval($0 * 10), latitude: Double($0) * 0.001)
        }
        await session.simulate(samples: samples)
        let recorded = session.finish()
        XCTAssertEqual(recorded.activeDurationSeconds, 150, accuracy: 0.001)

        let sync = SyncEngine(container: container, apiProvider: { nil })
        let pair = try await saveRun(
            session, rpe: 6, context: context, sync: sync,
            healthStore: StubRunHealthStore())
        XCTAssertEqual(pair.workout.durationSec, 150)
    }

    func testFreeRunSavesAsNewCompletedWorkout() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let backend = FakeRunActivityBackend()
        let (session, recorder, _) = makeSession(workout: nil, backend: backend)
        session.prepare()
        recorder.beginRecording()
        recorder.ingest(fix(at: 0, latitude: 0))
        recorder.ingest(fix(at: 10, latitude: 0.001))

        let started = await waitUntil { backend.starts.count == 1 }
        XCTAssertTrue(started)
        XCTAssertEqual(backend.starts.first?.0.title, "Free run")
        XCTAssertNil(session.content.stepType)
        XCTAssertEqual(session.steps, [])

        session.finish()
        let sync = SyncEngine(container: container, apiProvider: { nil })
        let pair = try await saveRun(
            session, rpe: 6, context: context, sync: sync,
            healthStore: StubRunHealthStore())
        XCTAssertEqual(pair.workout.title, "Free run")
        XCTAssertEqual(pair.workout.status, .completed)
        XCTAssertEqual(sync.pendingCount, 2)
    }

    /// #46: saving stores the per-step actuals on the local
    /// telemetry row (read back from a fresh context below), while
    /// the synced DTO pair stays unchanged — the review screen
    /// renders target-vs-actual offline from these local rows.
    func testSavePersistsStepActualsLocally() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let workoutID = UUID()
        let planned = plannedWorkout(id: workoutID)
        let stored = Workout(dto: planned)
        context.insert(stored)
        for step in stored.enduranceSteps ?? [] { context.insert(step) }
        try context.save()

        let backend = FakeRunActivityBackend()
        let (session, recorder, _) = makeSession(workout: planned, backend: backend)
        session.prepare()
        recorder.beginRecording()
        for index in 0...17 {
            recorder.ingest(fix(
                at: TimeInterval(index * 10), latitude: Double(index) * 0.001))
        }
        let finished = await waitUntil { session.engineFinished }
        XCTAssertTrue(finished)
        _ = session.finish()

        let sync = SyncEngine(container: container, apiProvider: { nil })
        _ = try await saveRun(
            session, rpe: 7, context: context, sync: sync,
            healthStore: StubRunHealthStore())

        // Read back through a fresh context: what the review
        // screen sees is exactly what landed in the store.
        let fresh = ModelContext(container)
        let telemetry = try XCTUnwrap(try fresh.fetch(FetchDescriptor<EnduranceTelemetry>(
            predicate: #Predicate { $0.workoutId == workoutID })).first)
        let actuals = try XCTUnwrap(telemetry.stepActuals)
        XCTAssertEqual(actuals.count, 3, "one actual per planned step")
        XCTAssertEqual(actuals.map(\.stepIndex), [0, 1, 2])
        XCTAssertTrue(actuals.allSatisfy { $0.completed })
        XCTAssertTrue(actuals.allSatisfy { $0.avgPaceSecPerKm != nil })
        // The outbox payload is the DTO pair only: actuals never
        // leave the device, so pending writes stay at two.
        XCTAssertEqual(sync.pendingCount, 2)
    }

    // MARK: - Save: Health import/export + single-flight

    /// HR samples straddling the recording window: only the
    /// inside ones (140, 160, 150) count toward the average.
    private func heartRateFixtures(
        for session: RunSession<FakeRunActivityBackend>
    ) -> [HealthTimedValue] {
        let recorded = session.recordedRun!
        let mid = recorded.startedAt.addingTimeInterval(
            recorded.endedAt.timeIntervalSince(recorded.startedAt) / 2)
        return [
            HealthTimedValue(value: 90, date: recorded.startedAt.addingTimeInterval(-60)),
            HealthTimedValue(value: 140, date: recorded.startedAt),
            HealthTimedValue(value: 160, date: mid),
            HealthTimedValue(value: 150, date: recorded.endedAt),
            HealthTimedValue(value: 180, date: recorded.endedAt.addingTimeInterval(60)),
        ]
    }

    func testSaveImportsAverageHeartRateAndExportsWhenEnabled() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let backend = FakeRunActivityBackend()
        let session = finishedFreeRunSession(backend: backend)

        let health = StubRunHealthStore()
        health.heartRateSamplesResult = heartRateFixtures(for: session)
        let sync = SyncEngine(container: container, apiProvider: { nil })
        let pair = try await saveRun(
            session, rpe: 6, context: context, sync: sync,
            healthStore: health, importEnabled: true, exportEnabled: true)

        XCTAssertEqual(pair.telemetry.avgHr ?? -1, 150, accuracy: 0.001,
                       "average over the in-window samples only")
        XCTAssertEqual(health.recordedHeartRateQueryCount, 1)
        XCTAssertEqual(health.savedWorkouts.count, 1, "one Health export")
        let exported = try XCTUnwrap(health.savedWorkouts.first)
        XCTAssertEqual(exported.toroWorkoutID, session.workoutID)
        XCTAssertEqual(exported.kind, .run)
        XCTAssertEqual(exported.route.count, 2, "the recording's route rides along")
        XCTAssertGreaterThan(exported.distanceM ?? 0, 100)
        XCTAssertEqual(sync.pendingCount, 2)
        XCTAssertEqual(session.phase, .saved)
        XCTAssertFalse(session.isSaving)
    }

    func testSaveSkipsHealthImportAndExportWhenDisabled() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let backend = FakeRunActivityBackend()
        let session = finishedFreeRunSession(backend: backend)

        let health = StubRunHealthStore()
        health.heartRateSamplesResult = heartRateFixtures(for: session)
        let sync = SyncEngine(container: container, apiProvider: { nil })
        let pair = try await saveRun(
            session, rpe: 6, context: context, sync: sync,
            healthStore: health, importEnabled: false, exportEnabled: false)

        XCTAssertNil(pair.telemetry.avgHr, "no import without the toggle")
        XCTAssertEqual(health.recordedHeartRateQueryCount, 0)
        XCTAssertTrue(health.savedWorkouts.isEmpty, "no export without the toggle")
        XCTAssertEqual(session.phase, .saved)
    }

    func testFailedHealthExportDoesNotBlockSave() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let backend = FakeRunActivityBackend()
        let session = finishedFreeRunSession(backend: backend)

        let health = StubRunHealthStore()
        health.saveWorkoutError = StubHealthStoreError()
        let sync = SyncEngine(container: container, apiProvider: { nil })
        let pair = try await saveRun(
            session, rpe: 6, context: context, sync: sync,
            healthStore: health, exportEnabled: true)

        XCTAssertEqual(pair.workout.id, session.workoutID)
        XCTAssertEqual(session.phase, .saved, "the local save stands despite the export")
        XCTAssertEqual(sync.pendingCount, 2)
        XCTAssertTrue(health.savedWorkouts.isEmpty)
    }

    func testSaveIsSingleFlight() async throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        let context = ModelContext(container)
        let backend = FakeRunActivityBackend()
        let session = finishedFreeRunSession(backend: backend)

        let health = StubRunHealthStore()
        health.heartRateSamplesResult = heartRateFixtures(for: session)
        health.armHeartRateGate()
        let sync = SyncEngine(container: container, apiProvider: { nil })

        // First save suspends inside the HR import, holding the
        // single-flight guard.
        let first = Task {
            try await self.saveRun(
                session, rpe: 6, context: context, sync: sync,
                healthStore: health, importEnabled: true, exportEnabled: true)
        }
        let enteredImport = await waitUntil {
            health.recordedHeartRateQueryCount == 1
        }
        XCTAssertTrue(enteredImport, "first save reached the HR import")
        XCTAssertTrue(session.isSaving)

        // A second save must be refused, and discard too — one
        // save in flight, or two exporters could both pass the
        // de-duplication lookup before either writes.
        do {
            _ = try await saveRun(
                session, rpe: 6, context: context, sync: sync,
                healthStore: health, importEnabled: true, exportEnabled: true)
            XCTFail("a concurrent save must throw")
        } catch {
            XCTAssertEqual(error as? RunSessionError, .saveInProgress)
        }
        session.discard()
        XCTAssertEqual(session.phase, .finished, "discard is refused mid-save")

        health.releaseHeartRateGate()
        let pair = try await first.value
        XCTAssertEqual(pair.telemetry.avgHr ?? -1, 150, accuracy: 0.001)
        XCTAssertEqual(session.phase, .saved)
        XCTAssertFalse(session.isSaving)
        XCTAssertEqual(sync.pendingCount, 2, "exactly one completion landed")
        XCTAssertEqual(health.savedWorkouts.count, 1, "exactly one export landed")
    }
}
