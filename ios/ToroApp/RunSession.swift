import Combine
import Foundation
import SwiftData
import ToroKit

/// Why a finished run could not be saved.
enum RunSessionError: Error, LocalizedError {
    case noRecording
    case emptyRecording
    case saveInProgress

    var errorDescription: String? {
        switch self {
        case .noRecording:
            return "This run has not been finished yet."
        case .emptyRecording:
            return "No GPS samples were recorded, so there is nothing to save."
        case .saveInProgress:
            return "This run is already being saved."
        }
    }
}

/// Orchestrates one run session (#45) end to end: the recorder
/// (#41), the run engine and voice coach (#42), and the Live
/// Activity (#43) around one planned or free-form workout (#44),
/// from Start through the post-run RPE/shoe ask to the
/// offline-first save.
///
/// This session is the single consumer of the recorder's sample
/// stream and state: it owns the `RunEngine`, speaks its events
/// through `VoiceCoachSpeaker`, pushes content state to the Live
/// Activity, and publishes the same state the active-run screen
/// renders — one engine feeds every surface, so they can never
/// disagree. Pause time is read from the recorder (the recorder
/// stamps it on every accepted fix as `pauseOffsetSeconds` and
/// totals it in `currentPausedDurationSeconds`), never tracked
/// twice.
///
/// Finishing builds the completed workout + telemetry pair
/// (`ToroKit.RunCompletion`) and persists it locally and into the
/// sync outbox, so the run is saved offline and syncs later
/// unchanged (ADR-0001). The full save — Health heart-rate import
/// for the average, the atomic local save + outbox enqueue, the
/// best-effort Health workout export, and the sync push — lives
/// in `save(...)` here behind the `HealthKitSyncStore` seam, so
/// the whole lifecycle is unit-testable without the view.
/// Discarding stops everything and persists nothing: a planned
/// workout stays planned and no local or queued row is touched,
/// so nothing already synced can be deleted.
@MainActor
final class RunSession<B: RunActivityBackend>: ObservableObject {
    enum Phase: Equatable {
        case ready
        case running
        case paused
        case finished
        case discarded
        case saved
    }

    @Published private(set) var phase: Phase = .ready
    /// Display state behind the big-numeral screen — the same state
    /// the Live Activity shows.
    @Published private(set) var content = RunActivityContentState()
    /// True once the engine walks off the final step. The recorder
    /// keeps running until the runner taps Finish.
    @Published private(set) var engineFinished = false
    @Published private(set) var recordedRun: RecordedRun?
    /// Mirrored from the recorder so the active screen reacts to a
    /// denied permission or a location error at any phase, not just
    /// before Start.
    @Published private(set) var authorizationStatus: LocationAuthorization
    @Published private(set) var lastLocationError: String?
    /// True once the workout+telemetry outbox pair is committed.
    /// From then on the run can only be retried, never discarded —
    /// discard would abandon rows the next sync will land anyway.
    @Published private(set) var completionPersisted = false
    /// Single-flight guard for `save(...)`: while a save is in
    /// flight (Health HR import pending, then local save, export,
    /// and sync), a second save throws `saveInProgress` and
    /// discard is refused — two concurrent saves could each pass
    /// the Health export de-duplication lookup before either
    /// writes. The view disables Save/Discard while this is true.
    @Published private(set) var isSaving = false

    let recorder: RunRecorder
    let steps: [EnduranceStep]
    let priorWorkout: WorkoutDTO?
    /// The saved workout's id, so the active-run screen can open
    /// its stored post-run review (#46) after saving.
    let workoutID: UUID

    private let speaker: VoiceCoachSpeaker
    private let controller: RunLiveActivityController<B>
    private let voiceSettings: () -> VoiceCoachSettings

