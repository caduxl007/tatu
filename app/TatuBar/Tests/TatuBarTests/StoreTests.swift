import XCTest
@testable import TatuBar

/// Fake runner: answers per command with fixtures and records the calls.
final class FakeRunner: TatuRunning, @unchecked Sendable {
    var calls: [[String]] = []
    var fail: [String: String] = [:] // subcommand → stderr
    var delayByAge: [String: UInt64] = [:] // --older-than value → nanoseconds
    var delayYes: UInt64 = 0 // delay of the actions (--yes)
    let lock = NSLock()

    func run(_ args: [String], timeout: TimeInterval) async -> Result<Data, TatuError> {
        lock.withLock { calls.append(args) }
        if args.contains("--yes"), delayYes > 0 {
            try? await Task.sleep(nanoseconds: delayYes)
        } else if let i = args.firstIndex(of: "--older-than"), i + 1 < args.count,
           let d = delayByAge[args[i + 1]] {
            try? await Task.sleep(nanoseconds: d)
        }
        if let msg = fail[args[0]] { return .failure(.failed(status: 1, stderr: msg)) }
        let name: String
        switch args.first {
        case "clean": name = "clean"
        case "purge": name = "purge"
        case "uninstall": name = "orphans"
        case "history": name = "history"
        default: name = "status"
        }
        return .success(try! fixture(name))
    }

    func count(_ args: [String]) -> Int { lock.withLock { calls.filter { $0 == args }.count } }
    var anyYes: Bool { lock.withLock { calls.contains { $0.contains("--yes") } } }
}

@MainActor
final class StoreTests: XCTestCase {
    var now = Date(timeIntervalSince1970: 1_800_000_000)

    func makeStore(_ r: FakeRunner) -> TatuStore {
        TatuStore(runner: r, clock: { [unowned self] in self.now })
    }

    func testRefreshStaleScansEachSectionOnceConcurrently() async {
        let r = FakeRunner()
        let store = makeStore(r)
        await store.refreshStale()
        await store.refreshStale() // fresh: does not rescan
        XCTAssertEqual(r.count(["clean", "--dry-run", "--json"]), 1)
        XCTAssertEqual(r.count(["purge", "--dry-run", "--json", "--older-than", "7d"]), 1)
        XCTAssertEqual(r.count(["uninstall", "--leftovers", "--dry-run", "--json"]), 1)
        XCTAssertEqual(r.count(["status", "--json"]), 2) // disk is cheap: always
        XCTAssertNotNil(store.caches.value)
        XCTAssertGreaterThan(store.reclaimable, 0)

        now = now.addingTimeInterval(TatuStore.staleAfter + 1)
        await store.refreshStale()
        XCTAssertEqual(r.count(["clean", "--dry-run", "--json"]), 2)
    }

    /// Safety (ADR-018): the app only passes --yes with a FRESH preview.
    func testPerformRefusesWithoutFreshPreview() async {
        let r = FakeRunner()
        let store = makeStore(r)
        XCTAssertFalse(store.canAct(.caches))
        await store.perform(.caches) // no preview at all
        XCTAssertFalse(r.anyYes)

        await store.refresh(.caches)
        XCTAssertTrue(store.canAct(.caches))
        now = now.addingTimeInterval(TatuStore.actionMaxAge + 1)
        XCTAssertFalse(store.canAct(.caches))
        await store.perform(.caches) // stale preview
        XCTAssertFalse(r.anyYes)
    }

    func testPerformRunsActionThenRefreshesPreview() async {
        let r = FakeRunner()
        let store = makeStore(r)
        await store.refresh(.projects)
        await store.perform(.projects)
        XCTAssertEqual(r.count(["purge", "--yes", "--json", "--older-than", "7d"]), 1)
        XCTAssertEqual(r.count(["purge", "--dry-run", "--json", "--older-than", "7d"]), 2)
        guard case .done(.projects, _) = store.outcome else {
            return XCTFail("outcome = \(String(describing: store.outcome))")
        }
    }

    func testOrphansActionArgs() async {
        let r = FakeRunner()
        let store = makeStore(r)
        await store.refresh(.orphans)
        await store.perform(.orphans)
        XCTAssertEqual(r.count(["uninstall", "--leftovers", "--yes", "--json"]), 1)
    }

    func testPurgeAgeChangesArgsAndInvalidatesPreview() async {
        let r = FakeRunner()
        let store = makeStore(r)
        await store.refresh(.projects)
        await store.setPurgeAge(.month)
        XCTAssertEqual(r.count(["purge", "--dry-run", "--json", "--older-than", "30d"]), 1)
    }

    func testFailureShowsCLIReason() async {
        let r = FakeRunner()
        r.fail["purge"] = "unsafe purge root: root \"~\": …\n"
        let store = makeStore(r)
        await store.refresh(.projects)
        XCTAssertNil(store.projects.value)
        XCTAssertEqual(store.projects.error, "unsafe purge root: root \"~\": …")
        XCTAssertFalse(store.canAct(.projects))
    }
}

/// Previews persist between runs: the UI paints right away, but a preview from
/// disk is STALE — it rescans and does not enable action (ADR-018).
@MainActor
final class PreviewCacheTests: XCTestCase {
    func testPersistedPreviewPaintsButNeverAuthorizesAction() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        var now = Date(timeIntervalSince1970: 1_800_000_000)
        let r1 = FakeRunner()
        let first = TatuStore(runner: r1, clock: { now }, cache: PreviewCache(dir: dir))
        await first.refresh(.caches)

