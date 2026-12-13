import Combine
import Foundation
import ToroKit

/// Wires one `RunRecorder` to the run Live Activity (#43) for the
/// length of a run: starts the activity when recording begins, feeds
/// recorder distance into the `RunEngine` when the workout has steps,
/// pushes throttled state as samples arrive, reflects pause at once,
/// and ends the activity when the recorder finishes.
///
/// The active-run screen (#45) replaces the current placeholder
/// recorder screen; it can reuse this session (or its controller)
/// unchanged. Until structured workouts reach the app, the session
/// runs free-form: no steps, activity title "Free run".
@MainActor
final class RunLiveActivitySession<B: RunActivityBackend> {
    private let steps: [EnduranceStep]
    private let title: String?
    private let controller: RunLiveActivityController<B>

    private var recorder: RunRecorder?
    private var engine: RunEngine?
    private var consumeTask: Task<Void, Never>?
    private var stateCancellable: AnyCancellable?

    private var startedActivity = false
    private var firstSampleAt: Date?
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

    private func handleSample(_ sample: RunSample) async {
        guard let recorder else { return }
        if firstSampleAt == nil { firstSampleAt = sample.timestamp }
        engine?.ingest(RunEngineSample(
            timestamp: sample.timestamp,
            distanceMeters: recorder.currentDistanceMeters))
        await controller.update(currentState(isPaused: recorder.state == .paused))
    }

    private func currentState(isPaused: Bool, now: Date = Date()) -> RunActivityContentState {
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
            distanceMeters: recorder?.currentDistanceMeters ?? 0,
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
