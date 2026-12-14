import XCTest
import ToroKit
@testable import ToroApp

@MainActor
final class RunRecorderTests: XCTestCase {
    private let epoch = Date(timeIntervalSince1970: 0)

    private func fix(
        at seconds: TimeInterval,
        latitude: Double = 0,
        longitude: Double = 0,
        altitude: Double? = nil,
        accuracy: Double = 5
    ) -> RunSample {
        RunSample(
            timestamp: epoch.addingTimeInterval(seconds),
            latitude: latitude,
            longitude: longitude,
            altitudeMeters: altitude,
            horizontalAccuracyMeters: accuracy
        )
    }

    func testAcceptedFixesReachSamplesAndStream() async {
        let recorder = RunRecorder()
        recorder.beginRecording()
        var iterator = recorder.sampleStream.makeAsyncIterator()

        recorder.ingest(fix(at: 0, altitude: 10))
        recorder.ingest(fix(at: 10, latitude: 0.001, altitude: 15))

        XCTAssertEqual(recorder.samples.count, 2)
        XCTAssertTrue(recorder.samples[0].startsNewSegment)
        let streamed = await iterator.next()
        XCTAssertEqual(streamed?.latitude, 0)
        let second = await iterator.next()
        XCTAssertEqual(second?.latitude, 0.001)
    }

    func testStopReturnsRecordedRunAndFinishesStream() async {
        let recorder = RunRecorder()
        recorder.beginRecording()
        var iterator = recorder.sampleStream.makeAsyncIterator()

        recorder.ingest(fix(at: 0, altitude: 10))
        recorder.ingest(fix(at: 10, latitude: 0.001, altitude: 15))
        let run = recorder.stop()

        XCTAssertEqual(run.totalDistanceMeters, 111.195, accuracy: 0.01)
        XCTAssertEqual(run.elevationGainMeters, 5, accuracy: 0.001)
        XCTAssertFalse(run.polyline.isEmpty)
        _ = await iterator.next()
        _ = await iterator.next()
        let end = await iterator.next()
        XCTAssertNil(end)
        // Stopping again returns the same run.
        XCTAssertEqual(recorder.stop(), run)
    }

    func testBadFixesAreRejectedWhileRecording() {
        let recorder = RunRecorder()
        recorder.beginRecording()

        recorder.ingest(fix(at: 0, accuracy: 80))
        XCTAssertTrue(recorder.samples.isEmpty)

        recorder.ingest(fix(at: 0))
        recorder.ingest(fix(at: 10, latitude: 0.02, longitude: 0.02))
        XCTAssertEqual(recorder.samples.count, 1)
    }

    func testFixesAreIgnoredWhileIdleAndPaused() {
        let recorder = RunRecorder()
        recorder.ingest(fix(at: 0))
        XCTAssertTrue(recorder.samples.isEmpty)

        recorder.beginRecording()
        recorder.ingest(fix(at: 0))
        recorder.pause()
        recorder.ingest(fix(at: 10, latitude: 0.001))
        XCTAssertEqual(recorder.samples.count, 1)
    }

    func testPausedGapAddsNoDistanceAndResumesAsNewSegment() {
        let recorder = RunRecorder()
        recorder.beginRecording()
        recorder.ingest(fix(at: 0, altitude: 10))
        recorder.ingest(fix(at: 10, latitude: 0.001, altitude: 15))
        recorder.pause()
        recorder.resume()
        // Runner moved 0.001° while paused; that leg must not count.
        recorder.ingest(fix(at: 70, latitude: 0.002, altitude: 40))

        XCTAssertEqual(recorder.samples.count, 3)
        XCTAssertTrue(recorder.samples[2].startsNewSegment)
        let run = recorder.stop()
        XCTAssertEqual(run.totalDistanceMeters, 111.195, accuracy: 0.01)
        XCTAssertEqual(run.elevationGainMeters, 5, accuracy: 0.001)
        XCTAssertGreaterThanOrEqual(run.pausedDurationSeconds, 0)
    }

    func testPauseOffsetStampedAtAcceptance() {
        let recorder = RunRecorder()
        recorder.beginRecording()
        recorder.ingest(fix(at: 0))
        recorder.ingest(fix(at: 10, latitude: 0.001))
        recorder.pause()
        recorder.resume()
        recorder.ingest(fix(at: 70, latitude: 0.002))

        XCTAssertEqual(recorder.samples.count, 3)
        XCTAssertEqual(recorder.samples[0].pauseOffsetSeconds, 0)
        XCTAssertEqual(recorder.samples[1].pauseOffsetSeconds, 0)
        XCTAssertGreaterThan(
            recorder.samples[2].pauseOffsetSeconds,
            recorder.samples[1].pauseOffsetSeconds,
            "post-resume fixes carry the completed pause offset")
    }

    func testAuthorizationMapping() {
        XCTAssertEqual(LocationAuthorization(.notDetermined), .notDetermined)
        XCTAssertEqual(LocationAuthorization(.denied), .denied)
        XCTAssertEqual(LocationAuthorization(.restricted), .restricted)
        XCTAssertEqual(LocationAuthorization(.authorizedWhenInUse), .whenInUse)
        XCTAssertEqual(LocationAuthorization(.authorizedAlways), .always)
    }
}
