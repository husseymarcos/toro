import XCTest
@testable import ToroKit

/// `#35` plate calculator: exact match, rounding down when exact is
/// impossible, and targets at or below the bare bar.
final class PlateCalculatorTests: XCTestCase {
    private let inventory = PlateCalculator.defaultInventoryKg

    func testExactMatch() {
        // 100 kg = 20 bar + 2 × (25 + 15).
        let result = PlateCalculator.plates(target: 100, bar: 20, inventory: inventory)
        XCTAssertEqual(result.perSide, [25, 15])
        XCTAssertEqual(result.achieved, 100)
    }

    func testExactMatchUsesSmallestPlates() {
        // 102.5 kg = 20 bar + 2 × (25 + 15 + 1.25).
        let result = PlateCalculator.plates(target: 102.5, bar: 20, inventory: inventory)
        XCTAssertEqual(result.perSide, [25, 15, 1.25])
        XCTAssertEqual(result.achieved, 102.5)
    }

    func testImpossibleWeightRoundsDown() {
        // 101 kg needs 40.5/side; the smallest plate is 1.25, so the
        // closest achievable load is 100 kg (40/side).
        let result = PlateCalculator.plates(target: 101, bar: 20, inventory: inventory)
        XCTAssertEqual(result.perSide, [25, 15])
        XCTAssertEqual(result.achieved, 100)
    }

    func testWeightBelowBarLoadsNoPlates() {
        let result = PlateCalculator.plates(target: 15, bar: 20, inventory: inventory)
        XCTAssertTrue(result.perSide.isEmpty)
        XCTAssertEqual(result.achieved, 20)
    }

    func testWeightEqualToBarLoadsNoPlates() {
        let result = PlateCalculator.plates(target: 20, bar: 20, inventory: inventory)
        XCTAssertTrue(result.perSide.isEmpty)
        XCTAssertEqual(result.achieved, 20)
    }

    func testExactLoadBeatsGreedyDeadEnd() {
        // Greedy takes 25+10 toward 40/side and stalls at 90 kg;
        // 2×20 reaches the 100 kg target exactly.
        let result = PlateCalculator.plates(
            target: 100, bar: 20, inventory: [25, 20, 10])
        XCTAssertEqual(result.perSide, [20, 20])
        XCTAssertEqual(result.achieved, 100)
    }

    func testExactLoadAtFourTonnes() {
        // 79×25 + 2×20 per side reaches 4,050 kg exactly; a greedy
        // pass stalls at 4,040 kg.
        let result = PlateCalculator.plates(
            target: 4050, bar: 20, inventory: [25, 20, 10])
        XCTAssertEqual(result.perSide, Array(repeating: 25.0, count: 79) + [20, 20])
        XCTAssertEqual(result.achieved, 4050)
    }

    func testSubGramTargetNeverLoadsAboveTarget() {
        // Budget is 3749 g/side after flooring; the heaviest
        // reachable load is one 2.5 kg plate → 25 kg, below target.
        let result = PlateCalculator.plates(
            target: 27.4999, bar: 20, inventory: inventory)
        XCTAssertEqual(result.perSide, [2.5])
        XCTAssertEqual(result.achieved, 25)
        XCTAssertLessThanOrEqual(result.achieved, 27.4999)
    }

    func testTargetBeyondSupportedRangeLoadsBareBar() {
        let result = PlateCalculator.plates(
            target: 100_000_000, bar: 20, inventory: inventory)
        XCTAssertTrue(result.perSide.isEmpty)
        XCTAssertEqual(result.achieved, 20)
    }

    func testMinimumPlateLoadFitsResultCap() {
        // Budget 3,998 g/side: the fewest-plates exact load is
        // 998×4 g + 2×3 g = 1,000 plates (the cap), which a
        // heaviest-first walk (…+1 g+1 g) overshoots by one plate.
        let result = PlateCalculator.plates(
            target: 27.996, bar: 20, inventory: [0.004, 0.003, 0.001], plateCap: 1000)
        XCTAssertEqual(result.perSide.count, 1000)
        XCTAssertEqual(result.achieved, 27.996)
    }

