import Foundation

#if os(iOS)
import ActivityKit
#endif

/// Live Activity attributes for a run (#43): the immutable identity of
/// the activity, fixed when the run starts. Everything that changes
/// during the run lives in `RunActivityContentState`.
///
/// `ActivityAttributes` exists only on iOS, so the conformance is
/// conditional; app and widget targets are iOS-only and always see
/// the real conformance, while `swift test` on macOS compiles the same
/// stored properties without ActivityKit.
public struct RunActivityAttributes: Codable {
    /// The workout this activity belongs to.
    public var workoutID: UUID
    /// Short human title shown on the lock screen, e.g. "Interval run".
    public var title: String
    /// When the run started.
    public var startedAt: Date

    public init(workoutID: UUID, title: String, startedAt: Date) {
        self.workoutID = workoutID
        self.title = title
        self.startedAt = startedAt
    }
}

#if os(iOS)
extension RunActivityAttributes: ActivityAttributes {
    public typealias ContentState = RunActivityContentState
}
#else
extension RunActivityAttributes {
    /// Mirrors the iOS `ContentState` associated type so shared code
    /// and tests can name it on every platform.
    public typealias ContentState = RunActivityContentState
}
#endif
