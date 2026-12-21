import AVFoundation
import XCTest
import ToroKit
@testable import ToroApp

/// The pure phrase output is covered in ToroKit's `VoiceCoachTests`.
/// These tests cover the app-side contract: silent events never touch
/// the audio session, and a spoken cue activates `.playback` with
/// `.duckOthers` + `.mixWithOthers` (the ducking half of #42; the
/// restore half is proven by `stop()` deactivating the session).
@MainActor
final class VoiceCoachSpeakerTests: XCTestCase {
    private func steps() -> [EnduranceStep] {
        [EnduranceStep(index: 0, type: .interval, targetType: .distance, targetValue: 400,
                       paceMinSecPerKm: 240, paceMaxSecPerKm: 260)]
    }

    func testCuesOffNeverActivatesSession() {
        let speaker = VoiceCoachSpeaker()
        speaker.speak(events: [.paceDrift(.speedUp), .finished], steps: steps(),
                      settings: VoiceCoachSettings(voiceCuesEnabled: false))
        XCTAssertFalse(speaker.isDuckingSessionActive)
    }

    func testSplitWithSplitsOffNeverActivatesSession() {
        let speaker = VoiceCoachSpeaker()
        speaker.speak(events: [.split(km: 1, pace: 302)], steps: steps(),
                      settings: VoiceCoachSettings(splitAnnouncementsEnabled: false))
        XCTAssertFalse(speaker.isDuckingSessionActive)
    }

    func testStepCompletedNeverActivatesSession() {
        let speaker = VoiceCoachSpeaker()
        speaker.speak(events: [.stepCompleted(steps()[0])], steps: steps(),
                      settings: VoiceCoachSettings())
        XCTAssertFalse(speaker.isDuckingSessionActive)
    }

    func testSimulatedRunIsSilentUnlessAskedToSpeak() {
        let settings = VoiceCoachSettings()
        XCTAssertFalse(RunSimulation.voiceSettings(
            settings, arguments: ["--simulate-gpx-run"]).voiceCuesEnabled)
        XCTAssertTrue(RunSimulation.voiceSettings(
            settings, arguments: ["--simulate-gpx-run", "--speak-cues"]).voiceCuesEnabled)
    }

    func testSpokenCueActivatesDuckingSessionAndStopRestores() {
        let speaker = VoiceCoachSpeaker()
        speaker.speak(events: [.paceDrift(.onTarget)], steps: steps(),
                      settings: VoiceCoachSettings())

        XCTAssertTrue(speaker.isDuckingSessionActive)
        let session = AVAudioSession.sharedInstance()
        XCTAssertEqual(session.category, .playback)
        XCTAssertTrue(session.categoryOptions.contains(.duckOthers))
        XCTAssertTrue(session.categoryOptions.contains(.mixWithOthers))

        speaker.stop()
        XCTAssertFalse(speaker.isDuckingSessionActive)
    }
}
