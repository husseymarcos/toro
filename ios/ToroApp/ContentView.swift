import SwiftUI
import ToroKit

/// Placeholder root screen. The Obsidian Ember theme and tab shell are a
/// later ticket (#27); this only proves the app launches.
struct ContentView: View {
    var body: some View {
        VStack(spacing: 12) {
            Text(ToroInfo.displayName)
                .font(.largeTitle.bold())
            Text("Placeholder — the Toro app shell lands in a later ticket.")
                .font(.subheadline)
                .multilineTextAlignment(.center)
                .foregroundStyle(.secondary)
        }
        .padding()
    }
}

#Preview {
    ContentView()
}
