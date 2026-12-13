import SwiftUI
import XCTest
import ToroKit
@testable import ToroApp

final class ToroAppTests: XCTestCase {
    func testAppUsesSharedToroKitIdentity() {
        XCTAssertEqual(ToroInfo.displayName, "Toro")
    }

    func testTabShellHasFourTabsInOrder() {
        XCTAssertEqual(
            AppTab.allCases.map(\.title),
            ["Today", "Plan", "Progress", "Settings"]
        )
        XCTAssertEqual(AppTab.allCases.map(\.systemImage).count, 4)
    }

    func testTabShellBuilds() {
        _ = ContentView()
    }

    func testEachTabBuilds() {
        MainActor.assumeIsolated {
            _ = TodayTabView(recorder: RunRecorder(), speaker: VoiceCoachSpeaker()) {}
        }
        _ = PlanTabView()
        _ = ProgressTabView()
        _ = SettingsTabView()
    }

    func testThemeComponentsBuild() {
        _ = ToroCard { Text("Card") }
        _ = ToroPrimaryButton(title: "Log a workout") {}
        _ = StatNumeral(value: "0", label: "Workouts")
        _ = ToroEmptyState(systemImage: "sun.max.fill", title: "Empty", message: "Nothing here yet.")
    }

    func testFeedbackSheetBuilds() {
        _ = FeedbackSheetView(screenshotData: nil)
        _ = FeedbackSheetView(screenshotData: Data([0xFF, 0xD8, 0xFF]))
        _ = ShakeDetector {}
    }

    func testFeedbackDeviceInfoProvidesCaptureValues() {
        XCTAssertFalse(FeedbackDeviceInfo.appVersion.isEmpty)
        XCTAssertFalse(FeedbackDeviceInfo.appBuild.isEmpty)
        XCTAssertFalse(FeedbackDeviceInfo.deviceModel.isEmpty)
        XCTAssertFalse(FeedbackDeviceInfo.iosVersion.isEmpty)
    }

    @MainActor
    func testSettingsViewBuilds() {
        let defaults = UserDefaults(suiteName: "ToroAppTests-\(UUID().uuidString)")!
        let store = ServerSettingsStore(
            tokenStore: InMemoryTokenStore(), defaults: defaults)
        _ = SettingsView(
            store: store,
            syncEngine: SyncEngine(
                container: try! ToroSchema.makeContainer(inMemory: true),
                apiProvider: { nil }
            )
        )
        XCTAssertEqual(store.connectionState, .idle)
        XCTAssertFalse(store.hasSavedToken)
    }

    func testModelContainerCreatesInMemory() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        XCTAssertNotNil(container)
    }
}