    // Engine + Live Activity fan-out state, fed by the recorder's
    // sample stream (see `attachToRecorder`).
    private var engine: RunEngine?
    private var consumeTask: Task<Void, Never>?
    private var startedActivity = false
    private var firstSampleAt: Date?
    private var lastSampleAt: Date?
    /// Cumulative distance through the last sample consumed, and
    /// that sample. The engine must see the distance at each
    /// sample's own moment: Core Location can deliver a batch of
    /// fixes at once, and the recorder's latest total would
    /// otherwise stamp the whole batch with its final distance.
    private var engineDistanceMeters = 0.0
    private var lastEngineSample: RunSample?

    private var isSimulated = false
    /// Start was tapped while authorization was undetermined; the
    /// recorder begins only when the prompt resolves to granted.
    private var pendingStart = false
    private var attached = false
    private var stateCancellable: AnyCancellable?
    private var authorizationCancellable: AnyCancellable?
    private var locationErrorCancellable: AnyCancellable?

    var title: String { priorWorkout?.title ?? "Free run" }

    init(
        workout: WorkoutDTO?,
        recorder: RunRecorder,
        speaker: VoiceCoachSpeaker,
        controller: RunLiveActivityController<B>,
        voiceSettings: @escaping () -> VoiceCoachSettings
    ) {
        self.priorWorkout = workout
        self.recorder = recorder
        self.speaker = speaker
        self.controller = controller
        self.voiceSettings = voiceSettings
        authorizationStatus = recorder.authorizationStatus
        workoutID = workout?.id ?? UUID()
        steps = (workout?.enduranceSteps ?? [])
            .sorted { $0.stepIndex < $1.stepIndex }
            .map { EnduranceStep(dto: $0) }

        // The one subscription to recorder state: phase mapping and
        // the Live Activity lifecycle both run from here.
        stateCancellable = recorder.$state.sink { [weak self] state in
            self?.handleRecorderState(state)
        }
        authorizationCancellable = recorder.$authorizationStatus
            .sink { [weak self] status in
                guard let self else { return }
                authorizationStatus = status
                guard pendingStart else { return }
                switch status {
                case .whenInUse, .always:
                    pendingStart = false
                    recorder.beginRecording()
                case .denied, .restricted:
                    pendingStart = false
                case .notDetermined:
                    break
                }
            }
        locationErrorCancellable = recorder.$lastLocationError
            .sink { [weak self] error in self?.lastLocationError = error }
    }

    /// Attaches to the recorder's sample stream: creates the engine
    /// (none for a free run) and starts consuming samples, fanning
    /// each out to the voice coach and the Live Activity. Split
    /// from `start()` so tests can drive the recorder through
    /// `beginRecording()` without triggering the system permission
    /// prompt (the same seam `RunRecorderTests` uses). Idempotent:
    /// later calls are no-ops.
    func prepare() {
        attachToRecorder()
    }

    private func attachToRecorder() {
        guard !attached else { return }
        attached = true
        engine = steps.isEmpty ? nil : RunEngine(steps: steps)
        consumeTask = Task { [weak self] in
            for await sample in recorder.sampleStream {
                await self?.handleSample(sample)
            }
        }
    }

    /// Starts the run. Recording begins only once location is
    /// authorized: while the prompt is pending the session stays
    /// ready (so prompt-answering time never inflates the saved
    /// duration), and a denial leaves it ready with the banner up.
    func start() {
        guard phase == .ready else { return }
        prepare()
        switch authorizationStatus {
        case .denied, .restricted:
            return
        case .notDetermined:
            pendingStart = true
            recorder.requestPermission()
        case .whenInUse, .always:
            recorder.beginRecording()
        }
    }

    /// Stops any cue still speaking (the voice-cues toggle turning
    /// off mid-run, as the placeholder recorder screen did).
    func stopSpeech() {
        speaker.stop()
    }

    func pause() {
        guard phase == .running else { return }
        speaker.stop()
        recorder.pause()
        phase = .paused
    }

    func resume() {
        guard phase == .paused else { return }
        recorder.resume()
        phase = .running
    }

