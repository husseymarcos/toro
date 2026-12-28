import Combine
import Foundation
import SwiftData
import ToroKit

/// Why a finished run could not be saved.
enum RunSessionError: Error, LocalizedError {
    case noRecording
    case emptyRecording

    var errorDescription: String? {
        switch self {
        case .noRecording:
            return "This run has not been finished yet."
        case .emptyRecording:
            return "No GPS samples were recorded, so there is nothing to save."
        }
    }
}

/// Orchestrates one run session (#45): the recorder (#41), the run
/// engine and voice coach (#42), and the Live Activity (#43) around
/// one planned or free-form workout (#44), from Start through the
/// post-run RPE/shoe ask to the offline-first save.
///
/// `RunLiveActivitySession` owns the recorder's sample stream and
/// the engine; this session subscribes to its events and content
/// state, speaks engine events through `VoiceCoachSpeaker`, and
/// publishes the display state the active-run screen renders.
/// Finishing builds the completed workout + telemetry pair
/// (`ToroKit.RunCompletion`) and persists it locally and into the
/// sync outbox, so the run is saved offline and syncs later
/// unchanged (ADR-0001). Discarding stops everything and persists
/// nothing: a planned workout stays planned and no local or queued
/// row is touched, so nothing already synced can be deleted.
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

    let recorder: RunRecorder
    let steps: [EnduranceStep]
    let priorWorkout: WorkoutDTO?

    private let speaker: VoiceCoachSpeaker
    private let liveSession: RunLiveActivitySession<B>
    private let voiceSettings: () -> VoiceCoachSettings
    /// The saved workout's id, so the active-run screen can open
    /// its stored post-run review (#46) after saving.
    let workoutID: UUID
    private var isSimulated = false
    /// Start was tapped while authorization was undetermined; the
    /// recorder begins only when the prompt resolves to granted.
    private var pendingStart = false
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
        self.voiceSettings = voiceSettings
        authorizationStatus = recorder.authorizationStatus
        workoutID = workout?.id ?? UUID()
        steps = (workout?.enduranceSteps ?? [])
            .sorted { $0.stepIndex < $1.stepIndex }
            .map { EnduranceStep(dto: $0) }
        liveSession = RunLiveActivitySession(
            steps: steps, title: workout?.title, controller: controller)

        liveSession.onEvents = { [weak self] events in
            self?.handleEvents(events)
        }
        liveSession.onState = { [weak self] state in
            self?.content = state
        }
        stateCancellable = recorder.$state.sink { [weak self] state in
            guard let self, phase != .discarded, phase != .saved else { return }
            switch state {
            case .idle: break
            case .recording: if phase != .finished { phase = .running }
            case .paused: if phase != .finished { phase = .paused }
            case .finished: phase = .finished
            }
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

    /// Attaches the Live Activity session to the recorder. Split
    /// from `start()` so tests can drive the recorder through
    /// `beginRecording()` without triggering the system permission
    /// prompt (the same seam `RunRecorderTests` uses).
    func prepare() {
        liveSession.attach(to: recorder)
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
    /// ask. Nothing is persisted until `save(rpe:shoeId:context:sync:)`.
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

    /// Abandons the run: stops speech and recording and dismisses the
    /// Live Activity at once. Persists and enqueues nothing, so a
    /// planned workout remains planned and synced rows are untouched.
    func discard() {
        phase = .discarded
        speaker.stop()
        liveSession.detach()
        _ = recorder.stop()
    }

    /// Builds the completed workout and its telemetry and commits
    /// them — local rows and both outbox entries — in ONE save on a
    /// dedicated staging context (offline-first). The caller's
    /// (autosaving) context is never mutated, so a failure or app
    /// exit mid-save can never leak completed rows with nothing
    /// queued, nor queued writes with no local rows. Re-saving
    /// after a failure reuses the same rows.
    @discardableResult
    func save(
        rpe: Double,
        shoeId: UUID?,
        now: Date = Date(),
        context: ModelContext,
        sync: SyncEngine,
        avgHr: Double? = nil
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

    /// Refreshes elapsed time between GPS samples for the timer on
    /// the active screen. No-op unless a run is live. The reference
    /// time never precedes the newest sample, so a simulated run
    /// (samples timestamped ahead of the wall clock) still shows
    /// elapsed on the run's own timeline.
    func tick(now: Date = Date()) {
        guard phase == .running || phase == .paused else { return }
        let reference = max(now, recorder.samples.last?.timestamp ?? now)
        content = liveSession.currentContentState(now: reference)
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

    private func handleEvents(_ events: [RunEvent]) {
        guard phase != .discarded, phase != .saved else { return }
        if events.contains(.finished) { engineFinished = true }
        speaker.speak(events: events, steps: steps, settings: voiceSettings())
    }
}
