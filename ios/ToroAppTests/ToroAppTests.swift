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
        _ = TodayTabView(isAtRoot: .constant(true))
        _ = PlanTabView()
        _ = ProgressTabView()
        _ = SettingsTabView()
    }

    @MainActor
    func testWorkoutLoggerBuilds() {
        _ = WorkoutLoggerView(workoutId: UUID(), logger: WorkoutLogger())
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
    func testConnectionViewBuilds() {
        let defaults = UserDefaults(suiteName: "ToroAppTests-\(UUID().uuidString)")!
        let store = ServerSettingsStore(
            tokenStore: InMemoryTokenStore(), defaults: defaults)
        _ = ConnectionView(
            store: store,
            syncEngine: SyncEngine(
                container: try! ToroSchema.makeContainer(inMemory: true),
                apiProvider: { nil }
            )
        )
        XCTAssertEqual(store.connectionState, .idle)
        XCTAssertFalse(store.hasSavedToken)
    }

    func testRunViewerAndBuilderBuild() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        var builder = RunBuilder.newRun(scheduledDate: nil)
        builder.addRepeatBlock(
            work: RunStepDraft(
                stepType: .interval, targetType: .distance, targetValue: 400,
                paceMinSecKm: 270, paceMaxSecKm: 300
            ),
            recovery: RunStepDraft(
                stepType: .recovery, targetType: .time, targetValue: 90
            ),
            count: 6
        )
        let dto = builder.makeWorkout(id: UUID(), now: now, prior: nil)

        _ = RunWorkoutDetailView(workoutID: dto.id)
        _ = PlannedWorkoutRow(workout: dto)
        _ = RunBuilderView(existing: nil)
        _ = RunBuilderView(existing: dto)
        XCTAssertEqual(RunStepFormatting.paceText(dto.enduranceSteps[1]), "4:30–5:00/km")
        XCTAssertEqual(RunStepFormatting.targetText(dto.enduranceSteps[1]), "400 m")
        XCTAssertEqual(PaceText.secPerKm(from: "5:30"), 330)
        XCTAssertNil(PaceText.secPerKm(from: ""))
    }

    func testModelContainerCreatesInMemory() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        XCTAssertNotNil(container)
    }
}
