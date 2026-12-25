import SwiftData
import SwiftUI
import ToroKit

/// Pace text entry ("5:30" or bare seconds) for the builder.
enum PaceText {
    static func text(forSecPerKm value: Int?) -> String {
        guard let value else { return "" }
        return RunActivityFormatting.durationText(seconds: Double(value))
    }

    static func secPerKm(from text: String) -> Int? {
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        let parts = trimmed.split(separator: ":")
        if parts.count == 2,
           let minutes = Int(parts[0]), let seconds = Int(parts[1]) {
            return minutes * 60 + seconds
        }
        return Int(trimmed)
    }
}

/// Editor rows for one step draft: type, time-or-distance target,
/// optional pace range, optional HR zone.
private struct RunStepDraftEditor: View {
    @Binding var draft: RunStepDraft
    @State private var minutesText: String
    @State private var secondsText: String
    @State private var metresText: String
    @State private var paceMinText: String
    @State private var paceMaxText: String

    init(draft: Binding<RunStepDraft>) {
        _draft = draft
        let value = draft.wrappedValue
        _minutesText = State(initialValue: "\(Int(value.targetValue) / 60)")
        _secondsText = State(initialValue: "\(Int(value.targetValue) % 60)")
        _metresText = State(initialValue: Self.numberText(value.targetValue))
        _paceMinText = State(initialValue: PaceText.text(forSecPerKm: value.paceMinSecKm))
        _paceMaxText = State(initialValue: PaceText.text(forSecPerKm: value.paceMaxSecKm))
    }

