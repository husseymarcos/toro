import CoreLocation
import HealthKit
import ToroKit

/// The real `HKHealthStore` backing of `HealthKitSyncStore`
/// (#63). The sync rules and their stub live in ToroKit; this
/// adapter only translates units, predicates, and the workout
/// builder dance. It holds no state of its own: the observable
/// Apple Health module (`AppleHealth` in ToroKit) owns the
/// toggles and authorization and is what views inject, backed
/// by this store in production. Authorization is requested when
/// the user turns a Health toggle on — never as a side effect of
/// finishing a workout or opening the readiness card.
@MainActor
final class HealthKitHealthStore: HealthKitSyncStore {
    @ObservationIgnored
    private let healthStore = HKHealthStore()

    func isAvailable() async -> Bool {
        HKHealthStore.isHealthDataAvailable()
    }

    func requestAuthorization(
        _ request: HealthAuthorizationRequest
    ) async throws {
        var share: Set<HKSampleType> = []
        var read: Set<HKObjectType> = []
        if request.contains(.shareWorkouts) {
            share.insert(HKObjectType.workoutType())
            share.insert(HKSeriesType.workoutRoute())
            // Route creation also needs read access to the workout
            // and route types.
            read.insert(HKObjectType.workoutType())
            read.insert(HKSeriesType.workoutRoute())
            // The run distance and heart-rate samples below need
            // their own grants; without them the sample writes
            // throw and the whole workout save fails with them.
            if let type = HKQuantityType.quantityType(
                forIdentifier: .distanceWalkingRunning) {
                share.insert(type)
            }
            if let type = HKQuantityType.quantityType(
                forIdentifier: .heartRate) {
                share.insert(type)
                // Reading the originals back is what lets the
                // export associate them instead of duplicating;
                // the import toggle still gates saving their
                // average into Toro telemetry.
                read.insert(type)
            }
        }
        if request.contains(.readBodyweight),
           let type = HKQuantityType.quantityType(forIdentifier: .bodyMass) {
            read.insert(type)
        }
        if request.contains(.readSleep),
           let type = HKCategoryType.categoryType(forIdentifier: .sleepAnalysis) {
            read.insert(type)
        }
        if request.contains(.readHeartRate),
           let type = HKQuantityType.quantityType(forIdentifier: .heartRate) {
            read.insert(type)
        }
        if request.contains(.readSteps) {
            if let type = HKQuantityType.quantityType(forIdentifier: .stepCount) {
                read.insert(type)
            }
            if let type = HKQuantityType.quantityType(
                forIdentifier: .distanceWalkingRunning) {
                read.insert(type)
            }
        }
        try await healthStore.requestAuthorization(toShare: share, read: read)
    }

    func savedWorkoutExists(toroWorkoutID: UUID) async throws -> Bool {
        let predicate = HKQuery.predicateForObjects(
            withMetadataKey: HealthKitSync.workoutIDMetadataKey,
            operatorType: .equalTo,
            value: toroWorkoutID.uuidString
        )
        let workouts: [HKWorkout] = try await samples(
            sampleType: HKObjectType.workoutType(),
            predicate: predicate,
            limit: 1,
            sortDescriptors: nil
        )
        return !workouts.isEmpty
    }

