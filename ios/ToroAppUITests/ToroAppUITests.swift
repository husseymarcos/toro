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

    /// Readiness card (#30): the form saves a check-in for today
    /// (bodyweight typed, soreness picked), collapses to the
    /// summary, and Edit reopens the form with the saved values.
    /// Handles a simulator that already holds today's check-in
    /// from an earlier run by going through Edit first.
    func testReadinessCheckinSaveAndEdit() {
        let app = XCUIApplication()
        app.launch()

        let saveButton = app.buttons["readiness.save"]
        let editButton = app.buttons["readiness.edit"]
        if editButton.waitForExistence(timeout: 10) {
            editButton.tap()
        }
        XCTAssertTrue(
            saveButton.waitForExistence(timeout: 10),
            "Readiness form should be showing (fresh or via Edit)")
        XCTAssertTrue(app.steppers["readiness.sleep"].exists)
        capture(app, named: "readiness-form")

        let soreness4 = app.buttons["readiness.soreness.4"]
        XCTAssertTrue(soreness4.exists)
        soreness4.tap()

        let bodyweight = app.textFields["readiness.bodyweight"]
        XCTAssertTrue(bodyweight.exists)
        bodyweight.tap()
        if let current = bodyweight.value as? String,
           !current.isEmpty, current != "kg", !current.hasPrefix("Last") {
            bodyweight.typeText(
                String(repeating: XCUIKeyboardKey.delete.rawValue, count: current.count))
        }
        bodyweight.typeText("81.5")
        app.buttons["readiness.done"].tap()

        let note = app.textFields["readiness.note"]
        XCTAssertTrue(note.exists)
        note.tap()
        note.typeText("Legs heavy")
        app.buttons["readiness.done"].tap()

        app.swipeUp()
        saveButton.tap()

        let savedWeight = app.staticTexts["81.5 kg"]
        XCTAssertTrue(
            savedWeight.waitForExistence(timeout: 10),
            "After saving, the card should collapse to today's summary")
        XCTAssertTrue(app.buttons["readiness.edit"].exists)
        capture(app, named: "readiness-saved")

        app.buttons["readiness.edit"].tap()
        XCTAssertTrue(saveButton.waitForExistence(timeout: 10))
        let reopened = app.textFields["readiness.bodyweight"]
        XCTAssertTrue(reopened.waitForExistence(timeout: 5))
        XCTAssertEqual(
            reopened.value as? String, "81.5",
            "Editing should reopen with the saved bodyweight")
        capture(app, named: "readiness-edit")
    }

    // No shake UI test: XCUITest has no motion-event API
    // (`XCUIDevice` exposes no shake in current SDKs). The shake
    // detector and the button above call the same
    // `presentFeedback()` path this test proves; shake delivery
    // itself is the first-responder `motionEnded` in
    // ShakeDetector.swift.
    ///
    /// Drives the active workout logger (#33) end to end: start an
    /// empty workout from Today (or resume the one a previous run
    /// left active), add a custom exercise, log the first set by
    /// typing weight and reps and tapping done, then finish. Each
    /// stage attaches a keepAlways screenshot as PR evidence.
    func testWorkoutLoggerFlowCapturesScreenshots() {
        let app = XCUIApplication()
        app.launch()

        let resume = app.buttons["resume-workout-button"]
        let startEmpty = app.buttons["start-empty-workout-button"]
        if resume.waitForExistence(timeout: 8), resume.isHittable || scrollsToHittable(app, resume) {
            resume.tap()
        } else {
            XCTAssertTrue(startEmpty.waitForExistence(timeout: 10))
            XCTAssertTrue(scrollsToHittable(app, startEmpty))
            startEmpty.tap()
        }

        let addExercise = app.buttons["add-exercise-button"]
        XCTAssertTrue(addExercise.waitForExistence(timeout: 10))
        capture(app, named: "workout-empty")

        addExercise.tap()
        let nameField = app.textFields["custom-exercise-name"]
        let pickerReady = waitForPickerField(
            app, nameField: nameField, addExercise: addExercise)
        XCTAssertTrue(
            pickerReady, "Picker should present with the custom-exercise field")
        if !pickerReady {
            XCTFail("""
                Picker missing: nameExists=\(nameField.exists) \
                addExists=\(addExercise.exists) addHittable=\(addExercise.isHittable)
                \(app.debugDescription)
                """)
        }
        XCTAssertTrue(scrollsToHittable(app, nameField))
        nameField.tap()
        nameField.typeText("Bench Press")
        tapKeyboardDone(app)
        let create = app.buttons["create-custom-exercise-button"]
        XCTAssertTrue(waitUntilExists(app, create))
        XCTAssertTrue(scrollsToHittable(app, create))
        create.tap()

        let weightField = app.textFields["set-weight-field"].firstMatch
        XCTAssertTrue(weightField.waitForExistence(timeout: 10))
        capture(app, named: "workout-sets")

        XCTAssertTrue(scrollsToHittable(app, weightField))
        if !tapsUntilKeyboard(app, weightField) {
            XCTFail("""
                Weight field never focused: exists=\\(weightField.exists) \
                hittable=\\(weightField.isHittable)
                \\(app.debugDescription)
                """)
        }
        app.typeText("60")
        tapKeyboardDone(app)
        let repsField = app.textFields["set-reps-field"].firstMatch
        XCTAssertTrue(repsField.waitForExistence(timeout: 5))
        if !tapsUntilKeyboard(app, repsField) {
            XCTFail("""
                Reps field never focused: exists=\\(repsField.exists) \
                hittable=\\(repsField.isHittable)
                \\(app.debugDescription)
                """)
        }
        app.typeText("8")
        tapKeyboardDone(app)

        let done = app.buttons["Mark set done"].firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 10))
        XCTAssertTrue(scrollsToHittable(app, done))
        done.tap()
        XCTAssertTrue(
            app.buttons["Undo set done"].firstMatch
                .waitForExistence(timeout: 10),
            "Tapping done must mark the set complete")
        capture(app, named: "workout-logged")

        let finish = app.buttons["Finish workout"]
        XCTAssertTrue(finish.waitForExistence(timeout: 10))
        finish.tap()
        XCTAssertTrue(
            app.buttons["start-empty-workout-button"]
                .waitForExistence(timeout: 10),
            "Finishing must return to Today with no active workout")
    }

    /// Waits for the picker's name field, helping it along
    /// the way a user would: if the sheet did not present (the
    /// Add button is still hittable underneath), tap Add again;
    /// otherwise swipe up so below-the-fold content renders.
    private func waitForPickerField(
        _ app: XCUIApplication, nameField: XCUIElement,
        addExercise: XCUIElement
    ) -> Bool {
        for _ in 0..<8 {
            if nameField.waitForExistence(timeout: 2) { return true }
            if addExercise.exists && addExercise.isHittable {
                addExercise.tap()
            } else {
                app.swipeUp()
            }
        }
        return nameField.exists
    }

    /// Waits for an element to exist, swiping up between polls so
    /// scroll-view content below the fold gets rendered.
    private func waitUntilExists(
        _ app: XCUIApplication, _ element: XCUIElement
    ) -> Bool {
        for _ in 0..<6 {
            if element.waitForExistence(timeout: 2) { return true }
            app.swipeUp()
        }
        return element.exists
    }

    /// Swipes the frontmost scroll view until the element is
    /// hittable. Elements below the fold need swipe-up; elements
    /// left above the fold (the done button after keyboard-driven
    /// scrolling on a short window) need swipe-down, so try up
    /// first, then down, then up again.
    private func scrollsToHittable(
        _ app: XCUIApplication, _ element: XCUIElement
    ) -> Bool {
        if element.isHittable { return true }
        for _ in 0..<6 {
            app.swipeUp()
            if element.isHittable { return true }
        }
        for _ in 0..<10 {
            app.swipeDown()
            if element.isHittable { return true }
        }
        for _ in 0..<4 {
            app.swipeUp()
            if element.isHittable { return true }
        }
        return element.isHittable
    }

    /// Waits until the element exists, is hittable, and its frame
    /// stopped moving. On slow CI the picker pop transition (and
    /// the relayout after it) runs for seconds; interacting during
    /// it taps stale coordinates and the element can briefly leave
    /// the accessibility tree. Property polls (exists, isHittable,
    /// frame) do not record failures the way actions do.
    private func waitsUntilStable(
        _ element: XCUIElement, timeout: TimeInterval = 10
    ) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        var lastFrame = CGRect.null
        while Date() < deadline {
            if element.exists, element.isHittable {
                let frame = element.frame
                if frame == lastFrame, !frame.isNull, frame != .zero {
                    return true
                }
                lastFrame = frame
            } else {
                lastFrame = .null
            }
            Thread.sleep(forTimeInterval: 0.4)
        }
        return false
    }

    /// Taps a field until the keyboard appears, proving focus.
    /// A tap that lands while the logger scroll view still has
    /// momentum (short CI window, field swiped into view) stops the
    /// scroll instead of focusing, so wait for a stable frame,
    /// tap, and retry.
    private func tapsUntilKeyboard(
        _ app: XCUIApplication, _ element: XCUIElement
    ) -> Bool {
        guard waitsUntilStable(element) else { return false }
        for _ in 0..<3 {
            guard element.waitForExistence(timeout: 3) else { return false }
            element.tap()
            if app.keyboards.firstMatch.waitForExistence(timeout: 6) {
                return true
            }
            Thread.sleep(forTimeInterval: 0.5)
        }
        return false
    }

    /// Taps the keyboard accessory Done button added by the logger
    /// and picker fields. Every set row contributes one (only the
    /// focused row's is hittable), so tap the first hittable match.
    private func tapKeyboardDone(_ app: XCUIApplication) {
        let toolbarDones = app.toolbars.buttons.matching(identifier: "Done")
        if toolbarDones.firstMatch.waitForExistence(timeout: 3) {
            for candidate in toolbarDones.allElementsBoundByIndex
            where candidate.isHittable {
                candidate.tap()
                return
            }
            return
        }
        let buttonDone = app.buttons.matching(identifier: "Done").firstMatch
        if buttonDone.exists {
            buttonDone.tap()
        }
    }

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
