import XCTest
import ToroKit

final class ToroAPIClientTests: XCTestCase {
    private func makeClient(token: String? = "secret-token") -> ToroAPIClient {
        ToroAPIClient(
            baseURL: URL(string: "http://server.test")!,
            tokenProvider: { token },
            session: StubURLProtocol.makeSession()
        )
    }

    override func tearDown() {
        StubURLProtocol.reset(handler: nil)
        super.tearDown()
    }

    func testUpsertSendsPutWithAuthHeaderAndDecodesResponse() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, statusCode: 201,
                body: FixtureLoader.data("upsertExercise_response201"))
        }
        let client = makeClient()
        let sent = try FixtureLoader.decode(
            ExerciseDTO.self, "upsertExercise_response200")
        let result = try await client.upsert(sent)

        XCTAssertEqual(result.id, sent.id)
        XCTAssertEqual(result.name, "Bench Press")
        XCTAssertEqual(result.createdAt,
                       ToroJSONCoding.parseRFC3339("2026-12-09T08:05:00Z"))

        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertEqual(request.httpMethod, "PUT")
        XCTAssertEqual(request.url?.path,
                       "/api/exercises/\(sent.id.uuidString.lowercased())")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"),
                       "Bearer secret-token")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Content-Type"),
                       "application/json")
        let body = try XCTUnwrap(request.httpBody)
        let decodedBody = try ToroJSONCoding.makeDecoder()
            .decode(ExerciseUpsertRequest.self, from: body)
        XCTAssertEqual(decodedBody.name, "Bench Press")
        XCTAssertEqual(decodedBody.primaryMuscle, "Chest")
    }

    func testUpsertPadelMatchSendsPutToPadelMatchesPath() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, statusCode: 201,
                body: FixtureLoader.data("upsertPadelMatch_response201"))
        }
        let client = makeClient()
        var sent = try FixtureLoader.decode(
            PadelMatchDTO.self, "upsertPadelMatch_response200")
        sent.clientUpdatedAt = ToroJSONCoding.parseRFC3339("2026-12-09T09:30:00Z")!
        let result = try await client.upsert(sent)

        XCTAssertEqual(result.id, sent.id)
        XCTAssertEqual(result.status, .completed)
        XCTAssertEqual(result.opponentNames, ["Sam", "Jo"])

        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertEqual(request.httpMethod, "PUT")
        XCTAssertEqual(request.url?.path,
                       "/api/padel-matches/\(sent.id.uuidString.lowercased())")
        let authHeader = try XCTUnwrap(request.value(forHTTPHeaderField: "Authorization"))
        XCTAssertTrue(authHeader.hasPrefix("Bearer "))
        XCTAssertGreaterThan(authHeader.count, "Bearer ".count)
        let body = try XCTUnwrap(request.httpBody)
        let decodedBody = try ToroJSONCoding.makeDecoder()
            .decode(PadelMatchUpsertRequest.self, from: body)
        XCTAssertEqual(decodedBody.playedDate, CalendarDay(year: 2026, month: 12, day: 7))
        XCTAssertEqual(decodedBody.partnerName, "Alex")
        XCTAssertEqual(decodedBody.result, .won)
    }

    func testNoAuthHeaderWhenTokenMissing() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: FixtureLoader.data("getShoe_response200"))
        }
        let client = makeClient(token: nil)
        _ = try await client.fetch(
            ShoeDTO.self, id: UUID(uuidString: "77777777-7777-4777-8777-777777777777")!)
        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertNil(request.value(forHTTPHeaderField: "Authorization"))
    }

    func testChangesSendsUpdatedSinceAndIncludesSoftDeleted() async throws {
        let json = """
        [{
          "id": "44444444-4444-4444-8444-444444444444",
          "name": "Bench Press", "primary_muscle": "Chest",
          "secondary_muscles": [], "equipment": null, "cue_notes": null,
          "video_url": null, "is_custom": false,
          "created_at": "2026-12-09T08:05:00Z",
          "updated_at": "2026-12-09T09:31:00Z",
          "deleted_at": "2026-12-09T10:00:00Z",
          "client_updated_at": "2026-12-09T09:30:00Z"
        }]
        """
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(for: request, body: Data(json.utf8))
        }
        let client = makeClient()
        let since = ToroJSONCoding.parseRFC3339("2026-12-09T09:30:00Z")!
        let results = try await client.changes(ExerciseDTO.self, since: since)
        XCTAssertEqual(results.count, 1)
        XCTAssertNotNil(results.first?.deletedAt)

        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertEqual(request.httpMethod, "GET")
        XCTAssertEqual(request.url?.path, "/api/exercises")
        let components = try XCTUnwrap(
            URLComponents(url: request.url!, resolvingAgainstBaseURL: false))
        XCTAssertEqual(
            components.queryItems?.first(where: { $0.name == "updated_since" })?.value,
            "2026-12-09T09:30:00Z")
    }

    func testChangesOmitsUpdatedSinceWhenNil() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: FixtureLoader.data("listShoe_response200"))
        }
        let client = makeClient()
        _ = try await client.changes(ShoeDTO.self, since: nil)
        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        let components = try XCTUnwrap(
            URLComponents(url: request.url!, resolvingAgainstBaseURL: false))
        XCTAssertNil(components.queryItems?.first(where: { $0.name == "updated_since" }))
    }

    func testChangesPassesFilterQueryItems() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: FixtureLoader.data("listFeedbackItem_response200"))
        }
        let client = makeClient()
        _ = try await client.changes(
            FeedbackItemDTO.self, since: nil,
            queryItems: [URLQueryItem(name: "status", value: "open")])
        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertEqual(request.url?.query,
                       "status=open")
    }

    func testFetchMaps401And404() async throws {
        let client = makeClient()
        let id = UUID()

        StubURLProtocol.reset { request in
            StubURLProtocol.respond(for: request, statusCode: 401, body: Data())
        }
        do {
            _ = try await client.fetch(ShoeDTO.self, id: id)
            XCTFail("Expected unauthorized")
        } catch ToroAPIError.unauthorized {
        } catch {
            XCTFail("Expected unauthorized, got \(error)")
        }

        StubURLProtocol.reset { request in
            StubURLProtocol.respond(for: request, statusCode: 404, body: Data())
        }
        do {
            _ = try await client.fetch(ShoeDTO.self, id: id)
            XCTFail("Expected notFound")
        } catch ToroAPIError.notFound {
        } catch {
            XCTFail("Expected notFound, got \(error)")
        }
    }

    func testValidationErrorDecodesFields() async throws {
        let body = Data("""
        {"error": {"code": "validation_failed",
          "message": "The given data failed validation.",
          "fields": {"discipline": ["The discipline field must be valid."]}}}
        """.utf8)
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(for: request, statusCode: 400, body: body)
        }
        let client = makeClient()
        do {
            _ = try await client.fetch(WorkoutDTO.self, id: UUID())
            XCTFail("Expected apiError")
        } catch let ToroAPIError.apiError(statusCode, serverError) {
            XCTAssertEqual(statusCode, 400)
            XCTAssertEqual(serverError?.code, "validation_failed")
            XCTAssertEqual(serverError?.fields?["discipline"]?.first,
                           "The discipline field must be valid.")
        } catch {
            XCTFail("Expected apiError, got \(error)")
        }
    }

    func testGuardrailViolationDecodes() async throws {
        let body = Data("""
        {"error": {"code": "guardrail_violation",
          "message": "Guardrail blocked this write.",
          "violations": [{"rule": "weekly_running_ramp", "severity": "error",
            "message": "Weekly running distance rose 20.0%.",
            "workout_ids": ["33333333-3333-4333-8333-333333333333"]}]}}
        """.utf8)
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(for: request, statusCode: 422, body: body)
        }
        let client = makeClient()
        let block = try FixtureLoader.decode(
            TrainingBlockDTO.self, "upsertTrainingBlock_response200")
        do {
            _ = try await client.upsert(block)
            XCTFail("Expected apiError")
        } catch let ToroAPIError.apiError(statusCode, serverError) {
            XCTAssertEqual(statusCode, 422)
            XCTAssertEqual(serverError?.violations?.first?.rule, .weeklyRunningRamp)
            XCTAssertEqual(serverError?.violations?.first?.severity, .error)
            XCTAssertEqual(serverError?.violations?.first?.workoutIds.count, 1)
        } catch {
            XCTFail("Expected apiError, got \(error)")
        }
    }

    func testSoftDeleteSendsClientUpdatedAtQuery() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: FixtureLoader.data("deleteShoe_response200"))
        }
        let client = makeClient()
        let id = UUID(uuidString: "77777777-7777-4777-8777-777777777777")!
        let at = ToroJSONCoding.parseRFC3339("2026-12-09T10:00:00Z")!
        let result = try await client.softDelete(
            ShoeDTO.self, id: id, clientUpdatedAt: at)
        XCTAssertNotNil(result.deletedAt)

        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertEqual(request.httpMethod, "DELETE")
        XCTAssertEqual(request.url?.path, "/api/shoes/\(id.uuidString.lowercased())")
        let components = try XCTUnwrap(
            URLComponents(url: request.url!, resolvingAgainstBaseURL: false))
        XCTAssertEqual(
            components.queryItems?.first(where: { $0.name == "client_updated_at" })?.value,
            "2026-12-09T10:00:00Z")
    }

    func testPatchFeedbackStatus() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request,
                body: FixtureLoader.data("patchFeedbackItemStatus_response200"))
        }
        let client = makeClient()
        let id = UUID(uuidString: "f2222222-2222-4222-8222-222222222222")!
        let at = ToroJSONCoding.parseRFC3339("2026-12-09T09:30:00Z")!
        let result = try await client.patchFeedbackStatus(
            id: id, status: .inProgress, clientUpdatedAt: at)
        XCTAssertEqual(result.status, .inProgress)

        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertEqual(request.httpMethod, "PATCH")
        XCTAssertEqual(request.url?.path,
                       "/api/feedback-items/\(id.uuidString.lowercased())")
        let body = try XCTUnwrap(request.httpBody)
        let patch = try ToroJSONCoding.makeDecoder()
            .decode(FeedbackItemPatchRequest.self, from: body)
        XCTAssertEqual(patch.status, .inProgress)
        XCTAssertEqual(patch.clientUpdatedAt, at)
    }

    func testUploadFeedbackScreenshotMultipart() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request,
                body: FixtureLoader.data("uploadFeedbackScreenshot_response200"))
        }
        let client = makeClient()
        let id = UUID(uuidString: "f2222222-2222-4222-8222-222222222222")!
        let png = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 1, 2, 3])
        _ = try await client.uploadFeedbackScreenshot(
            id: id, imageData: png, filename: "shot.png")

        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertEqual(request.httpMethod, "POST")
        XCTAssertEqual(request.url?.path,
                       "/api/feedback-items/\(id.uuidString.lowercased())/screenshot")
        let contentType = try XCTUnwrap(
            request.value(forHTTPHeaderField: "Content-Type"))
        XCTAssertTrue(contentType.hasPrefix("multipart/form-data; boundary="), contentType)
        XCTAssertFalse(contentType.contains("application/json"))
        let body = try XCTUnwrap(request.httpBody)
        XCTAssertTrue(body.range(of: Data("name=\"screenshot\"".utf8)) != nil)
        XCTAssertTrue(body.range(of: Data("filename=\"shot.png\"".utf8)) != nil)
        XCTAssertTrue(body.range(of: Data("Content-Type: image/png".utf8)) != nil)
        XCTAssertTrue(body.range(of: png) != nil)
    }

    func testUpsertWorkoutTelemetryPath() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request,
                body: FixtureLoader.data("upsertEnduranceTelemetry_response200"))
        }
        let client = makeClient()
        let workoutId = UUID(uuidString: "55555555-5555-4555-8555-555555555555")!
        let upload = EnduranceTelemetryWorkoutUploadRequest(
            id: UUID(), distanceM: 10042,
            clientUpdatedAt: Date(timeIntervalSince1970: 0))
        let result = try await client.upsertWorkoutTelemetry(
            upload, workoutId: workoutId)
        XCTAssertEqual(result.distanceM, 10042)

        let request = try XCTUnwrap(StubURLProtocol.lastRequest)
        XCTAssertEqual(request.httpMethod, "PUT")
        XCTAssertEqual(request.url?.path,
                       "/api/workouts/\(workoutId.uuidString.lowercased())/telemetry")
    }

    func testDerivedEndpoints() async throws {
        let client = makeClient()
        let exerciseId = UUID(uuidString: "44444444-4444-4444-8444-444444444444")!
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request,
                body: FixtureLoader.data("getProgressionSuggestion_response200"))
        }
        let suggestion = try await client.progressionSuggestion(exerciseId: exerciseId)
        XCTAssertEqual(suggestion.exerciseName, "Bench Press")
        XCTAssertEqual(StubURLProtocol.lastRequest?.url?.path,
                       "/api/exercises/\(exerciseId.uuidString.lowercased())/progression-suggestion")

        let workoutId = UUID(uuidString: "33333333-3333-4333-8333-333333333333")!
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: FixtureLoader.data("getWorkoutSummary_response200"))
        }
        let summary = try await client.workoutSummary(workoutId: workoutId)
        XCTAssertEqual(summary.title, "Upper Body Strength")
        XCTAssertEqual(StubURLProtocol.lastRequest?.url?.path,
                       "/api/workouts/\(workoutId.uuidString.lowercased())/summary")
    }

    func testConnectionSuccessAndFailures() async throws {
        let client = makeClient()

        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: FixtureLoader.data("health_up"))
        }
        let health = try await client.testConnection()
        XCTAssertEqual(health.status, "ok")
        XCTAssertEqual(StubURLProtocol.lastRequest?.url?.path, "/up")
        XCTAssertEqual(StubURLProtocol.lastRequest?.httpMethod, "GET")

        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: Data(#"{"status":"degraded"}"#.utf8))
        }
        do {
            _ = try await client.testConnection()
            XCTFail("Expected healthCheckFailed")
        } catch ToroAPIError.healthCheckFailed(let status) {
            XCTAssertEqual(status, "degraded")
        }

        StubURLProtocol.reset { request in
            StubURLProtocol.respond(for: request, statusCode: 500, body: Data())
        }
        do {
            _ = try await client.testConnection()
            XCTFail("Expected apiError")
        } catch let ToroAPIError.apiError(statusCode, _) {
            XCTAssertEqual(statusCode, 500)
        } catch {
            XCTFail("Expected apiError(500), got \(error)")
        }
    }

    func testInvalidBaseURLThrows() {
        XCTAssertThrowsError(try ToroAPIClient(baseURLString: "not a url")) { error in
            guard case ToroAPIError.invalidBaseURL = error else {
                return XCTFail("Expected invalidBaseURL, got \(error)")
            }
        }
        XCTAssertThrowsError(try ToroAPIClient(baseURLString: "server.test")) { error in
            guard case ToroAPIError.invalidBaseURL = error else {
                return XCTFail("Expected invalidBaseURL, got \(error)")
            }
        }
        XCTAssertNoThrow(try ToroAPIClient(baseURLString: "http://server.test:8080/"))
    }

    func testBaseURLWithPathPrefix() async throws {
        StubURLProtocol.reset { request in
            StubURLProtocol.respond(
                for: request, body: FixtureLoader.data("health_up"))
        }
        let client = ToroAPIClient(
            baseURL: URL(string: "http://server.test/toro/")!,
            session: StubURLProtocol.makeSession())
        _ = try await client.testConnection()
        XCTAssertEqual(StubURLProtocol.lastRequest?.url?.path, "/toro/up")
    }
}