    func saveWorkout(_ workout: HealthWorkoutExport) async throws {
        let configuration = HKWorkoutConfiguration()
        configuration.activityType =
            workout.kind == .run ? .running : .functionalStrengthTraining
        configuration.locationType =
            workout.kind == .run ? .outdoor : .indoor
        let builder = HKWorkoutBuilder(
            healthStore: healthStore, configuration: configuration, device: nil)

        try await builder.beginCollection(at: workout.startDate)

        // Route, distance/HR samples, and pause events enrich the
        // workout but never block it: each is gated on its own
        // write grant and best-effort, so a denied or failed extra
        // still leaves the base workout saved.
        if workout.kind == .run, !workout.route.isEmpty,
           healthStore.authorizationStatus(
               for: HKSeriesType.workoutRoute()) == .sharingAuthorized,
           let routeBuilder = builder.seriesBuilder(
               for: HKSeriesType.workoutRoute()) as? HKWorkoutRouteBuilder {
            try? await routeBuilder.insertRouteData(locations(for: workout))
        }

        if workout.kind == .run, let distanceM = workout.distanceM,
           distanceM > 0,
           let type = HKQuantityType.quantityType(
               forIdentifier: .distanceWalkingRunning),
           healthStore.authorizationStatus(for: type) == .sharingAuthorized {
            let sample = HKQuantitySample(
                type: type,
                quantity: HKQuantity(unit: .meter(), doubleValue: distanceM),
                start: workout.startDate, end: workout.endDate)
            try? await builder.addSamples([sample])
        }

        // Associate the ORIGINAL heart-rate samples already in
        // Health with this workout (the builder saves a sample
        // only if it has not been saved yet), so Health computes
        // its average-HR statistic from the real measurements —
        // recreating copies here would duplicate them and drop
        // their source. Strictly inside the collection span, as
        // the builder requires sample starts after its start.
        if workout.kind == .run,
           let type = HKQuantityType.quantityType(
               forIdentifier: .heartRate),
           healthStore.authorizationStatus(for: type) == .sharingAuthorized {
            let originals: [HKQuantitySample] = (try? await samples(
                sampleType: type,
                predicate: HKQuery.predicateForSamples(
                    withStart: workout.startDate, end: workout.endDate,
                    options: [.strictStartDate, .strictEndDate]),
                limit: HKObjectQueryNoLimit,
                sortDescriptors: nil)) ?? []
            if !originals.isEmpty {
                try? await builder.addSamples(originals)
            }
        }

        if workout.kind == .run, !workout.pauses.isEmpty {
            var events: [HKWorkoutEvent] = []
            for pause in workout.pauses {
                events.append(HKWorkoutEvent(
                    type: .pause, date: pause.start, metadata: [:]))
                events.append(HKWorkoutEvent(
                    type: .resume, date: pause.end, metadata: [:]))
            }
            try? await builder.addWorkoutEvents(events)
        }

        try await builder.addMetadata(workout.metadata)

        try await builder.endCollection(at: workout.endDate)
        try await finishWorkout(builder)
    }

    func latestBodyweightKg(atOrBefore date: Date) async throws -> Double? {
        guard let type = HKQuantityType.quantityType(forIdentifier: .bodyMass)
        else { return nil }
        let samples: [HKQuantitySample] = try await samples(
            sampleType: type,
            predicate: HKQuery.predicateForSamples(
                withStart: nil, end: date, options: .strictStartDate),
            limit: 1,
            sortDescriptors: [NSSortDescriptor(
                key: HKSampleSortIdentifierEndDate, ascending: false)]
        )
        let unit = HKUnit.gramUnit(with: .kilo)
        return samples.first?.quantity.doubleValue(for: unit)
    }

    func sleepIntervals(
        from start: Date, to end: Date
    ) async throws -> [HealthSleepInterval] {
        guard let type = HKCategoryType.categoryType(
            forIdentifier: .sleepAnalysis) else { return [] }
        let asleepValues: Set<Int> = [
            HKCategoryValueSleepAnalysis.asleepUnspecified.rawValue,
            HKCategoryValueSleepAnalysis.asleepCore.rawValue,
            HKCategoryValueSleepAnalysis.asleepDeep.rawValue,
            HKCategoryValueSleepAnalysis.asleepREM.rawValue,
        ]
        let samples: [HKCategorySample] = try await samples(
            sampleType: type,
            predicate: HKQuery.predicateForSamples(
                withStart: start, end: end, options: []),
            limit: HKObjectQueryNoLimit,
            sortDescriptors: [NSSortDescriptor(
                key: HKSampleSortIdentifierStartDate, ascending: true)]
        )
        return samples
            .filter { asleepValues.contains($0.value) }
            .map { HealthSleepInterval(start: $0.startDate, end: $0.endDate) }
    }

