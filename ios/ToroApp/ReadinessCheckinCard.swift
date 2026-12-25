import SwiftData
import SwiftUI
import ToroKit

/// Daily readiness check-in card (issue #30), opened from Today's trail: sleep,
/// soreness, energy and bodyweight in a few taps. With no
/// check-in today it shows the quick inputs (bodyweight
/// pre-filled with the last logged value); once saved it
/// collapses to a summary that can be edited. Saving writes the
/// local `ReadinessCheckin` row first, then enqueues it in the
/// outbox (`SyncEngine.enqueue`), so it works in airplane mode
/// and syncs when connectivity returns (ADR-0001).
struct ReadinessCheckinCard: View {
    /// Runs after a save lands locally and in the outbox.
    var onSaved: () -> Void = {}

    @Environment(SyncEngine.self) private var syncEngine
    @Environment(HealthKitHealthStore.self) private var healthKitStore
    @Environment(\.modelContext) private var modelContext
    @Environment(\.scenePhase) private var scenePhase
    @AppStorage("health.importEnabled") private var healthImportEnabled = false
    @Query(sort: \ReadinessCheckin.date, order: .reverse)
    private var checkins: [ReadinessCheckin]

    /// Nil means "not chosen yet": summary when today is already
    /// logged, the form when it is not.
    @State private var isEditing: Bool?
    /// Day the current draft was loaded for; a new local day
    /// reloads the draft instead of carrying yesterday's over.
    @State private var draftDay: CalendarDay?
    @State private var sleepHours = 7.0
    @State private var soreness = 3
    @State private var energy = 3
    @State private var bodyweightText = ""
    /// Set when the user types in the bodyweight field (via the
    /// binding below, never by programmatic draft loads), so a
    /// late-arriving default does not overwrite or refill it.
    @State private var bodyweightEdited = false
    /// Same guard for the sleep stepper, so a late-arriving
    /// Apple Health default (#63) never moves a value the user
    /// just picked.
    @State private var sleepEdited = false
    /// Set when Apple Health supplied the bodyweight default, so
    /// a later history pull does not replace it with an older
    /// Toro-logged weight.
    @State private var healthWeightApplied = false

    private var sleepBinding: Binding<Double> {
        Binding(
            get: { sleepHours },
            set: {
                sleepHours = $0
                sleepEdited = true
            })
    }

    private var bodyweightBinding: Binding<String> {
        Binding(
            get: { bodyweightText },
            set: {
                bodyweightText = $0
                bodyweightEdited = true
            })
    }
    @State private var notesText = ""
    @State private var errorMessage: String?
    @FocusState private var focusedField: Field?

    private enum Field {
        case bodyweight, note
    }

    private var today: CalendarDay { ReadinessCheckinStore.today() }

    private var todaysCheckin: ReadinessCheckin? {
        ReadinessCheckinStore.liveCheckin(in: checkins, for: today)
    }

    private var lastBodyweightKg: Double? {
        ReadinessCheckinStore.lastBodyweightKg(in: checkins, before: today)
    }

    /// Form when there is no check-in for today yet (including
    /// after midnight rolls a saved card into a new day), summary
    /// only while today's check-in exists and is not being edited.
    private var editing: Bool {
        todaysCheckin == nil || (isEditing ?? false)
    }

    /// Parsed bodyweight field; nil when the field is empty.
    private var bodyweightKg: Double? {
        let text = bodyweightText
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .replacingOccurrences(of: ",", with: ".")
        guard !text.isEmpty else { return nil }
        return Double(text)
    }

    private var bodyweightInvalid: Bool {
        let text = bodyweightText.trimmingCharacters(in: .whitespaces)
        guard !text.isEmpty else { return false }
        guard let value = bodyweightKg else { return true }
        return value <= 0
    }

