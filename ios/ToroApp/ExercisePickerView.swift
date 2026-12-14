import SwiftData
import SwiftUI
import ToroKit

/// Add-exercise picker for the workout logger (#33): pick from the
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
    @State private var customName = ""
    @State private var customMuscle = ""
    @State private var errorMessage: String?
    @FocusState private var focusedField: Field?

    private enum Field: Hashable {
        case name, muscle
    }

    private var library: [Exercise] {
        exercises.filter { $0.deletedAt == nil }
    }

    private var trimmedCustomName: String {
        customName.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    if library.isEmpty {
                        ToroEmptyState(
                            systemImage: "figure.strengthtraining.traditional",
                            title: "No exercises yet",
                            message: "Create your first exercise below; it syncs like everything else."
                        )
                    } else {
                        ToroCard {
                            VStack(alignment: .leading, spacing: 0) {
                                ForEach(Array(library.enumerated()), id: \.offset) { index, exercise in
                                    Button {
                                        add(exercise)
                                    } label: {
                                        HStack(spacing: 12) {
                                            VStack(alignment: .leading, spacing: 2) {
                                                Text(exercise.name)
                                                    .font(.toroBody())
                                                    .foregroundStyle(Color.fg)
                                                Text(exercise.primaryMuscle)
                                                    .font(.toroCaption())
                                                    .foregroundStyle(Color.muted)
                                            }
                                            Spacer()
                                            Image(systemName: "plus.circle")
                                                .font(.system(size: 22, weight: .medium))
                                                .foregroundStyle(Color.accent)
                                        }
                                        .frame(maxWidth: .infinity, alignment: .leading)
                                        .frame(minHeight: 52)
                                        .contentShape(Rectangle())
                                    }
                                    .accessibilityLabel("Add \(exercise.name)")
                                    if index < library.count - 1 {
                                        Rectangle()
                                            .fill(Color.line)
                                            .frame(height: 1)
                                    }
                                }
                            }
                        }
                    }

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
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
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
