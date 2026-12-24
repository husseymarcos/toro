import Foundation

// Pure plate calculator (#35): which plates to load per side for a
// target barbell weight, given a bar weight and the available plate
// denominations. The load is the heaviest achievable at or below
// the target — greedy largest-first alone misses exact loads for
// some inventories (e.g. 2×20 kg beats 25+10 toward 40 kg/side), so
// reaching the per-side budget exactly is verified by search.

/// Namespace for the plate calculator's pure rules (issue #35).
public enum PlateCalculator {
    /// Default bar weight in kilograms.
    public static let defaultBarKg: Double = 20

    /// Default plate denominations in kilograms, heaviest first.
    public static let defaultInventoryKg: [Double] = [25, 20, 15, 10, 5, 2.5, 1.25]

    /// UserDefaults keys for the editable settings; the inventory is
    /// stored as editable text (see `parseInventory(_:)`).
    public static let barStorageKey = "plates.barKg"
    public static let inventoryStorageKey = "plates.inventoryText"

    /// Default editable inventory text.
    public static var defaultInventoryText: String {
        formatInventory(defaultInventoryKg)
    }

    /// Largest weight (kg) treated as sane input; beyond this the
    /// value is rejected rather than trapping integer conversion.
    private static let maxKg: Double = 1_000_000_000

    /// Heaviest target (kg) the calculator supports. Bounds the
    /// exact search table (≤5M gram cells) and the result size for
    /// any accepted target; heavier requests load the bare bar.
    private static let maxSupportedTargetKg: Double = 10_000

    /// Most plates returned per side. Only reachable with absurd
    /// inputs (gram-scale plates at tonne-scale targets); past it,
    /// the heaviest plates kept still form a valid load.
    static let maxPlatesPerSide = 1_000_000

    /// Plates to load on one side of the bar for `target` kg.
    ///
    /// - `perSide`: denominations for one side, heaviest first
    ///   (repeats allowed — inventory lists denominations, not stock).
    /// - `achieved`: `bar + 2 × perSide.sum()`; equals `target` on an
    ///   exact match, sits below it when exact is impossible, and is
    ///   the bare bar when `target` is at or below `bar` or beyond
    ///   the supported range (10,000 kg). Never exceeds `target`.
    public static func plates(
        target: Double, bar: Double, inventory: [Double]
    ) -> (perSide: [Double], achieved: Double) {
        plates(target: target, bar: bar, inventory: inventory, plateCap: maxPlatesPerSide)
    }

    /// `plates(target:bar:inventory:)` with an explicit per-side cap, so
    /// tests can reach the cap without million-plate loads.
    static func plates(
        target: Double, bar: Double, inventory: [Double], plateCap: Int
    ) -> (perSide: [Double], achieved: Double) {
        // Clamp before the budget math: a negative bar would
        // otherwise inflate the search space without bound.
        let barGrams = max(0, saneGrams(bar) ?? 0)
        let barKg = Double(barGrams) / 1000
        // The target floors to whole grams so a sub-gram target
        // (22.4999 kg) can never recommend a load above it; the
        // epsilon absorbs binary error (0.29 kg is 289.999… g).
        guard target.isFinite, target <= maxSupportedTargetKg,
              let targetGrams = flooredGrams(target),
              targetGrams > barGrams
        else {
            return ([], barKg)
        }

        // Integer grams from the start: binary floating point makes
        // (32.8 − 17.8) / 2 land just under 7.5 kg.
        let budgetGrams = (targetGrams - barGrams) / 2
        let denominations = Array(Set(
            inventory.compactMap(saneGrams).filter { $0 > 0 }
        )).sorted(by: >)

        // Every reachable load is a multiple of the plates' common divisor,
        // so search in that unit: 1.25 kg steps for the default inventory
        // instead of 1 g steps, a table 1,250 times smaller.
        let unit = max(1, denominations.reduce(0, greatestCommonDivisor))
        let loadedGrams = loadUnits(
            budget: budgetGrams / unit,
            denominations: denominations.map { $0 / unit },
            plateCap: plateCap
        ).map { $0 * unit }
        let perSide = loadedGrams.map { Double($0) / 1000 }
        let achieved = Double(barGrams + 2 * loadedGrams.reduce(0, +)) / 1000
        return (perSide, achieved)
    }

    private static func greatestCommonDivisor(_ a: Int, _ b: Int) -> Int {
        b == 0 ? a : greatestCommonDivisor(b, a % b)
    }

