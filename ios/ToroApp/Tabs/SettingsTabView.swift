import SwiftUI
import ToroKit

/// Settings tab: app identity plus the server/token settings screen
/// (#28), presented as a sheet exactly as shipped there.
struct SettingsTabView: View {
    @EnvironmentObject private var settingsStore: ServerSettingsStore
    @Environment(SyncEngine.self) private var syncEngine
    @State private var showingServerSettings = false
    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                Text("Settings")
                    .font(.toroTitle())
                    .foregroundStyle(Color.fg)

                ToroCard {
                    VStack(spacing: 12) {
                        SettingsRow(label: "App", value: ToroInfo.displayName)
                        SettingsRow(label: "Appearance", value: "Dark")
                    }
                }

                ToroPrimaryButton(title: "Server settings") {
                    showingServerSettings = true
                }

                ToroEmptyState(
                    systemImage: "gearshape.fill",
                    title: "Nothing to configure yet",
                    message: "Account settings will live here as the app grows."
                )
            }
            .padding(16)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .background(Color.canvas)
        .sheet(isPresented: $showingServerSettings) {
            SettingsView(store: settingsStore, syncEngine: syncEngine)
        }
    }
}

private struct SettingsRow: View {
    let label: String
    let value: String

    var body: some View {
        HStack {
            Text(label)
                .font(.toroBody())
                .foregroundStyle(Color.muted)
            Spacer()
            Text(value)
                .font(.toroHeading())
                .foregroundStyle(Color.fg)
        }
    }
}

#Preview {
    SettingsTabView()
        .environmentObject(ServerSettingsStore(tokenStore: InMemoryTokenStore()))
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .environment(\.colorScheme, .dark)
}
