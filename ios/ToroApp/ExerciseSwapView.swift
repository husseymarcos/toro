import SwiftData
import SwiftUI
import ToroKit

/// Exercise swap picker for the workout logger (#34): candidates
/// come from `WorkoutLogging.swapCandidates` — same primary muscle
/// first, excluding anything needing equipment the active gym
/// profile does not have (all equipment when no profile is
/// active). Picking one swaps the exercise in place, keeping its
/// sets, and pops back to the logger (pushed, not sheeted — same
/// reasoning as `ExercisePickerView`).
struct ExerciseSwapView: View {
    var workoutExercise: WorkoutExercise
    var session: WorkoutSession
    var onFinish: () -> Void
    @Query(sort: [SortDescriptor(\Exercise.name)])
    private var exercises: [Exercise]
    @Query(sort: [SortDescriptor(\GymProfile.name)])
    private var gymProfiles: [GymProfile]
    @AppStorage(GymProfileStore.activeProfileDefaultsKey)
    private var activeGymProfileIDString = ""
    @State private var errorMessage: String?

    private var activeProfile: GymProfileDTO? {
        GymProfileStore.activeProfile(
            in: gymProfiles,
            activeID: UUID(uuidString: activeGymProfileIDString))?.dto
    }

    private var target: Exercise? {
        exercises.first { $0.id == workoutExercise.exerciseId }
    }

    private var candidates: [Exercise] {
        guard let target else { return [] }
        let byId = Dictionary(
            exercises.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
        return WorkoutLogging.swapCandidates(
            for: target.dto, in: exercises.map { $0.dto },
            activeProfile: activeProfile)
            .compactMap { byId[$0.id] }
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 20) {
                    if let target {
                        Text("Swap \(target.name) for an exercise targeting \(target.primaryMuscle).")
                            .font(.toroBody())
                            .foregroundStyle(Color.fg)
                        Text(activeProfile.map {
                            "Filtered by the \($0.name) gym profile."
                        } ?? "No active gym profile — all equipment shown.")
                            .font(.toroCaption())
                            .foregroundStyle(Color.muted)
                    }

                    if candidates.isEmpty {
                        ToroEmptyState(
                            systemImage: "arrow.left.arrow.right",
                            title: "No swaps available",
                            message: target == nil
                                ? "The current exercise is not in the library."
                                : "No other exercise fits the active gym profile. Add equipment to the profile in Settings or pick another profile."
                        )
                    } else {
                        ToroCard {
                            VStack(alignment: .leading, spacing: 0) {
                                ForEach(Array(candidates.enumerated()), id: \.offset) { index, exercise in
                                    Button {
                                        swap(to: exercise)
                                    } label: {
                                        HStack(spacing: 12) {
                                            VStack(alignment: .leading, spacing: 2) {
                                                Text(exercise.name)
                                                    .font(.toroBody())
                                                    .foregroundStyle(Color.fg)
                                                Text(rowCaption(exercise))
                                                    .font(.toroCaption())
                                                    .foregroundStyle(Color.muted)
                                            }
                                            Spacer()
                                            Image(systemName: "arrow.left.arrow.right.circle")
                                                .font(.system(size: 22, weight: .medium))
                                                .foregroundStyle(Color.accent)
                                        }
                                        .frame(maxWidth: .infinity, alignment: .leading)
                                        .frame(minHeight: 52)
                                        .contentShape(Rectangle())
                                    }
                                    .accessibilityLabel("Swap to \(exercise.name)")
                                    if index < candidates.count - 1 {
                                        Rectangle()
                                            .fill(Color.line)
                                            .frame(height: 1)
                                    }
                                }
                            }
                        }
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .background(Color.canvas)
            .navigationTitle("Swap exercise")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Cancel") { onFinish() }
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

    private func rowCaption(_ exercise: Exercise) -> String {
        var parts = [exercise.primaryMuscle]
        if let equipment = exercise.equipment, !equipment.isEmpty {
            parts.append(GymProfileStore.equipmentLabel(equipment))
        }
        return parts.joined(separator: " · ")
    }

    private func swap(to exercise: Exercise) {
        do {
            try session.swapExercise(workoutExercise, to: exercise)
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
    let bench = Exercise(
        id: UUID(), name: "Bench Press", primaryMuscle: "Chest",
        equipment: "barbell", isCustom: false, clientUpdatedAt: .now)
    context.insert(bench)
    try! context.save() // swiftlint:disable:this force_try
    let slot = try! logger.addExercise(bench, to: workout, in: context) // swiftlint:disable:this force_try

    let session = WorkoutSession.makeActive(workoutId: workout.id, logger: logger)
    session.configure(modelContext: context)
    return ExerciseSwapView(workoutExercise: slot, session: session, onFinish: {})
        .environment(\.colorScheme, .dark)
        .modelContainer(container)
}