    /// Plates for one side, in search units: the heaviest-first composition summing
    /// to the largest reachable total at or below `budget`, using
    /// the fewest plates among optimal loads. The DP tracks the
    /// minimum plate count per unit total over the budget (the
    /// supported-range check in `plates` keeps it ≤5M cells);
    /// reconstruction follows minimum-count steps, heaviest plate
    /// first, capped at `plateCap` entries.
    private static func loadUnits(
        budget: Int, denominations: [Int], plateCap: Int
    ) -> [Int] {
        guard budget > 0, !denominations.isEmpty else { return [] }

        var minCount = [Int32](repeating: .max, count: budget + 1)
        minCount[0] = 0
        for sum in 1...budget {
            var best = Int32.max
            for plate in denominations where plate <= sum {
                let prev = minCount[sum - plate]
                if prev != .max && prev + 1 < best {
                    best = prev + 1
                    if best == 1 { break }
                }
            }
            minCount[sum] = best
        }
        // Heaviest reachable total whose fewest-plates load fits
        // the result cap (total 0 always qualifies).
        var total = budget
        while total > 0
            && (minCount[total] == .max || minCount[total] > Int32(plateCap)) {
            total -= 1
        }

        var loaded: [Int] = []
        var remaining = total
        while remaining > 0 && loaded.count < plateCap {
            // Invariant: some plate steps to a minimum-count predecessor.
            let plate = denominations.first {
                $0 <= remaining && minCount[remaining - $0] == minCount[remaining] - 1
            }!
            loaded.append(plate)
            remaining -= plate
        }
        return loaded
    }

    /// Whole grams at or below `kg` (see `plates`): floors instead
    /// of rounding, with an epsilon for binary representation
    /// error, then steps down a gram whenever the candidate still
    /// exceeds `kg` when converted back.
    private static func flooredGrams(_ kg: Double) -> Int? {
        guard kg.isFinite, abs(kg) <= maxKg else { return nil }
        var grams = Int((kg * 1000 + 1e-6).rounded(.down))
        while grams > 0 && Double(grams) / 1000 > kg { grams -= 1 }
        return grams
    }

    /// Integer grams for a finite, sane weight; `nil` otherwise
    /// (NaN, infinity, or absurd magnitudes never reach `Int`).
    private static func saneGrams(_ kg: Double) -> Int? {
        guard kg.isFinite, abs(kg) <= maxKg else { return nil }
        return Int((kg * 1000).rounded())
    }

    // MARK: - Settings text

    /// Parses an editable inventory string such as
    /// `"25, 20, 15, 10, 5, 2.5, 1.25"`. Separators are commas,
    /// semicolons, and whitespace; non-numeric, non-positive, and
    /// non-finite entries are dropped. Result is heaviest first.
    public static func parseInventory(_ text: String) -> [Double] {
        text
            .split(whereSeparator: { $0 == "," || $0 == ";" || $0.isWhitespace })
            .compactMap { Double($0) }
            .filter { $0 > 0 && $0.isFinite && $0 <= maxKg }
            .sorted(by: >)
    }

    /// Renders denominations as editable text, heaviest first:
    /// `"25, 20, 15, 10, 5, 2.5, 1.25"`.
    public static func formatInventory(_ inventory: [Double]) -> String {
        inventory
            .filter { $0 > 0 && $0.isFinite }
            .sorted(by: >)
            .map { formatWeight($0) }
            .joined(separator: ", ")
    }

    /// `60` for whole kilograms, `62.5` / `0.125` otherwise —
    /// formatted at the calculator's gram precision, unlike the
    /// logger's two-decimal `formatWeightKg`.
    public static func formatWeight(_ kg: Double) -> String {
        var text = String(format: "%.3f", kg)
        while text.hasSuffix("0") { text.removeLast() }
        if text.hasSuffix(".") { text.removeLast() }
        return text
    }

    /// Parses an editable bar-weight string (`.` or `,` decimal).
    /// Returns `nil` for empty, non-numeric, non-positive, or
    /// non-finite input.
    public static func parseBar(_ text: String) -> Double? {
        let cleaned = text.trimmingCharacters(in: .whitespaces)
        guard let value = Double(cleaned.replacingOccurrences(of: ",", with: ".")),
              value > 0, value.isFinite, value <= maxKg
        else { return nil }
        return value
    }
}
