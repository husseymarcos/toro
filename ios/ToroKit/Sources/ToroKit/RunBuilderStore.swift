import Foundation
import SwiftData

/// Failure to persist a built run (#44).
public enum RunBuilderStoreError: Error, Equatable, Sendable {
    case workoutNotFound

    public var message: String {
        switch self {
        case .workoutNotFound:
            return "The run being edited no longer exists."
        }
    }
}

extension RunBuilderStoreError: LocalizedError {
    public var errorDescription: String? { message }
}

/// Local persistence for builder-made runs (#44): insert a new
/// workout graph or reconcile an edit against the stored rows,
/// WITHOUT saving — the caller commits the mutation and its
/// single workout upsert atomically via `SyncEngine.commit`.
public enum RunBuilderStore {
    /// Inserts a brand-new workout and its endurance steps.
    public static func insertNew(
        _ dto: WorkoutDTO, in context: ModelContext
    ) {
        let workout = Workout(dto: dto)
        context.insert(workout)
        for step in workout.enduranceSteps ?? [] {
            context.insert(step)
        }
    }

    /// Applies an edited run DTO to the stored rows: updates the
    /// workout, inserts steps the edit added, and deletes stored
    /// steps the edit removed (the backend soft-deletes absent
    /// steps at the workout's fresh `clientUpdatedAt`; locally
    /// the detached rows are deleted outright). Throws when the
    /// stored workout is gone.
    public static func applyEdit(
        _ dto: WorkoutDTO, in context: ModelContext
    ) throws {
        let workoutID = dto.id
        let storedSteps = try context.fetch(FetchDescriptor<EnduranceStepRecord>(
            predicate: #Predicate { $0.workoutId == workoutID }
        ))
        let existingIDs = Set(storedSteps.map(\.id))
        guard let stored = try context.fetch(FetchDescriptor<Workout>(
            predicate: #Predicate { $0.id == workoutID }
        )).first else {
            throw RunBuilderStoreError.workoutNotFound
        }
        stored.apply(dto: dto)
        for step in stored.enduranceSteps ?? [] where !existingIDs.contains(step.id) {
            context.insert(step)
        }
        let keptIDs = Set(dto.enduranceSteps.map(\.id))
        for step in storedSteps where !keptIDs.contains(step.id) {
            context.delete(step)
        }
    }
}
