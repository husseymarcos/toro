import SwiftUI
import ToroKit

/// Minimal recorder controls for #41, plus the voice-cue settings for
/// #42. The full pocket-run screen (steps, pace cues, Live Activity)
/// lands with its own tickets; this proves the recorder end to end,
/// explains the permission ask, and owns the cue toggles the
/// `VoiceCoachSpeaker` reads.
struct RunRecorderView: View {
    @ObservedObject var recorder: RunRecorder
    var speaker: VoiceCoachSpeaker
    var onNewRun: () -> Void

    @AppStorage("voiceCuesEnabled") private var voiceCuesEnabled = true
    @AppStorage("splitAnnouncementsEnabled") private var splitAnnouncementsEnabled = true

    /// Settings snapshot for `ToroKit.VoiceCoach` phrase generation.
    var voiceSettings: VoiceCoachSettings {
        VoiceCoachSettings(
            voiceCuesEnabled: voiceCuesEnabled,
            splitAnnouncementsEnabled: splitAnnouncementsEnabled)
    }

    var body: some View {
        VStack(spacing: 16) {
            Text(ToroInfo.displayName)
                .font(.largeTitle.bold())

            VStack(spacing: 4) {
                Text(recorder.currentDistanceMeters, format: .number.precision(.fractionLength(0)))
                    .font(.system(.largeTitle, design: .rounded).weight(.semibold))
                    .monospacedDigit()
                Text("metres")
                    .font(.caption)
                    .foregroundStyle(.secondary)
                Text(recorder.samples.count, format: .number)
                    .font(.headline)
                    .monospacedDigit()
                Text("GPS samples · \(recorder.currentElevationGainMeters, format: .number.precision(.fractionLength(0))) m up")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }

            controls

            VStack(alignment: .leading, spacing: 8) {
                Toggle("Voice cues", isOn: $voiceCuesEnabled)
                Toggle("Split announcements", isOn: $splitAnnouncementsEnabled)
                    .disabled(!voiceCuesEnabled)
                Text("Cues duck music while Toro speaks, then restore it.")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }

            Text(RunRecorder.alwaysAuthorizationExplanation)
                .font(.caption)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)

            if recorder.authorizationStatus == .denied {
                Text("Location is turned off for Toro. Enable When In Use in Settings to record runs.")
                    .font(.caption)
                    .foregroundStyle(.red)
                    .multilineTextAlignment(.center)
            }
            if let error = recorder.lastLocationError {
                Text(error)
                    .font(.caption)
                    .foregroundStyle(.red)
                    .multilineTextAlignment(.center)
            }
        }
        .padding()
        .onChange(of: voiceCuesEnabled) { _, enabled in
            if !enabled { speaker.stop() }
        }
    }

    @ViewBuilder
    private var controls: some View {
        switch recorder.state {
        case .idle:
            Button("Start run") { recorder.start() }
                .buttonStyle(.borderedProminent)
        case .recording:
            HStack {
                Button("Pause") { speaker.stop(); recorder.pause() }
                    .buttonStyle(.bordered)
                Button("Stop") { speaker.stop(); recorder.stop() }
                    .buttonStyle(.bordered)
            }
        case .paused:
            HStack {
                Button("Resume") { recorder.resume() }
                    .buttonStyle(.borderedProminent)
                Button("Stop") { speaker.stop(); recorder.stop() }
                    .buttonStyle(.bordered)
            }
        case .finished:
            Button("New run") { onNewRun() }
                .buttonStyle(.borderedProminent)
        }
    }
}

#Preview {
    RunRecorderView(recorder: RunRecorder(), speaker: VoiceCoachSpeaker()) {}
}
