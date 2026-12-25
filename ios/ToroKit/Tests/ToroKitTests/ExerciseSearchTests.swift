import XCTest
import ToroKit

final class ExerciseSearchTests: XCTestCase {
    private let library = [
        ("Close-Grip Barbell Bench Press", "Triceps"),
        ("Bench Press with Chains", "Triceps"),
        ("Dips", "Chest"),
        ("Pull-Up", "Lats"),
        ("Elevación lateral", "Shoulders"),
    ]

    private func search(_ query: String) -> [String] {
        ExerciseSearch.results(library, query: query, name: \.0, muscle: \.1).map(\.0)
    }

    func testBlankQueryKeepsEverythingInOrder() {
        XCTAssertEqual(search("  "), library.map(\.0))
    }

    func testNamesStartingWithTheQueryComeFirst() {
        XCTAssertEqual(
            search("bench press"),
            ["Bench Press with Chains", "Close-Grip Barbell Bench Press"])
    }

    func testWordsMatchInAnyOrder() {
        XCTAssertEqual(search("bench close"), ["Close-Grip Barbell Bench Press"])
    }

    func testNameMatchesComeBeforeMuscleMatches() {
        XCTAssertEqual(search("chest"), ["Dips"])
        XCTAssertEqual(search("press triceps").count, 2)
    }

    func testIgnoresCaseAccentsAndPunctuation() {
        XCTAssertEqual(search("PULL UP"), ["Pull-Up"])
        XCTAssertEqual(search("elevacion"), ["Elevación lateral"])
    }

    func testNoMatch() {
        XCTAssertEqual(search("zercher"), [])
    }
}
