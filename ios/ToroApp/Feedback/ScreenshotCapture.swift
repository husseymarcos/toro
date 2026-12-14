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

    /// JPEG of the main window, compressed (and shrunk, if
    /// needed) to at most `maxBytes`. Returns `nil` when no
    /// window can be captured or even the smallest encoding is
    /// too large; the sheet then offers feedback without a
    /// screenshot.
    ///
    /// Windows are tried largest-first, skipping empty ones: a
    /// zero-bounds auxiliary window (e.g. a keyboard-accessory
    /// host) can be the key window on newer OSes, and capturing
    /// it yields a zero-size image whose JPEG is always nil —
    /// which silently dropped the screenshot offer in CI for
    /// the readiness card's keyboard toolbar (#30). Each window
    /// gets `drawHierarchy` (with and without forced screen
    /// updates) and a `layer.render` fallback; blank results
    /// (drawHierarchy declined) are skipped.
    static func captureJPEGData() -> Data? {
        for window in candidateWindows() {
            for afterScreenUpdates in [true, false] {
                let renderer = UIGraphicsImageRenderer(bounds: window.bounds)
                let image = renderer.image { _ in
                    window.drawHierarchy(
                        in: window.bounds, afterScreenUpdates: afterScreenUpdates)
                }
                if !isBlank(image), let data = jpegData(fitting: image) {
                    return data
                }
            }
            let renderer = UIGraphicsImageRenderer(bounds: window.bounds)
            let image = renderer.image { context in
                window.layer.render(in: context.cgContext)
            }
            if !isBlank(image), let data = jpegData(fitting: image) {
                return data
            }
        }
        return nil
    }

    /// Non-empty windows, largest first (the main scene window
    /// dwarfs any accessory/tooling window).
    private static func candidateWindows() -> [UIWindow] {
        let scenes = UIApplication.shared.connectedScenes
            .compactMap { $0 as? UIWindowScene }
        return scenes.flatMap(\.windows)
            .filter { !$0.bounds.isEmpty }
            .sorted {
                $0.bounds.width * $0.bounds.height
                    > $1.bounds.width * $1.bounds.height
            }
    }

    /// Whether the image is fully transparent (drawHierarchy
    /// declined to render), sampled down to a single pixel.
    private static func isBlank(_ image: UIImage) -> Bool {
        guard image.size.width > 0, image.size.height > 0 else { return true }
        let renderer = UIGraphicsImageRenderer(size: CGSize(width: 1, height: 1))
        let pixel = renderer.image { _ in
            image.draw(in: CGRect(x: 0, y: 0, width: 1, height: 1))
        }
        guard let data = pixel.cgImage?.dataProvider?.data,
              let bytes = CFDataGetBytePtr(data), CFDataGetLength(data) >= 4
        else { return false }
        return bytes[3] == 0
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
