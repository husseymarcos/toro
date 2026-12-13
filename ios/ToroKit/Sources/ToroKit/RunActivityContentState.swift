import Foundation

/// Dynamic content of the run Live Activity (#43): everything that
/// changes while a run is in progress. The current step, what is left
/// of it, total elapsed time and distance, live pace, and pause state.
///
/// A free run with no structured steps leaves the step fields nil and
/// `stepCount` at 0; the widget renders that as "Free run" with no
/// remaining value.
public struct RunActivityContentState: Codable, Equatable, Hashable, Sendable {
    /// Type of the step being walked, or nil for a free run.
    public var stepType: EnduranceStep.StepType?
    /// Zero-based position of the current step, or nil for a free run.
    public var stepIndex: Int?
    /// Total number of steps in the workout; 0 for a free run.
    public var stepCount: Int
    /// Whether `remainingValue` counts seconds or metres.
    public var targetType: EnduranceStep.TargetType?
    /// Left in the current step at the last update: seconds for time
    /// steps, metres for distance steps. Nil for a free run.
    public var remainingValue: Double?
    /// Active elapsed time in seconds, pauses excluded.
    public var elapsedSeconds: Double
    /// Cumulative distance in metres.
    public var distanceMeters: Double
    /// Live rolling pace in sec/km, or nil before pace is measurable.
    public var paceSecPerKm: Double?
    /// Whether the run is currently paused.
    public var isPaused: Bool

    public init(
        stepType: EnduranceStep.StepType? = nil,
        stepIndex: Int? = nil,
        stepCount: Int = 0,
        targetType: EnduranceStep.TargetType? = nil,
        remainingValue: Double? = nil,
        elapsedSeconds: Double = 0,
        distanceMeters: Double = 0,
        paceSecPerKm: Double? = nil,
        isPaused: Bool = false
    ) {
        self.stepType = stepType
        self.stepIndex = stepIndex
        self.stepCount = stepCount
        self.targetType = targetType
        self.remainingValue = remainingValue
        self.elapsedSeconds = max(0, elapsedSeconds)
        self.distanceMeters = max(0, distanceMeters)
        self.paceSecPerKm = paceSecPerKm
        self.isPaused = isPaused
    }

    /// Builds a state from the engine's current step and remaining
    /// progress plus the recorder's totals. Pass `step: nil` (and a
    /// free-run pace from `RunMetrics`) for an unstructured run.
    public static func make(
        step: EnduranceStep?,
        stepCount: Int,
        remainingValue: Double?,
        elapsedSeconds: Double,
        distanceMeters: Double,
        paceSecPerKm: Double?,
        isPaused: Bool
    ) -> RunActivityContentState {
        RunActivityContentState(
            stepType: step?.type,
            stepIndex: step?.index,
            stepCount: stepCount,
            targetType: step?.targetType,
            remainingValue: remainingValue.map { max(0, $0) },
            elapsedSeconds: elapsedSeconds,
            distanceMeters: distanceMeters,
            paceSecPerKm: paceSecPerKm,
            isPaused: isPaused
        )
    }
}
