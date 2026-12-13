import XCTest
@testable import ToroKit

final class GPXRunTests: XCTestCase {
    // Fixture geometry: every legitimate leg moves 0.001° (≈111.195 m at
    // the equator) in 10 s. Elevations 10 → 15 → 12 → 20 → 20 → 23 → 23
    // gain 5 + 8 + 3 = 16 m. The seventh point teleports ~2.8 km away and
    // must be filtered out; the eighth resumes the route.
    private func loadFixtureSamples() throws -> [RunSample] {
        let url = try XCTUnwrap(
            Bundle.module.url(forResource: "run", withExtension: "gpx"))
        return try GPXParser.parse(data: Data(contentsOf: url))
    }

    func testParserReadsEveryTrackPoint() throws {
        let samples = try loadFixtureSamples()
        XCTAssertEqual(samples.count, 8)
        XCTAssertEqual(samples.first?.latitude, 0)
        XCTAssertEqual(samples.first?.longitude, 0)
        XCTAssertEqual(samples.first?.altitudeMeters, 10)
        XCTAssertEqual(samples.last?.altitudeMeters, 23)
        XCTAssertEqual(samples.first?.timestamp, Date(timeIntervalSince1970: 1_767_254_400))
        XCTAssertTrue(zip(samples, samples.dropFirst()).allSatisfy {
            $1.timestamp > $0.timestamp
        })
    }

    func testFilterDropsTeleportFromFixture() throws {
        let accepted = LocationFixFilter.filter(try loadFixtureSamples())
        XCTAssertEqual(accepted.count, 7)
        XCTAssertFalse(accepted.contains { $0.latitude == 0.02 })
    }

    func testDistanceFromFilteredFixture() throws {
        let accepted = LocationFixFilter.filter(try loadFixtureSamples())
        // Six legitimate 0.001° legs.
        XCTAssertEqual(RunMetrics.totalDistanceMeters(samples: accepted), 667.17, accuracy: 0.5)
    }

    func testElevationGainFromFilteredFixture() throws {
        let accepted = LocationFixFilter.filter(try loadFixtureSamples())
        XCTAssertEqual(RunMetrics.elevationGainMeters(samples: accepted), 16, accuracy: 0.001)
    }

    func testRecordedRunWrapsFixtureMetrics() throws {
        let accepted = LocationFixFilter.filter(try loadFixtureSamples())
        let run = RecordedRun(
            samples: accepted,
            startedAt: accepted[0].timestamp,
            endedAt: accepted[6].timestamp
        )
        XCTAssertEqual(run.totalDistanceMeters, 667.17, accuracy: 0.5)
        XCTAssertEqual(run.elevationGainMeters, 16, accuracy: 0.001)
        // Last accepted point is at +70 s; the teleported +60 s point was dropped.
        XCTAssertEqual(run.activeDurationSeconds, 70, accuracy: 0.001)
        XCTAssertFalse(run.polyline.isEmpty)
    }

    func testSegmentBreakAddsNoDistanceOrElevation() {
        let epoch = Date(timeIntervalSince1970: 0)
        func point(at seconds: TimeInterval, latitude: Double, altitude: Double,
                   startsNewSegment: Bool = false) -> RunSample {
            RunSample(
                timestamp: epoch.addingTimeInterval(seconds),
                latitude: latitude,
                longitude: 0,
                altitudeMeters: altitude,
                horizontalAccuracyMeters: 5,
                startsNewSegment: startsNewSegment
            )
        }
        let samples = [
            point(at: 0, latitude: 0, altitude: 10),
            point(at: 10, latitude: 0.001, altitude: 15),
            point(at: 70, latitude: 0.002, altitude: 40, startsNewSegment: true),
        ]
        XCTAssertEqual(RunMetrics.totalDistanceMeters(samples: samples), 111.195, accuracy: 0.01)
        XCTAssertEqual(RunMetrics.elevationGainMeters(samples: samples), 5, accuracy: 0.001)
    }

    func testEmptyAndSingleSampleMeasureZero() {
        XCTAssertEqual(RunMetrics.totalDistanceMeters(samples: []), 0)
        XCTAssertEqual(RunMetrics.elevationGainMeters(samples: []), 0)
        let single = [RunSample(
            timestamp: Date(), latitude: 52.2, longitude: 0.12,
            altitudeMeters: 10, horizontalAccuracyMeters: 5)]
        XCTAssertEqual(RunMetrics.totalDistanceMeters(samples: single), 0)
        XCTAssertEqual(RunMetrics.elevationGainMeters(samples: single), 0)
    }
}
