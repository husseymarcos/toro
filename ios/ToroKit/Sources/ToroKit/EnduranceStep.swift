import Foundation

/// One ordered step of a structured endurance workout, mirroring the
/// backend `endurance_steps` row (SPEC §4): a warmup, interval, recovery,
/// steady, or cooldown block with a time or distance target and an
/// optional target pace range.
public struct EnduranceStep: Equatable, Sendable {
    public enum StepType: String, Codable, Equatable, Hashable, Sendable {
        case warmup
        case interval
        case recovery
        case steady
        case cooldown
    }

    public enum TargetType: String, Codable, Equatable, Hashable, Sendable {
        case time
        case distance
    }

    /// Position in the workout (`step_index`). The engine walks steps in
    /// ascending index order regardless of the order they are passed in.
    public let index: Int
    public let type: StepType
    public let targetType: TargetType
    /// Target in seconds when `targetType` is `.time`, in metres when it
    /// is `.distance` (the backend `target_value` column).
    public let targetValue: Double
    /// Fastest target pace in sec/km — lower is faster. Nil means no fast
    /// bound, so running quicker never draws a "slow down" cue.
    public let paceMinSecPerKm: Double?
    /// Slowest target pace in sec/km. Nil means no slow bound, so running
    /// slower never draws a "speed up" cue.
    public let paceMaxSecPerKm: Double?
    public let hrZone: String?

    /// The engine-side step for a stored `endurance_steps` row: pace
    /// bounds convert from the DTO's whole sec/km to the engine's
    /// fractional form.
    public init(dto: EnduranceStepDTO) {
        self.init(
            index: dto.stepIndex,
            type: dto.stepType.enduranceStepType,
            targetType: dto.targetType.enduranceTargetType,
            targetValue: dto.targetValue,
            paceMinSecPerKm: dto.paceMinSecKm.map(Double.init),
            paceMaxSecPerKm: dto.paceMaxSecKm.map(Double.init),
            hrZone: dto.hrZone
        )
    }

    public init(
        index: Int,
        type: StepType,
        targetType: TargetType,
        targetValue: Double,
        paceMinSecPerKm: Double? = nil,
        paceMaxSecPerKm: Double? = nil,
        hrZone: String? = nil
    ) {
        self.index = index
        self.type = type
        self.targetType = targetType
        self.targetValue = targetValue
        self.paceMinSecPerKm = paceMinSecPerKm
        self.paceMaxSecPerKm = paceMaxSecPerKm
        self.hrZone = hrZone
    }
}

/// Short name used by the run-engine brief (`stepStarted(Step)`).
public typealias Step = EnduranceStep

/// One GPS sample fed to `RunEngine`: when it was taken and the runner's
/// cumulative distance since workout start, in metres.
public struct RunEngineSample: Equatable, Sendable {
    public let timestamp: Date
    public let distanceMeters: Double

    public init(timestamp: Date, distanceMeters: Double) {
        self.timestamp = timestamp
        self.distanceMeters = distanceMeters
    }
}

/// How the runner's current rolling pace compares with the current
/// step's target pace range.
public enum PaceDrift: Equatable, Sendable {
    /// Rolling pace is slower than the slowest allowed pace.
    case speedUp
    /// Rolling pace is faster than the fastest allowed pace.
    case slowDown
    /// Rolling pace is inside the allowed range.
    case onTarget
}

/// An announcement the engine makes for one ingested sample. A single
/// sample can produce several events (for example a split, a step
/// completion, and the next step starting).
public enum RunEvent: Equatable, Sendable {
    case stepStarted(EnduranceStep)
    /// The current step is within the configured ending-soon threshold.
    /// `remaining` is in the step's target unit: seconds for time steps,
    /// metres for distance steps. Emitted once per step.
    case stepEndingSoon(EnduranceStep, remaining: Double)
    case stepCompleted(EnduranceStep)
    case paceDrift(PaceDrift)
    /// A whole kilometre was covered. `pace` is that kilometre's pace in
    /// sec/km, interpolated between the samples straddling the boundary.
    case split(km: Int, pace: Double)
    /// The final step completed. Emitted once; later samples return no
    /// events.
    case finished
}
