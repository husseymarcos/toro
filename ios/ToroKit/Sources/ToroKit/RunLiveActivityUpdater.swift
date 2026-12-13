import Foundation

/// Decides when run state is worth pushing to the Live Activity
/// (#43): the first state, any step change, and any pause-state change
/// go out immediately; everything else is throttled to at most one
/// update per `minimumUpdateInterval` (5 s by default). Pure logic —
/// the app-side controller owns the ActivityKit calls.
public struct RunLiveActivityUpdater: Sendable {
    /// Minimum seconds between routine (non-step-change) updates.
    public let minimumUpdateInterval: TimeInterval

    private var lastSentAt: Date?
    private var lastSentStepKey: StepKey?
    private var lastSentIsPaused: Bool?

    public init(minimumUpdateInterval: TimeInterval = 5) {
        self.minimumUpdateInterval = minimumUpdateInterval
    }

    /// Forgets the last sent state, so the next state always sends.
    /// Call when a run ends or a new one begins.
    public mutating func reset() {
        lastSentAt = nil
        lastSentStepKey = nil
        lastSentIsPaused = nil
    }

    /// Returns `state` when it should be pushed to the Live Activity
    /// now, or nil when the throttle suppresses it. A returned state
    /// becomes the new throttle baseline.
    public mutating func nextUpdate(
        for state: RunActivityContentState,
        now: Date
    ) -> RunActivityContentState? {
        let stepKey = StepKey(state: state)
        let stepChanged = stepKey != lastSentStepKey
        let pauseChanged = state.isPaused != lastSentIsPaused
        let intervalElapsed = lastSentAt.map {
            now.timeIntervalSince($0) >= minimumUpdateInterval
        } ?? true

        // First call after init/reset: stepChanged and intervalElapsed
        // are both true, so the initial state always sends.
        guard stepChanged || pauseChanged || intervalElapsed else { return nil }

        lastSentAt = now
        lastSentStepKey = stepKey
        lastSentIsPaused = state.isPaused
        return state
    }

    private struct StepKey: Equatable, Sendable {
        var stepType: EnduranceStep.StepType?
        var stepIndex: Int?
        var targetType: EnduranceStep.TargetType?

        init(state: RunActivityContentState) {
            stepType = state.stepType
            stepIndex = state.stepIndex
            targetType = state.targetType
        }
    }
}