    var body: some View {
        ToroCard {
            if editing {
                form
            } else if let todaysCheckin {
                summary(todaysCheckin)
            }
        }
        .onAppear {
            loadDraftIfNeeded()
            Task { await importHealthDefaults() }
        }
        .onChange(of: today) { _, _ in
            // The view re-evaluated into a new local day: reload
            // the draft for it.
            reloadDraftForCurrentDay()
        }
        .onChange(of: scenePhase) { _, phase in
            // Returning to the foreground is the reliable daily
            // boundary (the clock alone does not re-evaluate the
            // view): reload if the local day moved on. On the same
            // day, refresh the Health defaults instead — Health
            // may have received the morning's weight or sleep
            // since the card appeared; the field-edit guards keep
            // anything the user already touched untouched.
            guard phase == .active else { return }
            if draftDay != today {
                reloadDraftForCurrentDay()
            } else {
                Task { await importHealthDefaults() }
            }
        }
        .onChange(of: lastBodyweightKg) { _, new in
            // History arrived after the form appeared (initial
            // pull): fill the default only while the user has
            // not touched the field.
            guard todaysCheckin == nil, !bodyweightEdited,
                  !healthWeightApplied
            else { return }
            bodyweightText = new.map(Self.formatKg) ?? ""
        }
        .toolbar {
            // The decimal pad has no Return key; without this the
            // bodyweight field cannot be dismissed by touch.
            ToolbarItemGroup(placement: .keyboard) {
                Spacer()
                Button("Done") { focusedField = nil }
                    .accessibilityIdentifier("readiness.done")
            }
        }
    }

    // MARK: - Form

