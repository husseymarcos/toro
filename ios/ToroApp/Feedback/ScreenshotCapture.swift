import UIKit

/// Captures the screen behind the feedback sheet (issue #53) as
/// JPEG data that fits the backend screenshot limit of 5 MiB
/// (`POST /api/feedback-items/{id}/screenshot`).
///
/// Capture must happen *before* the sheet presents, while the
/// reported screen is still on display; callers invoke this from
/// the button/shake action and hand the result to the sheet.
@MainActor
enum ScreenshotCapture {
    /// Backend limit: 5 MiB (5120 KB in the server validation).
    static let maxBytes = 5_242_880

    /// JPEG of the current key window, compressed (and shrunk, if
    /// needed) to at most `maxBytes`. Returns `nil` when no window
    /// can be captured or even the smallest encoding is too large;
    /// the sheet then offers feedback without a screenshot.
    static func captureJPEGData() -> Data? {
        guard let window = keyWindow() else { return nil }
        let renderer = UIGraphicsImageRenderer(bounds: window.bounds)
        let image = renderer.image { _ in
            window.drawHierarchy(in: window.bounds, afterScreenUpdates: true)
        }
        return jpegData(fitting: image)
    }

    private static func keyWindow() -> UIWindow? {
        let scenes = UIApplication.shared.connectedScenes
            .compactMap { $0 as? UIWindowScene }
        return scenes.flatMap(\.windows).first { $0.isKeyWindow }
            ?? scenes.first?.windows.first
    }

    private static func jpegData(fitting image: UIImage) -> Data? {
        for quality in [0.7, 0.5, 0.35] {
            if let data = image.jpegData(compressionQuality: quality),
               data.count <= maxBytes {
                return data
            }
        }
        // Still too large (dense photo-like screens): shrink the
        // longest side and retry at the lowest quality.
        for longestSide in [1600, 1170, 828] as [CGFloat] {
            guard let scaled = scaled(image, longestSide: longestSide) else {
                continue
            }
            if let data = scaled.jpegData(compressionQuality: 0.35),
               data.count <= maxBytes {
                return data
            }
        }
        return nil
    }

    private static func scaled(
        _ image: UIImage, longestSide: CGFloat
    ) -> UIImage? {
        let longest = max(image.size.width, image.size.height)
        guard longest > longestSide else { return image }
        let factor = longestSide / longest
        let size = CGSize(
            width: image.size.width * factor,
            height: image.size.height * factor
        )
        let renderer = UIGraphicsImageRenderer(size: size)
        return renderer.image { _ in
            image.draw(in: CGRect(origin: .zero, size: size))
        }
    }
}
