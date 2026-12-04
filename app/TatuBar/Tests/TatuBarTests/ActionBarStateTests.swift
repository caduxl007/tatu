import XCTest
@testable import TatuBar

/// The bar's state machine decides when the confirm button exists.
/// It was the app's safety-critical piece with no tests at all.
@MainActor
final class ActionBarStateTests: XCTestCase {
    var now = Date(timeIntervalSince1970: 1_800_000_000)
    func store(_ r: FakeRunner = FakeRunner()) -> TatuStore { TatuStore(runner: r, clock: { [unowned self] in self.now }) }

    func testNoPreviewNeverConfirms() {
        let bar = store().actionBar(.caches, itemCount: 0)
        XCTAssertFalse(bar.confirms)
        XCTAssertFalse(bar.model.primaryEnabled)
    }

    func testFreshPreviewConfirmsWithAmountAndPermanentTint() async {
        let s = store()
        await s.refresh(.caches)
        let bar = s.actionBar(.caches, itemCount: 3)
        XCTAssertTrue(bar.confirms)
        XCTAssertTrue(bar.model.primaryEnabled)
        XCTAssertTrue(bar.model.primary.hasPrefix("Clean "), bar.model.primary)
        XCTAssertEqual(bar.model.confirmDetail, "Skips the Trash")
    }

    func testStalePreviewOnlyOffersRefresh() async {
        let s = store()
        await s.refresh(.caches)
        now = now.addingTimeInterval(TatuStore.actionMaxAge + 1)
        let bar = s.actionBar(.caches, itemCount: 3)
        XCTAssertFalse(bar.confirms)
        XCTAssertEqual(bar.model.primary, "Refresh preview")
    }

    func testErrorOffersRetryNotConfirm() async {
        let r = FakeRunner()
        r.fail["clean"] = "error: unreadable whitelist"
        let s = store(r)
        await s.refresh(.caches)
        let bar = s.actionBar(.caches, itemCount: 0)
        XCTAssertFalse(bar.confirms)
        XCTAssertEqual(bar.model.primary, "Try again")
    }

    func testOrphansAreReversibleWording() async {
        let s = store()
        await s.refresh(.orphans)
        let bar = s.actionBar(.orphans, itemCount: 3)
        XCTAssertTrue(bar.confirms)
        XCTAssertEqual(bar.model.confirmTitle, "Move 3 items?")
        XCTAssertEqual(bar.model.confirmDetail, "They go to the Trash")
    }
}

/// `doneMessage` reads the REAL output of `--yes` (fixtures generated with the CLI in a
/// temporary HOME) — before, there were only dry-run fixtures.
@MainActor
final class DoneMessageTests: XCTestCase {
    func testMessagesFromRealYesOutput() throws {
        XCTAssertEqual(TatuStore.doneMessage(.caches, try fixture("clean-yes")), "\(Fmt.bytes(4096)) freed")
        XCTAssertEqual(TatuStore.doneMessage(.projects, try fixture("purge-yes")), "\(Fmt.bytes(2048)) freed")
        XCTAssertEqual(TatuStore.doneMessage(.orphans, try fixture("orphans-yes")), "\(Fmt.bytes(1024)) in the Trash")
    }
}
