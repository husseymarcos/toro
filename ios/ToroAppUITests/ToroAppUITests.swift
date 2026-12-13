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

    private func capture(_ app: XCUIApplication, named name: String) {
        let attachment = XCTAttachment(screenshot: app.screenshot())
        attachment.name = name
        attachment.lifetime = .keepAlways
        add(attachment)
    }
}
