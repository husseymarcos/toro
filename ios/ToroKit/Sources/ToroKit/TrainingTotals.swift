import Foundation

/// Count and minutes of the completed workouts in a set, of every
/// discipline.
public struct TrainingTotals: Equatable, Sendable {
    public let workouts: Int
    public let minutes: Int

    public init(workouts: [WorkoutDTO]) {
        let completed = workouts.filter { $0.status == .completed && $0.deletedAt == nil }
        self.workouts = completed.count
        let seconds = completed.reduce(0) { total, workout in
            if let duration = workout.durationSec { return total + max(duration, 0) }
            guard let start = workout.startedAt, let end = workout.endedAt else { return total }
            return total + max(Int(end.timeIntervalSince(start)), 0)
        }
        // Any logged time shows as at least a minute, as on Today.
        minutes = seconds > 0 ? max(seconds / 60, 1) : 0
    }
}