    /// Stops the recorder and keeps the recording for the RPE/shoe
    /// ask. Nothing is persisted until
    /// `save(rpe:shoeId:context:sync:healthStore:...)`.
    @discardableResult
    func finish() -> RecordedRun {
        speaker.stop()
        var run = recorder.stop()
        if isSimulated, let first = run.samples.first, let last = run.samples.last {
            // A simulated feed runs far ahead of the wall clock;
            // its duration is the GPX timeline, not feed time.
            run = RecordedRun(
                samples: run.samples, startedAt: first.timestamp,
                endedAt: last.timestamp,
                pausedDurationSeconds: run.pausedDurationSeconds,
                pauses: run.pauses)
        }
        recordedRun = run
        phase = .finished
        return run
    }

    /// Abandons the run: stops speech and recording and dismisses
    /// the Live Activity at once. Persists and enqueues nothing, so
    /// a planned workout remains planned and synced rows are
    /// untouched. Refused while a save is in flight (`isSaving`):
    /// the save owns the recording until it lands or fails.
    func discard() {
        guard !isSaving else { return }
        phase = .discarded
        speaker.stop()
        detachActivity()
        _ = recorder.stop()
    }

    // MARK: - Save

    /// Saves the finished run offline-first, then mirrors it to
    /// Apple Health (#63). Before saving, the run's average heart
    /// rate is imported from Health when the import toggle is on
    /// and samples exist in the recording window; after saving,
    /// the completed workout (with route and that HR) exports
    /// when the export toggle is on. Both Health steps are
    /// best-effort: a failed HR import saves without HR, and a
    /// failed export never blocks or undoes the local save.
    ///
    /// Single-flight: `isSaving` guards the whole flow, so a
    /// second call while one is in flight throws
    /// `RunSessionError.saveInProgress`. Health access goes
    /// through the `HealthKitSyncStore` seam, so tests stub the
    /// store instead of touching HealthKit.
    @discardableResult
    func save(
        rpe: Double,
        shoeId: UUID?,
        now: Date = Date(),
        context: ModelContext,
        sync: SyncEngine,
        appleHealth: AppleHealth
    ) async throws -> (workout: WorkoutDTO, telemetry: EnduranceTelemetryDTO) {
        guard !isSaving else { throw RunSessionError.saveInProgress }
        isSaving = true
        defer { isSaving = false }

        var avgHr: Double?
        if let recorded = recordedRun,
           let imported = try? await appleHealth.averageHeartRate(
               from: recorded.startedAt, to: recorded.endedAt) {
            avgHr = imported
        }
        let pair = try persistCompletion(
            rpe: rpe, shoeId: shoeId, now: now, context: context,
            sync: sync, avgHr: avgHr)
        // Toro sync and the best-effort Health export start
        // independently right after the local save — neither waits
        // for the other (a slow server sync must not strand the
        // export when the runner leaves, and the export must not
        // delay the push). Both are awaited here under the
        // single-flight save guard.
        let exportTask = Task {
            _ = try? await appleHealth.export(
                workout: pair.workout, telemetry: pair.telemetry,
                recorded: recordedRun)
        }
        await sync.syncNow()
        await exportTask.value
        return pair
    }

    @discardableResult
    func save(
        rpe: Double,
        shoeId: UUID?,
        now: Date = Date(),
        context: ModelContext,
        sync: SyncEngine,
        healthStore: any HealthKitSyncStore,
        healthImportEnabled: Bool,
        healthExportEnabled: Bool
    ) async throws -> (workout: WorkoutDTO, telemetry: EnduranceTelemetryDTO) {
        let prefs = InMemoryHealthPreferenceStore()
        prefs.setBool(healthImportEnabled, forKey: AppleHealth.importEnabledKey)
        prefs.setBool(healthExportEnabled, forKey: AppleHealth.exportEnabledKey)
        let health = AppleHealth(store: healthStore, preferences: prefs)
        return try await save(
            rpe: rpe, shoeId: shoeId, now: now, context: context,
            sync: sync, appleHealth: health)
    }

