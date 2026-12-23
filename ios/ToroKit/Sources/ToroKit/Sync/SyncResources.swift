import Foundation
import SwiftData

/// Type-erased sync behaviour for one synced resource collection.
///
/// The engine is generic over fifteen DTO/model pairs; this registry
/// erases each pair into closures so push, pull, and merge can be
/// driven per `resourcePath` without the engine knowing concrete
/// types. Merging is last-write-wins on `clientUpdatedAt` (ADR-0001),
/// mirroring the backend: a write only wins when its timestamp is
/// strictly newer, so equal timestamps (idempotent replays) no-op.
struct ResourceSync: Sendable {
    let resourcePath: String
    /// Performs the network call for a snapshot (upsert or soft
    /// delete) and returns the JSON-encoded server echo DTO. Runs no
    /// `ModelContext` work, so the engine can merge and do entry
    /// bookkeeping in a fresh context after the await.
    let perform: @MainActor @Sendable (any ToroAPI, OutboxSnapshot) async throws -> Data
    /// Merges a server DTO (echo or pulled row) into the context.
    /// Pulled rows apply only when strictly newer; push/delete
    /// echoes also apply on equal timestamps so the server-set
    /// `createdAt`/`updatedAt` refresh the local row.
    let merge: @MainActor @Sendable (Data, Bool, ModelContext) throws -> Void
    /// One delta pull: fetch rows changed since `cursor`, merge each
    /// strictly-newer row, and return the new high-water mark (the
    /// greatest `updatedAt` returned), or `nil` when nothing came
    /// back. The caller saves the context and persists the cursor.
    let pull: @MainActor @Sendable (any ToroAPI, Date?, ModelContext) async throws -> Date?
    /// JSON-encoded current local DTO for `resourceId`, if present.
    let localPayload: @MainActor @Sendable (ModelContext, UUID) throws -> Data?
}