    func testCappedLoadPicksHeaviestWithinPlateCap() {
        // Budget 4,002 g/side needs 1,001 plates at best; the
        // heaviest load within the cap is 1,000 × 4 g → 28 kg.
        let result = PlateCalculator.plates(
            target: 28.004, bar: 20, inventory: [0.004, 0.003, 0.001], plateCap: 1000)
        XCTAssertEqual(result.perSide.count, 1000)
        XCTAssertEqual(Set(result.perSide), [0.004])
        XCTAssertEqual(result.achieved, 28)
    }

    func testDefaultPlateCap() {
        XCTAssertEqual(PlateCalculator.maxPlatesPerSide, 1_000_000)
    }

    func testBudgetBetweenPlateStepsRoundsDown() {
        // 13 kg/side is not a multiple of the plates' 5 kg common
        // step; the heaviest load below it is one 10 kg plate.
        let result = PlateCalculator.plates(
            target: 46, bar: 20, inventory: [10, 15])
        XCTAssertEqual(result.perSide, [10])
        XCTAssertEqual(result.achieved, 40)
    }

    func testNearGramTargetNeverExceedsTarget() {
        // 22.4999999995 kg must not round up to a 22.5 kg load.
        let result = PlateCalculator.plates(
            target: 22.4999999995, bar: 20, inventory: [1.25])
        XCTAssertTrue(result.perSide.isEmpty)
        XCTAssertLessThanOrEqual(result.achieved, 22.4999999995)
    }

    func testNegativeBarIsClampedBeforeBudget() {
        // Bar clamps to 0, so the full 100 kg is plates: 2×25/side.
        let result = PlateCalculator.plates(
            target: 100, bar: -1_000_000_000, inventory: [25])
        XCTAssertEqual(result.perSide, [25, 25])
        XCTAssertEqual(result.achieved, 100)
    }

    func testDecimalWeightsStayExactInGrams() {
        // (32.8 − 17.8) / 2 is just under 7.5 in binary floating
        // point; in grams it is exactly 7500 → 5 + 2.5 per side.
        let result = PlateCalculator.plates(
            target: 32.8, bar: 17.8, inventory: inventory)
        XCTAssertEqual(result.perSide, [5, 2.5])
        XCTAssertEqual(result.achieved, 32.8)
    }

    func testAbsurdInventoryEntriesDoNotTrap() {
        let result = PlateCalculator.plates(
            target: 60, bar: 20, inventory: [1e30, 10])
        XCTAssertEqual(result.perSide, [10, 10])
        XCTAssertEqual(result.achieved, 60)
        XCTAssertEqual(PlateCalculator.parseInventory("1e30, 10"), [10])
    }

    func testCustomBarAndUnsortedInventory() {
        // 15 kg technique bar: 60 kg = 15 + 2 × 22.5, plates unsorted.
        let result = PlateCalculator.plates(
            target: 60, bar: 15, inventory: [2.5, 25, 10])
        XCTAssertEqual(result.perSide, [10, 10, 2.5])
        XCTAssertEqual(result.achieved, 60)
    }

    func testEmptyInventoryAchievesOnlyTheBar() {
        let result = PlateCalculator.plates(target: 100, bar: 20, inventory: [])
        XCTAssertTrue(result.perSide.isEmpty)
        XCTAssertEqual(result.achieved, 20)
    }

    func testInventoryTextRoundTrip() {
        XCTAssertEqual(
            PlateCalculator.defaultInventoryText, "25, 20, 15, 10, 5, 2.5, 1.25")
        XCTAssertEqual(
            PlateCalculator.parseInventory("10, 25  5; junk, -2.5, 0"),
            [25, 10, 5])
        XCTAssertEqual(
            PlateCalculator.formatInventory([2.5, 25, 10]), "25, 10, 2.5")
    }

    func testFormatWeightUsesGramPrecision() {
        XCTAssertEqual(PlateCalculator.formatWeight(60), "60")
        XCTAssertEqual(PlateCalculator.formatWeight(2.5), "2.5")
        XCTAssertEqual(PlateCalculator.formatWeight(0.125), "0.125")
    }

    func testParseBar() {
        XCTAssertEqual(PlateCalculator.parseBar("20"), 20)
        XCTAssertEqual(PlateCalculator.parseBar(" 15,5 "), 15.5)
        XCTAssertNil(PlateCalculator.parseBar(""))
        XCTAssertNil(PlateCalculator.parseBar("0"))
        XCTAssertNil(PlateCalculator.parseBar("-20"))
        XCTAssertNil(PlateCalculator.parseBar("heavy"))
    }
}
