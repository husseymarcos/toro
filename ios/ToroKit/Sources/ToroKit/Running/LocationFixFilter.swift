import Foundation

/// Pure acceptance test for raw GPS fixes, per the #41 brief: drop fixes
/// whose horizontal accuracy is worse than 20 m, and fixes that imply a
/// speed no runner can reach from the last accepted fix.
///
/// A rejected fix never becomes the reference point, so one teleporting
/// glitch cannot poison the next legitimate fix.
public enum LocationFixFilter {
    /// Fixes with a horizontal accuracy radius above this are rejected.
    public static let maxHorizontalAccuracyMeters = 20.0

    /// Implied speed (distance from the last accepted fix over elapsed
    /// time) above this is rejected. 15 m/s is faster than any human
    /// runner — peak sprint speed is about 12.4 m/s — so anything beyond
    /// it is a GPS glitch, not running.
    public static let maxPlausibleSpeedMetersPerSecond = 15.0

    /// Whether `fix` should be recorded, given the last accepted sample.
    ///
    /// Rejects: non-finite coordinates, negative or over-limit horizontal
    /// accuracy, a timestamp that does not advance past `lastAccepted`,
    /// and an implied speed above `maxPlausibleSpeedMetersPerSecond`. A
    /// fix that starts a new segment skips the speed check, because the
    /// distance travelled during a pause is deliberately not measured.
    public static func isAcceptable(_ fix: RunSample, lastAccepted: RunSample?) -> Bool {
        guard fix.latitude.isFinite, fix.longitude.isFinite else { return false }
        guard (0...maxHorizontalAccuracyMeters).contains(fix.horizontalAccuracyMeters) else {
            return false
        }
        guard let lastAccepted else { return true }
        let elapsed = fix.timestamp.timeIntervalSince(lastAccepted.timestamp)
        guard elapsed > 0 else { return false }
        if fix.startsNewSegment { return true }
        let impliedSpeed = RunMetrics.distanceMeters(from: lastAccepted, to: fix) / elapsed
        return impliedSpeed <= maxPlausibleSpeedMetersPerSecond
    }

    /// The accepted subsequence of `fixes`, in order.
    public static func filter(_ fixes: [RunSample]) -> [RunSample] {
        var accepted: [RunSample] = []
        for fix in fixes where isAcceptable(fix, lastAccepted: accepted.last) {
            accepted.append(fix)
        }
        return accepted
    }
}

/// Stateful form of `LocationFixFilter` for a live recording: feed each
/// raw fix, keep the samples it returns.
public struct FixFilter: Sendable {
    public private(set) var lastAccepted: RunSample?

    public init() {}

    /// Returns the fix as a sample when accepted, otherwise `nil`.
    /// Rejected fixes leave `lastAccepted` untouched.
    public mutating func consider(_ fix: RunSample) -> RunSample? {
        guard LocationFixFilter.isAcceptable(fix, lastAccepted: lastAccepted) else {
            return nil
        }
        lastAccepted = fix
        return fix
    }

    /// Forget the last accepted fix. The next accepted fix starts a new
    /// segment and is not speed-checked against pre-pause samples.
    public mutating func reset() {
        lastAccepted = nil
    }
}
