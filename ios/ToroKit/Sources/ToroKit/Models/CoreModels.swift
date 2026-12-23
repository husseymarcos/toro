import Foundation
import SwiftData

// SwiftData mirrors of the OpenAPI synced resources (ADR-0001):
// client-generated UUID primary keys plus `createdAt` / `updatedAt` /
// `deletedAt` / `clientUpdatedAt` on every model. Each model maps to
// and from its DTO (`init(dto:)`, `apply(dto:)`, `dto`).

@Model
public final class TrainingBlock {
    @Attribute(.unique) public var id: UUID
    public var name: String
    public var goal: String?
    public var disciplineFocus: Discipline?
    public var startDate: Date?
    public var endDate: Date?
    public var status: TrainingBlockStatus
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, name: String, goal: String? = nil,
        disciplineFocus: Discipline? = nil, startDate: Date? = nil,
        endDate: Date? = nil, status: TrainingBlockStatus,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.goal = goal
        self.disciplineFocus = disciplineFocus
        self.startDate = startDate
        self.endDate = endDate
        self.status = status
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public var startDay: CalendarDay? {
        get { startDate.map { CalendarDay(date: $0) } }
        set { startDate = newValue?.date }
    }

    public var endDay: CalendarDay? {
        get { endDate.map { CalendarDay(date: $0) } }
        set { endDate = newValue?.date }
    }
}

