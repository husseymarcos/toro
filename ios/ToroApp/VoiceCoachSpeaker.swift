import AVFoundation
import Foundation
import ToroKit

/// Speaks `ToroKit.VoiceCoach` phrases over other audio (#42).
///
/// Ducking contract: before speaking, the shared `AVAudioSession` is
/// set to `.playback` with `.duckOthers` + `.mixWithOthers`, so music
/// and podcasts dip instead of stopping. When the last queued
/// utterance finishes, the session is deactivated with
/// `.notifyOthersOnDeactivation`, which tells other apps to restore
/// full volume. The session is only active while cues are spoken, and
/// the `audio` background mode in `project.yml` keeps cues playing
/// with the screen locked.
@MainActor
final class VoiceCoachSpeaker: NSObject, ObservableObject {
    private let synthesizer = AVSpeechSynthesizer()
    /// Utterances still queued or speaking, by identity. The ducking
    /// session stays active until this is empty.
    private var activeUtterances: Set<ObjectIdentifier> = []
    /// True between activating the ducking session and deactivating it.
    private(set) var isDuckingSessionActive = false

    override init() {
        super.init()
        synthesizer.delegate = self
    }

    /// Speaks the phrases for a batch of run events. Events the pure
    /// coach maps to no phrase (cues off, splits off, step completed)
    /// never touch the synthesizer or the audio session.
    func speak(events: [RunEvent], steps: [EnduranceStep], settings: VoiceCoachSettings) {
        let coach = ToroKit.VoiceCoach(steps: steps, settings: settings)
        for phrase in coach.phrases(for: events) {
            speak(phrase)
        }
    }

    /// Speaks one phrase, ducking other audio for its duration.
    func speak(_ phrase: String) {
        activateDuckingSession()
        let utterance = AVSpeechUtterance(string: phrase)
        utterance.voice = AVSpeechSynthesisVoice(language: "en-US")
        activeUtterances.insert(ObjectIdentifier(utterance))
        synthesizer.speak(utterance)
    }

    /// Stops any current cue immediately and restores other audio.
    func stop() {
        activeUtterances.removeAll()
        synthesizer.stopSpeaking(at: .immediate)
        deactivateDuckingSession()
    }

    private func activateDuckingSession() {
        guard !isDuckingSessionActive else { return }
        let session = AVAudioSession.sharedInstance()
        do {
            try session.setCategory(.playback, options: [.duckOthers, .mixWithOthers])
            try session.setActive(true)
            isDuckingSessionActive = true
        } catch {
            // Speech without the session still plays; it just will not
            // duck other audio. Never fail a run over audio routing.
        }
    }

    private func deactivateDuckingSession() {
        guard isDuckingSessionActive else { return }
        isDuckingSessionActive = false
        try? AVAudioSession.sharedInstance().setActive(
            false, options: .notifyOthersOnDeactivation)
    }

    private func utteranceDidEnd(_ utterance: AVSpeechUtterance) {
        activeUtterances.remove(ObjectIdentifier(utterance))
        if activeUtterances.isEmpty {
            deactivateDuckingSession()
        }
    }
}

extension VoiceCoachSpeaker: AVSpeechSynthesizerDelegate {
    nonisolated func speechSynthesizer(
        _ synthesizer: AVSpeechSynthesizer, didFinish utterance: AVSpeechUtterance
    ) {
        Task { @MainActor [weak self] in self?.utteranceDidEnd(utterance) }
    }

    nonisolated func speechSynthesizer(
        _ synthesizer: AVSpeechSynthesizer, didCancel utterance: AVSpeechUtterance
    ) {
        Task { @MainActor [weak self] in self?.utteranceDidEnd(utterance) }
    }
}
