import Foundation

/// Pure rest-timer rules (#36). The timer is an end date, never a
/// tick counter: `remaining(at:)` derives what is left from `endsAt`
/// and the injected `now`, so resting in the background for the
/// whole interval still reports zero on return. Tests inject dates
/// instead of sleeping; the app injects `Date()` (or a TimelineView
/// date) the same way.
public struct RestTimer: Equatable, Sendable {
    /// Rest used when an exercise carries no `rest_sec`.
    public static let defaultRestSeconds: TimeInterval = 90
    /// The inline adjust step, in seconds.
    public static let adjustStep: TimeInterval = 15

    /// When the completed set was marked done.
    public private(set) var startedAt: Date
    /// When the rest ends.
    public private(set) var endsAt: Date

    public init(startedAt: Date, endsAt: Date) {
        self.startedAt = startedAt
        self.endsAt = endsAt
    }

    /// Starts a rest at `date` from an exercise's `rest_sec`: nil
    /// means unset and falls back to `defaultRestSeconds`; zero (or
    /// negative) means no rest and starts no timer.
    public static func start(restSec: Int?, at date: Date) -> RestTimer? {
        let seconds: TimeInterval
        switch restSec {
        case nil:
            seconds = defaultRestSeconds
        case let value?:
            seconds = TimeInterval(max(0, value))
        }
        guard seconds > 0 else { return nil }
        return RestTimer(startedAt: date, endsAt: date.addingTimeInterval(seconds))
    }

    /// Whole rest window in seconds.
    public var duration: TimeInterval {
        max(0, endsAt.timeIntervalSince(startedAt))
    }

    /// Seconds left at `now`; zero once expired, however long the
    /// app was away.
    public func remaining(at now: Date) -> TimeInterval {
        max(0, endsAt.timeIntervalSince(now))
    }

    public func isExpired(at now: Date) -> Bool {
        remaining(at: now) <= 0
    }

    /// Moves the end by `delta` (±15 s from the inline controls).
    /// The end never lands in the past: trimming past expiry expires
    /// the rest at `now`, and extending an expired rest by more than
    /// the overrun re-arms it.
    public func adjusted(by delta: TimeInterval, at now: Date) -> RestTimer {
        let target = endsAt.addingTimeInterval(delta)
        return RestTimer(startedAt: startedAt, endsAt: max(target, now))
    }

    public func contentState() -> RestTimerContentState {
        RestTimerContentState(startedAt: startedAt, endsAt: endsAt)
    }

    /// Remaining as "1:30" at `now`, for the in-app rest bar.
    public func remainingText(at now: Date) -> String {
        RunActivityFormatting.durationText(seconds: remaining(at: now))
    }
}

/// One-shot rest alerts (#36): a warning at 10 s left and a
/// completion alert at zero, each fired once per crossing. Extending
/// the rest back above 10 s re-arms the warning; starting a new rest
/// needs a fresh tracker (or `reset()`).
public struct RestTimerAlerts: Equatable, Sendable {
    public enum Alert: Equatable, Sendable {
        case tenSecondsRemaining
        case finished
    }

    /// Seconds-left threshold for the warning haptic.
    public static let warningThreshold: TimeInterval = 10

    private var firedWarning = false
    private var firedFinished = false

    public init() {}

    public mutating func reset() {
        firedWarning = false
        firedFinished = false
    }

    /// Alerts triggered by observing `timer` at `now`, in firing
    /// order. Safe to call on every UI tick: repeats return nothing.
    public mutating func alerts(
        for timer: RestTimer, at now: Date
    ) -> [Alert] {
        let remaining = timer.remaining(at: now)
        if remaining > Self.warningThreshold {
            firedWarning = false
        }
        var fired: [Alert] = []
        if remaining > 0,
           remaining <= Self.warningThreshold,
           !firedWarning {
            firedWarning = true
            fired.append(.tenSecondsRemaining)
        }
        if remaining <= 0, !firedFinished {
            firedFinished = true
            fired.append(.finished)
        }
        return fired
    }
}
