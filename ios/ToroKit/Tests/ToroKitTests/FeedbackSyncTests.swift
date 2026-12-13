import Foundation
import SwiftData
import XCTest
@testable import ToroKit

/// Acceptance: "Submitting offline syncs later including screenshot"
/// (#53). The item and its screenshot bytes are saved together, the
/// outbox carries the item while offline, and on reconnect the item
/// upserts first and the screenshot uploads right after — in the
/// same sync, and never before the item has landed.
@MainActor
final class FeedbackSyncTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private let jpeg = Data([0xFF, 0xD8, 0xFF, 0xE0]) + Data(repeating: 7, count: 64)

    private func makeEngine(
        container: ModelContainer, api: FakeToroAPI,
        connectivity: FakeConnectivity, clock: FakeClock
    ) -> SyncEngine {
        SyncEngine(
            container: container, api: api, connectivity: connectivity,
            now: { clock.now }, backoffBase: 1, backoffMax: 60,
            sleeper: { _ in }
        )
    }

    private func makeContainer() throws -> ModelContainer {
        try ToroSchema.makeContainer(inMemory: true)
    }

    private func submit(
        into container: ModelContainer, engine: SyncEngine,
        screenshotData: Data?
    ) throws -> FeedbackItem {
        let item = FeedbackCaptureContext.makeItem(
            id: UUID(), category: .bug, message: "Rest timer freezes",
            screenName: "Today", activeWorkoutId: nil,
            appVersion: "0.4.2", appBuild: "17",
            deviceModel: "iPhone 17 Pro", iosVersion: "18.0",
            screenshotData: screenshotData, now: t0
        )
        let context = ModelContext(container)
        context.insert(item)
        try context.save()
        try engine.enqueue(item.dto)
        return item
    }

    private func fetchItem(
        _ container: ModelContainer, id: UUID
    ) throws -> FeedbackItem? {
        let context = ModelContext(container)
        let descriptor = FetchDescriptor<FeedbackItem>(
            predicate: #Predicate { $0.id == id })
        return try context.fetch(descriptor).first
    }

    func testOfflineFeedbackSyncsLaterIncludingScreenshotAfterItem() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let connectivity = FakeConnectivity(online: false)
        let engine = makeEngine(
            container: container, api: api, connectivity: connectivity,
            clock: FakeClock(t0))
        engine.start()
        defer { engine.stop() }

        let item = try submit(into: container, engine: engine, screenshotData: jpeg)
        XCTAssertEqual(engine.pendingCount, 1)

        await engine.syncNow()
        XCTAssertTrue(api.upserts.isEmpty, "Nothing may push while offline")
        XCTAssertTrue(api.screenshotUploads.isEmpty)
        let offline = try XCTUnwrap(try fetchItem(container, id: item.id))
        XCTAssertEqual(offline.screenshotData, jpeg, "Bytes stay local while offline")

        connectivity.setOnline(true)
        await engine.syncNow()

        XCTAssertEqual(api.callOrder, ["upsert:feedback-items", "screenshot"])
        XCTAssertEqual(api.screenshotUploads, [item.id])
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(engine.status, .idle)

        let synced = try XCTUnwrap(try fetchItem(container, id: item.id))
        XCTAssertNil(synced.screenshotData, "Bytes clear after upload")
        XCTAssertEqual(
            synced.screenshotPath,
            "feedback/\(item.id.uuidString.lowercased())/screenshot.jpg"
        )
        let server = try XCTUnwrap(api.serverRow(FeedbackItemDTO.self, id: item.id))
        XCTAssertEqual(server.screenshotPath, synced.screenshotPath)
        XCTAssertEqual(server.context?["device"], .string("iPhone 17 Pro"))
    }

    func testScreenshotRetriesAfterRetryableFailure() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))
        api.screenshotErrors = [.transport(URLError(.timedOut))]

        let item = try submit(into: container, engine: engine, screenshotData: jpeg)
        await engine.syncNow()

        XCTAssertEqual(api.callOrder, ["upsert:feedback-items", "screenshot"])
        let failed = try XCTUnwrap(try fetchItem(container, id: item.id))
        XCTAssertEqual(failed.screenshotData, jpeg, "Retryable failure keeps bytes")
        XCTAssertNil(failed.screenshotPath)
        guard case .error = engine.status else {
            return XCTFail("Expected error status, got \(engine.status)")
        }

        await engine.syncNow()
        XCTAssertEqual(api.screenshotUploads, [item.id, item.id])
        let synced = try XCTUnwrap(try fetchItem(container, id: item.id))
        XCTAssertNil(synced.screenshotData)
        XCTAssertNotNil(synced.screenshotPath)
        XCTAssertEqual(engine.status, .idle)
    }

    func testScreenshotWaitsWhileItemUpsertStillQueued() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let clock = FakeClock(t0)
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: clock)
        api.upsertErrors = [.transport(URLError(.timedOut))]

        let item = try submit(into: container, engine: engine, screenshotData: jpeg)
        await engine.syncNow()
        await engine.syncNow() // retry not due yet; item still queued

        XCTAssertTrue(
            api.screenshotUploads.isEmpty,
            "Screenshot must never upload before its item lands")
        let queued = try XCTUnwrap(try fetchItem(container, id: item.id))
        XCTAssertEqual(queued.screenshotData, jpeg)

        clock.advance(1)
        await engine.syncNow()
        XCTAssertEqual(api.screenshotUploads, [item.id])
        let synced = try XCTUnwrap(try fetchItem(container, id: item.id))
        XCTAssertNil(synced.screenshotData)
        XCTAssertNotNil(synced.screenshotPath)
    }

    func testFeedbackWithoutScreenshotOnlyUpserts() async throws {
        let container = try makeContainer()
        let api = FakeToroAPI()
        let engine = makeEngine(
            container: container, api: api,
            connectivity: FakeConnectivity(online: true), clock: FakeClock(t0))

        let item = try submit(into: container, engine: engine, screenshotData: nil)
        await engine.syncNow()

        XCTAssertEqual(api.callOrder, ["upsert:feedback-items"])
        XCTAssertTrue(api.screenshotUploads.isEmpty)
        XCTAssertEqual(engine.pendingCount, 0)
        XCTAssertEqual(engine.status, .idle)
        _ = item
    }
}
