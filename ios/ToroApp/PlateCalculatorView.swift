import SwiftUI
import ToroKit

/// Payload for the plate calculator sheet (#35): the target weight
/// rides with the presentation (`.sheet(item:)`), per
/// docs/ios-testing.md, so the sheet is correct on first present.
struct PlateCalculatorPresentation: Identifiable {
    let id = UUID()
    let targetKg: Double?
}

/// Plates per side for a target barbell weight (#35). The target is
/// editable; bar and inventory come from Settings (`@AppStorage`
/// keys in `PlateCalculator`). The load rounds down to the closest
/// achievable weight when the target cannot be made exactly.
struct PlateCalculatorView: View {
    @Environment(\.dismiss) private var dismiss
    @AppStorage(PlateCalculator.barStorageKey) private var barText =
        WorkoutLogging.formatWeightKg(PlateCalculator.defaultBarKg)
    @AppStorage(PlateCalculator.inventoryStorageKey) private var inventoryText =
        PlateCalculator.defaultInventoryText
    @State private var targetText: String
    @FocusState private var targetFocused: Bool

    init(presentation: PlateCalculatorPresentation) {
        _targetText = State(initialValue: presentation.targetKg.map(
            PlateCalculator.formatWeight) ?? "")
    }

    private var targetKg: Double? {
        PlateCalculator.parseBar(targetText)
    }

    private var barKg: Double {
        PlateCalculator.parseBar(barText) ?? PlateCalculator.defaultBarKg
    }

    private var inventoryKg: [Double] {
        // `@AppStorage` supplies the default text while unset; an
        // explicitly cleared inventory stays cleared (bare bar only).
        PlateCalculator.parseInventory(inventoryText)
    }

    private var result: (perSide: [Double], achieved: Double)? {
        guard let targetKg else { return nil }
        return PlateCalculator.plates(
            target: targetKg, bar: barKg, inventory: inventoryKg)
    }

    var body: some View {
        NavigationStack {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    targetCard
                    if let targetKg, let result {
                        resultCard(targetKg: targetKg, result: result)
                    } else {
                        ToroCard {
                            Text("Enter a target weight to see how to load the bar.")
                                .font(.toroBody())
                                .foregroundStyle(Color.muted)
                        }
                    }
                }
                .padding(16)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .background(Color.canvas)
            .navigationTitle("Plate calculator")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                        .accessibilityIdentifier("plate-calculator-done")
                }
                ToolbarItemGroup(placement: .keyboard) {
                    Spacer()
                    Button("Done") { targetFocused = false }
                }
            }
        }
        .presentationDetents([.large])
    }

    private var targetCard: some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 8) {
                Text("TARGET WEIGHT")
                    .font(.toroLabel())
                    .foregroundStyle(Color.muted)
                TextField("kg", text: $targetText)
                    .keyboardType(.decimalPad)
                    .font(.toroBody())
                    .monospacedDigit()
                    .foregroundStyle(Color.fg)
                    .padding(.horizontal, 12)
                    .frame(minHeight: 44)
                    .background(Color.canvas, in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    .overlay {
                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                            .strokeBorder(Color.line, lineWidth: 1)
                    }
                    .focused($targetFocused)
                    .accessibilityLabel("Target weight in kilograms")
                    .accessibilityIdentifier("plate-target-field")
                Text("Bar: \(PlateCalculator.formatWeight(barKg)) kg · Plates: \(inventoryKg.isEmpty ? "none" : PlateCalculator.formatInventory(inventoryKg) + " kg") — edit in Settings.")
                    .font(.toroCaption())
                    .foregroundStyle(Color.muted)
            }
        }
    }

    private func resultCard(
        targetKg: Double, result: (perSide: [Double], achieved: Double)
    ) -> some View {
        ToroCard {
            VStack(alignment: .leading, spacing: 12) {
                Text("PER SIDE")
                    .font(.toroLabel())
                    .foregroundStyle(Color.muted)

                if result.perSide.isEmpty {
                    Text(targetKg < barKg
                        ? "Lighter than the \(PlateCalculator.formatWeight(barKg)) kg bar — load the bare bar."
                        : "Bare bar — no plates.")
                        .font(.toroBody())
                        .foregroundStyle(Color.fg)
                } else {
                    VStack(alignment: .leading, spacing: 6) {
                        ForEach(Array(grouped(result.perSide).enumerated()), id: \.offset) { _, group in
                            HStack {
                                Text("\(PlateCalculator.formatWeight(group.plate)) kg")
                                    .font(.toroBody())
                                    .monospacedDigit()
                                    .foregroundStyle(Color.fg)
                                Spacer()
                                if group.count > 1 {
                                    Text("× \(group.count)")
                                        .font(.toroBody())
                                        .monospacedDigit()
                                        .foregroundStyle(Color.muted)
                                }
                            }
                        }
                    }
                }

                Divider().overlay(Color.line)

                HStack {
                    Text("Achieved")
                        .font(.toroCaption())
                        .foregroundStyle(Color.muted)
                    Spacer()
                    Text("\(PlateCalculator.formatWeight(result.achieved)) kg")
                        .font(.toroHeading())
                        .monospacedDigit()
                        .foregroundStyle(Color.fg)
                        .accessibilityIdentifier("plate-achieved")
                }

                if result.achieved < targetKg {
                    Label(
                        "Closest achievable — rounds down from \(PlateCalculator.formatWeight(targetKg)) kg.",
                        systemImage: "arrow.down.circle")
                        .font(.toroCaption())
                        .foregroundStyle(Color.warn)
                } else if result.achieved == targetKg {
                    Label("Exact match.", systemImage: "checkmark.circle.fill")
                        .font(.toroCaption())
                        .foregroundStyle(Color.ok)
                }
                // achieved > target only below the bar, where the
                // per-side text above already explains the bare bar.
            }
        }
        .accessibilityIdentifier("plate-result")
    }

    private struct PlateGroup { var plate: Double; var count: Int }

    /// `perSide` is heaviest-first, so equal plates are consecutive.
    private func grouped(_ perSide: [Double]) -> [PlateGroup] {
        perSide.reduce(into: [PlateGroup]()) { groups, plate in
            if groups.last?.plate == plate {
                groups[groups.count - 1].count += 1
            } else {
                groups.append(PlateGroup(plate: plate, count: 1))
            }
        }
    }
}

#Preview {
    PlateCalculatorView(presentation: PlateCalculatorPresentation(targetKg: 100))
        .environment(\.colorScheme, .dark)
}