private func makeResource<T: SyncedResource, M: PersistentModel>(
    _ dtoType: T.Type,
    _ modelType: M.Type,
    make: @escaping @MainActor (T) -> M,
    apply: @escaping @MainActor (M, T) -> Void,
    clientUpdatedAt: @escaping @MainActor (M) -> Date,
    dtoOf: @escaping @MainActor (M) -> T,
    afterMerge: (@MainActor (ModelContext, T) -> Void)? = nil,
    insertGraph: (@MainActor (M, ModelContext) -> Void)? = nil
) -> ResourceSync where M.ID == UUID {
    @MainActor
    func fetchLocal(_ context: ModelContext, _ id: UUID) throws -> M? {
        let descriptor = FetchDescriptor<M>(predicate: #Predicate { $0.id == id })
        return try context.fetch(descriptor).first
    }

    @MainActor
    func mergeDTO(_ dto: T, applyOnEqual: Bool, into context: ModelContext) throws {
        if let local = try fetchLocal(context, dto.id) {
            let localTime = clientUpdatedAt(local)
            if dto.clientUpdatedAt > localTime
                || (applyOnEqual && dto.clientUpdatedAt == localTime)
            {
                apply(local, dto)
                afterMerge?(context, dto)
            }
        } else {
            let model = make(dto)
            if let insertGraph {
                insertGraph(model, context)
            } else {
                context.insert(model)
            }
            afterMerge?(context, dto)
        }
    }

    return ResourceSync(
        resourcePath: T.resourcePath,
        perform: { api, snapshot in
            let echoed: T
            switch snapshot.operation {
            case .upsert:
                guard let payload = snapshot.payload else {
                    throw ToroAPIError.invalidResponse
                }
                let dto = try ToroJSONCoding.makeDecoder()
                    .decode(T.self, from: payload)
                echoed = try await api.upsert(dto)
            case .delete:
                echoed = try await api.softDelete(
                    T.self, id: snapshot.resourceId,
                    clientUpdatedAt: snapshot.clientUpdatedAt
                )
            }
            return try ToroJSONCoding.makeEncoder().encode(echoed)
        },
        merge: { data, applyOnEqual, context in
            let dto = try ToroJSONCoding.makeDecoder().decode(T.self, from: data)
            try mergeDTO(dto, applyOnEqual: applyOnEqual, into: context)
        },
        pull: { api, cursor, context in
            let rows = try await api.changes(T.self, since: cursor)
            for row in rows {
                try mergeDTO(row, applyOnEqual: false, into: context)
            }
            return rows.map(\.updatedAt).max()
        },
        localPayload: { context, id in
            guard let local = try fetchLocal(context, id) else { return nil }
            return try ToroJSONCoding.makeEncoder().encode(dtoOf(local))
        }
    )
}

/// Deletes child rows of `workoutId` that a merged workout DTO no
/// longer contains. `Workout.apply(dto:)`/`WorkoutExercise.apply`
/// reconcile relationships but leave detached instances in the
/// store; the sync loop owns deleting them (see the model docs).
private func deleteWorkoutOrphans(_ context: ModelContext, _ dto: WorkoutDTO) {
    if let exercises = try? context.fetch(FetchDescriptor<WorkoutExercise>()) {
        let kept = Set(dto.workoutExercises.map(\.id))
        for exercise in exercises where exercise.workoutId == dto.id && !kept.contains(exercise.id) {
            context.delete(exercise)
        }
    }
    if let steps = try? context.fetch(FetchDescriptor<EnduranceStepRecord>()) {
        let kept = Set(dto.enduranceSteps.map(\.id))
        for step in steps where step.workoutId == dto.id && !kept.contains(step.id) {
            context.delete(step)
        }
    }
    if let legs = try? context.fetch(FetchDescriptor<BrickLeg>()) {
        let kept = Set(dto.brickLegs.map(\.id))
        for leg in legs where leg.workoutId == dto.id && !kept.contains(leg.id) {
            context.delete(leg)
        }
    }
    if let sets = try? context.fetch(FetchDescriptor<WorkoutSet>()) {
        let keptExerciseIds = Set(dto.workoutExercises.map(\.id))
        let keptSetIds = Set(dto.workoutExercises.flatMap { $0.workoutSets.map(\.id) })
        for set in sets where keptExerciseIds.contains(set.workoutExerciseId) && !keptSetIds.contains(set.id) {
            context.delete(set)
        }
    }
}

/// Reconciles a pulled readiness row with a same-day local
/// duplicate created offline under a different client UUID
/// (issue #30, Sol S2). The server allows one live row per date,
/// so the offline row's upsert was rejected (409) and
/// dead-lettered; without this, the edit would sit rejected
/// until the user happened to edit again, and become
/// unreachable once the day rolled over. The merged row is the
/// survivor (the server knows its id): a newer local duplicate's
/// values fold into it and requeue as an upsert under the
/// survivor's id, the duplicate is soft-deleted, and its outbox
/// entries (pending or dead-lettered) are removed. The
/// follow-up push in `SyncEngine.performSync` lands the folded
/// values in the same reconnect sync.
private func reconcileReadinessDuplicate(
    _ context: ModelContext, _ dto: ReadinessCheckinDTO
) {
    // Only a live server row can absorb a duplicate. A merged
    // tombstone (or a survivor the merge just deleted) must
    // leave a valid same-day local check-in — and its queued
    // write — alone to sync on its own.
    guard dto.deletedAt == nil else { return }
    guard let survivor = (try? context.fetch(
        FetchDescriptor<ReadinessCheckin>(
            predicate: #Predicate { $0.id == dto.id })
    ))?.first, survivor.deletedAt == nil else { return }
    let duplicates = ((try? context.fetch(
        FetchDescriptor<ReadinessCheckin>())) ?? [])
        .filter { $0.deletedAt == nil && $0.day == dto.date && $0.id != dto.id }
    guard !duplicates.isEmpty else { return }

    var needsUpsert = false
    for duplicate in duplicates {
        if duplicate.clientUpdatedAt > survivor.clientUpdatedAt {
            survivor.bodyweightKg = duplicate.bodyweightKg
            survivor.sleepHours = duplicate.sleepHours
            survivor.soreness15 = duplicate.soreness15
            survivor.energy15 = duplicate.energy15
            survivor.notes = duplicate.notes
            survivor.clientUpdatedAt = duplicate.clientUpdatedAt
            survivor.updatedAt = duplicate.updatedAt
            survivor.deletedAt = nil
            needsUpsert = true
        }
        let retiredAt = max(
            duplicate.clientUpdatedAt, survivor.updatedAt,
            survivor.clientUpdatedAt)
        duplicate.deletedAt = retiredAt
        duplicate.clientUpdatedAt = retiredAt
        let duplicateID = duplicate.id
        let readinessPath = ReadinessCheckinDTO.resourcePath
        if let entries = try? context.fetch(FetchDescriptor<OutboxEntry>(
            predicate: #Predicate {
                $0.resourceId == duplicateID && $0.resourcePath == readinessPath
            })
        ) {
            for entry in entries { context.delete(entry) }
        }
    }

    guard needsUpsert,
          let payload = try? ToroJSONCoding.makeEncoder().encode(survivor.dto)
    else { return }
    let survivorID = survivor.id
    let readinessPath = ReadinessCheckinDTO.resourcePath
    if let existing = (try? context.fetch(FetchDescriptor<OutboxEntry>(
        predicate: #Predicate {
            $0.resourceId == survivorID && $0.resourcePath == readinessPath
        })
    ))?.first {
        existing.operation = .upsert
        existing.payload = payload
        existing.clientUpdatedAt = survivor.clientUpdatedAt
        existing.attemptCount = 0
        existing.nextAttemptAt = nil
        existing.isFailed = false
        existing.lastError = nil
    } else {
        let lastSequence = (try? context.fetch(FetchDescriptor<OutboxEntry>(
            sortBy: [SortDescriptor(\OutboxEntry.sequence, order: .reverse)])
        ))?.first?.sequence ?? 0
        context.insert(OutboxEntry(
            resourcePath: ReadinessCheckinDTO.resourcePath,
            resourceId: survivor.id, operation: .upsert, payload: payload,
            clientUpdatedAt: survivor.clientUpdatedAt,
            sequence: lastSequence + 1, enqueuedAt: survivor.clientUpdatedAt))
    }
}

