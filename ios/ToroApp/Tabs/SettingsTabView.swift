import SwiftData
import SwiftUI
import ToroKit

/// Settings tab: app identity plus the server/token settings screen
/// (#28), presented as a sheet exactly as shipped there.
struct SettingsTabView: View {
    @EnvironmentObject private var settingsStore: ServerSettingsStore
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(HealthKitHealthStore.self) private var healthKitStore
    @Environment(\.modelContext) private var modelContext
    @Query private var appSettings: [AppSettings]
    @State private var showingServerSettings = false
    // Fixed daily step goal (#80), seeded from the synced
    // singleton on first appear and saved explicitly.
    @State private var goalText: String?
    @State private var goalError: String?
    // Shake-to-feedback (#53); same key ContentView observes.
    @AppStorage("feedback.shakeEnabled") private var shakeToFeedback = true
    // Plate calculator (#35): bar + inventory, read by the sheet.
    @AppStorage(PlateCalculator.barStorageKey) private var barText =
        WorkoutLogging.formatWeightKg(PlateCalculator.defaultBarKg)
    @AppStorage(PlateCalculator.inventoryStorageKey) private var inventoryText =
        PlateCalculator.defaultInventoryText
    // Apple Health toggles (#63); the same keys the readiness
    // card, logger, and run save read. Off until the user opts in:
    // turning one on is the moment HealthKit asks permission.
    @AppStorage("health.exportEnabled") private var healthExportEnabled = false
    @AppStorage("health.importEnabled") private var healthImportEnabled = false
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

                ToroCard {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("Apple Health")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)
                        Toggle(
                            "Export workouts to Apple Health",
                            isOn: $healthExportEnabled)
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                            .tint(Color.accent)
                            .accessibilityIdentifier("settings-health-export-toggle")
                        Text("Finished lifts and runs are written to Apple Health, each once — the Toro workout id stops duplicates on re-export.")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                        Toggle(
                            "Import from Apple Health",
                            isOn: $healthImportEnabled)
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                            .tint(Color.accent)
                            .accessibilityIdentifier("settings-health-import-toggle")
                        Text("Sleep and bodyweight pre-fill the readiness check-in, a run picks up its average heart rate from the same window when Health has samples, and steps sync hour-by-hour to the Today dashboard.")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)

                        Text("Daily step goal")
                            .font(.toroLabel())
                            .foregroundStyle(Color.muted)
                        TextField("", text: goalBinding)
                            .keyboardType(.numberPad)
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
                            .accessibilityLabel("Daily step goal in steps")
                            .accessibilityIdentifier("settings-step-goal-field")
                        Text("One fixed goal every day, training days included. Leave empty to clear it; it syncs to the web dashboard.")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                        if let goalError {
                            Text(goalError)
                                .font(.toroCaption())
                                .foregroundStyle(Color.danger)
                        }
                        Button {
                            saveStepGoal()
                        } label: {
                            Text("Save step goal")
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
                        .accessibilityIdentifier("settings-step-goal-save")
                    }
                    .onChange(of: healthExportEnabled) { _, enabled in
                        if enabled {
                            Task {
                                try? await healthKitStore.requestAuthorization(
                                    .shareWorkouts)
                            }
                        }
                    }
                    .onChange(of: healthImportEnabled) { _, enabled in
                        if enabled {
                            Task {
                                try? await healthKitStore.requestAuthorization(
                                    [.readiness, .readHeartRate, .readSteps])
                            }
                        }
                    }
                }
                GymProfileSettingsSection()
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

    /// Goal field text: the draft once editing started, else
    /// the synced singleton's goal (empty when unset).
    private var goalBinding: Binding<String> {
        Binding(
            get: {
                goalText
                    ?? StepGoalStore.liveGoal(in: appSettings).map { "\($0)" }
                    ?? ""
            },
            set: { goalText = $0; goalError = nil })
    }

    /// Saves the goal draft locally, enqueues it for sync, and
    /// kicks a push. Empty clears the goal; a non-positive or
    /// non-numeric entry is rejected inline and never saved.
    private func saveStepGoal() {
        let raw = goalBinding.wrappedValue
            .trimmingCharacters(in: .whitespacesAndNewlines)
        let goal: Int?
        if raw.isEmpty {
            goal = nil
        } else if let parsed = Int(raw), parsed > 0 {
            goal = parsed
        } else {
            goalError = "Enter a positive whole number of steps, or leave it empty to clear."
            return
        }

        do {
            let saved = try StepGoalStore.save(goal: goal, in: modelContext)
            goalText = goal.map { "\($0)" }
            goalError = nil
            try syncEngine.enqueue(saved)
            Task { await syncEngine.syncNow() }
        } catch {
            goalError = "Saved on this device. \(error.localizedDescription)"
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
    let container = try! ToroSchema.makeContainer(inMemory: true) // swiftlint:disable:this force_try
    SettingsTabView()
        .environmentObject(ServerSettingsStore(tokenStore: InMemoryTokenStore()))
        .environment(SyncEngine(container: container, apiProvider: { nil }))
        .environment(HealthKitHealthStore())
        .environment(FeedbackContext())
        .environment(\.colorScheme, .dark)
        .modelContainer(container)
}
