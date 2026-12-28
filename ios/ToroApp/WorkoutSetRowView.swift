import SwiftData
import SwiftUI
import ToroKit

/// One set row: number and type up top, previous/target hints, then
/// the actual kg/reps/RIR inputs and the one-tap done check. Every
/// control is at least 44pt tall for one-handed gym use, and all
/// numbers render with monospaced digits (DESIGN.md). All edits go
/// through the session (which persists and drives the rest timer);
/// failures surface in the logger's shared alert.
struct SetRowView: View {
    var set: WorkoutSet
    var previous: PreviousSet?
    var targetSummary: String
    var targetReason: String?
    var session: WorkoutSession
    /// When set (superset rows, #34), shown instead of the bare
    /// set number so interleaved rows stay attributable.
    var rowLabel: String?

    @State private var showingTargetReason = false
    @State private var weightText: String
    @State private var repsText: String
    @State private var rirText: String
    @State private var platePresentation: PlateCalculatorPresentation?
    @FocusState private var focusedField: Field?

    private enum Field: Hashable {
        case weight, reps, rir
    }

    init(
        set: WorkoutSet, previous: PreviousSet?, targetSummary: String,
        targetReason: String? = nil,
        session: WorkoutSession,
        rowLabel: String? = nil
    ) {
        self.set = set
        self.previous = previous
        self.targetSummary = targetSummary
        self.targetReason = targetReason
        self.session = session
        self.rowLabel = rowLabel
        _weightText = State(initialValue: set.weightKg.map(WorkoutLogging.formatWeightKg) ?? "")
        _repsText = State(initialValue: set.reps.map(String.init) ?? "")
        _rirText = State(initialValue: set.rir.map(WorkoutLogging.formatRIR) ?? "")
    }

    private var isDone: Bool { self.set.completedAt != nil }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(spacing: 8) {
                Text(rowLabel ?? "\(set.setIndex + 1)")
                    .font(.toroHeading())
                    .monospacedDigit()
                    .foregroundStyle(Color.fg)
                    .frame(
                        width: rowLabel == nil ? 36 : 150,
                        alignment: .leading)
                    .lineLimit(1)

                setTypeMenu

                Spacer()

                Button(role: .destructive) {
                    perform { try session.removeSet(set) }
                } label: {
                    Image(systemName: "trash")
                        .font(.system(size: 15, weight: .medium))
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel("Remove set \(set.setIndex + 1)")

                Button {
                    perform { try session.toggleDone(set) }
                } label: {
                    Image(systemName: isDone ? "checkmark.circle.fill" : "circle")
                        .font(.system(size: 28, weight: .medium))
                        .foregroundStyle(isDone ? Color.ok : Color.muted)
                        .frame(width: 44, height: 44)
                }
                .accessibilityLabel(isDone ? "Undo set done" : "Mark set done")
                .accessibilityValue("Set \(set.setIndex + 1)")
            }

            HStack(alignment: .top, spacing: 12) {
                hintCell(
                    label: "Previous",
                    value: WorkoutLogging.previousSummary(
                        weightKg: previous?.weightKg, reps: previous?.reps))
                if targetReason != nil {
                    Button {
                        showingTargetReason = true
                    } label: {
                        hintCell(label: "Target", value: targetSummary)
                    }
                    .accessibilityHint("Shows why this target was suggested")
                } else {
                    hintCell(label: "Target", value: targetSummary)
                }
            }

            // Plate calculator (#35): tapping opens the sheet
            // prefilled with this set's weight.
            Button {
                platePresentation = PlateCalculatorPresentation(
                    targetKg: currentWeightKg)
            } label: {
                Label("Plates", systemImage: "scalemass.fill")
                    .font(.toroBody())
                    .foregroundStyle(Color.fg)
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 10)
                    .frame(minHeight: 44)
                    .background(Color.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    .overlay {
                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                            .strokeBorder(Color.line, lineWidth: 1)
                    }
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Plates for set \(set.setIndex + 1)")
            .accessibilityIdentifier("plate-calculator-button")

            HStack(spacing: 8) {
                numberField(
                    label: "KG", text: $weightText, keyboard: .decimalPad,
                    field: .weight, identifier: "set-weight-field")
                numberField(
                    label: "REPS", text: $repsText, keyboard: .numberPad,
                    field: .reps, identifier: "set-reps-field")
                numberField(
                    label: "RIR", text: $rirText, keyboard: .decimalPad,
                    field: .rir, identifier: "set-rir-field")
            }
        }
        .padding(10)
        .background(
            isDone ? Color.raised : Color.clear,
            in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .alert("Target", isPresented: $showingTargetReason) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(targetReason ?? "")
        }
        .onChange(of: set.workoutExercise?.exerciseId) { _, _ in
            // A swap changed the parent exercise and cleared the
            // model actuals; drop the stale drafts so they cannot
            // re-commit as the replacement's numbers (#34).
            weightText = set.weightKg.map(WorkoutLogging.formatWeightKg) ?? ""
            repsText = set.reps.map(String.init) ?? ""
            rirText = set.rir.map(WorkoutLogging.formatRIR) ?? ""
        }
        .onChange(of: weightText) { _, text in
            perform { try session.commitWeight(text, on: set) }
        }
        .onChange(of: repsText) { _, text in
            perform { try session.commitReps(text, on: set) }
        }
        .onChange(of: rirText) { _, text in
            perform { try session.commitRIR(text, on: set) }
        }
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                Spacer()
                Button("Done") { focusedField = nil }
            }
        }
        .sheet(item: $platePresentation) { presentation in
            PlateCalculatorView(presentation: presentation)
        }
    }

    /// Weight the plate sheet starts from: the typed actual first,
    /// then the saved set weight, then previous performance.
    private var currentWeightKg: Double? {
        if let value = WorkoutLogging.parseDecimal(weightText), value > 0 {
            return value
        }
        return set.weightKg ?? previous?.weightKg
    }

    private var setTypeMenu: some View {
        Menu {
            ForEach(SetType.allCases, id: \.self) { type in
                Button {
                    perform { try session.setType(type, on: set) }
                } label: {
                    if type == set.setType {
                        Label(type.label, systemImage: "checkmark")
                    } else {
                        Text(type.label)
                    }
                }
            }
        } label: {
            HStack(spacing: 4) {
                Text(set.setType.shortLabel)
                Image(systemName: "chevron.up.chevron.down")
                    .font(.system(size: 10, weight: .semibold))
            }
            .font(.toroCaption())
            .foregroundStyle(Color.fg)
            .padding(.horizontal, 12)
            .frame(minHeight: 44)
            .background(Color.raised, in: Capsule())
            .overlay { Capsule().strokeBorder(Color.line, lineWidth: 1) }
        }
        .accessibilityLabel("Set type, \(set.setType.label)")
    }

    private func hintCell(label: String, value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label.uppercased())
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            Text(value)
                .font(.toroBody())
                .monospacedDigit()
                .foregroundStyle(value == "—" ? Color.subtle : Color.fg)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func numberField(
        label: String, text: Binding<String>, keyboard: UIKeyboardType,
        field: Field, identifier: String
    ) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(label)
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            TextField("", text: text)
                .keyboardType(keyboard)
                .multilineTextAlignment(.center)
                .font(.toroBody())
                .monospacedDigit()
                .foregroundStyle(Color.fg)
                .frame(maxWidth: .infinity)
                .frame(minHeight: 44)
                .background(Color.canvas, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(Color.line, lineWidth: 1)
                }
                .focused($focusedField, equals: field)
                .accessibilityLabel(label == "KG" ? "Weight in kilograms" : label.capitalized)
                .accessibilityIdentifier(identifier)
        }
        .frame(maxWidth: .infinity)
    }

    private func perform(_ action: () throws -> Void) {
        do {
            try action()
        } catch {
            session.errorMessage = error.localizedDescription
        }
    }
}

