import Foundation

/// The Today tab's day as an ordered path of stops: check in, the
/// day's sessions, and the finish. Pure logic, so the order and the
/// "where am I now" rule are tested without a simulator.
public struct DayTrail: Equatable, Sendable {
    public enum Kind: Hashable, Sendable {
        case checkin
        case workout(UUID)
        /// The step goal, only on a day with no sessions.
        case steps
        case finish
    }

    public struct Stop: Equatable, Identifiable, Sendable {
        public let kind: Kind
        public let isDone: Bool
        public var id: Kind { kind }
    }

    public let stops: [Stop]
    /// Index of the stop Toro stands on.
    public let currentIndex: Int

    public var current: Stop { stops[currentIndex] }

    public var sessionCount: Int { sessions.count }
    public var completedSessionCount: Int { sessions.filter(\.isDone).count }

    private var sessions: [Stop] {
        stops.filter {
            if case .workout = $0.kind { return true }
            return false
        }
    }

    /// Sessions run in the order they happen: finished ones first (by
    /// end time), then the lift in progress, then what is still
    /// planned for `today` (oldest plan first). Skipping the check-in
    /// never blocks the path: once a session is started or finished,
    /// Toro moves past it.
    ///
    /// `today` is the device's local day (`ReadinessCheckinStore.today`).
    public init(
        workouts: [WorkoutDTO], checkedIn: Bool,
        steps: Int = 0, stepGoal: Int? = nil,
        today: CalendarDay, timeZone: TimeZone = .current
    ) {
        let trainable = workouts.filter {
            $0.deletedAt == nil && ($0.discipline == .lift || $0.discipline == .run)
        }
        let completed = trainable
            .filter {
                // The day it actually happened wins over the day it
                // was scheduled for.
                $0.status == .completed
                    && ($0.endedAt.map {
                        ReadinessCheckinStore.today(now: $0, timeZone: timeZone)
                    } ?? $0.scheduledDate) == today
            }
            .sorted { ($0.endedAt ?? .distantPast) < ($1.endedAt ?? .distantPast) }
        let active = WorkoutLogging.activeWorkout(in: trainable)
        let planned = trainable
            .filter {
                $0.status == .planned && $0.scheduledDate == today
                    && $0.id != active?.id
                    && ($0.discipline == .run || $0.startedAt == nil)
            }
            .sorted { ($0.createdAt, $0.title) < ($1.createdAt, $1.title) }

        var stops = [Stop(kind: .checkin, isDone: checkedIn)]
        stops += completed.map { Stop(kind: .workout($0.id), isDone: true) }
        stops += ([active].compactMap { $0 } + planned)
            .map { Stop(kind: .workout($0.id), isDone: false) }
        if stops.count == 1, let stepGoal, stepGoal > 0 {
            stops.append(Stop(kind: .steps, isDone: steps >= stepGoal))
        }
        stops.append(Stop(kind: .finish, isDone: false))

        let pastCheckin = checkedIn || active != nil || !completed.isEmpty
        self.stops = stops
        currentIndex = stops.firstIndex {
            !$0.isDone && !($0.kind == .checkin && pastCheckin)
        } ?? stops.count - 1
    }
}
