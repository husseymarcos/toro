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
    /// it yields a zero-size image whose JPEG is always nil.
    /// Per window, capture tries `snapshotView` (composited by
    /// the window server, the reliable path for SwiftUI trees
    /// on newer OSes where `drawHierarchy` can come back blank),
    /// then `drawHierarchy`, then a `layer.render` fallback.
    /// The first non-blank JPEG wins; if every attempt renders
    /// blank (some simulator/OS combinations do that), the
    /// first JPEG produced is returned anyway rather than no
    /// screenshot at all — the sheet's toggle lets the user
    /// drop it.
    static func captureJPEGData() -> Data? {
        var fallback: Data?
        for window in candidateWindows() {
            for image in captureAttempts(for: window) {
                guard let data = jpegData(fitting: image) else { continue }
                if !isBlank(image) { return data }
                if fallback == nil { fallback = data }
            }
        }
        return fallback
    }

    /// One capture attempt per technique, in preference order.
    private static func captureAttempts(for window: UIWindow) -> [UIImage] {
        var images: [UIImage] = []
        if let snapshot = window.snapshotView(afterScreenUpdates: true) {
            let renderer = UIGraphicsImageRenderer(bounds: snapshot.bounds)
            images.append(renderer.image { _ in
                snapshot.drawHierarchy(
                    in: snapshot.bounds, afterScreenUpdates: false)
            })
        }
        for afterScreenUpdates in [true, false] {
            let renderer = UIGraphicsImageRenderer(bounds: window.bounds)
            images.append(renderer.image { _ in
                window.drawHierarchy(
                    in: window.bounds, afterScreenUpdates: afterScreenUpdates)
            })
        }
        let renderer = UIGraphicsImageRenderer(bounds: window.bounds)
        images.append(renderer.image { context in
            window.layer.render(in: context.cgContext)
        })
        return images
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

    /// Whether the image is fully transparent (the capture
    /// method declined to render). Samples the centre pixel
    /// into an explicit 1x1 RGBA bitmap at 1:1 scale —
    /// minifying the whole image into 1x1 to sample it is
    /// not reliable across OS versions.
    private static func isBlank(_ image: UIImage) -> Bool {
        guard image.size.width > 0, image.size.height > 0,
              let cgImage = image.cgImage,
              cgImage.width > 0, cgImage.height > 0
        else { return true }
        var pixel = [UInt8](repeating: 0, count: 4)
        let colorSpace = CGColorSpaceCreateDeviceRGB()
        guard let context = CGContext(
            data: &pixel, width: 1, height: 1, bitsPerComponent: 8,
            bytesPerRow: 4, space: colorSpace,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        else { return false }
        context.translateBy(
            x: -CGFloat(cgImage.width / 2),
            y: -CGFloat(cgImage.height / 2))
        context.draw(
            cgImage,
            in: CGRect(
                x: 0, y: 0,
                width: cgImage.width, height: cgImage.height))
        return pixel[3] == 0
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
