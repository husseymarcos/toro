import Foundation

/// Editable fields of one endurance step, before it becomes an
/// `EnduranceStepDTO` row. `targetValue` is in seconds for a time
/// target and metres for a distance target (the backend
/// `target_value` column); pace bounds are sec/km, fastest first.
public struct RunStepDraft: Equatable, Sendable, Identifiable {
    public var id: UUID
    public var stepType: StepType
    public var targetType: TargetType
    public var targetValue: Double
    public var paceMinSecKm: Int?
    public var paceMaxSecKm: Int?
    public var hrZone: String?

    public init(
        id: UUID = UUID(),
        stepType: StepType,
        targetType: TargetType,
        targetValue: Double,
        paceMinSecKm: Int? = nil,
        paceMaxSecKm: Int? = nil,
        hrZone: String? = nil
    ) {
        self.id = id
        self.stepType = stepType
        self.targetType = targetType
        self.targetValue = targetValue
        self.paceMinSecKm = paceMinSecKm
        self.paceMaxSecKm = paceMaxSecKm
        self.hrZone = hrZone
    }

    public init(dto: EnduranceStepDTO) {
        self.init(
            id: dto.id, stepType: dto.stepType, targetType: dto.targetType,
            targetValue: dto.targetValue, paceMinSecKm: dto.paceMinSecKm,
            paceMaxSecKm: dto.paceMaxSecKm, hrZone: dto.hrZone
        )
    }

    /// Whether the editable fields match a stored step (the id and
    /// `stepIndex` are compared separately by the caller).
    public func matches(_ dto: EnduranceStepDTO) -> Bool {
        stepType == dto.stepType
            && targetType == dto.targetType
            && targetValue == dto.targetValue
            && paceMinSecKm == dto.paceMinSecKm
            && paceMaxSecKm == dto.paceMaxSecKm
            && hrZone == dto.hrZone
    }
}

/// One block in the run builder: either a single step, or a repeat
/// block ("6 × 400 m / 90 s") that expands into ordered steps on
/// save. Repeat blocks keep one stable UUID per repetition, so
/// growing or shrinking the count never renumbers the repetitions
/// that already exist.
public enum RunBuilderBlock: Equatable, Sendable, Identifiable {
    case single(RunStepDraft)
    case repeated(
        work: RunStepDraft, recovery: RunStepDraft?, count: Int,
        repIDs: [UUID], recoveryRepIDs: [UUID]
    )

    public var id: UUID {
        switch self {
        case .single(let draft):
            return draft.id
        case .repeated(let work, _, _, let repIDs, _):
            return repIDs.first ?? work.id
        }
    }

    public static func repeated(
        work: RunStepDraft, recovery: RunStepDraft?, count: Int
    ) -> RunBuilderBlock {
        let total = max(1, count)
        var repIDs = [work.id]
        repIDs.append(contentsOf: (1..<total).map { _ in UUID() })
        var recoveryRepIDs: [UUID] = []
        if let recovery {
            recoveryRepIDs = [recovery.id]
            recoveryRepIDs.append(contentsOf: (1..<total).map { _ in UUID() })
        }
        return .repeated(
            work: work, recovery: recovery, count: total,
            repIDs: repIDs, recoveryRepIDs: recoveryRepIDs
        )
    }

    /// Grows with fresh ids or shrinks by truncation, keeping the
    /// surviving repetitions' ids (and therefore their stored rows).
    public mutating func setRepeatCount(_ newCount: Int) {
        guard case .repeated(let work, let recovery, _, var repIDs, var recoveryRepIDs) = self else {
            return
        }
        let total = max(1, newCount)
        if repIDs.isEmpty { repIDs = [work.id] }
        while repIDs.count < total { repIDs.append(UUID()) }
        repIDs = Array(repIDs.prefix(total))
        if let recovery {
            if recoveryRepIDs.isEmpty { recoveryRepIDs = [recovery.id] }
            while recoveryRepIDs.count < total { recoveryRepIDs.append(UUID()) }
            recoveryRepIDs = Array(recoveryRepIDs.prefix(total))
        }
        self = .repeated(
            work: work, recovery: recovery, count: total,
            repIDs: repIDs, recoveryRepIDs: recoveryRepIDs
        )
    }
}

