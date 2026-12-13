import XCTest
@testable import ToroKit

final class LocationFixFilterTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 0)

    private func sample(
        at seconds: TimeInterval,
        latitude: Double = 0,
        longitude: Double = 0,
        accuracy: Double = 5,
        startsNewSegment: Bool = false
    ) -> RunSample {
        RunSample(
            timestamp: epoch.addingTimeInterval(seconds),
            latitude: latitude,
            longitude: longitude,
            horizontalAccuracyMeters: accuracy,
            startsNewSegment: startsNewSegment
        )
    }

    func testAcceptsFirstAccurateFix() {
        XCTAssertTrue(LocationFixFilter.isAcceptable(sample(at: 0), lastAccepted: nil))
    }

    func testAcceptsFixAtExactlyTwentyMetreAccuracy() {
        XCTAssertTrue(LocationFixFilter.isAcceptable(
            sample(at: 0, accuracy: 20), lastAccepted: nil))
    }

    func testRejectsFixWorseThanTwentyMetreAccuracy() {
        XCTAssertFalse(LocationFixFilter.isAcceptable(
            sample(at: 0, accuracy: 20.1), lastAccepted: nil))
    }

    func testRejectsInvalidNegativeAccuracy() {
        XCTAssertFalse(LocationFixFilter.isAcceptable(
            sample(at: 0, accuracy: -1), lastAccepted: nil))
    }

    func testRejectsNonAdvancingTimestamp() {
        let last = sample(at: 10)
        XCTAssertFalse(LocationFixFilter.isAcceptable(sample(at: 10), lastAccepted: last))
        XCTAssertFalse(LocationFixFilter.isAcceptable(sample(at: 9), lastAccepted: last))
    }

    func testRejectsTeleportingFixWithGoodAccuracy() {
        // ~2.8 km away in 10 s implies ~280 m/s.
        let last = sample(at: 0)
        let teleport = sample(at: 10, latitude: 0.02, longitude: 0.02)
        XCTAssertFalse(LocationFixFilter.isAcceptable(teleport, lastAccepted: last))
    }

    func testAcceptsRunningSpeedAndRejectsBeyondPlausibleSpeed() {
        let last = sample(at: 0)
        // 0.001° latitude ≈ 111 m; in 10 s that is ~11 m/s, fast running.
        XCTAssertTrue(LocationFixFilter.isAcceptable(
            sample(at: 10, latitude: 0.001), lastAccepted: last))
        // The same step in 5 s implies ~22 m/s: implausible.
        XCTAssertFalse(LocationFixFilter.isAcceptable(
            sample(at: 5, latitude: 0.001), lastAccepted: last))
    }

    func testSegmentStartSkipsSpeedCheck() {
        let last = sample(at: 0)
        let resumed = sample(at: 600, latitude: 0.02, startsNewSegment: true)
        XCTAssertTrue(LocationFixFilter.isAcceptable(resumed, lastAccepted: last))
    }

    func testRejectedTeleportDoesNotPoisonNextLegitimateFix() {
        var filter = FixFilter()
        XCTAssertNotNil(filter.consider(sample(at: 0, latitude: 0.004, longitude: 0.001)))
        XCTAssertNil(filter.consider(sample(at: 10, latitude: 0.02, longitude: 0.02)))
        // Next fix is back on the route, 20 s after the last accepted one.
        XCTAssertNotNil(filter.consider(sample(at: 20, latitude: 0.005, longitude: 0.001)))
    }

    func testFilterKeepsAcceptedSubsequenceInOrder() {
        let fixes = [
            sample(at: 0, latitude: 0),
            sample(at: 10, latitude: 0.001, accuracy: 80),
            sample(at: 20, latitude: 0.001),
            sample(at: 30, latitude: 0.02, longitude: 0.02),
            sample(at: 40, latitude: 0.002),
        ]
        let accepted = LocationFixFilter.filter(fixes)
        XCTAssertEqual(accepted.map(\.latitude), [0, 0.001, 0.002])
    }
}
