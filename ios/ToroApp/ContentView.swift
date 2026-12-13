import SwiftUI
import ToroKit

/// Placeholder root screen. The Obsidian Ember theme and tab shell are a
/// later ticket (#27); for now it hosts the #41 GPS recorder controls.
struct ContentView: View {
    @State private var recorder = RunRecorder()

    var body: some View {
        RunRecorderView(recorder: recorder) {
            recorder = RunRecorder()
        }
    }
}

#Preview {
    ContentView()
}
