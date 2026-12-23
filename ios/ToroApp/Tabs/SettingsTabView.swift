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
    // Plate calculator (#35): bar + inventory, read by the sheet.
    @AppStorage(PlateCalculator.barStorageKey) private var barText =
        WorkoutLogging.formatWeightKg(PlateCalculator.defaultBarKg)
    @AppStorage(PlateCalculator.inventoryStorageKey) private var inventoryText =
        PlateCalculator.defaultInventoryText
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

                ToroCard {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("Plate calculator")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)

                        plateTextField(
                            label: "Bar (kg)",
                            text: $barText,
                            keyboard: .decimalPad,
                            identifier: "settings-bar-field",
                            accessibilityLabel: "Bar weight in kilograms")
                        plateTextField(
                            label: "Plates available (kg)",
                            text: $inventoryText,
                            // decimalPad has no comma separator, so a
                            // second plate size could never be typed.
                            keyboard: .numbersAndPunctuation,
                            identifier: "settings-inventory-field",
                            accessibilityLabel: "Available plates in kilograms, comma separated")

                        Text("Plates: comma-separated kg you can load, heaviest first. Defaults: \(WorkoutLogging.formatWeightKg(PlateCalculator.defaultBarKg)) kg bar; \(PlateCalculator.defaultInventoryText) kg plates.")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)

                        Button {
                            barText = WorkoutLogging.formatWeightKg(
                                PlateCalculator.defaultBarKg)
                            inventoryText = PlateCalculator.defaultInventoryText
                        } label: {
                            Text("Reset to defaults")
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
                        .accessibilityIdentifier("settings-plates-reset")
                    }
                }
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

    private func plateTextField(
        label: String, text: Binding<String>, keyboard: UIKeyboardType,
        identifier: String, accessibilityLabel: String
    ) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label)
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            TextField("", text: text)
                .keyboardType(keyboard)
                .font(.toroBody())
                .monospacedDigit()
                .foregroundStyle(Color.fg)
                .padding(.horizontal, 12)
                .frame(minHeight: 44)
                .background(Color.canvas, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(Color.line, lineWidth: 1)
                }
                .accessibilityLabel(accessibilityLabel)
                .accessibilityIdentifier(identifier)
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