extension TrainingBlock {
    public convenience init(dto: TrainingBlockDTO) {
        self.init(
            id: dto.id, name: dto.name, goal: dto.goal,
            disciplineFocus: dto.disciplineFocus,
            startDate: dto.startDate?.date, endDate: dto.endDate?.date,
            status: dto.status, createdAt: dto.createdAt,
            updatedAt: dto.updatedAt, deletedAt: dto.deletedAt,
            clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: TrainingBlockDTO) {
        name = dto.name
        goal = dto.goal
        disciplineFocus = dto.disciplineFocus
        startDate = dto.startDate?.date
        endDate = dto.endDate?.date
        status = dto.status
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: TrainingBlockDTO {
        TrainingBlockDTO(
            id: id, name: name, goal: goal, disciplineFocus: disciplineFocus,
            startDate: startDay, endDate: endDay, status: status,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> TrainingBlockUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class Exercise {
    @Attribute(.unique) public var id: UUID
    public var name: String
    public var primaryMuscle: String
    public var secondaryMuscles: [String]
    public var equipment: String?
    public var cueNotes: String?
    public var videoUrl: String?
    public var isCustom: Bool
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, name: String, primaryMuscle: String,
        secondaryMuscles: [String] = [], equipment: String? = nil,
        cueNotes: String? = nil, videoUrl: String? = nil, isCustom: Bool,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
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
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

extension Exercise {
    public convenience init(dto: ExerciseDTO) {
        self.init(
            id: dto.id, name: dto.name, primaryMuscle: dto.primaryMuscle,
            secondaryMuscles: dto.secondaryMuscles ?? [],
            equipment: dto.equipment, cueNotes: dto.cueNotes,
            videoUrl: dto.videoUrl, isCustom: dto.isCustom,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: ExerciseDTO) {
        name = dto.name
        primaryMuscle = dto.primaryMuscle
        secondaryMuscles = dto.secondaryMuscles ?? []
        equipment = dto.equipment
        cueNotes = dto.cueNotes
        videoUrl = dto.videoUrl
        isCustom = dto.isCustom
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: ExerciseDTO {
        ExerciseDTO(
            id: id, name: name, primaryMuscle: primaryMuscle,
            secondaryMuscles: secondaryMuscles, equipment: equipment,
            cueNotes: cueNotes, videoUrl: videoUrl, isCustom: isCustom,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> ExerciseUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class GymProfile {
    @Attribute(.unique) public var id: UUID
    public var name: String
    public var equipment: [String]
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, name: String, equipment: [String] = [],
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.equipment = equipment
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

extension GymProfile {
    public convenience init(dto: GymProfileDTO) {
        self.init(
            id: dto.id, name: dto.name, equipment: dto.equipment ?? [],
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: GymProfileDTO) {
        name = dto.name
        equipment = dto.equipment ?? []
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: GymProfileDTO {
        GymProfileDTO(
            id: id, name: name, equipment: equipment,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> GymProfileUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class Shoe {
    @Attribute(.unique) public var id: UUID
    public var name: String
    public var retiredAt: Date?
    public var startKm: Double
    /// Last server-computed total (computed on read; never sent on upsert).
    public var totalKm: Double
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, name: String, retiredAt: Date? = nil, startKm: Double = 0,
        totalKm: Double = 0,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.name = name
        self.retiredAt = retiredAt
        self.startKm = startKm
        self.totalKm = totalKm
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

extension Shoe {
    public convenience init(dto: ShoeDTO) {
        self.init(
            id: dto.id, name: dto.name, retiredAt: dto.retiredAt,
            startKm: dto.startKm, totalKm: dto.totalKm,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: ShoeDTO) {
        name = dto.name
        retiredAt = dto.retiredAt
        startKm = dto.startKm
        totalKm = dto.totalKm
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: ShoeDTO {
        ShoeDTO(
            id: id, name: name, retiredAt: retiredAt, startKm: startKm,
            totalKm: totalKm, createdAt: createdAt, updatedAt: updatedAt,
            deletedAt: deletedAt, clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> ShoeUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class ReadinessCheckin {
    @Attribute(.unique) public var id: UUID
    public var date: Date
    public var bodyweightKg: Double?
    public var sleepHours: Double?
    public var soreness15: Int?
    public var energy15: Int?
    public var notes: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, date: Date, bodyweightKg: Double? = nil,
        sleepHours: Double? = nil, soreness15: Int? = nil,
        energy15: Int? = nil, notes: String? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.date = date
        self.bodyweightKg = bodyweightKg
        self.sleepHours = sleepHours
        self.soreness15 = soreness15
        self.energy15 = energy15
        self.notes = notes
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public var day: CalendarDay {
        get { CalendarDay(date: date) }
        set { date = newValue.date }
    }
}

extension ReadinessCheckin {
    public convenience init(dto: ReadinessCheckinDTO) {
        self.init(
            id: dto.id, date: dto.date.date, bodyweightKg: dto.bodyweightKg,
            sleepHours: dto.sleepHours, soreness15: dto.soreness15,
            energy15: dto.energy15, notes: dto.notes,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: ReadinessCheckinDTO) {
        date = dto.date.date
        bodyweightKg = dto.bodyweightKg
        sleepHours = dto.sleepHours
        soreness15 = dto.soreness15
        energy15 = dto.energy15
        notes = dto.notes
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: ReadinessCheckinDTO {
        ReadinessCheckinDTO(
            id: id, date: day, bodyweightKg: bodyweightKg,
            sleepHours: sleepHours, soreness15: soreness15,
            energy15: energy15, notes: notes,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> ReadinessCheckinUpsertRequest {
        dto.asUpsertRequest()
    }
}

@Model
public final class FeedbackItem {
    @Attribute(.unique) public var id: UUID
    public var category: FeedbackCategory
    public var message: String
    public var screenName: String?
    /// JSON-encoded `[String: JSONValue]` capture context.
    public var contextData: Data?
    public var screenshotPath: String?
    /// Local-only screenshot bytes waiting to be uploaded after this
    /// item's upsert lands (issue #53). Never sent in the upsert
    /// payload; the sync engine uploads it via
    /// `POST /api/feedback-items/{id}/screenshot`, stores the
    /// returned `screenshotPath`, and clears this. Keeping the bytes
    /// on the row makes offline capture atomic with the item: the
    /// screenshot syncs later exactly when the item does.
    public var screenshotData: Data?
    public var status: FeedbackStatus
    public var githubIssueUrl: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, category: FeedbackCategory, message: String,
        screenName: String? = nil, contextData: Data? = nil,
        screenshotPath: String? = nil, screenshotData: Data? = nil,
        status: FeedbackStatus,
        githubIssueUrl: String? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.category = category
        self.message = message
        self.screenName = screenName
        self.contextData = contextData
        self.screenshotPath = screenshotPath
        self.screenshotData = screenshotData
        self.status = status
        self.githubIssueUrl = githubIssueUrl
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public var context: [String: JSONValue]? {
        get {
            guard let contextData else { return nil }
            return try? ToroJSONCoding.makeDecoder()
                .decode([String: JSONValue].self, from: contextData)
        }
        set {
            contextData = newValue.flatMap {
                try? ToroJSONCoding.makeEncoder().encode($0)
            }
        }
    }
}

extension FeedbackItem {
    public convenience init(dto: FeedbackItemDTO) {
        self.init(
            id: dto.id, category: dto.category, message: dto.message,
            screenName: dto.screenName, contextData: nil,
            screenshotPath: dto.screenshotPath, status: dto.status,
            githubIssueUrl: dto.githubIssueUrl,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
        context = dto.context
    }

    public func apply(dto: FeedbackItemDTO) {
        category = dto.category
        message = dto.message
        screenName = dto.screenName
        context = dto.context
        screenshotPath = dto.screenshotPath
        status = dto.status
        githubIssueUrl = dto.githubIssueUrl
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: FeedbackItemDTO {
        FeedbackItemDTO(
            id: id, category: category, message: message,
            screenName: screenName, context: context,
            screenshotPath: screenshotPath, status: status,
            githubIssueUrl: githubIssueUrl,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> FeedbackItemUpsertRequest {
        dto.asUpsertRequest()
    }
}

/// One logged padel match (issue #79), synced per ADR-0001.
@Model
public final class PadelMatch {
    @Attribute(.unique) public var id: UUID
    public var playedDate: Date
    public var status: PadelMatchStatus
    public var durationSec: Int?
    public var rpe: Double?
    public var partnerName: String?
    public var opponentNames: [String]
    public var result: PadelMatchResult?
    public var scoreText: String?
    public var notes: String?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, playedDate: Date, status: PadelMatchStatus,
        durationSec: Int? = nil, rpe: Double? = nil,
        partnerName: String? = nil, opponentNames: [String] = [],
        result: PadelMatchResult? = nil, scoreText: String? = nil,
        notes: String? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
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
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public var day: CalendarDay {
        get { CalendarDay(date: playedDate) }
        set { playedDate = newValue.date }
    }
}

extension PadelMatch {
    public convenience init(dto: PadelMatchDTO) {
        self.init(
            id: dto.id, playedDate: dto.playedDate.date, status: dto.status,
            durationSec: dto.durationSec, rpe: dto.rpe,
            partnerName: dto.partnerName,
            opponentNames: dto.opponentNames ?? [],
            result: dto.result, scoreText: dto.scoreText, notes: dto.notes,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: PadelMatchDTO) {
        playedDate = dto.playedDate.date
        status = dto.status
        durationSec = dto.durationSec
        rpe = dto.rpe
        partnerName = dto.partnerName
        opponentNames = dto.opponentNames ?? []
        result = dto.result
        scoreText = dto.scoreText
        notes = dto.notes
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: PadelMatchDTO {
        PadelMatchDTO(
            id: id, playedDate: day, status: status,
            durationSec: durationSec, rpe: rpe,
            partnerName: partnerName, opponentNames: opponentNames,
            result: result, scoreText: scoreText, notes: notes,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> PadelMatchUpsertRequest {
        dto.asUpsertRequest()
    }
}

/// One local hour of step counts from Apple Health (issue
/// #80), synced per ADR-0001. The id is derived
/// deterministically from date+hour by the importer
/// (`StepBuckets.bucketID`), so re-imports upsert the same row.
@Model
public final class StepBucket {
    @Attribute(.unique) public var id: UUID
    public var date: Date
    public var hour: Int
    public var steps: Int
    public var distanceM: Double?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, date: Date, hour: Int, steps: Int,
        distanceM: Double? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.date = date
        self.hour = hour
        self.steps = steps
        self.distanceM = distanceM
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }

    public var day: CalendarDay {
        get { CalendarDay(date: date) }
        set { date = newValue.date }
    }
}

extension StepBucket {
    public convenience init(dto: StepBucketDTO) {
        self.init(
            id: dto.id, date: dto.date.date, hour: dto.hour,
            steps: dto.steps, distanceM: dto.distanceM,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: StepBucketDTO) {
        date = dto.date.date
        hour = dto.hour
        steps = dto.steps
        distanceM = dto.distanceM
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: StepBucketDTO {
        StepBucketDTO(
            id: id, date: day, hour: hour, steps: steps,
            distanceM: distanceM,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> StepBucketUpsertRequest {
        dto.asUpsertRequest()
    }
}

/// The synced singleton settings row (issue #80): the fixed
/// daily step goal, one row addressed by
/// `AppSettingsDTO.singletonID`.
@Model
public final class AppSettings {
    @Attribute(.unique) public var id: UUID
    public var dailyStepGoal: Int?
    public var createdAt: Date
    public var updatedAt: Date
    public var deletedAt: Date?
    public var clientUpdatedAt: Date

    public init(
        id: UUID, dailyStepGoal: Int? = nil,
        createdAt: Date? = nil, updatedAt: Date? = nil, deletedAt: Date? = nil,
        clientUpdatedAt: Date
    ) {
        self.id = id
        self.dailyStepGoal = dailyStepGoal
        self.createdAt = createdAt ?? clientUpdatedAt
        self.updatedAt = updatedAt ?? clientUpdatedAt
        self.deletedAt = deletedAt
        self.clientUpdatedAt = clientUpdatedAt
    }
}

extension AppSettings {
    public convenience init(dto: AppSettingsDTO) {
        self.init(
            id: dto.id, dailyStepGoal: dto.dailyStepGoal,
            createdAt: dto.createdAt, updatedAt: dto.updatedAt,
            deletedAt: dto.deletedAt, clientUpdatedAt: dto.clientUpdatedAt
        )
    }

    public func apply(dto: AppSettingsDTO) {
        dailyStepGoal = dto.dailyStepGoal
        createdAt = dto.createdAt
        updatedAt = dto.updatedAt
        deletedAt = dto.deletedAt
        clientUpdatedAt = dto.clientUpdatedAt
    }

    public var dto: AppSettingsDTO {
        AppSettingsDTO(
            id: id, dailyStepGoal: dailyStepGoal,
            createdAt: createdAt, updatedAt: updatedAt, deletedAt: deletedAt,
            clientUpdatedAt: clientUpdatedAt
        )
    }

    public func upsertRequest() -> AppSettingsUpsertRequest {
        dto.asUpsertRequest()
    }
}
