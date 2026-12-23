import Foundation

/// Dynamic content of the rest-timer Live Activity (#36): the rest
/// window itself. `endsAt` is the only source of truth for what is
/// left — the widget renders a system countdown from
/// `[startedAt, endsAt]`, so the remaining time stays correct while
/// the app is backgrounded for the whole rest, with no tick counting
/// in the app process.
public struct RestTimerContentState: Codable, Equatable, Hashable, Sendable {
    /// When the completed set was marked done.
    public var startedAt: Date
    /// When the rest ends. Moves by ±15 s on every adjust.
    public var endsAt: Date

    public init(startedAt: Date, endsAt: Date) {
        self.startedAt = startedAt
        self.endsAt = endsAt
    }
}
