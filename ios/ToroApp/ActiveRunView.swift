import SwiftData
import SwiftUI
import ToroKit

/// Compact stat for the active-run pace/distance/elapsed row: the
/// 48pt `StatNumeral` truncates values like "4:12/km" three across,
/// so the pocket screen uses a smaller rounded numeral (the same
/// fix as the run detail header).
private struct ActiveRunStat: View {
    let value: String
    let label: String

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(value)
                .font(.toroDisplay(size: 32))
                .monospacedDigit()
                .foregroundStyle(Color.fg)
                .lineLimit(1)
                .minimumScaleFactor(0.7)
            Text(label.uppercased())
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
        }
        .accessibilityElement(children: .combine)
    }
}

/// The active-run screen (#45): big-numeral pocket mode. Before
/// Start it explains the location ask and owns the voice-cue
/// toggles; while running it shows the current step, what remains
/// of it, live pace, distance, and elapsed — the same state the
/// Live Activity shows; Finish asks for session RPE and shoe, then
/// saves the completed run offline-first and lands on its stored
/// post-run review (#46). Discard abandons the run and deletes
/// nothing.
struct ActiveRunView: View {
    @Environment(\.dismiss) private var dismiss
    @Environment(\.modelContext) private var modelContext
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(HealthKitHealthStore.self) private var healthKitStore
    @AppStorage("health.exportEnabled") private var healthExportEnabled = false
    @AppStorage("health.importEnabled") private var healthImportEnabled = false
    @Query(sort: \Shoe.name) private var shoes: [Shoe]
    @StateObject private var session: RunSession<ActivityKitRunActivityBackend>
    @AppStorage("voiceCuesEnabled") private var voiceCuesEnabled = true
    @AppStorage("splitAnnouncementsEnabled") private var splitAnnouncementsEnabled = true
    @State private var rpe = 7.0
    @State private var shoeId: UUID?
    @State private var saveError: String?
    @State private var showingDiscardConfirm = false
    /// Single-flight guard for the save flow: while the Health
    /// HR import is pending, a second Save tap (or a Discard)
    /// would race the first save — two completions, and two
    /// exporters passing the de-duplication lookup before either
    /// writes. Disabling both buttons plus this guard keeps one
    /// save in flight.
    @State private var isSaving = false

    private let simulationSamples: [RunSample]?

    init(workout: WorkoutDTO?, simulationSamples: [RunSample]? = nil) {
        self.simulationSamples = simulationSamples
        _session = StateObject(wrappedValue: RunSession(
            workout: workout,
            recorder: RunRecorder(),
            speaker: VoiceCoachSpeaker(),
            controller: RunLiveActivityController<ActivityKitRunActivityBackend>(),
            // @AppStorage writes these keys synchronously, so
            // reading them in the closure always sees the toggle.
            voiceSettings: {
                let defaults = UserDefaults.standard
                let settings = VoiceCoachSettings(
                    voiceCuesEnabled: defaults.object(forKey: "voiceCuesEnabled") as? Bool ?? true,
                    splitAnnouncementsEnabled: defaults.object(forKey: "splitAnnouncementsEnabled") as? Bool ?? true)
                return simulationSamples == nil
                    ? settings : RunSimulation.voiceSettings(settings)
            }
        ))
    }

    private var availableShoes: [Shoe] {
        shoes.filter { $0.deletedAt == nil && $0.retiredAt == nil }
    }