/// The structured-run builder behind issue #44: an ordered list of
/// blocks (single steps and repeat blocks) for one planned run
/// workout. `expand()` flattens repeat blocks into the ordered
/// steps the API stores; `makeWorkout(...)` builds the workout DTO
/// whose nested `endurance_steps` round-trip through
/// `PUT /api/workouts/{id}` unchanged (ADR-0001).
public struct RunBuilder: Equatable, Sendable {
    public var title: String
    public var scheduledDate: CalendarDay?
    public var blocks: [RunBuilderBlock]

    public init(title: String, scheduledDate: CalendarDay?, blocks: [RunBuilderBlock]) {
        self.title = title
        self.scheduledDate = scheduledDate
        self.blocks = blocks
    }

    /// A starter builder for a brand-new run: one 10-minute warmup.
    public static func newRun(scheduledDate: CalendarDay?) -> RunBuilder {
        RunBuilder(
            title: "New run",
            scheduledDate: scheduledDate,
            blocks: [
                .single(RunStepDraft(
                    stepType: .warmup, targetType: .time, targetValue: 600
                )),
            ]
        )
    }

    /// Loads a stored workout for editing. Steps become single
    /// blocks in `step_index` order; repeat grouping is a builder
    /// concept only, so a stored run reopens as its expanded steps.
    public init(workout: WorkoutDTO) {
        self.init(
            title: workout.title,
            scheduledDate: workout.scheduledDate,
            blocks: workout.enduranceSteps
                .sorted { $0.stepIndex < $1.stepIndex }
                .map { RunBuilderBlock.single(RunStepDraft(dto: $0)) }
        )
    }

    // MARK: - Editing

    public mutating func addStep(_ draft: RunStepDraft, at index: Int? = nil) {
        insert(.single(draft), at: index)
    }

    public mutating func addRepeatBlock(
        work: RunStepDraft, recovery: RunStepDraft?, count: Int, at index: Int? = nil
    ) {
        insert(.repeated(work: work, recovery: recovery, count: count), at: index)
    }

    private mutating func insert(_ block: RunBuilderBlock, at index: Int?) {
        if let index {
            blocks.insert(block, at: Swift.min(index, blocks.count))
        } else {
            blocks.append(block)
        }
    }

    public mutating func removeBlocks(at offsets: IndexSet) {
        for index in offsets.sorted(by: >) {
            blocks.remove(at: index)
        }
    }

    /// Moves blocks the way `List.onMove` reports them: the moved
    /// blocks land at `destination` in the array as it stands after
    /// the source blocks are taken out.
    public mutating func moveBlocks(fromOffsets source: IndexSet, toOffset destination: Int) {
        let moving = source.sorted().map { blocks[$0] }
        removeBlocks(at: source)
        blocks.insert(contentsOf: moving, at: Swift.min(destination, blocks.count))
    }

    public mutating func setRepeatCount(at index: Int, _ count: Int) {
        guard blocks.indices.contains(index) else { return }
        blocks[index].setRepeatCount(count)
    }

    // MARK: - Expansion

    /// Flattens the blocks into ordered step drafts: a repeat block
    /// interleaves its work and recovery steps once per repetition,
    /// each repetition carrying its own stable id.
    public func expand() -> [RunStepDraft] {
        var steps: [RunStepDraft] = []
        for block in blocks {
            switch block {
            case .single(let draft):
                steps.append(draft)
            case .repeated(let work, let recovery, let count, let repIDs, let recoveryRepIDs):
                for rep in 0..<count {
                    var workStep = work
                    workStep.id = rep < repIDs.count ? repIDs[rep] : work.id
                    steps.append(workStep)
                    if let recovery {
                        var recoveryStep = recovery
                        recoveryStep.id = rep < recoveryRepIDs.count
                            ? recoveryRepIDs[rep] : recovery.id
                        steps.append(recoveryStep)
                    }
                }
            }
        }
        return steps
    }

