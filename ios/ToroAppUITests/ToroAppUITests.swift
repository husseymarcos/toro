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

    /// #44: with the demo run seeded, walk Plan → run detail →
    /// builder and attach one keepAlways screenshot per screen.
    func testRunViewerAndBuilderScreenshots() {
        let app = XCUIApplication()
        app.launchArguments = ["--seed-demo-run"]
        app.launch()

        let plan = app.tabBars.buttons["Plan"]
        XCTAssertTrue(plan.waitForExistence(timeout: 10))
        plan.tap()

        let runRow = app.staticTexts["Interval Builder"]
        XCTAssertTrue(runRow.waitForExistence(timeout: 10))
        settle()
        capture(app, named: "run-plan")
        runRow.tap()

        let edit = app.navigationBars.buttons["Edit"]
        XCTAssertTrue(edit.waitForExistence(timeout: 10))
        settle()
        capture(app, named: "run-detail")

        edit.tap()
        let save = app.navigationBars.buttons["Save"]
        XCTAssertTrue(save.waitForExistence(timeout: 10))
        settle(seconds: 6)
        capture(app, named: "run-builder")
    }

    /// #45: the simulated GPX interval run (`--simulate-gpx-run`)
    /// drives the active-run screen in the simulator — big-numeral
    /// remaining/step while running, then the RPE/shoe ask after the
    /// final step, and Save dismisses back to the tabs.
    func testSimulatedGPXRunCompletesEndToEnd() {
        let app = XCUIApplication()
        app.launchArguments = ["--simulate-gpx-run"]
        app.launch()

        let screen = app.descendants(matching: .any)["active-run-screen"]
        XCTAssertTrue(screen.waitForExistence(timeout: 10))

        let remaining = app.staticTexts["active-run-remaining"]
        XCTAssertTrue(remaining.waitForExistence(timeout: 10))
        XCTAssertTrue(app.staticTexts["active-run-step"].exists)
        settle()
        capture(app, named: "active-run")

        let save = app.buttons["save-run-button"]
        XCTAssertTrue(
            save.waitForExistence(timeout: 30),
            "GPX run should finish and reach the RPE/shoe ask")
        settle()
        capture(app, named: "run-finish-ask")

        save.tap()
        let dismissed = expectation(
            for: NSPredicate(format: "exists == false"),
            evaluatedWith: remaining
        )
        wait(for: [dismissed], timeout: 10)
    }

    /// Screenshots taken mid-push/sheet animation show a half-
    /// transformed view; pause briefly after each transition.
    private func settle(seconds: TimeInterval = 1.2) {
        let settled = expectation(description: "settle")
        DispatchQueue.main.asyncAfter(deadline: .now() + seconds) {
            settled.fulfill()
        }
        wait(for: [settled], timeout: seconds + 5)
    }

    private func capture(_ app: XCUIApplication, named name: String) {
        let attachment = XCTAttachment(screenshot: app.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
