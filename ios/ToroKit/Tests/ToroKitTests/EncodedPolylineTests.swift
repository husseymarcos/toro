import XCTest
@testable import ToroKit

final class EncodedPolylineTests: XCTestCase {
    private func sample(latitude: Double, longitude: Double) -> RunSample {
        RunSample(
            timestamp: Date(timeIntervalSince1970: 0),
            latitude: latitude,
            longitude: longitude,
            horizontalAccuracyMeters: 5
        )
    }

    func testEncodesPublishedGoogleExample() {
        let samples = [
            sample(latitude: 38.5, longitude: -120.2),
            sample(latitude: 40.7, longitude: -120.95),
            sample(latitude: 43.252, longitude: -126.1),
        ]
        XCTAssertEqual(
            EncodedPolyline.encode(samples: samples),
            "_p~iF~ps|U_ulLnnqC_mqNnzl^"
        )
    }

    func testEmptyInputEncodesEmpty() {
        XCTAssertEqual(EncodedPolyline.encode(samples: []), "")
    }

    func testOriginEncodesAsZeroPair() {
        XCTAssertEqual(EncodedPolyline.encode(samples: [sample(latitude: 0, longitude: 0)]), "??")
    }
}
