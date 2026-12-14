import Foundation

// String-backed enums matching the OpenAPI component schemas.

public enum Discipline: String, Codable, Sendable, CaseIterable {
    case lift, run, bike, swim, brick
}

public enum WorkoutStatus: String, Codable, Sendable, CaseIterable {
    case planned, completed, skipped
}

public enum TrainingBlockStatus: String, Codable, Sendable, CaseIterable {
    case planned, active, completed, archived
}

public enum SetType: String, Codable, Sendable, CaseIterable {
    case warmup, working, drop, partial
}

public enum StepType: String, Codable, Sendable, CaseIterable {
    case warmup, interval, recovery, steady, cooldown
}

public enum TargetType: String, Codable, Sendable, CaseIterable {
    case time, distance
}

extension StepType {
    /// The `RunEngine`-side counterpart (`EnduranceStep.StepType`);
    /// cases and raw values match by construction.
    public var enduranceStepType: EnduranceStep.StepType {
        switch self {
        case .warmup: return .warmup
        case .interval: return .interval
        case .recovery: return .recovery
        case .steady: return .steady
        case .cooldown: return .cooldown
        }
    }
}

extension TargetType {
    /// The `RunEngine`-side counterpart (`EnduranceStep.TargetType`).
    public var enduranceTargetType: EnduranceStep.TargetType {
        switch self {
        case .time: return .time
        case .distance: return .distance
        }
    }
}

public enum SwimEnvironment: String, Codable, Sendable, CaseIterable {
    case pool, openWater = "open_water"
}

public enum BikeEnvironment: String, Codable, Sendable, CaseIterable {
    case indoor, outdoor
}

/// A brick leg's sport: the bike leg, then the run leg.
public enum BrickLegDiscipline: String, Codable, Sendable, CaseIterable {
    case bike, run
}

public enum FeedbackCategory: String, Codable, Sendable, CaseIterable {
    case bug, ux, idea, coach
}

public enum FeedbackStatus: String, Codable, Sendable, CaseIterable {
    case open, inProgress = "in_progress", done
}

/// A padel match's lifecycle status (issue #79): matches are their
/// own synced activity, separate from workout disciplines.
public enum PadelMatchStatus: String, Codable, Sendable, CaseIterable {
    case planned, completed, skipped
}

/// A padel match's outcome.
public enum PadelMatchResult: String, Codable, Sendable, CaseIterable {
    case won, lost
}
