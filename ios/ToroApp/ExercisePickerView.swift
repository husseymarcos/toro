import SwiftData
import SwiftUI
import ToroKit

/// Add-exercise picker for the workout logger (#33): search the
/// local exercise library, or create a custom exercise on the spot
/// (saved locally and synced through the outbox like everything
/// else, so it works before the library has ever synced).
struct ExercisePickerView: View {
    var workout: Workout
    var logger: WorkoutLogger
    /// Pops back to the logger (the picker is pushed, not sheeted —
    /// nested sheet-in-cover presentation proved unreliable in CI).
    var onFinish: () -> Void

    @Environment(\.modelContext) private var modelContext
    @Query(sort: [SortDescriptor(\Exercise.name)])
    private var exercises: [Exercise]
    @State private var query = ""
    @State private var isCreating = false
    @State private var customName = ""
    @State private var customMuscle = ""
    @State private var errorMessage: String?
    @FocusState private var focusedField: Field?

    private enum Field: Hashable {
        case search, name, muscle
    }

    private var library: [Exercise] {
        exercises.filter { $0.deletedAt == nil }
    }

    private var trimmedQuery: String {
        query.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    private var trimmedCustomName: String {
        customName.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        NavigationStack {
            ScrollViewReader { proxy in
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        newExercise
                            .id("top")
                        results
                    }
                    .padding(.horizontal, 16)
                    .padding(.bottom, 16)
                    .frame(maxWidth: .infinity, alignment: .leading)
                }
                .onChange(of: query) {
                    isCreating = false
                    proxy.scrollTo("top", anchor: .top)
                }
            }
            .safeAreaInset(edge: .top, spacing: 0) { searchField }
            .scrollDismissesKeyboard(.interactively)
            .background(Color.canvas)
            .navigationTitle("Add exercise")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Cancel") { onFinish() }
                }
                ToolbarItemGroup(placement: .keyboard) {
                    Spacer()
                    Button("Done") { focusedField = nil }
                }
            }
            .alert("Could not save", isPresented: errorAlertBinding) {
                Button("OK", role: .cancel) { errorMessage = nil }
            } message: {
                Text(errorMessage ?? "")
            }
        }
    }

    private var searchField: some View {
        HStack(spacing: 8) {
            Image(systemName: "magnifyingglass")
                .foregroundStyle(Color.muted)
                .accessibilityHidden(true)
            TextField("Search by name or muscle", text: $query)
                .font(.toroBody())
                .foregroundStyle(Color.fg)
                .autocorrectionDisabled()
                .submitLabel(.search)
                .focused($focusedField, equals: .search)
                .frame(minHeight: 48)
                .accessibilityIdentifier("exercise-search")
            if !query.isEmpty {
                Button {
                    query = ""
                } label: {
                    Image(systemName: "xmark.circle.fill")
                        .foregroundStyle(Color.muted)
                        .frame(width: 44, height: 48)
                        .contentShape(Rectangle())
                }
                .accessibilityLabel("Clear search")
            }
        }
        .padding(.leading, 12)
        .background(Color.surface, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
        .overlay {
            RoundedRectangle(cornerRadius: 10, style: .continuous)
                .strokeBorder(Color.line, lineWidth: 1)
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 8)
        .background(Color.canvas)
    }

    @ViewBuilder
    private var newExercise: some View {
        if isCreating {
            VStack(alignment: .leading, spacing: 12) {
                Text("New exercise")
                    .font(.toroHeading())
                    .foregroundStyle(Color.fg)
                sunkenField(
                    placeholder: "Exercise name", text: $customName,
                    field: .name, identifier: "custom-exercise-name")
                sunkenField(
                    placeholder: "Primary muscle (optional)", text: $customMuscle,
                    field: .muscle, identifier: "custom-exercise-muscle")
                ToroPrimaryButton(title: "Add custom exercise") {
                    createCustom()
                }
                .disabled(trimmedCustomName.isEmpty)
                .opacity(trimmedCustomName.isEmpty ? 0.55 : 1)
                .accessibilityIdentifier("create-custom-exercise-button")
            }
            .padding(.vertical, 8)
        } else {
            Button {
                customName = trimmedQuery
                isCreating = true
                focusedField = trimmedQuery.isEmpty ? .name : nil
            } label: {
                Label(
                    trimmedQuery.isEmpty
                        ? "Create your own" : "Create “\(trimmedQuery)”",
                    systemImage: "plus")
                    .font(.toroBody())
                    .foregroundStyle(Color.accent)
                    .frame(maxWidth: .infinity, minHeight: 52, alignment: .leading)
                    .contentShape(Rectangle())
            }
            .accessibilityIdentifier("new-exercise-button")
        }
    }

    @ViewBuilder
    private var results: some View {
        let matches = ExerciseSearch.results(
            library, query: query, name: \.name, muscle: \.primaryMuscle)
        if library.isEmpty {
            ToroEmptyState(
                systemImage: "figure.strengthtraining.traditional",
                title: "No exercises yet",
                message: "Create your first exercise above; it syncs like everything else."
            )
        } else if matches.isEmpty {
            Text("No exercise matches “\(trimmedQuery)”.")
                .font(.toroBody())
                .foregroundStyle(Color.muted)
        } else {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(matches, id: \.id) { exercise in
                    row(exercise)
                }
            }
        }
    }

    private func row(_ exercise: Exercise) -> some View {
        Button {
            add(exercise)
        } label: {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(exercise.name)
                        .font(.toroBody())
                        .foregroundStyle(Color.fg)
                        .multilineTextAlignment(.leading)
                    Text(exercise.primaryMuscle)
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                }
                Spacer()
                Image(systemName: "plus.circle")
                    .font(.system(size: 22, weight: .medium))
                    .foregroundStyle(Color.accent)
            }
            .padding(.vertical, 8)
            .frame(maxWidth: .infinity, minHeight: 52, alignment: .leading)
            .overlay(alignment: .top) {
                Rectangle()
                    .fill(Color.line)
                    .frame(height: 1)
            }
            .contentShape(Rectangle())
        }
        .accessibilityLabel("Add \(exercise.name)")
    }

    private var errorAlertBinding: Binding<Bool> {
        Binding(
            get: { errorMessage != nil },
            set: { if !$0 { errorMessage = nil } })
    }

    private func sunkenField(
        placeholder: String, text: Binding<String>, field: Field,
        identifier: String
    ) -> some View {
        TextField(placeholder, text: text)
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
            .focused($focusedField, equals: field)
            .accessibilityIdentifier(identifier)
    }

    private func add(_ exercise: Exercise) {
        do {
            _ = try logger.addExercise(exercise, to: workout, in: modelContext)
            onFinish()
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func createCustom() {
        let muscle = customMuscle.trimmingCharacters(in: .whitespacesAndNewlines)
        do {
            _ = try logger.createCustomExercise(
                name: trimmedCustomName,
                primaryMuscle: muscle.isEmpty ? "General" : muscle,
                to: workout, in: modelContext)
            onFinish()
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}

#Preview {
    let container = try! ToroSchema.makeContainer(inMemory: true) // swiftlint:disable:this force_try
    let context = ModelContext(container)
    let logger = WorkoutLogger()
    let workout = try! logger.startEmptyWorkout(in: context) // swiftlint:disable:this force_try
    context.insert(Exercise(
        id: UUID(), name: "Bench Press", primaryMuscle: "Chest",
        isCustom: false, clientUpdatedAt: .now))
    try! context.save() // swiftlint:disable:this force_try

    return ExercisePickerView(workout: workout, logger: logger, onFinish: {})
        .environment(\.colorScheme, .dark)
        .modelContainer(container)
}
