import Foundation

// Computed responses: not synced rows, so no sync fields or resource path.

public struct ProgressionSuggestionDTO: Codable, Equatable, Sendable {
    public var exerciseId: UUID
    public var exerciseName: String
    public var currentWeightKg: Double?
    public var currentReps: Int?
    public var suggestedWeightKg: Double?
    public var suggestedRepMin: Int?
    public var suggestedRepMax: Int?
    public var suggestedRir: Double?
    public var rationale: String

    public init(
        exerciseId: UUID, exerciseName: String,
        currentWeightKg: Double? = nil, currentReps: Int? = nil,
        suggestedWeightKg: Double? = nil, suggestedRepMin: Int? = nil,
        suggestedRepMax: Int? = nil, suggestedRir: Double? = nil,
        rationale: String
    ) {
        self.exerciseId = exerciseId
        self.exerciseName = exerciseName
        self.currentWeightKg = currentWeightKg
        self.currentReps = currentReps
        self.suggestedWeightKg = suggestedWeightKg
        self.suggestedRepMin = suggestedRepMin
        self.suggestedRepMax = suggestedRepMax
        self.suggestedRir = suggestedRir
        self.rationale = rationale
    }
}

public struct MuscleGroupVolumeDTO: Codable, Equatable, Sendable {
    public var primaryMuscle: String
    public var volumeKg: Double
    public var sets: Int

    public init(primaryMuscle: String, volumeKg: Double, sets: Int) {
        self.primaryMuscle = primaryMuscle
        self.volumeKg = volumeKg
        self.sets = sets
    }
}

public struct PersonalRecordDTO: Codable, Equatable, Sendable {
    public var exerciseId: UUID
    public var exerciseName: String
    public var metric: String
    public var value: Double
    public var weightKg: Double?

    public init(
        exerciseId: UUID, exerciseName: String, metric: String,
        value: Double, weightKg: Double? = nil
    ) {
        self.exerciseId = exerciseId
        self.exerciseName = exerciseName
        self.metric = metric
        self.value = value
        self.weightKg = weightKg
    }
}

public struct EstimatedOneRMDTO: Codable, Equatable, Sendable {
    public var exerciseId: UUID
    public var exerciseName: String
    public var estimated1rmKg: Double

    // Decoding converts `estimated_1rm_kg` to `estimated1RmKg`
    // (the converter capitalizes the first letter of the `1rm`
    // component), so match that spelling here.
    enum CodingKeys: String, CodingKey {
        case exerciseId, exerciseName
        case estimated1rmKg = "estimated1RmKg"
    }

    public init(exerciseId: UUID, exerciseName: String, estimated1rmKg: Double) {
        self.exerciseId = exerciseId
        self.exerciseName = exerciseName
        self.estimated1rmKg = estimated1rmKg
    }

    // Custom encoding: `estimated1rmKg` must become `estimated_1rm_kg`;
    // the standard snake_case conversion drops the underscore before `1`.
    public func encode(to encoder: Encoder) throws {
        enum Keys: String, CodingKey {
            case exerciseId, exerciseName
            case estimated1rmKg = "estimated_1rm_kg"
        }
        var container = encoder.container(keyedBy: Keys.self)
        try container.encode(exerciseId, forKey: .exerciseId)
        try container.encode(exerciseName, forKey: .exerciseName)
        try container.encode(estimated1rmKg, forKey: .estimated1rmKg)
    }
}

public struct WorkoutSummaryDTO: Codable, Equatable, Sendable {
    public var workoutId: UUID
    public var discipline: Discipline
    public var title: String?
    public var startedAt: Date?
    public var endedAt: Date?
    public var durationSec: Int?
    public var totalVolumeKg: Double?
    public var muscleGroupVolume: [MuscleGroupVolumeDTO]?
    public var muscleSets: [String: Double]?
    public var personalRecords: [PersonalRecordDTO]?
    public var estimatedOneRm: [EstimatedOneRMDTO]?
    public var e1rm: [String: Double]?
    public var weekMuscleSets: [String: Double]?
    public var totalDistanceM: Double?
    public var avgPaceSecKm: Double?

    public init(
        workoutId: UUID, discipline: Discipline, title: String? = nil,
        startedAt: Date? = nil, endedAt: Date? = nil, durationSec: Int? = nil,
        totalVolumeKg: Double? = nil,
        muscleGroupVolume: [MuscleGroupVolumeDTO]? = nil,
        muscleSets: [String: Double]? = nil,
        personalRecords: [PersonalRecordDTO]? = nil,
        estimatedOneRm: [EstimatedOneRMDTO]? = nil,
        e1rm: [String: Double]? = nil,
        weekMuscleSets: [String: Double]? = nil,
        totalDistanceM: Double? = nil, avgPaceSecKm: Double? = nil
    ) {
        self.workoutId = workoutId
        self.discipline = discipline
        self.title = title
        self.startedAt = startedAt
        self.endedAt = endedAt
        self.durationSec = durationSec
        self.totalVolumeKg = totalVolumeKg
        self.muscleGroupVolume = muscleGroupVolume
        self.muscleSets = muscleSets
        self.personalRecords = personalRecords
        self.estimatedOneRm = estimatedOneRm
        self.e1rm = e1rm
        self.weekMuscleSets = weekMuscleSets
        self.totalDistanceM = totalDistanceM
        self.avgPaceSecKm = avgPaceSecKm
    }
}

/// Response of the backend health check `GET /up` (not in the OpenAPI doc).
public struct HealthStatusDTO: Codable, Equatable, Sendable {
    public var status: String

    public init(status: String) {
        self.status = status
    }
}