/// Deletes sets of `exerciseId` that a merged exercise DTO no longer
/// contains (same detached-instance cleanup as for workouts).
private func deleteSetOrphans(_ context: ModelContext, _ dto: WorkoutExerciseDTO) {
    if let sets = try? context.fetch(FetchDescriptor<WorkoutSet>()) {
        let kept = Set(dto.workoutSets.map(\.id))
        for set in sets where set.workoutExerciseId == dto.id && !kept.contains(set.id) {
            context.delete(set)
        }
    }
}

/// Every synced collection, in pull order. Parent resources come
/// before their children so a pull creates workouts before their
/// exercises are reconciled standalone.
enum SyncResources {
    static let all: [ResourceSync] = [
        makeResource(
            TrainingBlockDTO.self, TrainingBlock.self,
            make: { TrainingBlock(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            ExerciseDTO.self, Exercise.self,
            make: { Exercise(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            GymProfileDTO.self, GymProfile.self,
            make: { GymProfile(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            ShoeDTO.self, Shoe.self,
            make: { Shoe(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            ReadinessCheckinDTO.self, ReadinessCheckin.self,
            make: { ReadinessCheckin(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto },
            afterMerge: { reconcileReadinessDuplicate($0, $1) }
        ),
        makeResource(
            FeedbackItemDTO.self, FeedbackItem.self,
            make: { FeedbackItem(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            PadelMatchDTO.self, PadelMatch.self,
            make: { PadelMatch(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            StepBucketDTO.self, StepBucket.self,
            make: { StepBucket(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            AppSettingsDTO.self, AppSettings.self,
            make: { AppSettings(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            WorkoutDTO.self, Workout.self,
            make: { Workout(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto },
            afterMerge: { deleteWorkoutOrphans($0, $1) },
            insertGraph: { workout, context in
                context.insert(workout)
                for exercise in workout.workoutExercises ?? [] {
                    context.insert(exercise)
                    for set in exercise.workoutSets ?? [] {
                        context.insert(set)
                    }
                }
                for step in workout.enduranceSteps ?? [] {
                    context.insert(step)
                }
                for leg in workout.brickLegs ?? [] {
                    context.insert(leg)
                }
            }
        ),
        makeResource(
            WorkoutExerciseDTO.self, WorkoutExercise.self,
            make: { WorkoutExercise(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto },
            afterMerge: { deleteSetOrphans($0, $1) },
            insertGraph: { exercise, context in
                context.insert(exercise)
                for set in exercise.workoutSets ?? [] {
                    context.insert(set)
                }
            }
        ),
        makeResource(
            WorkoutSetDTO.self, WorkoutSet.self,
            make: { WorkoutSet(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            EnduranceStepDTO.self, EnduranceStepRecord.self,
            make: { EnduranceStepRecord(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            BrickLegDTO.self, BrickLeg.self,
            make: { BrickLeg(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
        makeResource(
            EnduranceTelemetryDTO.self, EnduranceTelemetry.self,
            make: { EnduranceTelemetry(dto: $0) },
            apply: { $0.apply(dto: $1) },
            clientUpdatedAt: { $0.clientUpdatedAt },
            dtoOf: { $0.dto }
        ),
    ]

    static let byPath: [String: ResourceSync] = Dictionary(
        uniqueKeysWithValues: all.map { ($0.resourcePath, $0) }
    )
}