/// In-app rest bar (#36): big remaining numeral, ±15 s adjusts, and
/// skip/done. Remaining derives from the timer's `endsAt` on a
/// half-second TimelineView tick (no tick counting), and each tick
/// reports its date up so the session can fire the 10 s/zero
/// haptics. Lifecycle itself lives in `WorkoutSession`.
struct RestTimerBar: View {
    var timer: RestTimer
    var nextSetLabel: String
    var onAdjust: (TimeInterval) -> Void
    var onSkip: () -> Void
    var onTick: (Date) -> Void

    var body: some View {
        TimelineView(.periodic(from: timer.startedAt, by: 0.5)) { timeline in
            let remaining = timer.remaining(at: timeline.date)
            let expired = remaining <= 0
            VStack(alignment: .leading, spacing: 10) {
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Text(timer.remainingText(at: timeline.date))
                        .font(.toroNumeral())
                        .monospacedDigit()
                        .foregroundStyle(Color.accent)
                        .accessibilityIdentifier("rest-timer-remaining")
                    Text(expired ? "Rest complete" : "to go")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                    Spacer()
                    Text("Next · \(nextSetLabel)")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                        .lineLimit(1)
                }

                HStack(spacing: 8) {
                    Button {
                        onAdjust(-RestTimer.adjustStep)
                    } label: {
                        Text("−15s")
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                            .frame(maxWidth: .infinity)
                            .frame(minHeight: 44)
                            .background(Color.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                            .overlay {
                                RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    .strokeBorder(Color.line, lineWidth: 1)
                            }
                    }
                    .accessibilityLabel("Subtract 15 seconds of rest")
                    .accessibilityIdentifier("rest-timer-minus-15-button")

                    Button {
                        onAdjust(RestTimer.adjustStep)
                    } label: {
                        Text("+15s")
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                            .frame(maxWidth: .infinity)
                            .frame(minHeight: 44)
                            .background(Color.raised, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                            .overlay {
                                RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    .strokeBorder(Color.line, lineWidth: 1)
                            }
                    }
                    .accessibilityLabel("Add 15 seconds of rest")
                    .accessibilityIdentifier("rest-timer-plus-15-button")

                    Button {
                        onSkip()
                    } label: {
                        Text(expired ? "Done" : "Skip")
                            .font(.toroBody())
                            .foregroundStyle(Color.accentFg)
                            .frame(maxWidth: .infinity)
                            .frame(minHeight: 44)
                            .background(Color.accent, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }
                    .accessibilityLabel(expired ? "Dismiss finished rest timer" : "Skip rest timer")
                    .accessibilityIdentifier("rest-timer-skip-button")
                }
            }
            .padding(12)
            .background(Color.surface, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay {
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(Color.line, lineWidth: 1)
            }
            .onChange(of: timeline.date) { _, date in
                onTick(date)
            }
        }
    }
}