    var body: some View {
        NavigationStack {
            if session.phase == .saved {
                // Saved offline-first: land on the stored
                // post-run review (#46) instead of dismissing.
                RunReviewView(workoutID: session.workoutID, onDone: { dismiss() })
            } else {
            GeometryReader { proxy in
                ScrollView {
                    VStack(spacing: 14) {
                        switch session.phase {
                        case .ready:
                            readyContent
                        case .running, .paused:
                            runningContent
                        case .finished:
                            finishContent
                        case .discarded, .saved:
                            ProgressView()
                        }
                    }
                    .padding(16)
                    .frame(
                        maxWidth: .infinity, minHeight: proxy.size.height,
                        alignment: .top)
                }
            }
            .background(Color.canvas)
            .navigationTitle(session.title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if session.phase == .ready {
                    ToolbarItem(placement: .cancellationAction) {
                        Button("Cancel") { dismiss() }
                    }
                }
            }
            }
        }
        .background(Color.canvas)
        .feedbackScreen("Active run")
        .accessibilityIdentifier("active-run-screen")
        .task {
            if session.phase == .ready { session.tick() }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(1))
                session.tick()
            }
        }
        .task {
            guard let simulationSamples, session.phase == .ready else { return }
            // Simulated fixes need no real permission prompt: enter
            // recording the way the recorder tests do.
            session.prepare()
            session.recorder.beginRecording()
            await session.simulate(samples: simulationSamples, delay: .milliseconds(100))
            // The finish form opens only when the engine walks off
            // the final step — never just because the feed ended.
            for _ in 0..<40 where !session.engineFinished {
                try? await Task.sleep(for: .milliseconds(50))
            }
            if session.engineFinished { session.finish() }
        }
        .onChange(of: session.phase) { _, phase in
            // .saved stays up on the post-run review (#46); its
            // Done button dismisses. Discard dismisses at once.
            if phase == .discarded { dismiss() }
        }
        .onChange(of: voiceCuesEnabled) { _, enabled in
            if !enabled { session.stopSpeech() }
        }
        .confirmationDialog(
            "Discard this run?",
            isPresented: $showingDiscardConfirm,
            titleVisibility: .visible
        ) {
            Button("Discard run", role: .destructive) { session.discard() }
            Button("Keep running", role: .cancel) {}
        } message: {
            Text("The recording is thrown away. Nothing already saved or synced is deleted.")
        }
    }

    /// Permission denial and location errors, shown at every phase
    /// so a runner who denies the first prompt can act on it.
    @ViewBuilder
    private var locationBanner: some View {
        if session.authorizationStatus == .denied
            || session.authorizationStatus == .restricted {
            Text("Location is turned off for Toro. Enable When In Use in Settings to record runs.")
                .font(.toroCaption())
                .foregroundStyle(Color.danger)
                .multilineTextAlignment(.center)
        }
        if let error = session.lastLocationError {
            Text(error)
                .font(.toroCaption())
                .foregroundStyle(Color.danger)
                .multilineTextAlignment(.center)
        }
    }

    // MARK: - Before the start

    @ViewBuilder
    private var readyContent: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(session.title)
                .font(.toroTitle())
                .foregroundStyle(Color.fg)
            Text("\(session.steps.count) steps")
                .font(.toroCaption())
                .foregroundStyle(Color.muted)
        }
        .frame(maxWidth: .infinity, alignment: .leading)

        VStack(alignment: .leading, spacing: 8) {
            Toggle("Voice cues", isOn: $voiceCuesEnabled)
            Toggle("Split announcements", isOn: $splitAnnouncementsEnabled)
                .disabled(!voiceCuesEnabled)
            Text("Cues duck music while Toro speaks, then restore it.")
                .font(.toroCaption())
                .foregroundStyle(Color.muted)
        }

        Text(RunRecorder.alwaysAuthorizationExplanation)
            .font(.toroCaption())
            .foregroundStyle(Color.muted)
            .multilineTextAlignment(.center)

        locationBanner

        Button("Start run") { session.start() }
            .accessibilityIdentifier("start-run-button")
            .buttonStyle(.borderedProminent)
            .disabled(
                session.authorizationStatus == .denied
                    || session.authorizationStatus == .restricted)
    }

    // MARK: - While running

    @ViewBuilder
    private var runningContent: some View {
        Text(stepTitle)
            .font(.toroTitle())
            .foregroundStyle(Color.fg)
            .accessibilityIdentifier("active-run-step")

        VStack(spacing: 4) {
            Text(remainingText)
                .font(.toroDisplay(size: 56))
                .monospacedDigit()
                .foregroundStyle(Color.fg)
                .lineLimit(1)
                .minimumScaleFactor(0.6)
                .accessibilityIdentifier("active-run-remaining")
            Text(remainingLabel.uppercased())
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
        }

        locationBanner

        if session.phase == .paused {
            Label("Paused", systemImage: "pause.circle.fill")
                .font(.toroHeading())
                .foregroundStyle(Color.warn)
        } else if session.engineFinished {
            Label("All steps complete — tap Finish", systemImage: "flag.checkered")
                .font(.toroHeading())
                .foregroundStyle(Color.ok)
        }

        ToroCard {
            HStack(alignment: .top) {
                ActiveRunStat(
                    value: session.content.paceSecPerKm.map {
                        RunActivityFormatting.durationText(seconds: $0)
                    } ?? "—",
                    label: "Pace /km")
                Spacer()
                ActiveRunStat(
                    value: RunActivityFormatting.distanceText(
                        meters: session.content.distanceMeters),
                    label: "Distance")
                Spacer()
                ActiveRunStat(
                    value: RunActivityFormatting.durationText(
                        seconds: session.content.elapsedSeconds),
                    label: "Elapsed")
            }
        }
        .accessibilityIdentifier("active-run-stats")

        HStack(spacing: 12) {
            if session.phase == .paused {
                Button("Resume") { session.resume() }
                    .buttonStyle(.borderedProminent)
            } else {
                Button("Pause") { session.pause() }
                    .buttonStyle(.bordered)
            }
            Button("Finish") { session.finish() }
                .buttonStyle(.borderedProminent)
                .accessibilityIdentifier("finish-run-button")
        }

        Button("Discard run", role: .destructive) {
            showingDiscardConfirm = true
        }
        .accessibilityIdentifier("discard-run-button")
    }

    private var stepTitle: String {
        let content = session.content
        guard let stepType = content.stepType else { return "Free run" }
        return RunActivityFormatting.stepTitle(
            type: stepType, index: content.stepIndex, count: content.stepCount)
    }

    private var remainingText: String {
        RunActivityFormatting.remainingText(
            value: session.content.remainingValue,
            targetType: session.content.targetType)
    }

    private var remainingLabel: String {
        session.content.targetType == nil ? "Elapsed" : "Left in step"
    }

    // MARK: - After Finish: RPE and shoe

    @ViewBuilder
    private var finishContent: some View {
        VStack(alignment: .leading, spacing: 4) {
            Text("Workout complete")
                .font(.toroTitle())
                .foregroundStyle(Color.fg)
            if let recorded = session.recordedRun {
                Text("\(RunActivityFormatting.distanceText(meters: recorded.totalDistanceMeters)) · \(RunActivityFormatting.durationText(seconds: recorded.activeDurationSeconds))")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)

        VStack(alignment: .leading, spacing: 8) {
            Text("Session RPE: \(rpe, specifier: "%.1f") / 10")
                .font(.toroHeading())
                .foregroundStyle(Color.fg)
            Slider(value: $rpe, in: 1...10, step: 0.5)
                .accessibilityIdentifier("rpe-slider")
            Picker("Shoe", selection: $shoeId) {
                Text("None").tag(nil as UUID?)
                ForEach(availableShoes, id: \.id) { shoe in
                    Text(shoe.name).tag(shoe.id as UUID?)
                }
            }
            .accessibilityIdentifier("shoe-picker")
            if let saveError {
                Label(saveError, systemImage: "exclamationmark.triangle")
                    .font(.toroCaption())
                    .foregroundStyle(Color.danger)
            }
        }

        Button(session.completionPersisted ? "Retry save" : "Save run") { save() }
            .buttonStyle(.borderedProminent)
            .disabled(isSaving)
            .accessibilityIdentifier("save-run-button")

        if !session.completionPersisted {
            Button("Discard run", role: .destructive) {
                showingDiscardConfirm = true
            }
            .disabled(isSaving)
        }
    }

    private func save() {
        guard !isSaving else { return }
        isSaving = true
        Task { await saveRun() }
    }

    /// Saves the run offline-first, then mirrors it to Apple
    /// Health (#63). Before saving, the run's average heart rate
    /// is imported from Health when the import toggle is on and
    /// samples exist in the recording window; after saving, the
    /// completed workout (with route and that HR) exports when the
    /// export toggle is on. Both Health steps are best-effort: a
    /// failed HR import saves without HR, and a failed export
    /// never blocks or undoes the local save.
    private func saveRun() async {
        defer { isSaving = false }
        do {
            var heartRateSamples: [HealthTimedValue] = []
            var avgHr: Double?
            if healthImportEnabled, let recorded = session.recordedRun {
                heartRateSamples = (try? await HealthKitSync.heartRateSamples(
                    from: recorded.startedAt, to: recorded.endedAt,
                    store: healthKitStore, enabled: true)) ?? []
                avgHr = HealthKitSync.average(
                    heartRateSamples,
                    from: recorded.startedAt, to: recorded.endedAt)
            }
            let pair = try session.save(
                rpe: rpe, shoeId: shoeId, context: modelContext,
                sync: syncEngine, avgHr: avgHr)
            // Toro sync and the best-effort Health export start
            // independently right after the local save — neither
            // waits for the other (a slow server sync must not
            // strand the export when the runner leaves, and the
            // export must not delay the push). Both are awaited
            // here under the single-flight save guard.
            let export = healthExportEnabled
                ? HealthKitSync.makeExport(
                    workout: pair.workout, telemetry: pair.telemetry,
                    recorded: session.recordedRun)
                : nil
            let exportTask = export.map { pending in
                Task { _ = try? await HealthKitSync.export(
                    pending, store: healthKitStore,
                    enabled: healthExportEnabled) }
            }
            await syncEngine.syncNow()
            await exportTask?.value
        } catch {
            saveError = error.localizedDescription
        }
    }
}

#Preview {
    ActiveRunView(workout: nil)
        .environment(HealthKitHealthStore())
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .environment(FeedbackContext())
        // swiftlint:disable:next force_try
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
        .environment(\.colorScheme, .dark)
}
