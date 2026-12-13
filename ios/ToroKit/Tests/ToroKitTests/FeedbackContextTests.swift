import Foundation
import XCTest
@testable import ToroKit

/// Acceptance: "Context fields populated (unit test on the context
/// builder)" (#53). The builder is pure — every field the sheet
/// auto-attaches is asserted here against exact values.
final class FeedbackContextTests: XCTestCase {
    private let workoutId = UUID(uuidString: "33333333-3333-4333-8333-333333333333")!

    func testCaptureContextIncludesEveryFieldWithActiveWorkout() {
        let context = FeedbackCaptureContext.make(
            activeWorkoutId: workoutId,
            appVersion: "0.4.2",
            appBuild: "17",
            deviceModel: "iPhone 17 Pro",
            iosVersion: "18.0"
        )
        XCTAssertEqual(context, [
            "source": .string("ios"),
            "app_version": .string("0.4.2"),
            "app_build": .string("17"),
            "device": .string("iPhone 17 Pro"),
            "ios_version": .string("18.0"),
            "active_workout_id": .string("33333333-3333-4333-8333-333333333333"),
        ])
    }

    func testCaptureContextOmitsWorkoutIdWhenNoWorkoutActive() {
        let context = FeedbackCaptureContext.make(
            activeWorkoutId: nil,
            appVersion: "0.4.2",
            appBuild: "17",
            deviceModel: "iPhone 17 Pro",
            iosVersion: "18.0"
        )
        XCTAssertNil(context["active_workout_id"])
        XCTAssertEqual(context.count, 5)
        XCTAssertEqual(context["source"], .string("ios"))
    }

    @MainActor
    func testProviderSnapshotUsesRegisteredScreenAndWorkout() {
        let provider = FeedbackContext()
        XCTAssertNil(provider.screenName)
        XCTAssertNil(provider.activeWorkoutId)

        provider.register(screen: "Today")
        provider.register(activeWorkoutId: workoutId)
        XCTAssertEqual(provider.screenName, "Today")
        XCTAssertEqual(provider.activeWorkoutId, workoutId)

        let context = provider.captureContext(
            appVersion: "0.4.2", appBuild: "17",
            deviceModel: "iPhone 17 Pro", iosVersion: "18.0"
        )
        XCTAssertEqual(
            context["active_workout_id"],
            .string("33333333-3333-4333-8333-333333333333")
        )

        provider.register(activeWorkoutId: nil)
        XCTAssertNil(provider.activeWorkoutId)
        let cleared = provider.captureContext(
            appVersion: "0.4.2", appBuild: "17",
            deviceModel: "iPhone 17 Pro", iosVersion: "18.0"
        )
        XCTAssertNil(cleared["active_workout_id"])
    }

    func testMakeItemCarriesCategoryScreenContextAndLocalScreenshot() throws {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let screenshot = Data([0xFF, 0xD8, 0xFF, 0x00])
        let item = FeedbackCaptureContext.makeItem(
            id: UUID(uuidString: "f2222222-2222-4222-8222-222222222222")!,
            category: .bug,
            message: "Rest timer freezes",
            screenName: "Today",
            activeWorkoutId: workoutId,
            appVersion: "0.4.2",
            appBuild: "17",
            deviceModel: "iPhone 17 Pro",
            iosVersion: "18.0",
            screenshotData: screenshot,
            now: now
        )

        XCTAssertEqual(item.category, .bug)
        XCTAssertEqual(item.message, "Rest timer freezes")
        XCTAssertEqual(item.screenName, "Today")
        XCTAssertEqual(item.status, .open)
        XCTAssertEqual(item.clientUpdatedAt, now)
        XCTAssertEqual(item.screenshotData, screenshot)
        XCTAssertNil(item.screenshotPath)
        XCTAssertEqual(item.context?["app_version"], .string("0.4.2"))
        XCTAssertEqual(item.context?["app_build"], .string("17"))
        XCTAssertEqual(item.context?["device"], .string("iPhone 17 Pro"))
        XCTAssertEqual(item.context?["ios_version"], .string("18.0"))
        XCTAssertEqual(
            item.context?["active_workout_id"],
            .string("33333333-3333-4333-8333-333333333333")
        )

        // The screenshot bytes are local-only: neither the DTO nor
        // the upsert payload may carry them (the path arrives later
        // from the screenshot upload echo).
        let payload = try ToroJSONCoding.makeEncoder()
            .encode(item.dto.asUpsertRequest())
        let payloadText = try XCTUnwrap(String(data: payload, encoding: .utf8))
        XCTAssertFalse(payloadText.contains("screenshot_data"), payloadText)
    }

    func testMakeItemWithoutScreenshotOrWorkout() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let item = FeedbackCaptureContext.makeItem(
            id: UUID(), category: .idea, message: "Add plate calculator",
            screenName: "Plan", activeWorkoutId: nil,
            appVersion: "0.4.2", appBuild: "17",
            deviceModel: "iPhone 17 Pro", iosVersion: "18.0",
            now: now
        )
        XCTAssertEqual(item.category, .idea)
        XCTAssertNil(item.screenshotData)
        XCTAssertNil(item.context?["active_workout_id"])
    }
}
