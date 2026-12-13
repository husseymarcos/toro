import Foundation

/// `ToroAPI` client speaking the contract in `openapi.yaml` to one
/// Toro server. The bearer token comes from a provider closure so the
/// client never holds (or logs) the secret itself; tests inject a
/// `URLSession` backed by a `URLProtocol` stub.
public final class ToroAPIClient: ToroAPI, Sendable {
    public let baseURL: URL
    private let session: URLSession
    private let tokenProvider: @Sendable () -> String?

    public init(
        baseURL: URL,
        tokenProvider: @escaping @Sendable () -> String? = { nil },
        session: URLSession = .shared
    ) {
        self.baseURL = Self.normalized(baseURL)
        self.tokenProvider = tokenProvider
        self.session = session
    }

    public convenience init(
        baseURLString: String,
        tokenProvider: @escaping @Sendable () -> String? = { nil },
        session: URLSession = .shared
    ) throws {
        let trimmed = baseURLString.trimmingCharacters(in: .whitespacesAndNewlines)
        guard let url = URL(string: trimmed), url.scheme != nil, url.host != nil else {
            throw ToroAPIError.invalidBaseURL(baseURLString)
        }
        self.init(baseURL: url, tokenProvider: tokenProvider, session: session)
    }

    private static func normalized(_ url: URL) -> URL {
        var text = url.absoluteString
        while text.hasSuffix("/") { text.removeLast() }
        return URL(string: text) ?? url
    }

    // MARK: - Generic synced resources

    public func upsert<T: SyncedResource>(_ resource: T) async throws -> T {
        let body: Data
        do {
            body = try ToroJSONCoding.makeEncoder().encode(resource.asUpsertRequest())
        } catch {
            throw ToroAPIError.encoding(error)
        }
        let request = try makeRequest(
            path: "/api/\(T.resourcePath)/\(resource.id.uuidString.lowercased())",
            method: "PUT",
            body: body
        )
        return try await perform(request)
    }

    public func fetch<T: SyncedResource>(_ type: T.Type, id: UUID) async throws -> T {
        let request = try makeRequest(
            path: "/api/\(T.resourcePath)/\(id.uuidString.lowercased())",
            method: "GET"
        )
        return try await perform(request)
    }

    public func changes<T: SyncedResource>(
        _ type: T.Type, since: Date?, queryItems: [URLQueryItem]
    ) async throws -> [T] {
        var items = queryItems
        if let since {
            items.append(URLQueryItem(
                name: "updated_since",
                value: ToroJSONCoding.formatRFC3339(since)
            ))
        }
        let request = try makeRequest(
            path: "/api/\(T.resourcePath)", method: "GET", queryItems: items
        )
        return try await perform(request)
    }

    public func softDelete<T: SyncedResource>(
        _ type: T.Type, id: UUID, clientUpdatedAt: Date
    ) async throws -> T {
        let request = try makeRequest(
            path: "/api/\(T.resourcePath)/\(id.uuidString.lowercased())",
            method: "DELETE",
            queryItems: [URLQueryItem(
                name: "client_updated_at",
                value: ToroJSONCoding.formatRFC3339(clientUpdatedAt)
            )]
        )
        return try await perform(request)
    }

    // MARK: - Contract-specific endpoints

    public func upsertWorkoutTelemetry(
        _ requestBody: EnduranceTelemetryWorkoutUploadRequest, workoutId: UUID
    ) async throws -> EnduranceTelemetryDTO {
        let body: Data
        do {
            body = try ToroJSONCoding.makeEncoder().encode(requestBody)
        } catch {
            throw ToroAPIError.encoding(error)
        }
        let request = try makeRequest(
            path: "/api/workouts/\(workoutId.uuidString.lowercased())/telemetry",
            method: "PUT",
            body: body
        )
        return try await perform(request)
    }

    public func patchFeedbackStatus(
        id: UUID, status: FeedbackStatus, clientUpdatedAt: Date
    ) async throws -> FeedbackItemDTO {
        let patch = FeedbackItemPatchRequest(status: status, clientUpdatedAt: clientUpdatedAt)
        let body: Data
        do {
            body = try ToroJSONCoding.makeEncoder().encode(patch)
        } catch {
            throw ToroAPIError.encoding(error)
        }
        let request = try makeRequest(
            path: "/api/feedback-items/\(id.uuidString.lowercased())",
            method: "PATCH",
            body: body
        )
        return try await perform(request)
    }