    var body: some View {
        Picker("Step", selection: $draft.stepType) {
            ForEach(StepType.allCases, id: \.self) {
                Text(RunStepFormatting.typeLabel($0)).tag($0)
            }
        }
        Picker("Target", selection: $draft.targetType) {
            Text("Time").tag(TargetType.time)
            Text("Distance").tag(TargetType.distance)
        }
        .pickerStyle(.segmented)
        if draft.targetType == .time {
            HStack {
                TextField("Minutes", text: $minutesText)
                    .keyboardType(.numberPad)
                Text("min")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
                TextField("Seconds", text: $secondsText)
                    .keyboardType(.numberPad)
                Text("sec")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        } else {
            HStack {
                TextField("Distance", text: $metresText)
                    .keyboardType(.decimalPad)
                Text("metres")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
        TextField("Fastest pace, e.g. 4:30 (optional)", text: $paceMinText)
            .keyboardType(.numbersAndPunctuation)
        TextField("Slowest pace, e.g. 5:30 (optional)", text: $paceMaxText)
            .keyboardType(.numbersAndPunctuation)
        TextField(
            "Heart-rate zone, e.g. Zone 2 (optional)",
            text: Binding<String>(
                get: { draft.hrZone ?? "" },
                set: { draft.hrZone = $0.isEmpty ? nil : $0 }
            )
        )
        .onChange(of: minutesText) { _, _ in commitTime() }
        .onChange(of: secondsText) { _, _ in commitTime() }
        .onChange(of: metresText) { _, _ in
            if let metres = Double(metresText) {
                draft.targetValue = metres
            }
        }
        .onChange(of: paceMinText) { _, _ in draft.paceMinSecKm = PaceText.secPerKm(from: paceMinText) }
        .onChange(of: paceMaxText) { _, _ in draft.paceMaxSecKm = PaceText.secPerKm(from: paceMaxText) }
        .onChange(of: draft.targetType) { _, _ in syncTextsFromDraft() }
    }

    private func commitTime() {
        let minutes = Int(minutesText) ?? 0
        let seconds = Int(secondsText) ?? 0
        draft.targetValue = Double(minutes * 60 + seconds)
    }

    private func syncTextsFromDraft() {
        if draft.targetType == .time {
            minutesText = "\(Int(draft.targetValue) / 60)"
            secondsText = "\(Int(draft.targetValue) % 60)"
        } else {
            metresText = Self.numberText(draft.targetValue)
        }
    }

    private static func numberText(_ value: Double) -> String {
        value == value.rounded() ? "\(Int(value))" : "\(value)"
    }
}

/// Builds or edits one planned run (#44): title and date, ordered
/// step blocks (add, reorder with the chevrons, remove), and repeat
/// blocks that expand into ordered `endurance_steps` on save.
/// Saving writes the SwiftData graph, enqueues one workout upsert
/// in the outbox (ADR-0001), and kicks a sync, so the run works
/// offline and round-trips through the API when back online.
struct RunBuilderView: View {
    @Environment(\.modelContext) private var modelContext
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(\.dismiss) private var dismiss
    @State private var builder: RunBuilder
    @State private var saveError: String?
    private let existing: WorkoutDTO?

    init(existing: WorkoutDTO?) {
        self.existing = existing
        _builder = State(initialValue: existing.map { RunBuilder(workout: $0) }
            ?? .newRun(scheduledDate: ReadinessCheckinStore.today()))
    }

    var body: some View {
        NavigationStack {
            List {
                Section("Run") {
                    TextField("Run name", text: $builder.title)
                    DatePicker(
                        "Scheduled",
                        selection: Binding<Date>(
                            get: { builder.scheduledDate?.date ?? Date() },
                            set: { builder.scheduledDate = CalendarDay(date: $0) }
                        ),
                        displayedComponents: .date
                    )
                }

                ForEach(Array(builder.blocks.enumerated()), id: \.element.id) { index, block in
                    blockSection(block, at: index)
                }

                Section {
                    Button {
                        builder.addStep(RunStepDraft(
                            stepType: .steady, targetType: .time, targetValue: 600
                        ))
                    } label: {
                        Label("Add step", systemImage: "plus")
                    }
                    Button {
                        builder.addRepeatBlock(
                            work: RunStepDraft(
                                stepType: .interval, targetType: .distance,
                                targetValue: 400, paceMinSecKm: 270, paceMaxSecKm: 300
                            ),
                            recovery: RunStepDraft(
                                stepType: .recovery, targetType: .time, targetValue: 90
                            ),
                            count: 6
                        )
                    } label: {
                        Label("Add repeat block (6 × 400 m / 90 s)", systemImage: "repeat")
                    }
                }

                if !builder.errors.isEmpty {
                    Section {
                        ForEach(builder.errors, id: \.self) {
                            Label($0, systemImage: "exclamationmark.triangle")
                                .font(.toroCaption())
                                .foregroundStyle(.red)
                        }
                    }
                }
                if let saveError {
                    Section {
                        Label(saveError, systemImage: "xmark.octagon")
                            .font(.toroCaption())
                            .foregroundStyle(.red)
                    }
                }
            }
            .navigationTitle(existing == nil ? "New run" : "Edit run")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") { save() }
                        .disabled(!builder.isValid)
                }
            }
        }
    }

    @ViewBuilder
    private func blockSection(_ block: RunBuilderBlock, at index: Int) -> some View {
        switch block {
        case .single:
            Section {
                RunStepDraftEditor(draft: draftBinding(at: index))
                blockControls(at: index)
            } header: {
                Text("Step \(index + 1)")
            }
        case let .repeated(_, _, count, _, _):
            Section {
                Stepper(
                    "Repeat \(count)×",
                    value: Binding<Int>(
                        get: { if case .repeated(_, _, let c, _, _) = block { return c }; return 1 },
                        set: { builder.setRepeatCount(at: index, $0) }
                    ),
                    in: 1...20
                )
                Text("Work")
                    .font(.toroLabel())
                    .foregroundStyle(Color.muted)
                RunStepDraftEditor(draft: draftBinding(at: index))
                if case .repeated(_, let recovery, _, _, _) = block, recovery != nil {
                    Text("Recovery")
                        .font(.toroLabel())
                        .foregroundStyle(Color.muted)
                    RunStepDraftEditor(draft: draftBinding(at: index, isRecovery: true))
                    Button("Remove recovery step", role: .destructive) {
                        removeRecovery(at: index)
                    }
                } else {
                    Button("Add recovery step") {
                        addRecovery(at: index)
                    }
                }
                blockControls(at: index)
            } header: {
                Text("Repeat block")
            }
        }
    }

    private func blockControls(at index: Int) -> some View {
        HStack {
            Button {
                builder.moveBlocks(fromOffsets: IndexSet(integer: index), toOffset: index - 1)
            } label: {
                Label("Move up", systemImage: "chevron.up")
            }
            .disabled(index == 0)
            Spacer()
            Button {
                builder.moveBlocks(fromOffsets: IndexSet(integer: index), toOffset: index + 1)
            } label: {
                Label("Move down", systemImage: "chevron.down")
            }
            .disabled(index == builder.blocks.count - 1)
            Spacer()
            Button(role: .destructive) {
                builder.removeBlocks(at: IndexSet(integer: index))
            } label: {
                Label("Remove", systemImage: "trash")
            }
        }
        .font(.toroCaption())
    }

    private func draftBinding(at index: Int, isRecovery: Bool = false) -> Binding<RunStepDraft> {
        Binding(
            get: {
                guard builder.blocks.indices.contains(index) else {
                    return RunStepDraft(stepType: .steady, targetType: .time, targetValue: 60)
                }
                switch builder.blocks[index] {
                case .single(let draft):
                    return draft
                case .repeated(let work, let recovery, _, _, _):
                    return isRecovery ? (recovery ?? work) : work
                }
            },
            set: { newDraft in
                guard builder.blocks.indices.contains(index) else { return }
                switch builder.blocks[index] {
                case .single:
                    builder.blocks[index] = .single(newDraft)
                case .repeated(let work, let recovery, let count, let repIDs, let recoveryRepIDs):
                    builder.blocks[index] = .repeated(
                        work: isRecovery ? work : newDraft,
                        recovery: isRecovery ? newDraft : recovery,
                        count: count, repIDs: repIDs, recoveryRepIDs: recoveryRepIDs
                    )
                }
            }
        )
    }

    private func addRecovery(at index: Int) {
        guard case .repeated(let work, _, let count, let repIDs, _) = builder.blocks[index] else {
            return
        }
        let recovery = RunStepDraft(stepType: .recovery, targetType: .time, targetValue: 90)
        builder.blocks[index] = .repeated(
            work: work, recovery: recovery, count: count,
            repIDs: repIDs,
            recoveryRepIDs: [recovery.id] + (1..<count).map { _ in UUID() }
        )
    }

    private func removeRecovery(at index: Int) {
        guard case .repeated(let work, _, let count, let repIDs, _) = builder.blocks[index] else {
            return
        }
        builder.blocks[index] = .repeated(
            work: work, recovery: nil, count: count, repIDs: repIDs, recoveryRepIDs: []
        )
    }

    private func save() {
        let now = Date()
        let dto = builder.makeWorkout(
            id: existing?.id ?? UUID(), now: now, prior: existing
        )
        do {
            if existing == nil {
                let workout = Workout(dto: dto)
                modelContext.insert(workout)
                for step in workout.enduranceSteps ?? [] {
                    modelContext.insert(step)
                }
            } else {
                try persistEdit(dto)
            }
            try modelContext.save()
            try syncEngine.enqueue(dto)
            Task { await syncEngine.syncNow() }
            dismiss()
        } catch {
            saveError = "Could not save the run: \(error.localizedDescription)"
        }
    }

    private func persistEdit(_ dto: WorkoutDTO) throws {
        let workoutID = dto.id
        let storedSteps = try modelContext.fetch(FetchDescriptor<EnduranceStepRecord>(
            predicate: #Predicate { $0.workoutId == workoutID }
        ))
        let existingIDs = Set(storedSteps.map(\.id))
        guard let stored = try modelContext.fetch(FetchDescriptor<Workout>(
            predicate: #Predicate { $0.id == workoutID }
        )).first else {
            throw CocoaError(.fileNoSuchFile)
        }
        stored.apply(dto: dto)
        for step in stored.enduranceSteps ?? [] where !existingIDs.contains(step.id) {
            modelContext.insert(step)
        }
        let keptIDs = Set(dto.enduranceSteps.map(\.id))
        for step in storedSteps where !keptIDs.contains(step.id) {
            modelContext.delete(step)
        }
    }
}

#Preview {
    RunBuilderView(existing: nil)
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .environment(\.colorScheme, .dark)
}

