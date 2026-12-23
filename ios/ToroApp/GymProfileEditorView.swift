import SwiftData
import SwiftUI
import ToroKit

/// New/edit screen for one gym profile (#34): name plus the
/// equipment available there, picked from the shared vocabulary
/// (`GymProfileStore.equipmentVocabulary`). Saving writes through
/// `GymProfileStore` and queues the row for sync; deleting
/// soft-deletes locally and queues the delete (ADR-0001).
struct GymProfileEditorView: View {
    var profile: GymProfile?
    var onFinish: () -> Void

    @Environment(\.modelContext) private var modelContext
    @Environment(SyncEngine.self) private var syncEngine
    @AppStorage(GymProfileStore.activeProfileDefaultsKey)
    private var activeGymProfileIDString = ""
    @State private var name: String
    @State private var equipment: Set<String>
    @State private var errorMessage: String?
    @State private var showingDeleteConfirm = false

    init(profile: GymProfile?, onFinish: @escaping () -> Void) {
        self.profile = profile
        self.onFinish = onFinish
        _name = State(initialValue: profile?.name ?? "")
        _equipment = State(initialValue: Set(
            GymProfileStore.normalizeEquipment(profile?.equipment ?? [])))
    }

    private var trimmedName: String {
        name.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("Name")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)
                        TextField("Commercial gym", text: $name)
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                            .padding(.horizontal, 12)
                            .frame(maxWidth: .infinity)
                            .frame(minHeight: 48)
                            .background(Color.canvas, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                            .overlay {
                                RoundedRectangle(cornerRadius: 10, style: .continuous)
                                    .strokeBorder(Color.line, lineWidth: 1)
                            }
                            .accessibilityLabel("Gym profile name")
                            .accessibilityIdentifier("gym-profile-name-field")
                    }

                    VStack(alignment: .leading, spacing: 12) {
                        Text("Equipment available")
                            .font(.toroHeading())
                            .foregroundStyle(Color.fg)
                        Text("Exercises needing equipment outside this list stay out of swap suggestions while the profile is active.")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                        ToroCard {
                            VStack(alignment: .leading, spacing: 0) {
                                ForEach(
                                    Array(
                                        GymProfileStore.equipmentVocabulary
                                            .enumerated()),
                                    id: \.offset) { index, token in
                                    Toggle(
                                        GymProfileStore.equipmentLabel(token),
                                        isOn: equipmentBinding(token))
                                        .font(.toroBody())
                                        .foregroundStyle(Color.fg)
                                        .tint(Color.accent)
                                        .frame(minHeight: 44)
                                        .accessibilityIdentifier(
                                            "gym-profile-equipment-\(token)")
                                    if index
                                        < GymProfileStore.equipmentVocabulary.count - 1 {
                                        Rectangle()
                                            .fill(Color.line)
                                            .frame(height: 1)
                                    }
                                }
                            }
                        }
                    }

                    if profile != nil {
                        Button(role: .destructive) {
                            showingDeleteConfirm = true
                        } label: {
                            Label("Delete gym profile", systemImage: "trash")
                                .font(.toroHeading())
                                .frame(maxWidth: .infinity)
                                .padding(.vertical, 12)
                                .frame(minHeight: 44)
                        }
                        .accessibilityIdentifier("delete-gym-profile-button")
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollDismissesKeyboard(.interactively)
            .background(Color.canvas)
            .navigationTitle(profile == nil ? "New gym profile" : "Gym profile")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { onFinish() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Save") { save() }
                        .disabled(trimmedName.isEmpty)
                }
            }
            .confirmationDialog(
                "Delete this gym profile?",
                isPresented: $showingDeleteConfirm,
                titleVisibility: .visible
            ) {
                Button("Delete gym profile", role: .destructive) { delete() }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text("Its equipment will no longer filter exercise swaps. This cannot be undone.")
            }
            .alert("Could not save", isPresented: errorAlertBinding) {
                Button("OK", role: .cancel) { errorMessage = nil }
            } message: {
                Text(errorMessage ?? "")
            }
        }
    }

    private var errorAlertBinding: Binding<Bool> {
        Binding(
            get: { errorMessage != nil },
            set: { if !$0 { errorMessage = nil } })
    }

    private func equipmentBinding(_ token: String) -> Binding<Bool> {
        Binding(
            get: { equipment.contains(token) },
            set: { selected in
                if selected {
                    equipment.insert(token)
                } else {
                    equipment.remove(token)
                }
            })
    }

    private func save() {
        // Keep tags outside the built-in vocabulary (e.g. synced
        // from elsewhere) instead of silently dropping them on a
        // rename (#34).
        let normalized = GymProfileStore.normalizeEquipment(Array(equipment))
        let selected = GymProfileStore.equipmentVocabulary
            .filter { normalized.contains($0) }
            + normalized.filter {
                !GymProfileStore.equipmentVocabulary.contains($0)
            }
        do {
            if let profile {
                try GymProfileStore.update(
                    profile, name: name, equipment: selected,
                    in: modelContext)
                try syncEngine.enqueue(profile.dto)
            } else {
                // One transaction for the new row and its outbox
                // entry: a queueing failure rolls the context
                // back, so neither the draft nor its staged entry
                // survives and retrying Save cannot mint a second
                // profile under a new UUID (#34).
                let draft = try GymProfileStore.make(
                    name: name, equipment: selected, in: modelContext)
                do {
                    try syncEngine.enqueueAll(
                        [try OutboxWrite.upsert(draft.dto)],
                        in: modelContext)
                    try modelContext.save()
                    syncEngine.refreshPendingCount()
                } catch {
                    modelContext.rollback()
                    throw error
                }
            }
            onFinish()
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func delete() {
        guard let profile else { return }
        do {
            try GymProfileStore.delete(profile, in: modelContext)
            try syncEngine.enqueueDelete(
                GymProfileDTO.self, id: profile.id,
                clientUpdatedAt: profile.clientUpdatedAt)
            if activeGymProfileIDString == profile.id.uuidString {
                activeGymProfileIDString = ""
            }
            onFinish()
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

#Preview {
    let container = try! ToroSchema.makeContainer(inMemory: true) // swiftlint:disable:this force_try
    let context = ModelContext(container)
    let profile = GymProfile(
        id: UUID(), name: "Home",
        equipment: ["dumbbell", "band"], clientUpdatedAt: .now)
    context.insert(profile)
    try! context.save() // swiftlint:disable:this force_try

    return GymProfileEditorView(profile: profile, onFinish: {})
        .environment(\.colorScheme, .dark)
        .environment(SyncEngine(container: container, apiProvider: { nil }))
        .modelContainer(container)
}