    /// Builds the completed workout and its telemetry and commits
    /// them — local rows and both outbox entries — in ONE save on a
    /// dedicated staging context (offline-first). The caller's
    /// (autosaving) context is never mutated, so a failure or app
    /// exit mid-save can never leak completed rows with nothing
    /// queued, nor queued writes with no local rows. Re-saving
    /// after a failure reuses the same rows.
    private func persistCompletion(
        rpe: Double,
        shoeId: UUID?,
        now: Date,
        context: ModelContext,
        sync: SyncEngine,
        avgHr: Double?
    ) throws -> (workout: WorkoutDTO, telemetry: EnduranceTelemetryDTO) {
        guard let recordedRun else {
            throw RunSessionError.noRecording
        }
        guard !recordedRun.samples.isEmpty else {
            throw RunSessionError.emptyRecording
        }
        let staging = ModelContext(context.container)
        let pair = try sync.commit(in: staging) { staging, stager in
            let existingTelemetry = try staging.fetch(
                FetchDescriptor<EnduranceTelemetry>(
                    predicate: #Predicate { $0.workoutId == workoutID }
                )).first
            let pair = RunCompletion.make(
                prior: priorWorkout, workoutID: workoutID,
                recorded: recordedRun,
                rpe: rpe, shoeId: shoeId,
                telemetryID: existingTelemetry?.id ?? UUID(), now: now,
                avgHr: avgHr
            )

            if let stored = try staging.fetch(FetchDescriptor<Workout>(
                predicate: #Predicate { $0.id == workoutID }
            )).first {
                stored.apply(dto: pair.workout)
            } else {
                let workout = Workout(dto: pair.workout)
                staging.insert(workout)
                for step in workout.enduranceSteps ?? [] {
                    staging.insert(step)
                }
            }
            let storedWorkout = try staging.fetch(FetchDescriptor<Workout>(
                predicate: #Predicate { $0.id == workoutID }
            )).first
            // Per-step actuals live only on the local telemetry row
            // (#46): the synced DTO has no field for them, and the
            // review screen reads them back offline from these rows.
            let stepActuals = RunReview.stepActuals(
                steps: steps, recorded: recordedRun)
            if let existingTelemetry {
                existingTelemetry.apply(dto: pair.telemetry)
                existingTelemetry.stepActuals = stepActuals
            } else {
                let telemetry = EnduranceTelemetry(dto: pair.telemetry)
                telemetry.workout = storedWorkout
                storedWorkout?.telemetry = telemetry
                telemetry.stepActuals = stepActuals
                staging.insert(telemetry)
            }
            try stager.upsert(pair.workout)
            try stager.upsert(pair.telemetry)
            return pair
        }
        completionPersisted = true
        phase = .saved
        return pair
    }

    // MARK: - Engine + Live Activity fan-out

    /// Refreshes elapsed time between GPS samples for the timer on
    /// the active screen. No-op unless a run is live. The reference
    /// time never precedes the newest sample, so a simulated run
    /// (samples timestamped ahead of the wall clock) still shows
    /// elapsed on the run's own timeline.
    func tick(now: Date = Date()) {
        guard phase == .running || phase == .paused else { return }
        let reference = max(now, recorder.samples.last?.timestamp ?? now)
        content = currentContentState(now: reference)
    }

    /// Feeds simulated fixes through the recorder — the simulator
    /// GPX run (#45) and tests. Samples arrive through the same
    /// filter, engine, voice, and Live Activity paths as live GPS.
    func simulate(samples: [RunSample], delay: Duration = .zero) async {
        isSimulated = true
        for sample in samples {
            recorder.ingest(sample)
            if delay > .zero { try? await Task.sleep(for: delay) }
        }
    }

    /// Stops consuming samples and dismisses any live activity at
    /// once (the run is being abandoned).
    private func detachActivity() {
        consumeTask?.cancel()
        consumeTask = nil
        let wasActive = startedActivity
        let final = currentState(isPaused: false)
        engine = nil
        resetRunState()
        if wasActive {
            Task { @MainActor [weak self] in
                await self?.controller.finish(final, dismissImmediately: true)
            }
        }
    }

