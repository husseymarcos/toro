import XCTest
@testable import ToroKit

final class ToroInfoTests: XCTestCase {
    func testDisplayName() {
        XCTAssertEqual(ToroInfo.displayName, "Toro")
    }
}