        now = now.addingTimeInterval(3600) // app reopened an hour later
        let r2 = FakeRunner()
        let second = TatuStore(runner: r2, clock: { now }, cache: PreviewCache(dir: dir))
        XCTAssertEqual(second.caches.value?.totalFreed, first.caches.value?.totalFreed)
        XCTAssertEqual(second.caches.updatedAt?.timeIntervalSince1970 ?? 0,
                       now.addingTimeInterval(-3600).timeIntervalSince1970, accuracy: 1)
        XCTAssertTrue(second.isStale(.caches))
        XCTAssertFalse(second.canAct(.caches))
        await second.perform(.caches)
        XCTAssertFalse(r2.anyYes)
    }

    func testCorruptCacheIsIgnored() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let cache = PreviewCache(dir: dir)
        let probe = TatuStore(runner: FakeRunner())
        try Data("{garbage".utf8).write(to: cache.fileURL(.caches, args: probe.previewArgs(.caches)))
        let store = TatuStore(runner: FakeRunner(), cache: cache)
        XCTAssertNil(store.caches.value)
    }
}


/// ADR-018 promised "a preview from disk never authorizes action", but restore
/// used the file's date as freshness: reopening the app in < 5 min unlocked
/// --yes. And the saved Projects preview didn't store the age: 90 days on
/// screen, action with 7 days (deletes MORE than what was shown).
@MainActor
final class PreviewAuthorizationTests: XCTestCase {
    func tempDir() -> URL {
        let d = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        addTeardownBlock { try? FileManager.default.removeItem(at: d) }
        return d
    }

    func testRestoredPreviewNeverAuthorizesEvenMinutesLater() async {
        let dir = tempDir()
        var now = Date(timeIntervalSince1970: 1_800_000_000)
        let first = TatuStore(runner: FakeRunner(), clock: { now }, cache: PreviewCache(dir: dir))
        await first.refresh(.caches)

        now = now.addingTimeInterval(60) // app reopened 1 min later
        let r = FakeRunner()
        let second = TatuStore(runner: r, clock: { now }, cache: PreviewCache(dir: dir))
        XCTAssertNotNil(second.caches.value, "paints right away")
        XCTAssertFalse(second.canAct(.caches))
        XCTAssertTrue(second.isStale(.caches), "restored = re-measure in the background")
        await second.perform(.caches)
        XCTAssertFalse(r.anyYes)
    }

    func testRestoredProjectsPreviewOfAnotherAgeIsNotShown() async {
        let dir = tempDir()
        let first = TatuStore(runner: FakeRunner(), cache: PreviewCache(dir: dir))
        await first.setPurgeAge(.quarter)
        let second = TatuStore(runner: FakeRunner(), cache: PreviewCache(dir: dir)) // back to 7 days
        XCTAssertNil(second.projects.value, "a 90-day preview must not appear under 7 days")
    }

    func testOutOfOrderAgeResultsKeepOnlyTheCurrentAge() async {
        let r = FakeRunner()
        r.delayByAge["90d"] = 300_000_000 // the 90-day preview arrives last
        let store = TatuStore(runner: r)
        let slow = Task { await store.setPurgeAge(.quarter) }
        try? await Task.sleep(nanoseconds: 50_000_000)
        await store.setPurgeAge(.week)
        await slow.value
        XCTAssertEqual(store.purgeAge, .week)
        XCTAssertEqual(store.projects.args, store.previewArgs(.projects),
                       "the displayed preview must be for the current age")
        XCTAssertTrue(store.canAct(.projects))
        XCTAssertEqual(store.actionArgs(.projects).last, "7d")
    }

    func testFutureDatedCacheIsStaleAndNeverActionable() async throws {
        let dir = tempDir()
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let seed = TatuStore(runner: FakeRunner(), clock: { now.addingTimeInterval(365 * 86400) },
                             cache: PreviewCache(dir: dir))
        await seed.refresh(.caches) // writes with a date one year ahead
        let store = TatuStore(runner: FakeRunner(), clock: { now }, cache: PreviewCache(dir: dir))
        XCTAssertTrue(store.isStale(.caches))
        XCTAssertFalse(store.canAct(.caches))
    }

    func testRefusedPerformSaysWhy() async {
        let store = TatuStore(runner: FakeRunner())
        await store.perform(.caches)
        guard case .failed(.caches, let msg) = store.outcome else {
            return XCTFail("silent refusal: outcome = \(String(describing: store.outcome))")
        }
        XCTAssertTrue(msg.contains("preview"), msg)
    }
}


/// ⌘R during the action measured the state in the MIDDLE of the operation, marked
/// the preview as fresh and the post-action refresh was skipped (isLoading).
@MainActor
final class RefreshDuringActionTests: XCTestCase {
    func testRefreshIsIgnoredWhileTheSectionActionRuns() async {
        let r = FakeRunner()
        r.delayYes = 300_000_000
        let store = TatuStore(runner: r)
        await store.refresh(.caches)
        let action = Task { await store.perform(.caches) }
        try? await Task.sleep(nanoseconds: 50_000_000)
        await store.refresh(.caches) // user presses ⌘R midway
        await action.value
        XCTAssertEqual(r.count(["clean", "--dry-run", "--json"]), 2,
                       "only the initial preview and the one at the end of the action")
        XCTAssertNotNil(store.caches.actionableAt)
    }
}
