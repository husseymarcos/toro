import Foundation

// DTOs for the top-level synced resources other than workouts.
// Field names are camelCase; `ToroJSONCoding` converts snake_case keys.

public struct TrainingBlockDTO: SyncedResource {
    public typealias UpsertRequest = TrainingBlockUpsertRequest

    public var id: UUID
    public var name: String
    public var goal: String?
    public var disciplineFocus: Discipline?
    public var startDate: CalendarDay?
    public var endDate: CalendarDay?
    public var status: TrainingBlockStatus
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date
    /// Advisory guardrail warnings from the returning write; omitted on reads.
    public var guardrailWarnings: [GuardrailViolationDTO]?

    public static let resourcePath = "training-blocks"

    public init(
        id: UUID, name: String, goal: String? = nil,
        disciplineFocus: Discipline? = nil, startDate: CalendarDay? = nil,
        endDate: CalendarDay? = nil, status: TrainingBlockStatus,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date, guardrailWarnings: [GuardrailViolationDTO]? = nil
    ) {
        self.id = id
        self.name = name
        self.goal = goal
        self.disciplineFocus = disciplineFocus
        self.startDate = startDate
        self.endDate = endDate
        self.status = status
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
        self.guardrailWarnings = guardrailWarnings
    }

    public func asUpsertRequest() -> TrainingBlockUpsertRequest {
        TrainingBlockUpsertRequest(
            id: id, name: name, goal: goal, disciplineFocus: disciplineFocus,
            startDate: startDate, endDate: endDate, status: status,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct TrainingBlockUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var name: String
    public var goal: String?
    public var disciplineFocus: Discipline?
    public var startDate: CalendarDay?
    public var endDate: CalendarDay?
    public var status: TrainingBlockStatus
    public var overrideReason: String?
    public var clientUpdatedAt: Date

    public static let resourcePath = "training-blocks"

    public init(
        id: UUID, name: String, goal: String? = nil,
        disciplineFocus: Discipline? = nil, startDate: CalendarDay? = nil,
        endDate: CalendarDay? = nil, status: TrainingBlockStatus,
        overrideReason: String? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.goal = goal
        self.disciplineFocus = disciplineFocus
        self.startDate = startDate
        self.endDate = endDate
        self.status = status
        self.overrideReason = overrideReason
        self.clientUpdatedAt = clientUpdatedAt
    }
}

public struct ExerciseDTO: SyncedResource {
    public typealias UpsertRequest = ExerciseUpsertRequest

    public var id: UUID
    public var name: String
    public var primaryMuscle: String
    /// Nil when the server sends `null` or omits the field.
    public var secondaryMuscles: [String]?
    public var equipment: String?
    public var cueNotes: String?
    public var videoUrl: String?
    public var isCustom: Bool
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "exercises"

    public init(
        id: UUID, name: String, primaryMuscle: String,
        secondaryMuscles: [String]? = nil, equipment: String? = nil,
        cueNotes: String? = nil, videoUrl: String? = nil, isCustom: Bool,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.primaryMuscle = primaryMuscle
        self.secondaryMuscles = secondaryMuscles
        self.equipment = equipment
        self.cueNotes = cueNotes
        self.videoUrl = videoUrl
        self.isCustom = isCustom
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> ExerciseUpsertRequest {
        ExerciseUpsertRequest(
            id: id, name: name, primaryMuscle: primaryMuscle,
            secondaryMuscles: secondaryMuscles, equipment: equipment,
            cueNotes: cueNotes, videoUrl: videoUrl, isCustom: isCustom,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct ExerciseUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var name: String
    public var primaryMuscle: String
    public var secondaryMuscles: [String]?
    public var equipment: String?
    public var cueNotes: String?
    public var videoUrl: String?
    public var isCustom: Bool
    public var clientUpdatedAt: Date

    public static let resourcePath = "exercises"

    public init(
        id: UUID, name: String, primaryMuscle: String,
        secondaryMuscles: [String]? = nil, equipment: String? = nil,
        cueNotes: String? = nil, videoUrl: String? = nil, isCustom: Bool,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.primaryMuscle = primaryMuscle
        self.secondaryMuscles = secondaryMuscles
        self.equipment = equipment
        self.cueNotes = cueNotes
        self.videoUrl = videoUrl
        self.isCustom = isCustom
        self.clientUpdatedAt = clientUpdatedAt
    }
}

public struct GymProfileDTO: SyncedResource {
    public typealias UpsertRequest = GymProfileUpsertRequest

    public var id: UUID
    public var name: String
    /// Nil when the server sends `null` or omits the field.
    public var equipment: [String]?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "gym-profiles"

    public init(
        id: UUID, name: String, equipment: [String]? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.equipment = equipment
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> GymProfileUpsertRequest {
        GymProfileUpsertRequest(
            id: id, name: name, equipment: equipment,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct GymProfileUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var name: String
    public var equipment: [String]?
    public var clientUpdatedAt: Date

    public static let resourcePath = "gym-profiles"

    public init(id: UUID, name: String, equipment: [String]? = nil, clientUpdatedAt: Date) {
        self.id = id
        self.name = name
        self.equipment = equipment
        self.clientUpdatedAt = clientUpdatedAt
    }
}

public struct ReadinessCheckinDTO: SyncedResource {
    public typealias UpsertRequest = ReadinessCheckinUpsertRequest

    public var id: UUID
    public var date: CalendarDay
    public var bodyweightKg: Double?
    public var sleepHours: Double?
    public var soreness15: Int?
    public var energy15: Int?
    public var notes: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "readiness-checkins"

    enum CodingKeys: String, CodingKey {
        case id, date, bodyweightKg, sleepHours, soreness15, energy15, notes
        case createdAt, updatedAt, deletedAt, clientUpdatedAt
    }

    public init(
        id: UUID, date: CalendarDay, bodyweightKg: Double? = nil,
        sleepHours: Double? = nil, soreness15: Int? = nil,
        energy15: Int? = nil, notes: String? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.date = date
        self.bodyweightKg = bodyweightKg
        self.sleepHours = sleepHours
        self.soreness15 = soreness15
        self.energy15 = energy15
        self.notes = notes
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> ReadinessCheckinUpsertRequest {
        ReadinessCheckinUpsertRequest(
            id: id, date: date, bodyweightKg: bodyweightKg,
            sleepHours: sleepHours, soreness15: soreness15,
            energy15: energy15, notes: notes,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    // Custom encoding: the snake_case key conversion cannot turn
    // `soreness15` back into `soreness_1_5`, so write those keys literally.
    // Decoding stays synthesized (the decoder converts `soreness_1_5`
    // to `soreness15`, matching CodingKeys above).
    public func encode(to encoder: Encoder) throws {
        enum Keys: String, CodingKey {
            case id, date, bodyweightKg, sleepHours, notes
            case createdAt, updatedAt, deletedAt, clientUpdatedAt
            case soreness15 = "soreness_1_5"
            case energy15 = "energy_1_5"
        }
        var container = encoder.container(keyedBy: Keys.self)
        try container.encode(id, forKey: .id)
        try container.encode(date, forKey: .date)
        try container.encodeIfPresent(bodyweightKg, forKey: .bodyweightKg)
        try container.encodeIfPresent(sleepHours, forKey: .sleepHours)
        try container.encodeIfPresent(soreness15, forKey: .soreness15)
        try container.encodeIfPresent(energy15, forKey: .energy15)
        try container.encodeIfPresent(notes, forKey: .notes)
        try container.encode(createdAt, forKey: .createdAt)
        try container.encode(updatedAt, forKey: .updatedAt)
        try container.encodeIfPresent(deletedAt, forKey: .deletedAt)
        try container.encode(clientUpdatedAt, forKey: .clientUpdatedAt)
    }
}

public struct ReadinessCheckinUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var date: CalendarDay
    public var bodyweightKg: Double?
    public var sleepHours: Double?
    public var soreness15: Int?
    public var energy15: Int?
    public var notes: String?
    public var clientUpdatedAt: Date

    public static let resourcePath = "readiness-checkins"

    enum CodingKeys: String, CodingKey {
        case id, date, bodyweightKg, sleepHours, soreness15, energy15, notes
        case clientUpdatedAt
    }

    public init(
        id: UUID, date: CalendarDay, bodyweightKg: Double? = nil,
        sleepHours: Double? = nil, soreness15: Int? = nil,
        energy15: Int? = nil, notes: String? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.date = date
        self.bodyweightKg = bodyweightKg
        self.sleepHours = sleepHours
        self.soreness15 = soreness15
        self.energy15 = energy15
        self.notes = notes
        self.clientUpdatedAt = clientUpdatedAt
    }

    // Custom encoding for `soreness_1_5` / `energy_1_5` (see DTO above).
    public func encode(to encoder: Encoder) throws {
        enum Keys: String, CodingKey {
            case id, date, bodyweightKg, sleepHours, notes, clientUpdatedAt
            case soreness15 = "soreness_1_5"
            case energy15 = "energy_1_5"
        }
        var container = encoder.container(keyedBy: Keys.self)
        try container.encode(id, forKey: .id)
        try container.encode(date, forKey: .date)
        try container.encodeIfPresent(bodyweightKg, forKey: .bodyweightKg)
        try container.encodeIfPresent(sleepHours, forKey: .sleepHours)
        try container.encodeIfPresent(soreness15, forKey: .soreness15)
        try container.encodeIfPresent(energy15, forKey: .energy15)
        try container.encodeIfPresent(notes, forKey: .notes)
        try container.encode(clientUpdatedAt, forKey: .clientUpdatedAt)
    }
}

public struct FeedbackItemDTO: SyncedResource {
    public typealias UpsertRequest = FeedbackItemUpsertRequest

    public var id: UUID
    public var category: FeedbackCategory
    public var message: String
    public var screenName: String?
    public var context: [String: JSONValue]?
    public var screenshotPath: String?
    public var status: FeedbackStatus
    public var githubIssueUrl: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "feedback-items"

    public init(
        id: UUID, category: FeedbackCategory, message: String,
        screenName: String? = nil, context: [String: JSONValue]? = nil,
        screenshotPath: String? = nil, status: FeedbackStatus,
        githubIssueUrl: String? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.category = category
        self.message = message
        self.screenName = screenName
        self.context = context
        self.screenshotPath = screenshotPath
        self.status = status
        self.githubIssueUrl = githubIssueUrl
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> FeedbackItemUpsertRequest {
        FeedbackItemUpsertRequest(
            id: id, category: category, message: message,
            screenName: screenName, context: context,
            screenshotPath: screenshotPath, status: status,
            githubIssueUrl: githubIssueUrl,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct FeedbackItemUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var category: FeedbackCategory
    public var message: String
    public var screenName: String?
    public var context: [String: JSONValue]?
    public var screenshotPath: String?
    public var status: FeedbackStatus
    public var githubIssueUrl: String?
    public var clientUpdatedAt: Date

    public static let resourcePath = "feedback-items"

    public init(
        id: UUID, category: FeedbackCategory, message: String,
        screenName: String? = nil, context: [String: JSONValue]? = nil,
        screenshotPath: String? = nil, status: FeedbackStatus,
        githubIssueUrl: String? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.category = category
        self.message = message
        self.screenName = screenName
        self.context = context
        self.screenshotPath = screenshotPath
        self.status = status
        self.githubIssueUrl = githubIssueUrl
        self.clientUpdatedAt = clientUpdatedAt
    }
}

/// Body for `PATCH /api/feedback-items/{id}` (status forward moves).
public struct FeedbackItemPatchRequest: Codable, Sendable {
    public var status: FeedbackStatus
    public var clientUpdatedAt: Date

    public init(status: FeedbackStatus, clientUpdatedAt: Date) {
        self.status = status
        self.clientUpdatedAt = clientUpdatedAt
    }
}

public struct ShoeDTO: SyncedResource {
    public typealias UpsertRequest = ShoeUpsertRequest

    public var id: UUID
    public var name: String
    public var retiredAt: Date?
    public var startKm: Double
    /// Computed on read by the server: `start_km` plus summed run distances.
    public var totalKm: Double
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "shoes"

    public init(
        id: UUID, name: String, retiredAt: Date? = nil, startKm: Double = 0,
        totalKm: Double = 0,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.retiredAt = retiredAt
        self.startKm = startKm
        self.totalKm = totalKm
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> ShoeUpsertRequest {
        ShoeUpsertRequest(
            id: id, name: name, retiredAt: retiredAt, startKm: startKm,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct ShoeUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var name: String
    public var retiredAt: Date?
    public var startKm: Double?
    public var clientUpdatedAt: Date

    public static let resourcePath = "shoes"

    public init(
        id: UUID, name: String, retiredAt: Date? = nil,
        startKm: Double? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.retiredAt = retiredAt
        self.startKm = startKm
        self.clientUpdatedAt = clientUpdatedAt
    }
}

/// One logged padel match (issue #79): its own synced activity,
/// separate from workout disciplines. Completed matches feed the
/// unified training load model with session RPE x duration.
public struct PadelMatchDTO: SyncedResource {
    public typealias UpsertRequest = PadelMatchUpsertRequest

    public var id: UUID
    public var playedDate: CalendarDay
    public var status: PadelMatchStatus
    public var durationSec: Int?
    public var rpe: Double?
    public var partnerName: String?
    public var opponentNames: [String]?
    public var result: PadelMatchResult?
    public var scoreText: String?
    public var notes: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "padel-matches"

    public init(
        id: UUID, playedDate: CalendarDay, status: PadelMatchStatus,
        durationSec: Int? = nil, rpe: Double? = nil,
        partnerName: String? = nil, opponentNames: [String]? = nil,
        result: PadelMatchResult? = nil, scoreText: String? = nil,
        notes: String? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.playedDate = playedDate
        self.status = status
        self.durationSec = durationSec
        self.rpe = rpe
        self.partnerName = partnerName
        self.opponentNames = opponentNames
        self.result = result
        self.scoreText = scoreText
        self.notes = notes
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> PadelMatchUpsertRequest {
        PadelMatchUpsertRequest(
            id: id, playedDate: playedDate, status: status,
            durationSec: durationSec, rpe: rpe,
            partnerName: partnerName, opponentNames: opponentNames,
            result: result, scoreText: scoreText, notes: notes,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct PadelMatchUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var playedDate: CalendarDay
    public var status: PadelMatchStatus
    public var durationSec: Int?
    public var rpe: Double?
    public var partnerName: String?
    public var opponentNames: [String]?
    public var result: PadelMatchResult?
    public var scoreText: String?
    public var notes: String?
    public var clientUpdatedAt: Date

    public static let resourcePath = "padel-matches"

    public init(
        id: UUID, playedDate: CalendarDay, status: PadelMatchStatus,
        durationSec: Int? = nil, rpe: Double? = nil,
        partnerName: String? = nil, opponentNames: [String]? = nil,
        result: PadelMatchResult? = nil, scoreText: String? = nil,
        notes: String? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.playedDate = playedDate
        self.status = status
        self.durationSec = durationSec
        self.rpe = rpe
        self.partnerName = partnerName
        self.opponentNames = opponentNames
        self.result = result
        self.scoreText = scoreText
        self.notes = notes
        self.clientUpdatedAt = clientUpdatedAt
    }
}

/// One local hour of step counts imported from Apple Health
/// (issue #80). The storage grain is the hour; daily totals
/// are sums over a day's buckets. Context only — buckets never
/// feed the training load model.
public struct StepBucketDTO: SyncedResource {
    public typealias UpsertRequest = StepBucketUpsertRequest

    public var id: UUID
    public var date: CalendarDay
    public var hour: Int
    public var steps: Int
    public var distanceM: Double?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "step-buckets"

    public init(
        id: UUID, date: CalendarDay, hour: Int, steps: Int,
        distanceM: Double? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.date = date
        self.hour = hour
        self.steps = steps
        self.distanceM = distanceM
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> StepBucketUpsertRequest {
        StepBucketUpsertRequest(
            id: id, date: date, hour: hour, steps: steps,
            distanceM: distanceM, clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct StepBucketUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var date: CalendarDay
    public var hour: Int
    public var steps: Int
    public var distanceM: Double?
    public var clientUpdatedAt: Date

    public static let resourcePath = "step-buckets"

    public init(
        id: UUID, date: CalendarDay, hour: Int, steps: Int,
        distanceM: Double? = nil, clientUpdatedAt: Date
    ) {
        self.id = id
        self.date = date
        self.hour = hour
        self.steps = steps
        self.distanceM = distanceM
        self.clientUpdatedAt = clientUpdatedAt
    }
}

/// The synced singleton settings row (issue #80). Toro is
/// single-user, so every client addresses the one row by
/// `singletonID`; it carries the fixed daily step goal.
public struct AppSettingsDTO: SyncedResource {
    public typealias UpsertRequest = AppSettingsUpsertRequest

    /// Well-known primary key of the single settings row.
    /// Must match `models.AppSettingsSingletonID` in the
    /// backend.
    public static let singletonID = UUID(uuid: (
        0x5a, 0x17, 0xe7, 0x71, 0x00, 0x80, 0x40, 0x00,
        0x80, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80
    ))

    public var id: UUID
    public var dailyStepGoal: Int?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public static let resourcePath = "app-settings"

    public init(
        id: UUID, dailyStepGoal: Int? = nil,
        createdAt: Date, updatedAt: Date, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.dailyStepGoal = dailyStepGoal
        self.createdAt = createdAt
        self.updatedAt = updatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public func asUpsertRequest() -> AppSettingsUpsertRequest {
        AppSettingsUpsertRequest(
            id: id, dailyStepGoal: dailyStepGoal,
            clientUpdatedAt: clientUpdatedAt
        )
    }
}

public struct AppSettingsUpsertRequest: SyncedUpsertRequest {
    public var id: UUID
    public var dailyStepGoal: Int?
    public var clientUpdatedAt: Date

    public static let resourcePath = "app-settings"

    public init(id: UUID, dailyStepGoal: Int? = nil, clientUpdatedAt: Date) {
        self.id = id
        self.dailyStepGoal = dailyStepGoal
        self.clientUpdatedAt = clientUpdatedAt
    }
}
