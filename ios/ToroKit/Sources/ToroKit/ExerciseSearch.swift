import Foundation

/// Matches exercises against what someone types in the exercise
/// picker. Every typed word has to appear in the name or the muscle,
/// in any order, ignoring case, accents and punctuation.
public enum ExerciseSearch {
    /// Names starting with the query come first, then other name
    /// matches, then muscle-only matches. Order is otherwise kept.
    public static func results<Item>(
        _ items: [Item], query: String,
        name: (Item) -> String, muscle: (Item) -> String
    ) -> [Item] {
        let needle = normalized(query)
        guard !needle.isEmpty else { return items }
        let words = needle.split(separator: " ")
        var ranked: [[Item]] = [[], [], []]
        for item in items {
            let itemName = normalized(name(item))
            if itemName.hasPrefix(needle) {
                ranked[0].append(item)
            } else if words.allSatisfy({ itemName.contains($0) }) {
                ranked[1].append(item)
            } else {
                let both = itemName + " " + normalized(muscle(item))
                if words.allSatisfy({ both.contains($0) }) { ranked[2].append(item) }
            }
        }
        return ranked.flatMap { $0 }
    }

    private static func normalized(_ text: String) -> String {
        text.folding(options: [.caseInsensitive, .diacriticInsensitive], locale: nil)
            .split { !$0.isLetter && !$0.isNumber }
            .joined(separator: " ")
    }
}
