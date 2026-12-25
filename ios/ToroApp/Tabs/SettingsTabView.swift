import SwiftData
import SwiftUI
import ToroKit

/// One settings screen each; the tab itself is only the list.
enum SettingsPage: Hashable, CaseIterable {
    case connection, health, stepGoal, gyms, plates, feedback

    var title: String {
        switch self {
        case .connection: "Connection"
        case .health: "Apple Health"
        case .stepGoal: "Step goal"
        case .gyms: "Gyms"
        case .plates: "Plates"
        case .feedback: "Feedback"
        }
    }

    var systemImage: String {
        switch self {
        case .connection: "arrow.triangle.2.circlepath"
        case .health: "heart.fill"
        case .stepGoal: "shoeprints.fill"
        case .gyms: "building.2.fill"
        case .plates: "dumbbell.fill"
        case .feedback: "message.fill"
        }
    }
}

/// Settings tab: a short list, each row showing its current value and
/// opening its own screen.
struct SettingsTabView: View {
    @EnvironmentObject private var settingsStore: ServerSettingsStore
    @Environment(SyncEngine.self) private var syncEngine
    @Query private var appSettings: [AppSettings]
    @Query private var gymProfiles: [GymProfile]
    @AppStorage(GymProfileStore.activeProfileDefaultsKey) private var activeGymID = ""
    @AppStorage(PlateCalculator.barStorageKey) private var barText =
        WorkoutLogging.formatWeightKg(PlateCalculator.defaultBarKg)
    @AppStorage("health.exportEnabled") private var healthExportEnabled = false
    @AppStorage("health.importEnabled") private var healthImportEnabled = false

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    Text("Settings")
                        .font(.toroTitle())
                        .foregroundStyle(Color.fg)
                    ToroCard {
                        VStack(spacing: 0) {
                            ForEach(SettingsPage.allCases, id: \.self) { page in
                                NavigationLink(value: page) { row(page) }
                                    .buttonStyle(.plain)
                                    .accessibilityIdentifier("settings-\(page)")
                                if page != SettingsPage.allCases.last {
                                    Divider().overlay(Color.line)
                                }
                            }
                        }
                    }
                }
                .padding(16)
            }
            .background(Color.canvas)
            // Names the back button on the pushed screens.
            .navigationTitle("Settings")
            .toolbar(.hidden, for: .navigationBar)
            .navigationDestination(for: SettingsPage.self) { page in
                destination(page)
                    .navigationTitle(page.title)
                    .navigationBarTitleDisplayMode(.inline)
            }
        }
        .feedbackScreen("Settings")
    }

    private func row(_ page: SettingsPage) -> some View {
        HStack(spacing: 14) {
            Image(systemName: page.systemImage)
                .font(.system(size: 17))
                .foregroundStyle(Color.muted)
                .frame(width: 26)
            Text(page.title)
                .font(.system(size: 17))
                .foregroundStyle(Color.fg)
            Spacer()
            Text(value(for: page))
                .font(.toroBody())
                .foregroundStyle(Color.muted)
                .lineLimit(1)
            Image(systemName: "chevron.right")
                .font(.caption2)
                .foregroundStyle(Color.subtle)
        }
        .frame(minHeight: 54)
        .contentShape(Rectangle())
    }

    private func value(for page: SettingsPage) -> String {
        switch page {
        case .connection:
            guard settingsStore.isConfigured else { return "Not connected" }
            switch syncEngine.status {
            case .idle, .syncing: return "Connected"
            case .offline: return "Offline"
            case .error: return "Needs a look"
            }
        case .health:
            return healthImportEnabled || healthExportEnabled ? "On" : "Off"
        case .stepGoal:
            return StepGoalStore.liveGoal(in: appSettings)?.formatted() ?? "None"
        case .gyms:
            return GymProfileStore.liveProfiles(in: gymProfiles)
                .first { $0.id.uuidString == activeGymID }?.name ?? "None"
        case .plates:
            return "\(barText) kg bar"
        case .feedback:
            return ""
        }
    }

    @ViewBuilder
    private func destination(_ page: SettingsPage) -> some View {
        switch page {
        case .connection: ConnectionView(store: settingsStore, syncEngine: syncEngine)
        case .health: HealthSettingsView()
        case .stepGoal: StepGoalSettingsView()
        case .gyms: SettingsPageLayout { GymProfileSettingsSection() }
        case .plates: PlateSettingsView()
        case .feedback: FeedbackSettingsView()
        }
    }
}

private struct SettingsPageLayout<Content: View>: View {
    @ViewBuilder var content: Content

    var body: some View {
        ScrollView {
            content
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(16)
        }
        .background(Color.canvas)
        .scrollDismissesKeyboard(.interactively)
    }
}

private struct FeedbackSettingsView: View {
    // Shake-to-feedback (#53); same key ContentView observes.
    @AppStorage("feedback.shakeEnabled") private var shakeToFeedback = true

    var body: some View {
        SettingsPageLayout {
            VStack(alignment: .leading, spacing: 12) {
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
    }
}

private struct PlateSettingsView: View {
    // Plate calculator (#35): bar + inventory, read by the sheet.
    @AppStorage(PlateCalculator.barStorageKey) private var barText =
        WorkoutLogging.formatWeightKg(PlateCalculator.defaultBarKg)
    @AppStorage(PlateCalculator.inventoryStorageKey) private var inventoryText =
        PlateCalculator.defaultInventoryText

    var body: some View {
        SettingsPageLayout {
            VStack(alignment: .leading, spacing: 12) {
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

private struct HealthSettingsView: View {
    @Environment(HealthKitHealthStore.self) private var healthKitStore
    // Apple Health toggles (#63); the same keys the readiness
    // card, logger, and run save read. Off until the user opts in:
    // turning one on is the moment HealthKit asks permission.
    @AppStorage("health.exportEnabled") private var healthExportEnabled = false
    @AppStorage("health.importEnabled") private var healthImportEnabled = false

    var body: some View {
        SettingsPageLayout {
            VStack(alignment: .leading, spacing: 12) {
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
    }
}

private struct StepGoalSettingsView: View {
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(\.modelContext) private var modelContext
    @Query private var appSettings: [AppSettings]
    // Fixed daily step goal (#80), seeded from the synced
    // singleton on first appear and saved explicitly.
    @State private var goalText: String?
    @State private var goalError: String?

    var body: some View {
        SettingsPageLayout {
            VStack(alignment: .leading, spacing: 12) {
                Text("Steps per day")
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
