import Foundation
import SwiftData

// Workout aggregate models. A workout embeds its exercises (with
// sets), endurance steps, brick legs, and telemetry; every child is
// also a top-level row with its own UUID and sync fields, so children
// denormalize their parent id (`workoutId`) alongside the relationship.

@Model
public final class WorkoutSet {
    @Attribute(.unique) public var id: UUID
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

    public var workoutExercise: WorkoutExercise?

    public init(
        id: UUID, workoutExerciseId: UUID, setIndex: Int, setType: SetType,
        weightKg: Double? = nil, reps: Int? = nil, rir: Double? = nil,
        completedAt: Date? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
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
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

extension WorkoutSet {
    public convenience init(dto: WorkoutSetDTO) {
        self.init(
            id: dto.id, workoutExerciseId: dto.workoutExerciseId,
            setIndex: dto.setIndex, setType: dto.setType,
            weightKg: dto.weightKg, reps: dto.reps, rir: dto.rir,
            completedAt: dto.completedAt, createdAt: dto.createdAt,
            updatedAt: dto.updatedAt, deletedAt: dto.deletedAt,
            clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: WorkoutSetDTO) {
        workoutExerciseId = dto.workoutExerciseId
        setIndex = dto.setIndex
        setType = dto.setType
        weightKg = dto.weightKg
        reps = dto.reps
        rir = dto.rir
        completedAt = dto.completedAt
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: WorkoutSetDTO {
        WorkoutSetDTO(
            id: id, workoutExerciseId: workoutExerciseId, setIndex: setIndex,
            setType: setType, weightKg: weightKg, reps: reps, rir: rir,
            completedAt: completedAt, createdAt: createdAt,
            updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> WorkoutSetUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class WorkoutExercise {
    @Attribute(.unique) public var id: UUID
    public var workoutId: UUID
    public var exerciseId: UUID
    public var orderIndex: Int
    public var supersetGroup: String?
    public var targetSets: Int?
    public var targetRepMin: Int?
    public var targetRepMax: Int?
    public var targetRir: Double?
    public var restSec: Int?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    @Relationship(deleteRule: .cascade, inverse: \WorkoutSet.workoutExercise)
    public var workoutSets: [WorkoutSet]?

    public var workout: Workout?

    public init(
        id: UUID, workoutId: UUID, exerciseId: UUID, orderIndex: Int,
        supersetGroup: String? = nil, targetSets: Int? = nil,
        targetRepMin: Int? = nil, targetRepMax: Int? = nil,
        targetRir: Double? = nil, restSec: Int? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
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
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

extension WorkoutExercise {
    public convenience init(dto: WorkoutExerciseDTO) {
        self.init(dto: dto, workoutSets: dto.workoutSets.map { WorkoutSet(dto: $0) })
    }

    private convenience init(
        dto: WorkoutExerciseDTO, workoutSets: [WorkoutSet]
    ) {
        self.init(
            id: dto.id, workoutId: dto.workoutId, exerciseId: dto.exerciseId,
            orderIndex: dto.orderIndex, supersetGroup: dto.supersetGroup,
            targetSets: dto.targetSets, targetRepMin: dto.targetRepMin,
            targetRepMax: dto.targetRepMax, targetRir: dto.targetRir,
            restSec: dto.restSec, createdAt: dto.createdAt,
            updatedAt: dto.updatedAt, deletedAt: dto.deletedAt,
            clientUpdatedAt: dto.clientUpdatedAt
        )
        self.workoutSets = workoutSets
        for set in workoutSets { set.workoutExercise = self }
    }

    public func apply(dto: WorkoutExerciseDTO) {
        workoutId = dto.workoutId
        exerciseId = dto.exerciseId
        orderIndex = dto.orderIndex
        supersetGroup = dto.supersetGroup
        targetSets = dto.targetSets
        targetRepMin = dto.targetRepMin
        targetRepMax = dto.targetRepMax
        targetRir = dto.targetRir
        restSec = dto.restSec
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
        workoutSets = Self.reconciledSets(
            existing: workoutSets ?? [], dtoSets: dto.workoutSets, parent: self
        )
    }

    /// Reuses existing set instances by id, creates new ones, and
    /// detaches sets the DTO no longer contains. Detached instances
    /// stay in the store; the sync loop deletes them via its context.
    private static func reconciledSets(
        existing: [WorkoutSet], dtoSets: [WorkoutSetDTO], parent: WorkoutExercise
    ) -> [WorkoutSet] {
        let byId = Dictionary(uniqueKeysWithValues: existing.map { ($0.id, $0) })
        return dtoSets.map { dtoSet in
            let set = byId[dtoSet.id] ?? WorkoutSet(dto: dtoSet)
            set.apply(dto: dtoSet)
            set.workoutExercise = parent
            return set
        }
    }

    public var dto: WorkoutExerciseDTO {
        WorkoutExerciseDTO(
            id: id, workoutId: workoutId, exerciseId: exerciseId,
            orderIndex: orderIndex, supersetGroup: supersetGroup,
            targetSets: targetSets, targetRepMin: targetRepMin,
            targetRepMax: targetRepMax, targetRir: targetRir, restSec: restSec,
            // Relationships are unordered after a fetch; the DTO
            // contract is ordered by index, so sort on the way out.
            workoutSets: (workoutSets ?? [])
                .sorted { $0.setIndex < $1.setIndex }.map { $0.dto },
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> WorkoutExerciseUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class EnduranceStepRecord {
    @Attribute(.unique) public var id: UUID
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

    public var workout: Workout?

    public init(
        id: UUID, workoutId: UUID, stepIndex: Int, stepType: StepType,
        targetType: TargetType, targetValue: Double,
        paceMinSecKm: Int? = nil, paceMaxSecKm: Int? = nil,
        hrZone: String? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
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
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

extension EnduranceStepRecord {
    public convenience init(dto: EnduranceStepDTO) {
        self.init(
            id: dto.id, workoutId: dto.workoutId, stepIndex: dto.stepIndex,
            stepType: dto.stepType, targetType: dto.targetType,
            targetValue: dto.targetValue, paceMinSecKm: dto.paceMinSecKm,
            paceMaxSecKm: dto.paceMaxSecKm, hrZone: dto.hrZone,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: EnduranceStepDTO) {
        workoutId = dto.workoutId
        stepIndex = dto.stepIndex
        stepType = dto.stepType
        targetType = dto.targetType
        targetValue = dto.targetValue
        paceMinSecKm = dto.paceMinSecKm
        paceMaxSecKm = dto.paceMaxSecKm
        hrZone = dto.hrZone
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: EnduranceStepDTO {
        EnduranceStepDTO(
            id: id, workoutId: workoutId, stepIndex: stepIndex,
            stepType: stepType, targetType: targetType,
            targetValue: targetValue, paceMinSecKm: paceMinSecKm,
            paceMaxSecKm: paceMaxSecKm, hrZone: hrZone,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> EnduranceStepUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class BrickLeg {
    @Attribute(.unique) public var id: UUID
    public var workoutId: UUID
    public var legIndex: Int
    public var discipline: BrickLegDiscipline
    public var transitionTimeSec: Int?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public var workout: Workout?

    public init(
        id: UUID, workoutId: UUID, legIndex: Int,
        discipline: BrickLegDiscipline, transitionTimeSec: Int? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.workoutId = workoutId
        self.legIndex = legIndex
        self.discipline = discipline
        self.transitionTimeSec = transitionTimeSec
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

extension BrickLeg {
    public convenience init(dto: BrickLegDTO) {
        self.init(
            id: dto.id, workoutId: dto.workoutId, legIndex: dto.legIndex,
            discipline: dto.discipline,
            transitionTimeSec: dto.transitionTimeSec,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: BrickLegDTO) {
        workoutId = dto.workoutId
        legIndex = dto.legIndex
        discipline = dto.discipline
        transitionTimeSec = dto.transitionTimeSec
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: BrickLegDTO {
        BrickLegDTO(
            id: id, workoutId: workoutId, legIndex: legIndex,
            discipline: discipline, transitionTimeSec: transitionTimeSec,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> BrickLegUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class EnduranceTelemetry {
    @Attribute(.unique) public var id: UUID
    public var workoutId: UUID
    public var distanceM: Double?
    public var avgPaceSecKm: Double?
    public var elevationGainM: Double?
    public var avgHr: Double?
    /// JSON-encoded `[SplitDTO]` breakdown.
    public var splitsData: Data?
    /// JSON-encoded `[StepActual]` per-step actuals (#46).
    /// Local-only on purpose: the synced DTO has no such field,
    /// and `init(dto:)`/`apply(dto:)` never touch it, so a sync
    /// pull cannot erase the actuals saved with the run.
    public var stepActualsData: Data?
    public var routePolyline: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public var workout: Workout?

    public init(
        id: UUID, workoutId: UUID, distanceM: Double? = nil,
        avgPaceSecKm: Double? = nil, elevationGainM: Double? = nil,
        avgHr: Double? = nil, splitsData: Data? = nil,
        routePolyline: String? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date,
        stepActualsData: Data? = nil
    ) {
        self.id = id
        self.workoutId = workoutId
        self.distanceM = distanceM
        self.avgPaceSecKm = avgPaceSecKm
        self.elevationGainM = elevationGainM
        self.avgHr = avgHr
        self.splitsData = splitsData
        self.stepActualsData = stepActualsData
        self.routePolyline = routePolyline
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public var splits: [SplitDTO]? {
        get {
            guard let splitsData else { return nil }
            return try? ToroJSONCoding.makeDecoder()
                .decode([SplitDTO].self, from: splitsData)
        }
        set {
            splitsData = newValue.flatMap {
                try? ToroJSONCoding.makeEncoder().encode($0)
            }
        }
    }

    /// Per-step actuals saved locally at finish time (#46); nil
    /// for telemetry synced in or saved before this existed.
    public var stepActuals: [StepActual]? {
        get {
            guard let stepActualsData else { return nil }
            return try? ToroJSONCoding.makeDecoder()
                .decode([StepActual].self, from: stepActualsData)
        }
        set {
            stepActualsData = newValue.flatMap {
                try? ToroJSONCoding.makeEncoder().encode($0)
            }
        }
    }
}

extension EnduranceTelemetry {
    public convenience init(dto: EnduranceTelemetryDTO) {
        self.init(
            id: dto.id, workoutId: dto.workoutId, distanceM: dto.distanceM,
            avgPaceSecKm: dto.avgPaceSecKm, elevationGainM: dto.elevationGainM,
            avgHr: dto.avgHr, splitsData: nil,
            routePolyline: dto.routePolyline, createdAt: dto.createdAt,
            updatedAt: dto.updatedAt, deletedAt: dto.deletedAt,
            clientUpdatedAt: dto.clientUpdatedAt
        )
        splits = dto.splits
    }

    public func apply(dto: EnduranceTelemetryDTO) {
        workoutId = dto.workoutId
        distanceM = dto.distanceM
        avgPaceSecKm = dto.avgPaceSecKm
        elevationGainM = dto.elevationGainM
        avgHr = dto.avgHr
        splits = dto.splits
        routePolyline = dto.routePolyline
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: EnduranceTelemetryDTO {
        EnduranceTelemetryDTO(
            id: id, workoutId: workoutId, distanceM: distanceM,
            avgPaceSecKm: avgPaceSecKm, elevationGainM: elevationGainM,
            avgHr: avgHr, splits: splits, routePolyline: routePolyline,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> EnduranceTelemetryUpsertRequest {
        dto.asUpsertRequest()
    }

    public func workoutUploadRequest() -> EnduranceTelemetryWorkoutUploadRequest {
        let base = dto
        return EnduranceTelemetryWorkoutUploadRequest(
            id: base.id, workoutId: base.workoutId, distanceM: base.distanceM,
            avgPaceSecKm: base.avgPaceSecKm,
            elevationGainM: base.elevationGainM, avgHr: base.avgHr,
            splits: base.splits, routePolyline: base.routePolyline,
            clientUpdatedAt: base.clientUpdatedAt
        )
    }
}

@Model
public final class Workout {
    @Attribute(.unique) public var id: UUID
    public var blockId: UUID?
    public var discipline: Discipline
    public var title: String
    public var scheduledDate: Date?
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
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    @Relationship(deleteRule: .cascade, inverse: \WorkoutExercise.workout)
    public var workoutExercises: [WorkoutExercise]?

    @Relationship(deleteRule: .cascade, inverse: \EnduranceStepRecord.workout)
    public var enduranceSteps: [EnduranceStepRecord]?

    @Relationship(deleteRule: .cascade, inverse: \BrickLeg.workout)
    public var brickLegs: [BrickLeg]?

    @Relationship(deleteRule: .cascade, inverse: \EnduranceTelemetry.workout)
    public var telemetry: EnduranceTelemetry?

    public init(
        id: UUID, blockId: UUID? = nil, discipline: Discipline, title: String,
        scheduledDate: Date? = nil, status: WorkoutStatus,
        startedAt: Date? = nil, endedAt: Date? = nil, durationSec: Int? = nil,
        rpe: Double? = nil, notes: String? = nil,
        externalSource: String? = nil, externalId: String? = nil,
        shoeId: UUID? = nil, fuelingNotes: String? = nil,
        swimPoolLengthM: Double? = nil, swimEnvironment: SwimEnvironment? = nil,
        swimPaceSecPer100M: Double? = nil, bikeAvgPowerW: Double? = nil,
        bikeNormalizedPowerW: Double? = nil, bikeAvgCadenceRpm: Double? = nil,
        bikeEnvironment: BikeEnvironment? = nil, bikeTss: Double? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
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
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public var scheduledDay: CalendarDay? {
        get { scheduledDate.map { CalendarDay(date: $0) } }
        set { scheduledDate = newValue?.date }
    }
}

extension Workout {
    public convenience init(dto: WorkoutDTO) {
        self.init(
            id: dto.id, blockId: dto.blockId, discipline: dto.discipline,
            title: dto.title, scheduledDate: dto.scheduledDate?.date,
            status: dto.status, startedAt: dto.startedAt,
            endedAt: dto.endedAt, durationSec: dto.durationSec, rpe: dto.rpe,
            notes: dto.notes, externalSource: dto.externalSource,
            externalId: dto.externalId, shoeId: dto.shoeId,
            fuelingNotes: dto.fuelingNotes,
            swimPoolLengthM: dto.swimPoolLengthM,
            swimEnvironment: dto.swimEnvironment,
            swimPaceSecPer100M: dto.swimPaceSecPer100M,
            bikeAvgPowerW: dto.bikeAvgPowerW,
            bikeNormalizedPowerW: dto.bikeNormalizedPowerW,
            bikeAvgCadenceRpm: dto.bikeAvgCadenceRpm,
            bikeEnvironment: dto.bikeEnvironment, bikeTss: dto.bikeTss,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
        let exercises = dto.workoutExercises.map { WorkoutExercise(dto: $0) }
        for exercise in exercises { exercise.workout = self }
        workoutExercises = exercises
        let steps = dto.enduranceSteps.map { EnduranceStepRecord(dto: $0) }
        for step in steps { step.workout = self }
        enduranceSteps = steps
        let legs = dto.brickLegs.map { BrickLeg(dto: $0) }
        for leg in legs { leg.workout = self }
        brickLegs = legs
    }

    /// Reuses existing child instances by id, applies each DTO, drops
    /// children the DTO no longer contains (detached instances stay in
    /// the store until the sync loop deletes them via its context).
    public func apply(dto: WorkoutDTO) {
        blockId = dto.blockId
        discipline = dto.discipline
        title = dto.title
        scheduledDate = dto.scheduledDate?.date
        status = dto.status
        startedAt = dto.startedAt
        endedAt = dto.endedAt
        durationSec = dto.durationSec
        rpe = dto.rpe
        notes = dto.notes
        externalSource = dto.externalSource
        externalId = dto.externalId
        shoeId = dto.shoeId
        fuelingNotes = dto.fuelingNotes
        swimPoolLengthM = dto.swimPoolLengthM
        swimEnvironment = dto.swimEnvironment
        swimPaceSecPer100M = dto.swimPaceSecPer100M
        bikeAvgPowerW = dto.bikeAvgPowerW
        bikeNormalizedPowerW = dto.bikeNormalizedPowerW
        bikeAvgCadenceRpm = dto.bikeAvgCadenceRpm
        bikeEnvironment = dto.bikeEnvironment
        bikeTss = dto.bikeTss
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt

        workoutExercises = Self.reconciled(
            existing: workoutExercises ?? [], dtos: dto.workoutExercises,
            make: { WorkoutExercise(dto: $0) },
            apply: { $0.apply(dto: $1) },
            link: { $0.workout = self }
        )
        enduranceSteps = Self.reconciled(
            existing: enduranceSteps ?? [], dtos: dto.enduranceSteps,
            make: { EnduranceStepRecord(dto: $0) },
            apply: { $0.apply(dto: $1) },
            link: { $0.workout = self }
        )
        brickLegs = Self.reconciled(
            existing: brickLegs ?? [], dtos: dto.brickLegs,
            make: { BrickLeg(dto: $0) },
            apply: { $0.apply(dto: $1) },
            link: { $0.workout = self }
        )
    }

    private static func reconciled<Model: PersistentModel, DTO: SyncedResource>(
        existing: [Model], dtos: [DTO],
        make: (DTO) -> Model,
        apply: (Model, DTO) -> Void,
        link: (Model) -> Void
    ) -> [Model] where Model.ID == UUID {
        let byId = Dictionary(uniqueKeysWithValues: existing.map { ($0.id, $0) })
        return dtos.map { dto in
            let model = byId[dto.id] ?? make(dto)
            apply(model, dto)
            link(model)
            return model
        }
    }

    public var dto: WorkoutDTO {
        WorkoutDTO(
            id: id, blockId: blockId, discipline: discipline, title: title,
            scheduledDate: scheduledDay, status: status,
            startedAt: startedAt, endedAt: endedAt, durationSec: durationSec,
            rpe: rpe, notes: notes, externalSource: externalSource,
            externalId: externalId, shoeId: shoeId, fuelingNotes: fuelingNotes,
            swimPoolLengthM: swimPoolLengthM,
            swimEnvironment: swimEnvironment,
            swimPaceSecPer100M: swimPaceSecPer100M,
            bikeAvgPowerW: bikeAvgPowerW,
            bikeNormalizedPowerW: bikeNormalizedPowerW,
            bikeAvgCadenceRpm: bikeAvgCadenceRpm,
            bikeEnvironment: bikeEnvironment, bikeTss: bikeTss,
            workoutExercises: (workoutExercises ?? [])
                .sorted { $0.orderIndex < $1.orderIndex }.map { $0.dto },
            enduranceSteps: (enduranceSteps ?? [])
                .sorted { $0.stepIndex < $1.stepIndex }.map { $0.dto },
            brickLegs: (brickLegs ?? [])
                .sorted { $0.legIndex < $1.legIndex }.map { $0.dto },
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> WorkoutUpsertRequest {
        dto.asUpsertRequest()
    }
}

/// The SwiftData schema for the local Toro store.
public enum ToroSchema {
    public static let models: [any PersistentModel.Type] = [
        TrainingBlock.self, Exercise.self, GymProfile.self, Shoe.self,
        ReadinessCheckin.self, FeedbackItem.self, PadelMatch.self,
        StepBucket.self, AppSettings.self, Workout.self,
        WorkoutExercise.self, WorkoutSet.self, EnduranceStepRecord.self,
        BrickLeg.self, EnduranceTelemetry.self, OutboxEntry.self, SyncCursor.self,
    ]

    public static func makeContainer(inMemory: Bool = false) throws -> ModelContainer {
        let configuration = ModelConfiguration(
            "Toro", schema: Schema(models), isStoredInMemoryOnly: inMemory
        )
        return try ModelContainer(for: Schema(models), configurations: [configuration])
    }

    public static var schema: Schema {
        Schema(models)
    }
}
