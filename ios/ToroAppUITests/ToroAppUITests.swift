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

    /// Readiness check-in (#30), opened from the trail's first stop:
    /// the form saves today's check-in (bodyweight typed, soreness
    /// picked) and closes; reopening shows the summary, and Edit
    /// reopens the form with the saved values.
    /// Handles a simulator that already holds today's check-in
    /// from an earlier run by going through Edit first.
    func testReadinessCheckinSaveAndEdit() {
        let app = XCUIApplication()
        app.launch()

        let checkinStop = app.buttons["trail-checkin"]
        XCTAssertTrue(checkinStop.waitForExistence(timeout: 10))
        checkinStop.tap()

        let saveButton = app.buttons["readiness.save"]
        let editButton = app.buttons["readiness.edit"]
        if editButton.waitForExistence(timeout: 3) {
            editButton.tap()
        }
        XCTAssertTrue(
            saveButton.waitForExistence(timeout: 10),
            "Readiness form should be showing (fresh or via Edit)")
        XCTAssertTrue(app.sliders["readiness.sleep"].exists)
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

        XCTAssertTrue(scrollsToHittable(app, saveButton))
        saveButton.tap()
        XCTAssertTrue(
            saveButton.waitForNonExistence(timeout: 10),
            "Saving should close the check-in sheet")
        settle()
        capture(app, named: "today-checked-in")
        checkinStop.tap()

        let savedWeight = app.staticTexts["81.5 kg"]
        XCTAssertTrue(
            savedWeight.waitForExistence(timeout: 10),
            "Reopening the stop should show today's summary")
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

        // The + button is always on Today and renders together with
        // Resume, so wait for it. A wait for Resume alone runs out
        // its timeout on every fresh install.
        let resume = app.buttons["resume-workout-button"]
        let startSomething = app.buttons["today-start-button"]
        XCTAssertTrue(startSomething.appears(within: 10))
        if resume.exists {
            XCTAssertTrue(scrollsToHittable(app, resume))
            resume.tap()
        } else {
            startSomething.tap()
            let startEmpty = app.buttons["start-empty-workout-button"]
            XCTAssertTrue(startEmpty.waitForExistence(timeout: 10))
            // The row exists while the sheet is still sliding in;
            // a tap then lands where the row no longer is.
            waitUntilStill(startEmpty)
            startEmpty.tap()
        }

        let addExercise = app.buttons["add-exercise-button"]
        XCTAssertTrue(addExercise.waitForExistence(timeout: 10))
        capture(app, named: "workout-empty")

        addExercise.tap()
        let searchField = app.textFields["exercise-search"]
        let pickerReady = waitForPickerField(
            app, field: searchField, addExercise: addExercise)
        XCTAssertTrue(
            pickerReady, "Picker should present with the search field")
        if !pickerReady {
            XCTFail("""
                Picker missing: searchExists=\(searchField.exists) \
                addExists=\(addExercise.exists) addHittable=\(addExercise.isHittable)
                \(app.debugDescription)
                """)
        }
        if !typesIntoField(app, searchField, "Bench Press") {
            XCTFail("""
                Exercise search rejected typing: value=\(String(describing: searchField.value))
                \(app.debugDescription)
                """)
        }
        tapKeyboardDone(app)
        app.buttons["new-exercise-button"].tap()
        let nameField = app.textFields["custom-exercise-name"]
        XCTAssertTrue(nameField.waitForExistence(timeout: 10))
        XCTAssertEqual(
            nameField.value as? String, "Bench Press",
            "Creating should start from the searched name")
        capture(app, named: "exercise-create")
        let create = app.buttons["create-custom-exercise-button"]
        XCTAssertTrue(waitUntilExists(app, create))
        // No scroll-to-visible assert for the button: XCUI tap
        // auto-scrolls non-hittable elements, and the picker-gone
        // wait below catches a genuinely missed tap.
        create.tap()

        // Wait for the picker pop to fully finish before touching
        // the logger. During the transition the logger's frames
        // are offset and its elements flap in and out of snapshots
        // on slow CI; interacting then taps stale coordinates
        // (and has popped the navigation twice, back to Today).
        XCTAssertTrue(
            app.textFields["custom-exercise-name"]
                .waitForNonExistence(timeout: 15),
            "Picker must finish popping before logging sets")

        let weightField = app.textFields["set-weight-field"].firstMatch
        XCTAssertTrue(weightField.waitForExistence(timeout: 10))
        capture(app, named: "workout-sets")

        XCTAssertTrue(scrollsToHittable(app, weightField))
        if !typesIntoField(app, weightField, "60") {
            XCTFail("""
                Weight field rejected typing: value=\(String(describing: weightField.value)) \
                exists=\(weightField.exists) hittable=\(weightField.isHittable)
                \(app.debugDescription)
                """)
        }
        // Focus reps through the same helper as every other
        // field: Done dismisses the weight keyboard first, then
        // typesIntoField scrolls/focuses/types/verifies. The old
        // Tab-keystroke path lost focus on slow CI simulators
        // (see docs/ios-testing.md).
        tapKeyboardDone(app)
        let repsField = app.textFields["set-reps-field"].firstMatch
        XCTAssertTrue(repsField.appears(within: 5))
        if !typesIntoField(app, repsField, "8") {
            XCTFail("""
                Reps field rejected typing: value=\(String(describing: repsField.value)) \
                exists=\(repsField.exists) hittable=\(repsField.isHittable)
                \(app.debugDescription)
                """)
        }
        tapKeyboardDone(app)

        let done = app.buttons["Mark set done"].firstMatch
        XCTAssertTrue(done.appears(within: 10))
        if !scrollsToHittable(app, done) {
            XCTFail("""
                Done button never became visible: frame=\(done.frame) \
                window=\(windowFrame(app)) hittable=\(done.isHittable)
                \(app.debugDescription)
                """)
        }
        done.tap()
        XCTAssertTrue(
            app.buttons["Undo set done"].firstMatch
                .waitForExistence(timeout: 10),
            "Tapping done must mark the set complete")
        capture(app, named: "workout-logged")

        let finish = app.buttons["Finish workout"]
        XCTAssertTrue(finish.appears(within: 10))
        finish.tap()

        // Finishing replaces the logger with the post-workout
        // summary (#38), computed locally with no server: the
        // first-ever set for this exercise is a PR on every metric.
        let summary = app.descendants(matching: .any)["workout-summary-screen"]
        XCTAssertTrue(
            summary.appears(within: 10),
            "Finishing must open the post-workout summary")
        XCTAssertTrue(
            app.descendants(matching: .any)["workout-summary-prs"]
                .appears(within: 10),
            "A first completed set should show PRs")
        settle()
        capture(app, named: "workout-summary")

        let summaryDone = app.buttons["workout-summary-done"]
        XCTAssertTrue(summaryDone.appears(within: 10))
        summaryDone.tap()
        let dismissed = expectation(
            for: NSPredicate(format: "exists == false"),
            evaluatedWith: summary
        )
        wait(for: [dismissed], timeout: 10)
        XCTAssertTrue(
            startSomething.waitForExistence(timeout: 10),
            "Summary Done must return to Today")
        XCTAssertFalse(
            resume.exists, "No workout should be active after finishing")
        settle(seconds: 2)
        capture(app, named: "today-workout-done")
    }

    /// Waits for the picker's name field, helping it along
    /// the way a user would: if the sheet did not present (the
    /// Add button is still hittable underneath), tap Add again;
    /// otherwise swipe up so below-the-fold content renders.
    private func waitForPickerField(
        _ app: XCUIApplication, field: XCUIElement,
        addExercise: XCUIElement
    ) -> Bool {
        for _ in 0..<8 {
            if field.waitForExistence(timeout: 2) { return true }
            if addExercise.exists && addExercise.isHittable {
                addExercise.tap()
            } else {
                app.swipeUp()
            }
        }
        return field.exists
    }

    /// Waits until an element's frame stops changing between polls.
    private func waitUntilStill(_ element: XCUIElement) {
        var last = CGRect.null
        for _ in 0..<20 {
            let frame = element.frame
            if frame == last { return }
            last = frame
            settle(seconds: 0.3)
        }
    }

    /// Waits for an element to exist, swiping up between polls so
    /// scroll-view content below the fold gets rendered.
    private func waitUntilExists(
        _ app: XCUIApplication, _ element: XCUIElement
    ) -> Bool {
        for _ in 0..<6 {
            if element.appears(within: 2) { return true }
            app.swipeUp()
        }
        return element.exists
    }

    /// Swipes until the element's center is inside the window.
    /// isHittable alone is not enough: an element with a 1pt
    /// sliver inside the window counts as hittable, but a tap
    /// synthesized at its center lands outside the window and
    /// focuses nothing (the picker's name field sits exactly
    /// there on a short window). Center-inside is the right
    /// bar: it also accepts elements flush with the window
    /// edge, which full containment would never reach.
    /// Direction follows the element: below the fold swipes
    /// up, above it swipes down.
    private func scrollsToHittable(
        _ app: XCUIApplication, _ element: XCUIElement
    ) -> Bool {
        let window = windowFrame(app)
        func centerVisible() -> Bool {
            guard element.exists else { return false }
            let frame = element.frame
            guard !frame.isNull, frame != .zero else { return false }
            // Element frames are window-local (origin at the
            // window's top-left); compare against the height.
            return frame.midY >= 0 && frame.midY <= window.height
        }
        // Swipes (not coordinate drags): a drag starting on a
        // full-width row button never scrolls, while a swipe
        // flings the scroll view regardless of the start point.
        // Poll between swipes at settled offsets (top/bottom);
        // every target here sits near a content extreme, so a
        // settled position always lands it inside the window.
        for _ in 0..<12 {
            if centerVisible() { return true }
            // Re-check existence immediately before reading the
            // frame: reading it on a vanished element records a
            // snapshot failure instead of returning a null rect.
            guard element.exists else {
                app.swipeUp()
                settle(seconds: 0.4)
                continue
            }
            let frame = element.frame
            if frame.isNull || frame == .zero || frame.midY > window.height / 2 {
                app.swipeUp()
            } else {
                app.swipeDown()
            }
            settle(seconds: 0.4)
        }
        return centerVisible()
    }

    /// Scrolls until the element is hittable with its center
    /// inside the window. Hittable is the criterion that matters
    /// for a synthesized tap: a field covered by the keyboard
    /// (previous field still focused) reports hittable=false
    /// even though its AX frame is inside the window, and a tap
    /// there hits keyboard keys. Swiping toward the element
    /// scrolls it clear of the keyboard; swiping down with the
    /// keyboard up dismisses it interactively instead — either
    /// way the field becomes tappable.
    private func scrollsUntilHittable(
        _ app: XCUIApplication, _ element: XCUIElement
    ) -> Bool {
        let window = windowFrame(app)
        for _ in 0..<12 {
            guard element.exists else {
                app.swipeUp()
                settle(seconds: 0.4)
                continue
            }
            let frame = element.frame
            let centerInside = !frame.isNull && frame != .zero
                && frame.midY >= 0 && frame.midY <= window.height
            if centerInside, element.isHittable { return true }
            if frame.isNull || frame == .zero
                || frame.midY > window.height / 2 {
                app.swipeUp()
            } else {
                app.swipeDown()
            }
            settle(seconds: 0.4)
        }
        return false
    }

    /// Focuses a field, types, and verifies the text landed.
    /// A bare synthesized tap does not always focus this
    /// scroll-view field on the CI simulator (iOS 26), and
    /// element.typeText does not focus either (it fails with
    /// 'no keyboard focus' and records a hard error). So scroll
    /// until hittable, tap (then press on retry), poll for the
    /// keyboard by property access (which records no failures),
    /// type through the app, and verify the value landed.
    private func typesIntoField(
        _ app: XCUIApplication, _ element: XCUIElement, _ text: String
    ) -> Bool {
        for attempt in 0..<3 {
            guard scrollsUntilHittable(app, element) else { continue }
            if attempt == 1 {
                element.press(forDuration: 0.5)
            } else {
                element.tap()
            }
            let focused = app.keyboards.firstMatch
                .appears(within: 4)
            // No element.typeText fallback: it does not focus
            // either, and its synth failure records a hard error.
            guard focused else { continue }
            app.typeText(text)
            // Tolerant check: synthesized keystrokes occasionally
            // land twice ('6060'); the flow only needs the typed
            // value present in this field, not exact equality.
            // A mismatch usually means the keystrokes landed in
            // the previously focused field (the keyboard was
            // already up, so its presence proved nothing about
            // this field); retry the whole attempt instead of
            // giving up.
            let landedExpectation = expectation(
                for: NSPredicate(format: "value ENDSWITH %@", text),
                evaluatedWith: element
            )
            if XCTWaiter().wait(for: [landedExpectation], timeout: 5) == .completed {
                return true
            }
        }
        return false
    }

    /// The main window's frame in screen coordinates (element
    /// frames use the same space). app.frame is not usable here:
    /// its origin sits at zero while element frames are offset
    /// by the status-bar area, skewing every comparison.
    private func windowFrame(_ app: XCUIApplication) -> CGRect {
        let window = app.windows.firstMatch
        return window.exists ? window.frame : app.frame
    }

    /// Taps the keyboard accessory Done button. Every row
    /// contributes a Done item; only the focused row's is
    /// hittable. Resolving a hidden zero-frame item records a
    /// hittability failure, and those items are present while
    /// the accessory bar is still animating in — so first wait
    /// for the keyboard frame to settle (polling the keyboard
    /// element itself is always safe), then scan and tap the
    /// first hittable candidate, by which point only the
    /// visible item remains to resolve.
    private func tapKeyboardDone(_ app: XCUIApplication) {
        let keyboard = app.keyboards.firstMatch
        guard keyboard.appears(within: 5) else { return }
        let deadline = Date().addingTimeInterval(8)
        var lastFrame = CGRect.null
        var stablePolls = 0
        while Date() < deadline, stablePolls < 2 {
            let frame = keyboard.frame
            if !frame.isNull, frame != .zero, frame == lastFrame {
                stablePolls += 1
            } else {
                stablePolls = 0
                lastFrame = frame
            }
            settle(seconds: 0.3)
        }
        let dones = app.toolbars.buttons.matching(identifier: "Done")
        for candidate in dones.allElementsBoundByIndex
        where candidate.isHittable {
            candidate.tap()
            return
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

        // Cold CI simulators can take well over 10 s to start
        // recording the simulated feed; poll like the save wait.
        let remaining = app.staticTexts["active-run-remaining"]
        XCTAssertTrue(remaining.waitForExistence(timeout: 30))
        XCTAssertTrue(
            app.staticTexts["active-run-step"].waitForExistence(timeout: 10))
        settle()
        capture(app, named: "active-run")

        // Green CI runs have needed up to 23 s here.
        let save = app.buttons["save-run-button"]
        XCTAssertTrue(
            save.waitForExistence(timeout: 60),
            "GPX run should finish and reach the RPE/shoe ask")
        settle()
        capture(app, named: "run-finish-ask")

        save.tap()
        // Saving lands on the stored post-run review (#46), not a
        // dismissal back to the tabs.
        let review = app.descendants(matching: .any)["run-review-screen"]
        XCTAssertTrue(
            review.waitForExistence(timeout: 10),
            "saving should open the post-run review")
        settle()
        capture(app, named: "run-review-after-save")

        app.buttons["run-review-done"].tap()
        let dismissed = expectation(
            for: NSPredicate(format: "exists == false"),
            evaluatedWith: review
        )
        wait(for: [dismissed], timeout: 10)
    }

    /// #46: with the completed demo run seeded, Progress lists it
    /// and its review shows the route map, splits, and the
    /// target-vs-actual step table — all from local rows.
    func testRunReviewFromSeededRun() {
        let app = XCUIApplication()
        app.launchArguments = ["--seed-review-run"]
        app.launch()

        let progress = app.tabBars.buttons["Progress"]
        XCTAssertTrue(progress.waitForExistence(timeout: 10))
        progress.tap()

        // Scoped by id: the same seeded title also sits in the
        // Today tab's completed card, alive in the tab hierarchy.
        let runRow = app.descendants(matching: .any)[
            "recent-run-00000000-0000-4000-8000-000000000046"]
        XCTAssertTrue(runRow.waitForExistence(timeout: 10))
        settle()
        capture(app, named: "progress-recent-runs")
        runRow.tap()

        let review = app.descendants(matching: .any)["run-review-screen"]
        XCTAssertTrue(review.waitForExistence(timeout: 10))
        XCTAssertTrue(
            app.descendants(matching: .any)["run-review-map"].waitForExistence(timeout: 10),
            "route map should render from the stored polyline")
        settle(seconds: 2)
        capture(app, named: "run-review")

        // Step rows enter the accessibility tree only once
        // scrolled into view (and leave it above the viewport),
        // so poll after each swipe and stop at the first sight.
        // Asserted by label: the interval row must show its
        // target range beside the actual pace from the fixture.
        let intervalRow = app.staticTexts["2. Interval · 400 m"]
        var foundStepRow = false
        for _ in 0..<4 where !foundStepRow {
            app.swipeUp()
            settle()
            foundStepRow = intervalRow.waitForExistence(timeout: 2)
        }
        XCTAssertTrue(foundStepRow, "step table should show target vs actual rows")
        XCTAssertTrue(app.staticTexts["Actual 4:10/km"].exists)
        capture(app, named: "run-review-steps")
    }

    /// Screenshots taken mid-push/sheet animation show a half-
    /// transformed view; pause briefly after each transition.
    /// The polling helpers also reuse this between condition
    /// re-checks — it is a pause, never the synchronization
    /// itself (fixed-sleep sync is banned here, see
    /// docs/ios-testing.md).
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

private extension XCUIElement {
    /// `waitForExistence` that returns at once for an element
    /// already on screen. The framework version first checks after
    /// a full second. Keep that version right before a screenshot,
    /// where the pause lets a transition finish.
    func appears(within timeout: TimeInterval) -> Bool {
        exists || waitForExistence(timeout: timeout)
    }
}
