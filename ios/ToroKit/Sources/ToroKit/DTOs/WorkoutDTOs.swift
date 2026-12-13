import Foundation

// DTOs for workouts and their embedded children. A workout upsert
// embeds `workout_exercises` (with nested `workout_sets`),
// `endurance_steps`, and `brick_legs`; each child also has its own
// resource path for direct reconciliation.

public struct WorkoutSetDTO: SyncedResource {
    public typealias UpsertRequest = WorkoutSetUpsertRequest

    public var id: UUID
    public var workoutExerciseId: UUID
    public var setIndex: Int
    public var setType: SetType
    public var weightKg: Double?
    public var reps: Int?
    public var rir: Double?
    public var completedAt: Date?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "workout-sets"

    public init(
        id: UUID, workoutExerciseId: UUID, setIndex: Int, setType: SetType,
        weightKg: Double? = nil, reps: Int? = nil, rir: Double? = nil,
        completedAt: Date? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutExerciseId = workoutExerciseId
        self.setIndex = setIndex
        self.setType = setType
        self.weightKg = weightKg
        self.reps = reps
        self.rir = rir
        self.completedAt = completedAt
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> WorkoutSetUpsertRequest {
        WorkoutSetUpsertRequest(
            id: id, workoutExerciseId: workoutExerciseId, setIndex: setIndex,
            setType: setType, weightKg: weightKg, reps: reps, rir: rir,
            completedAt: completedAt, clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct WorkoutSetUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var workoutExerciseId: UUID
    public var setIndex: Int
    public var setType: SetType
    public var weightKg: Double?
    public var reps: Int?
    public var rir: Double?
    public var completedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "workout-sets"

    public init(
        id: UUID, workoutExerciseId: UUID, setIndex: Int, setType: SetType,
        weightKg: Double? = nil, reps: Int? = nil, rir: Double? = nil,
        completedAt: Date? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutExerciseId = workoutExerciseId
        self.setIndex = setIndex
        self.setType = setType
        self.weightKg = weightKg
        self.reps = reps
        self.rir = rir
        self.completedAt = completedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

public struct WorkoutExerciseDTO: SyncedResource {
    public typealias UpsertRequest = WorkoutExerciseUpsertRequest

    public var id: UUID
    public var workoutId: UUID
    public var exerciseId: UUID
    public var orderIndex: Int
    public var supersetGroup: String?
    public var targetSets: Int?
    public var targetRepMin: Int?
    public var targetRepMax: Int?
    public var targetRir: Double?
    public var restSec: Int?
    public var workoutSets: [WorkoutSetDTO]
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date
    public var guardrailWarnings: [GuardrailViolationDTO]?

    public static let resourcePath = "workout-exercises"

    public init(
        id: UUID, workoutId: UUID, exerciseId: UUID, orderIndex: Int,
        supersetGroup: String? = nil, targetSets: Int? = nil,
        targetRepMin: Int? = nil, targetRepMax: Int? = nil,
        targetRir: Double? = nil, restSec: Int? = nil,
        workoutSets: [WorkoutSetDTO] = [],
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date, guardrailWarnings: [GuardrailViolationDTO]? = nil
    ) {
        self.id = id
        self.workoutId = workoutId
        self.exerciseId = exerciseId
        self.orderIndex = orderIndex
        self.supersetGroup = supersetGroup
        self.targetSets = targetSets
        self.targetRepMin = targetRepMin
        self.targetRepMax = targetRepMax
        self.targetRir = targetRir
        self.restSec = restSec
        self.workoutSets = workoutSets
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
        self.guardrailWarnings = guardrailWarnings
    }

    public func asUpsertRequest() -> WorkoutExerciseUpsertRequest {
        WorkoutExerciseUpsertRequest(
            id: id, workoutId: workoutId, exerciseId: exerciseId,
            orderIndex: orderIndex, supersetGroup: supersetGroup,
            targetSets: targetSets, targetRepMin: targetRepMin,
            targetRepMax: targetRepMax, targetRir: targetRir,
            restSec: restSec,
            workoutSets: workoutSets.map { $0.asUpsertRequest() },
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct WorkoutExerciseUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var workoutId: UUID
    public var exerciseId: UUID
    public var orderIndex: Int
    public var supersetGroup: String?
    public var targetSets: Int?
    public var targetRepMin: Int?
    public var targetRepMax: Int?
    public var targetRir: Double?
    public var restSec: Int?
    public var workoutSets: [WorkoutSetUpsertRequest]
    public var overrideReason: String?
    public var clientUpdatedAt: Date

    public static let resourcePath = "workout-exercises"

    public init(
        id: UUID, workoutId: UUID, exerciseId: UUID, orderIndex: Int,
        supersetGroup: String? = nil, targetSets: Int? = nil,
        targetRepMin: Int? = nil, targetRepMax: Int? = nil,
        targetRir: Double? = nil, restSec: Int? = nil,
        workoutSets: [WorkoutSetUpsertRequest] = [],
        overrideReason: String? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutId = workoutId
        self.exerciseId = exerciseId
        self.orderIndex = orderIndex
        self.supersetGroup = supersetGroup
        self.targetSets = targetSets
        self.targetRepMin = targetRepMin
        self.targetRepMax = targetRepMax
        self.targetRir = targetRir
        self.restSec = restSec
        self.workoutSets = workoutSets
        self.overrideReason = overrideReason
        self.clientUpdatedAt = clientUpdatedAt
    }
}

public struct EnduranceStepDTO: SyncedResource {
    public typealias UpsertRequest = EnduranceStepUpsertRequest

    public var id: UUID
    public var workoutId: UUID
    public var stepIndex: Int
    public var stepType: StepType
    public var targetType: TargetType
    public var targetValue: Double
    public var paceMinSecKm: Int?
    public var paceMaxSecKm: Int?
    public var hrZone: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date
    public var guardrailWarnings: [GuardrailViolationDTO]?

    public static let resourcePath = "endurance-steps"

    public init(
        id: UUID, workoutId: UUID, stepIndex: Int, stepType: StepType,
        targetType: TargetType, targetValue: Double,
        paceMinSecKm: Int? = nil, paceMaxSecKm: Int? = nil,
        hrZone: String? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date, guardrailWarnings: [GuardrailViolationDTO]? = nil
    ) {
        self.id = id
        self.workoutId = workoutId
        self.stepIndex = stepIndex
        self.stepType = stepType
        self.targetType = targetType
        self.targetValue = targetValue
        self.paceMinSecKm = paceMinSecKm
        self.paceMaxSecKm = paceMaxSecKm
        self.hrZone = hrZone
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
        self.guardrailWarnings = guardrailWarnings
    }

    public func asUpsertRequest() -> EnduranceStepUpsertRequest {
        EnduranceStepUpsertRequest(
            id: id, workoutId: workoutId, stepIndex: stepIndex,
            stepType: stepType, targetType: targetType,
            targetValue: targetValue, paceMinSecKm: paceMinSecKm,
            paceMaxSecKm: paceMaxSecKm, hrZone: hrZone,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct EnduranceStepUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var workoutId: UUID
    public var stepIndex: Int
    public var stepType: StepType
    public var targetType: TargetType
    public var targetValue: Double
    public var paceMinSecKm: Int?
    public var paceMaxSecKm: Int?
    public var hrZone: String?
    public var overrideReason: String?
    public var clientUpdatedAt: Date

    public static let resourcePath = "endurance-steps"

    public init(
        id: UUID, workoutId: UUID, stepIndex: Int, stepType: StepType,
        targetType: TargetType, targetValue: Double,
        paceMinSecKm: Int? = nil, paceMaxSecKm: Int? = nil,
        hrZone: String? = nil, overrideReason: String? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutId = workoutId
        self.stepIndex = stepIndex
        self.stepType = stepType
        self.targetType = targetType
        self.targetValue = targetValue
        self.paceMinSecKm = paceMinSecKm
        self.paceMaxSecKm = paceMaxSecKm
        self.hrZone = hrZone
        self.overrideReason = overrideReason
        self.clientUpdatedAt = clientUpdatedAt
    }
}

public struct BrickLegDTO: SyncedResource {
    public typealias UpsertRequest = BrickLegUpsertRequest

    public var id: UUID
    public var workoutId: UUID
    public var legIndex: Int
    public var discipline: BrickLegDiscipline
    public var transitionTimeSec: Int?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "brick-legs"

    public init(
        id: UUID, workoutId: UUID, legIndex: Int,
        discipline: BrickLegDiscipline, transitionTimeSec: Int? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutId = workoutId
        self.legIndex = legIndex
        self.discipline = discipline
        self.transitionTimeSec = transitionTimeSec
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> BrickLegUpsertRequest {
        BrickLegUpsertRequest(
            id: id, workoutId: workoutId, legIndex: legIndex,
            discipline: discipline, transitionTimeSec: transitionTimeSec,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct BrickLegUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var workoutId: UUID
    public var legIndex: Int
    public var discipline: BrickLegDiscipline
    public var transitionTimeSec: Int?
    public var clientUpdatedAt: Date

    public static let resourcePath = "brick-legs"

    public init(
        id: UUID, workoutId: UUID, legIndex: Int,
        discipline: BrickLegDiscipline, transitionTimeSec: Int? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutId = workoutId
        self.legIndex = legIndex
        self.discipline = discipline
        self.transitionTimeSec = transitionTimeSec
        self.clientUpdatedAt = clientUpdatedAt
    }
}

/// One per-split segment of endurance telemetry (no id or sync fields).
public struct SplitDTO: Codable, Equatable, Sendable {
    public var index: Int
    public var distanceM: Double?
    public var durationSec: Int?
    public var avgPaceSecKm: Double?
    public var avgHr: Double?

    public init(
        index: Int, distanceM: Double? = nil, durationSec: Int? = nil,
        avgPaceSecKm: Double? = nil, avgHr: Double? = nil
    ) {
        self.index = index
        self.distanceM = distanceM
        self.durationSec = durationSec
        self.avgPaceSecKm = avgPaceSecKm
        self.avgHr = avgHr
    }
}

public struct EnduranceTelemetryDTO: SyncedResource {
    public typealias UpsertRequest = EnduranceTelemetryUpsertRequest

    public var id: UUID
    public var workoutId: UUID
    public var distanceM: Double?
    public var avgPaceSecKm: Double?
    public var elevationGainM: Double?
    public var avgHr: Double?
    /// Nil when the server sends `null` or omits the field.
    public var splits: [SplitDTO]?
    public var routePolyline: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "endurance-telemetry"

    public init(
        id: UUID, workoutId: UUID, distanceM: Double? = nil,
        avgPaceSecKm: Double? = nil, elevationGainM: Double? = nil,
        avgHr: Double? = nil, splits: [SplitDTO]? = nil,
        routePolyline: String? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutId = workoutId
        self.distanceM = distanceM
        self.avgPaceSecKm = avgPaceSecKm
        self.elevationGainM = elevationGainM
        self.avgHr = avgHr
        self.splits = splits
        self.routePolyline = routePolyline
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> EnduranceTelemetryUpsertRequest {
        EnduranceTelemetryUpsertRequest(
            id: id, workoutId: workoutId, distanceM: distanceM,
            avgPaceSecKm: avgPaceSecKm, elevationGainM: elevationGainM,
            avgHr: avgHr, splits: splits, routePolyline: routePolyline,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct EnduranceTelemetryUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var workoutId: UUID
    public var distanceM: Double?
    public var avgPaceSecKm: Double?
    public var elevationGainM: Double?
    public var avgHr: Double?
    public var splits: [SplitDTO]?
    public var routePolyline: String?
    public var clientUpdatedAt: Date

    public static let resourcePath = "endurance-telemetry"

    public init(
        id: UUID, workoutId: UUID, distanceM: Double? = nil,
        avgPaceSecKm: Double? = nil, elevationGainM: Double? = nil,
        avgHr: Double? = nil, splits: [SplitDTO]? = nil,
        routePolyline: String? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutId = workoutId
        self.distanceM = distanceM
        self.avgPaceSecKm = avgPaceSecKm
        self.elevationGainM = elevationGainM
        self.avgHr = avgHr
        self.splits = splits
        self.routePolyline = routePolyline
        self.clientUpdatedAt = clientUpdatedAt
    }
}

/// Body for `PUT /api/workouts/{id}/telemetry`; the path is authoritative
/// for the workout, so `workoutId` is optional here.
public struct EnduranceTelemetryWorkoutUploadRequest: Codable, Sendable {
    public var id: UUID
    public var workoutId: UUID?
    public var distanceM: Double?
    public var avgPaceSecKm: Double?
    public var elevationGainM: Double?
    public var avgHr: Double?
    public var splits: [SplitDTO]?
    public var routePolyline: String?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, workoutId: UUID? = nil, distanceM: Double? = nil,
        avgPaceSecKm: Double? = nil, elevationGainM: Double? = nil,
        avgHr: Double? = nil, splits: [SplitDTO]? = nil,
        routePolyline: String? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutId = workoutId
        self.distanceM = distanceM
        self.avgPaceSecKm = avgPaceSecKm
        self.elevationGainM = elevationGainM
        self.avgHr = avgHr
        self.splits = splits
        self.routePolyline = routePolyline
        self.clientUpdatedAt = clientUpdatedAt
    }
}

public struct WorkoutDTO: SyncedResource {
    public typealias UpsertRequest = WorkoutUpsertRequest

    public var id: UUID
    public var blockId: UUID?
    public var discipline: Discipline
    public var title: String
    public var scheduledDate: CalendarDay?
    public var status: WorkoutStatus
    public var startedAt: Date?
    public var endedAt: Date?
    public var durationSec: Int?
    public var rpe: Double?
    public var notes: String?
    public var externalSource: String?
    public var externalId: String?
    public var shoeId: UUID?
    public var fuelingNotes: String?
    public var swimPoolLengthM: Double?
    public var swimEnvironment: SwimEnvironment?
    public var swimPaceSecPer100M: Double?
    public var bikeAvgPowerW: Double?
    public var bikeNormalizedPowerW: Double?
    public var bikeAvgCadenceRpm: Double?
    public var bikeEnvironment: BikeEnvironment?
    public var bikeTss: Double?
    public var workoutExercises: [WorkoutExerciseDTO]
    public var enduranceSteps: [EnduranceStepDTO]
    public var brickLegs: [BrickLegDTO]
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date
    public var guardrailWarnings: [GuardrailViolationDTO]?

    public static let resourcePath = "workouts"

    public init(
        id: UUID, blockId: UUID? = nil, discipline: Discipline, title: String,
        scheduledDate: CalendarDay? = nil, status: WorkoutStatus,
        startedAt: Date? = nil, endedAt: Date? = nil, durationSec: Int? = nil,
        rpe: Double? = nil, notes: String? = nil,
        externalSource: String? = nil, externalId: String? = nil,
        shoeId: UUID? = nil, fuelingNotes: String? = nil,
        swimPoolLengthM: Double? = nil, swimEnvironment: SwimEnvironment? = nil,
        swimPaceSecPer100M: Double? = nil, bikeAvgPowerW: Double? = nil,
        bikeNormalizedPowerW: Double? = nil, bikeAvgCadenceRpm: Double? = nil,
        bikeEnvironment: BikeEnvironment? = nil, bikeTss: Double? = nil,
        workoutExercises: [WorkoutExerciseDTO] = [],
        enduranceSteps: [EnduranceStepDTO] = [], brickLegs: [BrickLegDTO] = [],
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date, guardrailWarnings: [GuardrailViolationDTO]? = nil
    ) {
        self.id = id
        self.blockId = blockId
        self.discipline = discipline
        self.title = title
        self.scheduledDate = scheduledDate
        self.status = status
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.durationSec = durationSec
        self.rpe = rpe
        self.notes = notes
        self.externalSource = externalSource
        self.externalId = externalId
        self.shoeId = shoeId
        self.fuelingNotes = fuelingNotes
        self.swimPoolLengthM = swimPoolLengthM
        self.swimEnvironment = swimEnvironment
        self.swimPaceSecPer100M = swimPaceSecPer100M
        self.bikeAvgPowerW = bikeAvgPowerW
        self.bikeNormalizedPowerW = bikeNormalizedPowerW
        self.bikeAvgCadenceRpm = bikeAvgCadenceRpm
        self.bikeEnvironment = bikeEnvironment
        self.bikeTss = bikeTss
        self.workoutExercises = workoutExercises
        self.enduranceSteps = enduranceSteps
        self.brickLegs = brickLegs
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
        self.guardrailWarnings = guardrailWarnings
    }

    public func asUpsertRequest() -> WorkoutUpsertRequest {
        WorkoutUpsertRequest(
            id: id, blockId: blockId, discipline: discipline, title: title,
            scheduledDate: scheduledDate, status: status,
            startedAt: startedAt, endedAt: endedAt, durationSec: durationSec,
            rpe: rpe, notes: notes, externalSource: externalSource,
            externalId: externalId, shoeId: shoeId, fuelingNotes: fuelingNotes,
            swimPoolLengthM: swimPoolLengthM, swimEnvironment: swimEnvironment,
            swimPaceSecPer100M: swimPaceSecPer100M,
            bikeAvgPowerW: bikeAvgPowerW, bikeNormalizedPowerW: bikeNormalizedPowerW,
            bikeAvgCadenceRpm: bikeAvgCadenceRpm, bikeEnvironment: bikeEnvironment,
            bikeTss: bikeTss,
            workoutExercises: workoutExercises.map { $0.asUpsertRequest() },
            enduranceSteps: enduranceSteps.map { $0.asUpsertRequest() },
            brickLegs: brickLegs.map { $0.asUpsertRequest() },
            clientUpdatedAt: clientUpdatedAt
        )
    }

    // Custom encoding: `swimPaceSecPer100M` must become
    // `swim_pace_sec_per_100m`; the standard snake_case conversion
    // drops the underscore before `100`. Decoding stays synthesized.
    public func encode(to encoder: Encoder) throws {
        enum Keys: String, CodingKey {
            case id, blockId, discipline, title, scheduledDate, status
            case startedAt, endedAt, durationSec, rpe, notes, externalSource
            case externalId, shoeId, fuelingNotes, swimPoolLengthM
            case swimEnvironment, bikeAvgPowerW, bikeNormalizedPowerW
            case bikeAvgCadenceRpm, bikeEnvironment, bikeTss
            case workoutExercises, enduranceSteps, brickLegs
            case createdAt, updatedAt, deletedAt, clientUpdatedAt
            case guardrailWarnings
            case swimPaceSecPer100M = "swim_pace_sec_per_100m"
        }
        var container = encoder.container(keyedBy: Keys.self)
        try container.encode(id, forKey: .id)
        try container.encodeIfPresent(blockId, forKey: .blockId)
        try container.encode(discipline, forKey: .discipline)
        try container.encode(title, forKey: .title)
        try container.encodeIfPresent(scheduledDate, forKey: .scheduledDate)
        try container.encode(status, forKey: .status)
        try container.encodeIfPresent(startedAt, forKey: .startedAt)
        try container.encodeIfPresent(endedAt, forKey: .endedAt)
        try container.encodeIfPresent(durationSec, forKey: .durationSec)
        try container.encodeIfPresent(rpe, forKey: .rpe)
        try container.encodeIfPresent(notes, forKey: .notes)
        try container.encodeIfPresent(externalSource, forKey: .externalSource)
        try container.encodeIfPresent(externalId, forKey: .externalId)
        try container.encodeIfPresent(shoeId, forKey: .shoeId)
        try container.encodeIfPresent(fuelingNotes, forKey: .fuelingNotes)
        try container.encodeIfPresent(swimPoolLengthM, forKey: .swimPoolLengthM)
        try container.encodeIfPresent(swimEnvironment, forKey: .swimEnvironment)
        try container.encodeIfPresent(swimPaceSecPer100M, forKey: .swimPaceSecPer100M)
        try container.encodeIfPresent(bikeAvgPowerW, forKey: .bikeAvgPowerW)
        try container.encodeIfPresent(bikeNormalizedPowerW, forKey: .bikeNormalizedPowerW)
        try container.encodeIfPresent(bikeAvgCadenceRpm, forKey: .bikeAvgCadenceRpm)
        try container.encodeIfPresent(bikeEnvironment, forKey: .bikeEnvironment)
        try container.encodeIfPresent(bikeTss, forKey: .bikeTss)
        try container.encode(workoutExercises, forKey: .workoutExercises)
        try container.encode(enduranceSteps, forKey: .enduranceSteps)
        try container.encode(brickLegs, forKey: .brickLegs)
        try container.encode(createdAt, forKey: .createdAt)
        try container.encode(updatedAt, forKey: .updatedAt)
        try container.encodeIfPresent(deletedAt, forKey: .deletedAt)
        try container.encode(clientUpdatedAt, forKey: .clientUpdatedAt)
        try container.encodeIfPresent(guardrailWarnings, forKey: .guardrailWarnings)
    }
}

public struct WorkoutUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var blockId: UUID?
    public var discipline: Discipline
    public var title: String
    public var scheduledDate: CalendarDay?
    public var status: WorkoutStatus
    public var startedAt: Date?
    public var endedAt: Date?
    public var durationSec: Int?
    public var rpe: Double?
    public var notes: String?
    public var externalSource: String?
    public var externalId: String?
    public var shoeId: UUID?
    public var fuelingNotes: String?
    public var swimPoolLengthM: Double?
    public var swimEnvironment: SwimEnvironment?
    public var swimPaceSecPer100M: Double?
    public var bikeAvgPowerW: Double?
    public var bikeNormalizedPowerW: Double?
    public var bikeAvgCadenceRpm: Double?
    public var bikeEnvironment: BikeEnvironment?
    public var bikeTss: Double?
    public var workoutExercises: [WorkoutExerciseUpsertRequest]
    public var enduranceSteps: [EnduranceStepUpsertRequest]
    /// Optional on the wire: omit to leave stored legs untouched, send
    /// (possibly empty) to reconcile them exactly.
    public var brickLegs: [BrickLegUpsertRequest]?
    public var overrideReason: String?
    public var clientUpdatedAt: Date

    public static let resourcePath = "workouts"

    public init(
        id: UUID, blockId: UUID? = nil, discipline: Discipline, title: String,
        scheduledDate: CalendarDay? = nil, status: WorkoutStatus,
        startedAt: Date? = nil, endedAt: Date? = nil, durationSec: Int? = nil,
        rpe: Double? = nil, notes: String? = nil,
        externalSource: String? = nil, externalId: String? = nil,
        shoeId: UUID? = nil, fuelingNotes: String? = nil,
        swimPoolLengthM: Double? = nil, swimEnvironment: SwimEnvironment? = nil,
        swimPaceSecPer100M: Double? = nil, bikeAvgPowerW: Double? = nil,
        bikeNormalizedPowerW: Double? = nil, bikeAvgCadenceRpm: Double? = nil,
        bikeEnvironment: BikeEnvironment? = nil, bikeTss: Double? = nil,
        workoutExercises: [WorkoutExerciseUpsertRequest] = [],
        enduranceSteps: [EnduranceStepUpsertRequest] = [],
        brickLegs: [BrickLegUpsertRequest]? = nil,
        overrideReason: String? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.blockId = blockId
        self.discipline = discipline
        self.title = title
        self.scheduledDate = scheduledDate
        self.status = status
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.durationSec = durationSec
        self.rpe = rpe
        self.notes = notes
        self.externalSource = externalSource
        self.externalId = externalId
        self.shoeId = shoeId
        self.fuelingNotes = fuelingNotes
        self.swimPoolLengthM = swimPoolLengthM
        self.swimEnvironment = swimEnvironment
        self.swimPaceSecPer100M = swimPaceSecPer100M
        self.bikeAvgPowerW = bikeAvgPowerW
        self.bikeNormalizedPowerW = bikeNormalizedPowerW
        self.bikeAvgCadenceRpm = bikeAvgCadenceRpm
        self.bikeEnvironment = bikeEnvironment
        self.bikeTss = bikeTss
        self.workoutExercises = workoutExercises
        self.enduranceSteps = enduranceSteps
        self.brickLegs = brickLegs
        self.overrideReason = overrideReason
        self.clientUpdatedAt = clientUpdatedAt
    }

    // Custom encoding for `swim_pace_sec_per_100m` (see WorkoutDTO).
    public func encode(to encoder: Encoder) throws {
        enum Keys: String, CodingKey {
            case id, blockId, discipline, title, scheduledDate, status
            case startedAt, endedAt, durationSec, rpe, notes, externalSource
            case externalId, shoeId, fuelingNotes, swimPoolLengthM
            case swimEnvironment, bikeAvgPowerW, bikeNormalizedPowerW
            case bikeAvgCadenceRpm, bikeEnvironment, bikeTss
            case workoutExercises, enduranceSteps, brickLegs
            case overrideReason, clientUpdatedAt
            case swimPaceSecPer100M = "swim_pace_sec_per_100m"
        }
        var container = encoder.container(keyedBy: Keys.self)
        try container.encode(id, forKey: .id)
        try container.encodeIfPresent(blockId, forKey: .blockId)
        try container.encode(discipline, forKey: .discipline)
        try container.encode(title, forKey: .title)
        try container.encodeIfPresent(scheduledDate, forKey: .scheduledDate)
        try container.encode(status, forKey: .status)
        try container.encodeIfPresent(startedAt, forKey: .startedAt)
        try container.encodeIfPresent(endedAt, forKey: .endedAt)
        try container.encodeIfPresent(durationSec, forKey: .durationSec)
        try container.encodeIfPresent(rpe, forKey: .rpe)
        try container.encodeIfPresent(notes, forKey: .notes)
        try container.encodeIfPresent(externalSource, forKey: .externalSource)
        try container.encodeIfPresent(externalId, forKey: .externalId)
        try container.encodeIfPresent(shoeId, forKey: .shoeId)
        try container.encodeIfPresent(fuelingNotes, forKey: .fuelingNotes)
        try container.encodeIfPresent(swimPoolLengthM, forKey: .swimPoolLengthM)
        try container.encodeIfPresent(swimEnvironment, forKey: .swimEnvironment)
        try container.encodeIfPresent(swimPaceSecPer100M, forKey: .swimPaceSecPer100M)
        try container.encodeIfPresent(bikeAvgPowerW, forKey: .bikeAvgPowerW)
        try container.encodeIfPresent(bikeNormalizedPowerW, forKey: .bikeNormalizedPowerW)
        try container.encodeIfPresent(bikeAvgCadenceRpm, forKey: .bikeAvgCadenceRpm)
        try container.encodeIfPresent(bikeEnvironment, forKey: .bikeEnvironment)
        try container.encodeIfPresent(bikeTss, forKey: .bikeTss)
        try container.encode(workoutExercises, forKey: .workoutExercises)
        try container.encode(enduranceSteps, forKey: .enduranceSteps)
        try container.encodeIfPresent(brickLegs, forKey: .brickLegs)
        try container.encodeIfPresent(overrideReason, forKey: .overrideReason)
        try container.encode(clientUpdatedAt, forKey: .clientUpdatedAt)
    }
}
