import Foundation

#if os(iOS)
import ActivityKit
#endif

/// Live Activity attributes for the strength rest timer (#36): the
/// immutable identity of the activity, fixed when a set completes.
/// Everything that changes while resting — above all `endsAt`, which
/// moves on every ±15 s adjust — lives in `RestTimerContentState`,
/// because ActivityKit attributes cannot change after `request`.
/// Putting `endsAt` in the state is what lets ±15 s update the
/// running activity instead of ending and restarting it.
///
/// `ActivityAttributes` exists only on iOS, so the conformance is
/// conditional; app and widget targets are iOS-only and always see
/// the real conformance, while `swift test` on macOS compiles the same
/// stored properties without ActivityKit.
public struct RestTimerAttributes: Codable {
    /// The workout this rest belongs to.
    public var workoutID: UUID
    /// Exercise just finished, e.g. "Bench Press".
    public var exerciseName: String
    /// What comes next, e.g. "Set 2" or the next exercise's name.
    public var nextSetLabel: String
    /// When the completed set was marked done and the rest began.
    public var startedAt: Date

    public init(
        workoutID: UUID, exerciseName: String, nextSetLabel: String,
        startedAt: Date
    ) {
        self.workoutID = workoutID
        self.exerciseName = exerciseName
        self.nextSetLabel = nextSetLabel
        self.startedAt = startedAt
    }
}

#if os(iOS)
extension RestTimerAttributes: ActivityAttributes {
    public typealias ContentState = RestTimerContentState
}
#else
extension RestTimerAttributes {
    /// Mirrors the iOS `ContentState` associated type so shared code
    /// and tests can name it on every platform.
    public typealias ContentState = RestTimerContentState
}
#endif
