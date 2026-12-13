import Foundation

/// What the voice coach is allowed to say. Persisted by the app target
/// (see `RunRecorderView`); kept here so phrase generation stays pure
/// and testable without `AVFoundation`.
public struct VoiceCoachSettings: Equatable, Sendable {
    /// Master switch for spoken cues. When off, every event maps to no
    /// phrase and the synthesizer is never touched.
    public var voiceCuesEnabled: Bool
    /// Whether kilometre splits are announced. Only consulted when
    /// `voiceCuesEnabled` is on.
    public var splitAnnouncementsEnabled: Bool

    public init(voiceCuesEnabled: Bool = true, splitAnnouncementsEnabled: Bool = true) {
        self.voiceCuesEnabled = voiceCuesEnabled
        self.splitAnnouncementsEnabled = splitAnnouncementsEnabled
    }
}

/// Pure `RunEvent` → spoken phrase mapping (#42). The app target owns
/// the `AVSpeechSynthesizer` and the ducking audio session; this type
/// only decides what to say, so every event's output is unit tested
/// here.
///
/// Phrases are short enough to hear over ducked music while running:
/// "Interval 2 of 6, 400 meters at 4:10", "Speed up slightly",
/// "On target", "1 km, 5:02". `stepCompleted` maps to no phrase on
/// purpose: the engine emits it in the same batch as the next step's
/// `stepStarted` (or `finished`), and announcing both would talk over
/// the cue that matters.
public struct VoiceCoach: Equatable, Sendable {
    /// The workout's steps in walking order, used to number intervals
    /// ("Interval 2 of 6"). May be empty when no structured workout is
    /// loaded; interval phrases then omit the numbering.
    public let steps: [EnduranceStep]
    public var settings: VoiceCoachSettings

    public init(steps: [EnduranceStep] = [], settings: VoiceCoachSettings = VoiceCoachSettings()) {
        self.steps = steps.sorted { $0.index < $1.index }
        self.settings = settings
    }

    /// The phrase for one event, or nil when the event should not be
    /// spoken (cues off, splits off, or a completed step).
    public func phrase(for event: RunEvent) -> String? {
        guard settings.voiceCuesEnabled else { return nil }
        switch event {
        case .stepStarted(let step):
            return stepStartedPhrase(step)
        case .stepEndingSoon(let step, let remaining):
            return endingSoonPhrase(step, remaining: remaining)
        case .stepCompleted:
            return nil
        case .paceDrift(let drift):
            switch drift {
            case .speedUp: return "Speed up slightly"
            case .slowDown: return "Slow down slightly"
            case .onTarget: return "On target"
            }
        case .split(let km, let pace):
            guard settings.splitAnnouncementsEnabled else { return nil }
            return "\(km) km, \(Self.formatPace(pace))"
        case .finished:
            return "Workout complete. Well done."
        }
    }

    /// The speakable phrases for a batch of events, in order.
    public func phrases(for events: [RunEvent]) -> [String] {
        events.compactMap { phrase(for: $0) }
    }

    /// Formats sec/km as minutes:seconds, e.g. 250 → "4:10".
    public static func formatPace(_ paceSecPerKm: Double) -> String {
        let totalSeconds = Int(paceSecPerKm.rounded())
        return "\(totalSeconds / 60):\(String(format: "%02d", totalSeconds % 60))"
    }

    private func stepStartedPhrase(_ step: EnduranceStep) -> String {
        var phrase = stepName(step) + ", " + targetDescription(step)
        if let pace = targetPace(step) {
            phrase += " at \(Self.formatPace(pace))"
        }
        return phrase
    }

    private func stepName(_ step: EnduranceStep) -> String {
        switch step.type {
        case .warmup: return "Warmup"
        case .recovery: return "Recovery"
        case .steady: return "Steady"
        case .cooldown: return "Cooldown"
        case .interval:
            let intervals = steps.filter { $0.type == .interval }
            guard let position = intervals.firstIndex(of: step) else { return "Interval" }
            return "Interval \(position + 1) of \(intervals.count)"
        }
    }

    private func targetDescription(_ step: EnduranceStep) -> String {
        switch step.targetType {
        case .distance:
            let meters = Int(step.targetValue.rounded())
            return meters == 1 ? "1 meter" : "\(meters) meters"
        case .time:
            return Self.formatDuration(step.targetValue)
        }
    }

    private func endingSoonPhrase(_ step: EnduranceStep, remaining: Double) -> String {
        switch step.targetType {
        case .distance:
            let meters = Int(remaining.rounded())
            return meters == 1 ? "1 meter to go" : "\(meters) meters to go"
        case .time:
            let seconds = Int(remaining.rounded())
            return seconds == 1 ? "1 second to go" : "\(seconds) seconds to go"
        }
    }

    /// Mid-range target pace when both bounds exist ("at 4:10" for a
    /// 4:00–4:20 range), the lone bound when only one exists, else nil.
    private func targetPace(_ step: EnduranceStep) -> Double? {
        switch (step.paceMinSecPerKm, step.paceMaxSecPerKm) {
        case let (fastest?, slowest?): return (fastest + slowest) / 2
        case let (fastest?, nil): return fastest
        case let (nil, slowest?): return slowest
        case (nil, nil): return nil
        }
    }

    /// Whole minutes when the duration is an exact minute count
    /// ("5 minutes"), otherwise rounded seconds ("90 seconds").
    static func formatDuration(_ seconds: Double) -> String {
        let rounded = Int(seconds.rounded())
        if rounded >= 60, rounded % 60 == 0 {
            let minutes = rounded / 60
            return minutes == 1 ? "1 minute" : "\(minutes) minutes"
        }
        return rounded == 1 ? "1 second" : "\(rounded) seconds"
    }
}
