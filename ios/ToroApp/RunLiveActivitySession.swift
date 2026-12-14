import Combine
import Foundation
import ToroKit

/// Wires one `RunRecorder` to the run Live Activity (#43) for the
/// length of a run: starts the activity when recording begins, feeds
/// recorder distance into the `RunEngine` when the workout has steps,
/// pushes throttled state as samples arrive, reflects pause at once,
/// and ends the activity when the recorder finishes.
///
/// The active-run screen (#45) drives this session through
/// `RunSession`, which receives the engine's events (`onEvents`, for
/// the voice coach) and the same content state the Live Activity
/// shows (`onState`, for the big-numeral screen) — one engine feeds
/// every surface, so they can never disagree.
@MainActor
final class RunLiveActivitySession<B: RunActivityBackend> {
    /// Engine events for each ingested sample, in order. The single
    /// consumer of the recorder's sample stream is this session, so
    /// event consumers subscribe here instead of iterating the stream.
    var onEvents: (([RunEvent]) -> Void)?
    /// The content state behind every Live Activity update.
    var onState: ((RunActivityContentState) -> Void)?
    private let steps: [EnduranceStep]
    private let title: String?
    private let controller: RunLiveActivityController<B>

    private var recorder: RunRecorder?
    private var engine: RunEngine?
    private var consumeTask: Task<Void, Never>?
    private var stateCancellable: AnyCancellable?

    private var startedActivity = false
    private var firstSampleAt: Date?
    private var lastSampleAt: Date?
    /// Cumulative distance through the last sample this session
    /// consumed, and that sample. The engine must see the distance
    /// at each sample's own moment: Core Location can deliver a
    /// batch of fixes at once, and the recorder's latest total
    /// would otherwise stamp the whole batch with its final distance.
    private var engineDistanceMeters = 0.0
    private var lastEngineSample: RunSample?
    private var accumulatedPause: TimeInterval = 0
    private var pausedAt: Date?

    init(
        steps: [EnduranceStep] = [],
        title: String? = nil,
        controller: RunLiveActivityController<B>
    ) {
        self.steps = steps
        self.title = title
        self.controller = controller
    }

    /// Attaches to a recorder, detaching from any previous one. The
    /// recorder's sample stream has one consumer: this session.
    func attach(to recorder: RunRecorder) {
        guard recorder !== self.recorder else { return }
        detach()
        self.recorder = recorder
        engine = steps.isEmpty ? nil : RunEngine(steps: steps)

        consumeTask = Task { [weak self] in
            for await sample in recorder.sampleStream {
                await self?.handleSample(sample)
            }
        }
        stateCancellable = recorder.$state
            .sink { [weak self] state in
                Task { @MainActor [weak self] in
                    self?.handleRecorderState(state)
                }
            }
    }

    /// Detaches from the recorder, dismissing any live activity at
    /// once (the run this session started is being abandoned).
    func detach() {
        consumeTask?.cancel()
        consumeTask = nil
        stateCancellable?.cancel()
        stateCancellable = nil
        let wasActive = startedActivity
        let final = currentState(isPaused: false)
        recorder = nil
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
        accumulatedPause = 0
        pausedAt = nil
    }

    private func handleRecorderState(_ state: RunRecorder.State) {
        let now = Date()
        switch state {
        case .recording:
            if let pausedAt {
                accumulatedPause += now.timeIntervalSince(pausedAt)
                self.pausedAt = nil
            }
            guard !startedActivity else { return }
            startedActivity = true
            controller.start(
                title: title ?? (steps.isEmpty ? "Free run" : "Structured run"),
                startedAt: now,
                initialState: currentState(isPaused: false, now: now))
        case .paused:
            pausedAt = now
            let paused = currentState(isPaused: true, now: now)
            onState?(paused)
            Task { @MainActor [weak self] in
                await self?.controller.update(paused, now: now)
            }
        case .finished:
            pausedAt = nil
            guard startedActivity else { return }
            startedActivity = false
            let final = currentState(isPaused: false, now: now)
            Task { @MainActor [weak self] in
                await self?.controller.finish(final)
            }
        case .idle:
            break
        }
    }

    /// The state the Live Activity would show right now. The active
    /// screen polls this on a timer so elapsed keeps counting between
    /// GPS samples.
    func currentContentState(now: Date = Date()) -> RunActivityContentState {
        currentState(isPaused: recorder?.state == .paused, now: now)
    }

    private func handleSample(_ sample: RunSample) async {
        guard let recorder else { return }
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
        if !events.isEmpty { onEvents?(events) }
        let state = currentState(isPaused: recorder.state == .paused)
        onState?(state)
        await controller.update(state)
    }

    private func currentState(isPaused: Bool, now: Date = Date()) -> RunActivityContentState {
        // Elapsed runs on the samples' timeline: a simulated run's
        // timestamps lead the wall clock and must not read near zero.
        let now = max(now, lastSampleAt ?? now)
        let pace: Double?
        if let enginePace = engine?.currentPaceSecPerKm {
            pace = enginePace
        } else {
            pace = recorder.map { RunMetrics.rollingPaceSecPerKm(samples: $0.samples) } ?? nil
        }
        return .make(
            step: engine?.currentStep,
            stepCount: steps.count,
            remainingValue: engine?.currentStepRemaining,
            elapsedSeconds: activeElapsedSeconds(now: now),
            distanceMeters: engine == nil
                ? (recorder?.currentDistanceMeters ?? 0)
                : engineDistanceMeters,
            paceSecPerKm: pace,
            isPaused: isPaused)
    }

    private func activeElapsedSeconds(now: Date) -> Double {
        guard let firstSampleAt else { return 0 }
        var elapsed = now.timeIntervalSince(firstSampleAt) - accumulatedPause
        if let pausedAt { elapsed -= now.timeIntervalSince(pausedAt) }
        return max(0, elapsed)
    }
}
