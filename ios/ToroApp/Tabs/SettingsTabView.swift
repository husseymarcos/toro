import SwiftUI
import ToroKit

/// Settings tab: app identity plus the server/token settings screen
/// (#28), presented as a sheet exactly as shipped there.
struct SettingsTabView: View {
    @EnvironmentObject private var settingsStore: ServerSettingsStore
    @Environment(SyncEngine.self) private var syncEngine
    @State private var showingServerSettings = false
    // Shake-to-feedback (#53); same key ContentView observes.
    @AppStorage("feedback.shakeEnabled") private var shakeToFeedback = true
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

                ToroCard {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("Feedback")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)
                        Toggle("Shake to send feedback", isOn: $shakeToFeedback)
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                            .tint(Color.accent)
                            .accessibilityIdentifier("settings-shake-toggle")
                        Text("Shake anywhere — or use the floating bubble — to capture a bug, friction point, or idea in seconds. The screen, device, and any active workout attach automatically.")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                        Button {
                            NotificationCenter.default.post(
                                name: .toroSendFeedback, object: nil)
                        } label: {
                            Text("Send feedback")
                                .font(.toroHeading())
                                .foregroundStyle(Color.fg)
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 12)
                                .background(Color.raised, in: Capsule())
                                .overlay {
                                    Capsule()
                                        .strokeBorder(Color.line, lineWidth: 1)
                                }
                        }
                        .buttonStyle(.plain)
                        .accessibilityIdentifier("settings-send-feedback")
                    }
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
        .feedbackScreen("Settings")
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
        .environment(FeedbackContext())
        .environment(\.colorScheme, .dark)
}