    public func uploadFeedbackScreenshot(
        id: UUID, imageData: Data, filename: String
    ) async throws -> FeedbackItemDTO {
        let boundary = "ToroBoundary-\(UUID().uuidString)"
        var body = Data()
        body.append(Data("--\(boundary)\r\n".utf8))
        let safeName = filename
            .replacingOccurrences(of: "\"", with: "_")
            .replacingOccurrences(of: "\r", with: "_")
            .replacingOccurrences(of: "\n", with: "_")
        body.append(Data(
            "Content-Disposition: form-data; name=\"screenshot\"; filename=\"\(safeName)\"\r\n".utf8
        ))
        body.append(Data("Content-Type: \(Self.mimeType(for: imageData))\r\n\r\n".utf8))
        body.append(imageData)
        body.append(Data("\r\n--\(boundary)--\r\n".utf8))

        var request = try makeRequest(
            path: "/api/feedback-items/\(id.uuidString.lowercased())/screenshot",
            method: "POST",
            body: body
        )
        request.setValue(
            "multipart/form-data; boundary=\(boundary)",
            forHTTPHeaderField: "Content-Type"
        )
        return try await perform(request)
    }

    public func progressionSuggestion(exerciseId: UUID) async throws -> ProgressionSuggestionDTO {
        let request = try makeRequest(
            path: "/api/exercises/\(exerciseId.uuidString.lowercased())/progression-suggestion",
            method: "GET"
        )
        return try await perform(request)
    }

    public func workoutSummary(workoutId: UUID) async throws -> WorkoutSummaryDTO {
        let request = try makeRequest(
            path: "/api/workouts/\(workoutId.uuidString.lowercased())/summary",
            method: "GET"
        )
        return try await perform(request)
    }

    public func testConnection() async throws -> HealthStatusDTO {
        let request = try makeRequest(path: "/up", method: "GET")
        let health: HealthStatusDTO = try await perform(request)
        guard health.status == "ok" else {
            throw ToroAPIError.healthCheckFailed(status: health.status)
        }
        return health
    }

    // MARK: - Request plumbing

    private func makeRequest(
        path: String, method: String, queryItems: [URLQueryItem] = [], body: Data? = nil
    ) throws -> URLRequest {
        guard var components = URLComponents(
            url: baseURL, resolvingAgainstBaseURL: false
        ) else {
            throw ToroAPIError.invalidBaseURL(baseURL.absoluteString)
        }
        var fullPath = components.path
        while fullPath.hasSuffix("/") { fullPath.removeLast() }
        components.path = fullPath + path
        if !queryItems.isEmpty {
            components.queryItems = queryItems
        }
        guard let url = components.url else {
            throw ToroAPIError.invalidBaseURL(baseURL.absoluteString)
        }
        var request = URLRequest(url: url)
        request.httpMethod = method
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        if let body {
            request.httpBody = body
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        if let token = tokenProvider()?.trimmingCharacters(in: .whitespacesAndNewlines),
           !token.isEmpty {
            request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        }
        return request
    }

    private func perform<T: Decodable>(_ request: URLRequest) async throws -> T {
        let data: Data
        let response: URLResponse
        do {
            (data, response) = try await session.data(for: request)
        } catch let error as URLError {
            throw ToroAPIError.transport(error)
        } catch {
            throw ToroAPIError.invalidResponse
        }
        guard let http = response as? HTTPURLResponse else {
            throw ToroAPIError.invalidResponse
        }
        switch http.statusCode {
        case 200...299:
            do {
                return try ToroJSONCoding.makeDecoder().decode(T.self, from: data)
            } catch {
                throw ToroAPIError.decoding(error)
            }
        case 401:
            throw ToroAPIError.unauthorized
        case 404:
            throw ToroAPIError.notFound
        default:
            let serverError = try? ToroJSONCoding.makeDecoder()
                .decode(ServerErrorResponseDTO.self, from: data)
            throw ToroAPIError.apiError(
                statusCode: http.statusCode,
                serverError: serverError?.error
            )
        }
    }

    private static func mimeType(for data: Data) -> String {
        let prefix = [UInt8](data.prefix(4))
        if prefix.count >= 4, prefix[0] == 0x89, prefix[1] == 0x50,
           prefix[2] == 0x4E, prefix[3] == 0x47 {
            return "image/png"
        }
        if prefix.count >= 3, prefix[0] == 0xFF, prefix[1] == 0xD8, prefix[2] == 0xFF {
            return "image/jpeg"
        }
        if prefix.count >= 4, prefix[0] == 0x47, prefix[1] == 0x49,
           prefix[2] == 0x46, prefix[3] == 0x38 {
            return "image/gif"
        }
        return "application/octet-stream"
    }
}
