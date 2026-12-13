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
}
