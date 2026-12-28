import SwiftData
import SwiftUI
import ToroKit

/// Log a padel match (issue #79): date, duration, partner and
/// opponents, result, and session RPE. The match commits
/// atomically — local row plus outbox entry in one save
/// (offline-first, ADR-0001) — and the sync engine pushes it
/// when the server is reachable, retrying with backoff until
/// it lands.
struct PadelMatchLogView: View {
    @Environment(SyncEngine.self) private var syncEngine
    @Environment(\.dismiss) private var dismiss
    @Environment(\.modelContext) private var modelContext

    @State private var playedOn = Date()
    @State private var status: PadelMatchStatus = .completed
    @State private var durationMinutes = 90
    @State private var partnerName = ""
    @State private var opponent1Name = ""
    @State private var opponent2Name = ""
    @State private var result: PadelMatchResult? = .won
    @State private var scoreText = ""
    @State private var rpe = 7.0
    @State private var notes = ""
    @State private var saving = false
    @State private var errorMessage: String?

    private let matchID = UUID()

    var body: some View {
        NavigationStack {
            Form {
                Section("Match") {
                    DatePicker("Played", selection: $playedOn, displayedComponents: .date)
                    Picker("Status", selection: $status) {
                        Text("Planned").tag(PadelMatchStatus.planned)
                        Text("Completed").tag(PadelMatchStatus.completed)
                        Text("Skipped").tag(PadelMatchStatus.skipped)
                    }
                    .pickerStyle(.segmented)
                    Stepper(
                        "Duration: \(durationMinutes) min",
                        value: $durationMinutes, in: 0...300, step: 15
                    )
                }

                Section("Players") {
                    TextField("Partner", text: $partnerName)
                        .textInputAutocapitalization(.never)
                    TextField("Opponent 1", text: $opponent1Name)
                        .textInputAutocapitalization(.never)
                    TextField("Opponent 2", text: $opponent2Name)
                        .textInputAutocapitalization(.never)
                }

                Section("Result") {
                    Picker("Outcome", selection: $result) {
                        Text("None").tag(nil as PadelMatchResult?)
                        Text("Won").tag(PadelMatchResult?.some(.won))
                        Text("Lost").tag(PadelMatchResult?.some(.lost))
                    }
                    .pickerStyle(.segmented)
                    TextField("Score (e.g. 6-3, 6-4)", text: $scoreText)
                        .textInputAutocapitalization(.never)
                }

                Section("Effort") {
                    VStack(alignment: .leading, spacing: 8) {
                        Text("Session RPE: \(rpe, specifier: "%.1f") / 10")
                        Slider(value: $rpe, in: 1...10, step: 0.5)
                    }
                    TextField("Notes", text: $notes, axis: .vertical)
                        .lineLimit(3...6)
                }

                if let errorMessage {
                    Section {
                        Label(errorMessage, systemImage: "exclamationmark.triangle")
                            .foregroundStyle(.secondary)
                    }
                }
            }
            .navigationTitle("Log padel match")
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") { save() }
                        .disabled(saving)
                }
            }
        }
    }

    /// Commits the match and its outbox entry in one save and
    /// kicks an immediate push attempt. A failed commit rolls
    /// both back, shows the error inline, and keeps the form
    /// open; saving again reuses the same client UUID
    /// (idempotent, ADR-0001).
    private func save() {
        saving = true
        errorMessage = nil

        let opponents = [opponent1Name, opponent2Name]
            .map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }
            .filter { !$0.isEmpty }
        let trimmedPartner = partnerName.trimmingCharacters(in: .whitespacesAndNewlines)
        let trimmedScore = scoreText.trimmingCharacters(in: .whitespacesAndNewlines)
        let trimmedNotes = notes.trimmingCharacters(in: .whitespacesAndNewlines)
        let now = Date()

        let dto = PadelMatchDTO(
            id: matchID,
            playedDate: CalendarDay(date: playedOn),
            status: status,
            durationSec: durationMinutes > 0 ? durationMinutes * 60 : nil,
            rpe: rpe,
            partnerName: trimmedPartner.isEmpty ? nil : trimmedPartner,
            opponentNames: opponents.isEmpty ? nil : opponents,
            result: result,
            scoreText: trimmedScore.isEmpty ? nil : trimmedScore,
            notes: trimmedNotes.isEmpty ? nil : trimmedNotes,
            createdAt: now,
            updatedAt: now,
            clientUpdatedAt: now
        )

        do {
            try syncEngine.commit(in: modelContext, triggerSync: true) {
                context, stager in
                context.insert(PadelMatch(dto: dto))
                try stager.upsert(dto)
            }
        } catch {
            saving = false
            errorMessage = "Could not save the match: \(error.localizedDescription)"
            return
        }
        saving = false
        dismiss()
    }
}

#Preview {
    PadelMatchLogView()
        .environment(SyncEngine(
            container: try! ToroSchema.makeContainer(inMemory: true),
            apiProvider: { nil }
        ))
        .environment(\.colorScheme, .dark)
}
