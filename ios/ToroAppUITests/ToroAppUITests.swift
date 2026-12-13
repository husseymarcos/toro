import XCTest

/// Walks every tab in the shell and attaches one keepAlways screenshot per
/// tab. These attachments are the screenshot evidence for the tab shell.
final class ToroAppUITests: XCTestCase {
    func testCapturesEachTab() {
        let app = XCUIApplication()
        app.launch()

        let today = app.tabBars.buttons["Today"]
        XCTAssertTrue(today.waitForExistence(timeout: 10))
        capture(app, named: "today")

        for name in ["Plan", "Progress", "Settings"] {
            let tab = app.tabBars.buttons[name]
            XCTAssertTrue(tab.waitForExistence(timeout: 5))
            tab.tap()
            capture(app, named: name.lowercased())
        }
    }

    /// The persistent button opens the sheet with the screen behind
    /// it captured (screenshot toggle present), and submitting
    /// saves + dismisses (offline with no server configured, the
    /// item waits in the outbox — see FeedbackSyncTests).
    func testFeedbackSheetCapturesScreenshotAndSubmits() {
        let app = XCUIApplication()
        app.launch()

        let button = app.buttons["feedback-button"]
        XCTAssertTrue(button.waitForExistence(timeout: 10))
        button.tap()

        let message = app.textViews["feedback-message"]
        XCTAssertTrue(message.waitForExistence(timeout: 5))
        XCTAssertTrue(
            app.switches["feedback-screenshot-toggle"].waitForExistence(timeout: 5),
            "Screenshot of the screen behind the sheet should be offered"
        )
        XCTAssertTrue(app.buttons["feedback-category-bug"].exists)
        XCTAssertTrue(app.buttons["feedback-category-ux"].exists)
        XCTAssertTrue(app.buttons["feedback-category-idea"].exists)
        XCTAssertTrue(app.buttons["feedback-category-coach"].exists)

        message.tap()
        message.typeText("Rest timer froze during set 3")
        capture(app, named: "feedback-sheet")

        let submit = app.buttons["feedback-submit"]
        XCTAssertTrue(submit.waitForExistence(timeout: 5))
        submit.tap()
        let dismissed = expectation(
            for: NSPredicate(format: "exists == false"),
            evaluatedWith: submit
        )
        wait(for: [dismissed], timeout: 10)
        capture(app, named: "today-after-feedback")
    }

    // No shake UI test: XCUITest has no motion-event API
    // (`XCUIDevice` exposes no shake in current SDKs). The shake
    // detector and the button above call the same
    // `presentFeedback()` path this test proves; shake delivery
    // itself is the first-responder `motionEnded` in
    // ShakeDetector.swift.

    private func capture(_ app: XCUIApplication, named name: String) {
        let attachment = XCTAttachment(screenshot: app.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