    /// Sum of the distance targets; time targets contribute nothing
    /// (their distance is unknowable before the run).
    public var totalDistanceMeters: Double {
        expand().filter { $0.targetType == .distance }
            .reduce(0) { $0 + $1.targetValue }
    }

    /// Sum of the time targets, in seconds.
    public var totalTimeSeconds: Double {
        expand().filter { $0.targetType == .time }
            .reduce(0) { $0 + $1.targetValue }
    }

    // MARK: - Validation

    /// Human-readable problems that stop a save. Empty means valid.
    public var errors: [String] {
        var problems: [String] = []
        if title.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            problems.append("Give the run a name.")
        }
        let steps = expand()
        if steps.isEmpty {
            problems.append("Add at least one step.")
        }
        if steps.contains(where: { $0.targetValue <= 0 }) {
            problems.append("Every step needs a target above zero.")
        }
        let inverted = steps.contains { draft in
            guard let paceMinSecKm = draft.paceMinSecKm,
                  let paceMaxSecKm = draft.paceMaxSecKm
            else { return false }
            return paceMinSecKm > paceMaxSecKm
        }
        if inverted {
            problems.append("A pace range is upside down — the fast bound must be quicker than the slow bound.")
        }
        return problems
    }

    public var isValid: Bool { errors.isEmpty }

    // MARK: - Workout DTO

    /// Builds the workout DTO to persist and enqueue. For a new run
    /// (`prior` is nil) every step is created at `now`. For an edit,
    /// steps keep their ids and `created_at`/`updated_at`; a step
    /// whose fields or position changed gets `client_updated_at =
    /// now` so the backend's per-row last-write-wins applies it,
    /// unchanged steps keep their timestamp, and steps absent from
    /// the expansion are omitted — the backend soft-deletes them at
    /// the workout's fresh `client_updated_at`.
    public func makeWorkout(id: UUID, now: Date, prior: WorkoutDTO?) -> WorkoutDTO {
        let priorByID = Dictionary(
            (prior?.enduranceSteps ?? []).map { ($0.id, $0) },
            uniquingKeysWith: { first, _ in first }
        )
        let steps: [EnduranceStepDTO] = expand().enumerated().map { index, draft in
            let existing = priorByID[draft.id]
            let changed = existing.map {
                $0.stepIndex != index || !draft.matches($0)
            } ?? true
            return EnduranceStepDTO(
                id: draft.id,
                workoutId: id,
                stepIndex: index,
                stepType: draft.stepType,
                targetType: draft.targetType,
                targetValue: draft.targetValue,
                paceMinSecKm: draft.paceMinSecKm,
                paceMaxSecKm: draft.paceMaxSecKm,
                hrZone: draft.hrZone,
                createdAt: existing?.createdAt ?? now,
                updatedAt: existing?.updatedAt ?? now,
                clientUpdatedAt: changed ? now : (existing?.clientUpdatedAt ?? now)
            )
        }

        if var prior {
            prior.title = title
            prior.scheduledDate = scheduledDate
            prior.enduranceSteps = steps
            prior.clientUpdatedAt = now
            return prior
        }
        return WorkoutDTO(
            id: id,
            discipline: .run,
            title: title,
            scheduledDate: scheduledDate,
            status: .planned,
            enduranceSteps: steps,
            createdAt: now,
            updatedAt: now,
            clientUpdatedAt: now
        )
    }
}

/// Totals over a stored step list, for the run viewer.
public enum RunWorkoutSummary {
    public static func totalDistanceMeters(_ steps: [EnduranceStepDTO]) -> Double {
        steps.filter { $0.targetType == .distance }
            .reduce(0) { $0 + $1.targetValue }
    }

    public static func totalTimeSeconds(_ steps: [EnduranceStepDTO]) -> Double {
        steps.filter { $0.targetType == .time }
            .reduce(0) { $0 + $1.targetValue }
    }
}