    func heartRateSamples(
        from start: Date, to end: Date
    ) async throws -> [HealthTimedValue] {
        guard let type = HKQuantityType.quantityType(forIdentifier: .heartRate)
        else { return [] }
        let samples: [HKQuantitySample] = try await samples(
            sampleType: type,
            predicate: HKQuery.predicateForSamples(
                withStart: start, end: end, options: .strictStartDate),
            limit: HKObjectQueryNoLimit,
            sortDescriptors: [NSSortDescriptor(
                key: HKSampleSortIdentifierEndDate, ascending: true)]
        )
        let unit = HKUnit.count().unitDivided(by: HKUnit.minute())
        return samples.map {
            HealthTimedValue(
                value: $0.quantity.doubleValue(for: unit), date: $0.startDate)
        }
    }

    func stepSamples(
        from start: Date, to end: Date
    ) async throws -> [HealthTimedValue] {
        try await quantitySamples(
            identifier: .stepCount, unit: HKUnit.count(),
            from: start, to: end)
    }

    func walkingDistanceSamples(
        from start: Date, to end: Date
    ) async throws -> [HealthTimedValue] {
        try await quantitySamples(
            identifier: .distanceWalkingRunning, unit: HKUnit.meter(),
            from: start, to: end)
    }

    /// Quantity samples starting in `[start, end]`, oldest
    /// first, converted to `unit` (#80 step/distance import).
    private func quantitySamples(
        identifier: HKQuantityTypeIdentifier, unit: HKUnit,
        from start: Date, to end: Date
    ) async throws -> [HealthTimedValue] {
        guard let type = HKQuantityType.quantityType(forIdentifier: identifier)
        else { return [] }
        let samples: [HKQuantitySample] = try await samples(
            sampleType: type,
            predicate: HKQuery.predicateForSamples(
                withStart: start, end: end, options: .strictStartDate),
            limit: HKObjectQueryNoLimit,
            sortDescriptors: [NSSortDescriptor(
                key: HKSampleSortIdentifierStartDate, ascending: true)]
        )
        return samples.map {
            HealthTimedValue(
                value: $0.quantity.doubleValue(for: unit), date: $0.startDate)
        }
    }

    // MARK: - Internals

    /// Route locations for a run export, at the recording fixes'
    /// own timestamps.
    private func locations(for workout: HealthWorkoutExport) -> [CLLocation] {
        workout.route.map { point in
            CLLocation(
                coordinate: CLLocationCoordinate2D(
                    latitude: point.latitude, longitude: point.longitude),
                altitude: 0, horizontalAccuracy: 5, verticalAccuracy: -1,
                timestamp: point.timestamp)
        }
    }

    /// Finishes the builder. A nil workout with no error is still
    /// a successful save (the device may be locked, deferring the
    /// workout's availability), so only a callback error throws.
    private func finishWorkout(_ builder: HKWorkoutBuilder) async throws {
        try await withCheckedThrowingContinuation {
            (continuation: CheckedContinuation<Void, Error>) in
            builder.finishWorkout { _, error in
                if let error {
                    continuation.resume(throwing: error)
                } else {
                    continuation.resume()
                }
            }
        }
    }

    private func samples<T: HKSample>(
        sampleType: HKSampleType,
        predicate: NSPredicate?,
        limit: Int,
        sortDescriptors: [NSSortDescriptor]?
    ) async throws -> [T] {
        try await withCheckedThrowingContinuation { continuation in
            let query = HKSampleQuery(
                sampleType: sampleType,
                predicate: predicate,
                limit: limit,
                sortDescriptors: sortDescriptors
            ) { _, results, error in
                if let error {
                    continuation.resume(throwing: error)
                } else {
                    continuation.resume(
                        returning: (results as? [T]) ?? [])
                }
            }
            healthStore.execute(query)
        }
    }
}
