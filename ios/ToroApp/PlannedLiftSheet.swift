import SwiftData
import SwiftUI
import ToroKit

/// A planned lift's exercises, with the button to start it.
struct PlannedLiftSheet: View {
    let workout: Workout
    var onStart: () -> Void
    @Query private var exercises: [Exercise]

    private var names: [String] {
        (workout.workoutExercises ?? [])
            .filter { $0.deletedAt == nil }
            .sorted { $0.orderIndex < $1.orderIndex }
            .map { slot in
                exercises.first { $0.id == slot.exerciseId }?.name ?? "Exercise"
            }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(workout.title)
                .font(.toroTitle())
                .foregroundStyle(Color.fg)
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    if names.isEmpty {
                        Text("No exercises yet. Add them as you go.")
                            .font(.toroBody())
                            .foregroundStyle(Color.muted)
                    }
                    ForEach(Array(names.enumerated()), id: \.offset) { _, name in
                        Text(name)
                            .font(.system(size: 17))
                            .foregroundStyle(Color.fg)
                            .frame(maxWidth: .infinity, minHeight: 48, alignment: .leading)
                    }
                }
            }
            ToroPrimaryButton(
                title: "Start workout",
                accessibilityIdentifier: "start-planned-lift-button", action: onStart)
        }
        .padding(20)
        .padding(.top, 8)
        .presentationDetents([.medium, .large])
        .presentationBackground(Color.surface)
        .presentationDragIndicator(.visible)
    }
}
