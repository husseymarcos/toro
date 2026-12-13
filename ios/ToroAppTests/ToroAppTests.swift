import XCTest
import ToroKit
@testable import ToroApp

final class ToroAppTests: XCTestCase {
    func testAppUsesSharedToroKitIdentity() {
        XCTAssertEqual(ToroInfo.displayName, "Toro")
    }

    func testPlaceholderRootViewBuilds() {
        _ = ContentView()
    }

    @MainActor
    func testSettingsViewBuilds() {
        let defaults = UserDefaults(suiteName: "ToroAppTests-\(UUID().uuidString)")!
        let store = ServerSettingsStore(
            tokenStore: InMemoryTokenStore(), defaults: defaults)
        _ = SettingsView(store: store)
        XCTAssertEqual(store.connectionState, .idle)
        XCTAssertFalse(store.hasSavedToken)
    }

    func testModelContainerCreatesInMemory() throws {
        let container = try ToroSchema.makeContainer(inMemory: true)
        XCTAssertNotNil(container)
    }
}