    private var form: some View {
        VStack(alignment: .leading, spacing: 14) {
            VStack(alignment: .leading, spacing: 4) {
                Text(todaysCheckin == nil ? "Readiness check-in" : "Edit check-in")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                Text("How did you sleep, and how do you feel?")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
            .accessibilityIdentifier("readiness.heading")

            sleepRow

            ratingRow(
                label: "Soreness", words: ReadinessWords.soreness, selection: $soreness, idPrefix: "readiness.soreness")
            ratingRow(
                label: "Energy", words: ReadinessWords.energy, selection: $energy, idPrefix: "readiness.energy")

            bodyweightRow

            TextField("Optional note", text: $notesText)
                .font(.toroBody())
                .foregroundStyle(Color.fg)
                .padding(10)
                .wellBackground()
                .focused($focusedField, equals: .note)
                .submitLabel(.done)
                .onSubmit { focusedField = nil }
                .accessibilityIdentifier("readiness.note")

            if let errorMessage {
                Label(errorMessage, systemImage: "exclamationmark.triangle.fill")
                    .font(.toroCaption())
                    .foregroundStyle(Color.danger)
            }

            ToroPrimaryButton(
                title: todaysCheckin == nil ? "Save check-in" : "Save changes",
                isDisabled: bodyweightInvalid,
                accessibilityIdentifier: "readiness.save"
            ) {
                save()
            }
        }
    }

    private var sleepRow: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack {
                Text("Sleep")
                    .font(.toroLabel())
                    .foregroundStyle(Color.muted)
                Spacer()
                Text("\(sleepHours, specifier: "%.1f") h")
                    .font(.toroDisplay(size: 22))
                    .monospacedDigit()
                    .foregroundStyle(Color.fg)
            }
            // Nights past 12 h still fit: a longer Health value
            // widens the track instead of being cut to the end.
            Slider(value: sleepBinding, in: 0...max(12, sleepHours), step: 0.5)
                .tint(Color.accent)
                .accessibilityLabel("Sleep hours")
                .accessibilityValue("\(sleepHours, specifier: "%.1f") hours")
                .accessibilityIdentifier("readiness.sleep")
        }
    }

    private func ratingRow(
        label: String, words: [String], selection: Binding<Int>, idPrefix: String
    ) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Text(label)
                    .font(.toroLabel())
                    .foregroundStyle(Color.muted)
                Spacer()
                Text(words[selection.wrappedValue - 1])
                    .font(.toroCaption())
                    .foregroundStyle(Color.fg)
            }
            HStack(spacing: 8) {
                ForEach(1...5, id: \.self) { value in
                    let selected = selection.wrappedValue == value
                    Button {
                        selection.wrappedValue = value
                    } label: {
                        Text("\(value)")
                            .font(.toroBody().weight(.semibold))
                            .monospacedDigit()
                            .foregroundStyle(selected ? Color.accentFg : Color.fg)
                            .frame(maxWidth: .infinity)
                            .frame(minHeight: 44)
                            .background(
                                selected
                                    ? AnyShapeStyle(LinearGradient.glossAccent)
                                    : AnyShapeStyle(Color.raised),
                                in: Capsule()
                            )
                            .overlay {
                                Capsule()
                                    .strokeBorder(
                                        selected ? Color.accentFg.opacity(0.18) : Color.line,
                                        lineWidth: 1)
                            }
                    }
                    .accessibilityLabel("\(label) \(value), \(words[value - 1])")
                    .accessibilityIdentifier("\(idPrefix).\(value)")
                    .accessibilityAddTraits(selected ? .isSelected : [])
                }
            }
        }
    }

    private var bodyweightRow: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Bodyweight")
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            TextField(
                "",
                text: bodyweightBinding,
                prompt: Text(
                    lastBodyweightKg.map { "Last \(Self.formatKg($0)) kg" } ?? "kg")
            )
            .font(.toroBody())
            .monospacedDigit()
            .foregroundStyle(Color.fg)
            .keyboardType(.decimalPad)
            .padding(10)
            .wellBackground()
            .focused($focusedField, equals: .bodyweight)
            .accessibilityLabel("Bodyweight kilograms")
            .accessibilityIdentifier("readiness.bodyweight")
            if bodyweightInvalid {
                Label(
                    "Enter a bodyweight above 0 kg, or leave it empty.",
                    systemImage: "exclamationmark.triangle.fill"
                )
                .font(.toroCaption())
                .foregroundStyle(Color.warn)
            }
        }
    }

    // MARK: - Summary

    private func summary(_ checkin: ReadinessCheckin) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 12) {
                Text("Readiness")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                Spacer()
                // Reading pendingCount subscribes the view to
                // outbox changes, so the label refreshes when
                // this row's entry is acknowledged.
                if syncEngine.pendingCount > 0,
                   syncEngine.hasPendingChange(for: checkin.id) {
                    Label("Waiting to sync", systemImage: "wifi.slash")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                } else {
                    Label("Logged today", systemImage: "checkmark.circle.fill")
                        .font(.toroCaption())
                        .foregroundStyle(Color.ok)
                }
                Button {
                    loadDraft(from: checkin)
                    isEditing = true
                } label: {
                    Text("Edit")
                        .font(.toroHeading())
                        .foregroundStyle(Color.accent)
                }
                .accessibilityIdentifier("readiness.edit")
            }

            summaryRow(
                "Sleep",
                checkin.sleepHours.map { "\(String(format: "%.1f", $0)) h" } ?? "—")
            summaryRow(
                "Soreness",
                checkin.soreness15.map { "\($0) / 5" } ?? "—")
            summaryRow(
                "Energy",
                checkin.energy15.map { "\($0) / 5" } ?? "—")
            summaryRow(
                "Bodyweight",
                checkin.bodyweightKg.map { "\(Self.formatKg($0)) kg" } ?? "—")

            if let notes = checkin.notes, !notes.isEmpty {
                Text(notes)
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
    }

    private func summaryRow(_ label: String, _ value: String) -> some View {
        HStack {
            Text(label)
                .font(.toroLabel())
                .foregroundStyle(Color.muted)
            Spacer()
            Text(value)
                .font(.toroBody())
                .monospacedDigit()
                .foregroundStyle(Color.fg)
        }
    }

    // MARK: - Draft and save

    private func reloadDraftForCurrentDay() {
        draftDay = nil
        isEditing = nil
        bodyweightEdited = false
        sleepEdited = false
        healthWeightApplied = false
        loadDraftIfNeeded()
        // A reload is a new day's draft (midnight rollover or
        // foregrounding the morning after): refresh the Health
        // defaults for it too, not only on first appearance.
        Task { await importHealthDefaults() }
    }

    private func loadDraftIfNeeded() {
        guard draftDay != today else { return }
        draftDay = today
        bodyweightEdited = false
        sleepEdited = false
        healthWeightApplied = false
        if let todaysCheckin {
            loadDraft(from: todaysCheckin)
        } else {
            sleepHours = 7
            soreness = 3
            energy = 3
            bodyweightText = lastBodyweightKg.map(Self.formatKg) ?? ""
            notesText = ""
        }
    }

    /// Apple Health defaults (#63): when the import toggle is on
    /// and today has no check-in yet, last night's sleep and the
    /// latest bodyweight pre-fill the form — each only while the
    /// user has not touched that field, and never into a saved
    /// check-in's edit draft. Best-effort: no grant or no samples
    /// simply leaves the usual defaults in place.
    private func importHealthDefaults() async {
        guard healthImportEnabled, todaysCheckin == nil,
              draftDay == today
        else { return }
        let day = today
        guard let defaults = try? await HealthKitSync.readinessDefaults(
            for: day, store: healthKitStore, enabled: true)
        else { return }
        guard draftDay == day, todaysCheckin == nil else { return }
        if let kg = defaults.bodyweightKg, !bodyweightEdited {
            bodyweightText = Self.formatKg(kg)
            healthWeightApplied = true
        }
        if let hours = defaults.sleepHours, !sleepEdited {
            sleepHours = hours
        }
    }

    private func loadDraft(from checkin: ReadinessCheckin) {
        bodyweightEdited = false
        sleepEdited = false
        healthWeightApplied = false
        sleepHours = checkin.sleepHours ?? 7
        soreness = checkin.soreness15 ?? 3
        energy = checkin.energy15 ?? 3
        bodyweightText = checkin.bodyweightKg.map(Self.formatKg) ?? ""
        notesText = checkin.notes ?? ""
    }

    /// Saves locally first, then enqueues for sync and kicks an
    /// immediate push attempt (a no-op while offline; the outbox
    /// entry waits and syncs later). A failed enqueue keeps the
    /// form open with the local save intact, so saving again
    /// retries the same row — the day's one check-in, updated.
    private func save() {
        // Never save a stale draft into a new day: if the local
        // day moved on since the draft loaded, reload today's
        // draft and let the user save that instead.
        guard draftDay == today else {
            reloadDraftForCurrentDay()
            return
        }
        errorMessage = nil
        let input = ReadinessCheckinInput(
            bodyweightKg: bodyweightKg,
            sleepHours: sleepHours,
            soreness15: soreness,
            energy15: energy,
            notes: notesText
        )

        // Same-day duplicates this save will retire (captured
        // before saving soft-deletes them locally): their soft
        // deletes enqueue first, freeing the server's
        // one-row-per-date slot before the surviving upsert.
        let duplicateIDs = checkins
            .filter { $0.deletedAt == nil && $0.day == today }
            .map(\.id)

        let saved: ReadinessCheckin
        do {
            saved = try ReadinessCheckinStore.save(
                input, for: today, in: modelContext)
        } catch {
            errorMessage = (error as? ReadinessCheckinValidationError)?.message
                ?? error.localizedDescription
            return
        }

        do {
            for duplicateID in duplicateIDs where duplicateID != saved.id {
                try syncEngine.enqueueDelete(
                    ReadinessCheckinDTO.self, id: duplicateID,
                    clientUpdatedAt: saved.clientUpdatedAt)
            }
            try syncEngine.enqueue(saved.dto)
        } catch {
            errorMessage = "Saved on this device. \(error.localizedDescription)"
            return
        }

        isEditing = false
        onSaved()
        Task { await syncEngine.syncNow() }
    }

    private static func formatKg(_ value: Double) -> String {
        String(format: "%g", value)
    }
}

/// Words for the 1-5 ratings, shared by the form and Today's trail.
enum ReadinessWords {
    static let soreness = ["Fresh", "Fine", "A bit sore", "Sore", "Wrecked"]
    static let energy = ["Empty", "Low", "Okay", "Good", "Flying"]
}

private extension View {
    /// Sunken well behind text inputs (DESIGN.md): raised fill,
    /// 10pt radius, hairline ring.
    func wellBackground() -> some View {
        background(
            Color.raised,
            in: RoundedRectangle(cornerRadius: 10, style: .continuous)
        )
        .overlay {
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .strokeBorder(Color.line, lineWidth: 1)
        }
    }
}

#Preview {
    ReadinessCheckinCard()
        .environment(HealthKitHealthStore())
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .modelContainer(try! ToroSchema.makeContainer(inMemory: true))
        .environment(\.colorScheme, .dark)
}
