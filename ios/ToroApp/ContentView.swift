import SwiftUI
import ToroKit

/// Root screen. The Obsidian Ember theme and tab shell are a later
/// ticket (#27); for now it hosts the #41 GPS recorder controls, with
/// the gear button opening server/token settings (#28). The voice
/// coach speaker (#42) lives here so recorder resets stop any cue.
struct ContentView: View {
    @EnvironmentObject private var settingsStore: ServerSettingsStore
    @State private var recorder = RunRecorder()
    @State private var speaker = VoiceCoachSpeaker()
    @State private var showingSettings = false

    var body: some View {
        NavigationStack {
            RunRecorderView(recorder: recorder, speaker: speaker) {
                speaker.stop()
                recorder = RunRecorder()
            }
            .navigationTitle(ToroInfo.displayName)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button {
                        showingSettings = true
                    } label: {
                        Label("Settings", systemImage: "gearshape")
                    }
                }
            }
            .sheet(isPresented: $showingSettings) {
                SettingsView(store: settingsStore)
            }
        }
    }
}

#Preview {
    ContentView()
        .environmentObject(ServerSettingsStore(tokenStore: InMemoryTokenStore()))
}
