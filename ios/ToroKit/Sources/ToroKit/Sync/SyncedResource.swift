import Foundation

/// A server response row for one synced resource (ADR-0001): a
/// client-generated UUID primary key, server-set `created_at` /
/// `updated_at`, a nullable `deleted_at` soft-delete tombstone, and the
/// client-supplied `client_updated_at` used for last-write-wins.
/// An upsert request body for a synced resource.
public protocol SyncedUpsertRequest: Codable, Sendable {
    var id: UUID { get }
    static var resourcePath: String { get }
}

public protocol SyncedResource: Codable, Sendable, Identifiable {
    associatedtype UpsertRequest: SyncedUpsertRequest

    var id: UUID { get }
    var createdAt: Date { get }
    var updatedAt: Date { get }
    var deletedAt: Date? { get }
    var clientUpdatedAt: Date { get }

    /// Collection path segment, e.g. `training-blocks` for
    /// `PUT /api/training-blocks/{uuid}`.
    static var resourcePath: String { get }

    /// The request body that upserts this row's current values.
    func asUpsertRequest() -> UpsertRequest
}

/// Errors thrown by `ToroAPIClient`. Server failures decode the
/// contract error shape `{ "error": { code, message, fields?, violations? } }`.
public enum ToroAPIError: Error, Sendable {
    case invalidBaseURL(String)
    case unauthorized
    case notFound
    case apiError(statusCode: Int, serverError: ServerErrorDTO?)
    case healthCheckFailed(status: String)
    case transport(URLError)
    case decoding(Error)
    case encoding(Error)
    case invalidResponse

    public var message: String {
        switch self {
        case let .invalidBaseURL(raw):
            return "Invalid server URL: \(raw)"
        case .unauthorized:
            return "Not authorized. Check the bearer token in Settings."
        case .notFound:
            return "Not found on the server."
        case let .apiError(statusCode, serverError):
            if let serverError {
                return "Server error \(statusCode) (\(serverError.code)): \(serverError.message)"
            }
            return "Server error \(statusCode)."
        case let .healthCheckFailed(status):
            return "Server responded with unexpected health status: \(status)"
        case let .transport(error):
            return "Could not reach the server: \(error.localizedDescription)"
        case let .decoding(error):
            return "Could not read the server response: \(error.localizedDescription)"
        case let .encoding(error):
            return "Could not encode the request: \(error.localizedDescription)"
        case .invalidResponse:
            return "Unexpected response from the server."
        }
    }
}

extension ToroAPIError: LocalizedError {
    public var errorDescription: String? { message }
}

/// The contract error body: `{ "code", "message", "fields"?, "violations"? }`.
public struct ServerErrorDTO: Codable, Equatable, Sendable {
    public var code: String
    public var message: String
    public var fields: [String: [String]]?
    public var violations: [GuardrailViolationDTO]?

    public init(
        code: String,
        message: String,
        fields: [String: [String]]? = nil,
        violations: [GuardrailViolationDTO]? = nil
    ) {
        self.code = code
        self.message = message
        self.fields = fields
        self.violations = violations
    }
}

public struct ServerErrorResponseDTO: Codable, Equatable, Sendable {
    public var error: ServerErrorDTO

    public init(error: ServerErrorDTO) {
        self.error = error
    }
}

/// A coaching-guardrail violation on a plan write (422 responses and
/// upsert `guardrail_warnings`). Warnings never block; errors block
/// unless the write carries an override reason.
public struct GuardrailViolationDTO: Codable, Equatable, Sendable {
    public enum Rule: String, Codable, Sendable {
        case weeklyRunningRamp = "weekly_running_ramp"
        case lowerBodyHardRun = "lower_body_hard_run"
        case deloadCadence = "deload_cadence"
    }

    public enum Severity: String, Codable, Sendable {
        case error
        case warning
    }

    public var rule: Rule
    public var severity: Severity
    public var message: String
    public var workoutIds: [UUID]

    public init(rule: Rule, severity: Severity, message: String, workoutIds: [UUID]) {
        self.rule = rule
        self.severity = severity
        self.message = message
        self.workoutIds = workoutIds
    }
}