    private func resetRunState() {
        startedActivity = false
        firstSampleAt = nil
        lastSampleAt = nil
        engineDistanceMeters = 0
        lastEngineSample = nil
    }

    /// The recorder-state subscription's one entry point: phase
    /// mapping for the screen plus the Live Activity lifecycle —
    /// start when recording begins, reflect pause at once, end
    /// (lingering briefly) when the recorder finishes.
    private func handleRecorderState(_ state: RunRecorder.State) {
        guard phase != .discarded, phase != .saved else { return }
        switch state {
        case .idle:
            break
        case .recording:
            if phase != .finished { phase = .running }
            guard !startedActivity else { return }
            startedActivity = true
            let now = Date()
            controller.start(
                title: priorWorkout?.title
                    ?? (steps.isEmpty ? "Free run" : "Structured run"),
                startedAt: now,
                initialState: currentState(isPaused: false, now: now))
        case .paused:
            if phase != .finished { phase = .paused }
            let now = Date()
            let paused = currentState(isPaused: true, now: now)
            content = paused
            Task { @MainActor [weak self] in
                await self?.controller.update(paused, now: now)
            }
        case .finished:
            phase = .finished
            guard startedActivity else { return }
            startedActivity = false
            let final = currentState(isPaused: false)
            Task { @MainActor [weak self] in
                await self?.controller.finish(final)
            }
        }
    }

    private func handleSample(_ sample: RunSample) async {
        if firstSampleAt == nil { firstSampleAt = sample.timestamp }
        lastSampleAt = sample.timestamp
        if let last = lastEngineSample, !sample.startsNewSegment {
            engineDistanceMeters += RunMetrics.distanceMeters(from: last, to: sample)
        }
        lastEngineSample = sample
        // Engine time excludes pauses, using the offset stamped on
        // the fix at acceptance: a timed step paused past its target
        // must not complete on the first fix after resume, and a fix
        // buffered before the pause must not pick up the post-resume
        // offset and fall out of order.
        let events = engine?.ingest(RunEngineSample(
            timestamp: sample.timestamp.addingTimeInterval(-sample.pauseOffsetSeconds),
            distanceMeters: engineDistanceMeters)) ?? []
        if !events.isEmpty { handleEvents(events) }
        let state = currentState(isPaused: recorder.state == .paused)
        content = state
        await controller.update(state)
    }

    private func handleEvents(_ events: [RunEvent]) {
        guard phase != .discarded, phase != .saved else { return }
        if events.contains(.finished) { engineFinished = true }
        speaker.speak(events: events, steps: steps, settings: voiceSettings())
    }

    /// The state the Live Activity would show right now. The active
    /// screen polls this on a timer so elapsed keeps counting between
    /// GPS samples.
    private func currentContentState(now: Date = Date()) -> RunActivityContentState {
        currentState(isPaused: recorder.state == .paused, now: now)
    }

    private func currentState(isPaused: Bool, now: Date = Date()) -> RunActivityContentState {
        // Elapsed runs on the samples' timeline: a simulated run's
        // timestamps lead the wall clock and must not read near zero.
        let now = max(now, lastSampleAt ?? now)
        let pace: Double?
        if let enginePace = engine?.currentPaceSecPerKm {
            pace = enginePace
        } else {
            pace = RunMetrics.rollingPaceSecPerKm(samples: recorder.samples)
        }
        return .make(
            step: engine?.currentStep,
            stepCount: steps.count,
            remainingValue: engine?.currentStepRemaining,
            elapsedSeconds: activeElapsedSeconds(now: now),
            distanceMeters: engine == nil
                ? recorder.currentDistanceMeters
                : engineDistanceMeters,
            paceSecPerKm: pace,
            isPaused: isPaused)
    }

    private func activeElapsedSeconds(now: Date) -> Double {
        guard let firstSampleAt else { return 0 }
        // Pause time comes from the recorder — the one owner of it —
        // including a pause still in progress.
        let paused = recorder.currentPausedDurationSeconds(now: now)
        return max(0, now.timeIntervalSince(firstSampleAt) - paused)
    }
}
