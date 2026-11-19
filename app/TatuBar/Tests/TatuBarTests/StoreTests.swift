import XCTest
@testable import TatuBar

/// Runner falso: responde por comando com fixtures e registra as chamadas.
final class FakeRunner: TatuRunning, @unchecked Sendable {
    var calls: [[String]] = []
    var fail: [String: String] = [:] // subcomando → stderr
    let lock = NSLock()

    func run(_ args: [String], timeout: TimeInterval) async -> Result<Data, TatuError> {
        lock.withLock { calls.append(args) }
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
        await store.refreshStale() // fresco: não reescaneia
        XCTAssertEqual(r.count(["clean", "--dry-run", "--json"]), 1)
        XCTAssertEqual(r.count(["purge", "--dry-run", "--json", "--older-than", "7d"]), 1)
        XCTAssertEqual(r.count(["uninstall", "--leftovers", "--dry-run", "--json"]), 1)
        XCTAssertEqual(r.count(["status", "--json"]), 2) // disco é barato: sempre
        XCTAssertNotNil(store.caches.value)
        XCTAssertGreaterThan(store.reclaimable, 0)

        now = now.addingTimeInterval(TatuStore.staleAfter + 1)
        await store.refreshStale()
        XCTAssertEqual(r.count(["clean", "--dry-run", "--json"]), 2)
    }

    /// Segurança (ADR-018): o app só passa --yes com prévia FRESCA.
    func testPerformRefusesWithoutFreshPreview() async {
        let r = FakeRunner()
        let store = makeStore(r)
        XCTAssertFalse(store.canAct(.caches))
        await store.perform(.caches) // sem prévia nenhuma
        XCTAssertFalse(r.anyYes)

        await store.refresh(.caches)
        XCTAssertTrue(store.canAct(.caches))
        now = now.addingTimeInterval(TatuStore.actionMaxAge + 1)
        XCTAssertFalse(store.canAct(.caches))
        await store.perform(.caches) // prévia velha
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
        r.fail["purge"] = "unsafe purge root: raiz \"~\": …\n"
        let store = makeStore(r)
        await store.refresh(.projects)
        XCTAssertNil(store.projects.value)
        XCTAssertEqual(store.projects.error, "unsafe purge root: raiz \"~\": …")
        XCTAssertFalse(store.canAct(.projects))
    }
}

/// Prévias persistem entre execuções: a UI pinta na hora, mas prévia do
/// disco é VELHA — reescaneia e não habilita ação (ADR-018).
@MainActor
final class PreviewCacheTests: XCTestCase {
    func testPersistedPreviewPaintsButNeverAuthorizesAction() async throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        defer { try? FileManager.default.removeItem(at: dir) }
        var now = Date(timeIntervalSince1970: 1_800_000_000)
        let r1 = FakeRunner()
        let first = TatuStore(runner: r1, clock: { now }, cache: PreviewCache(dir: dir))
        await first.refresh(.caches)

        now = now.addingTimeInterval(3600) // app reaberto uma hora depois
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
        try Data("{lixo".utf8).write(to: dir.appendingPathComponent("caches.json"))
        let store = TatuStore(runner: FakeRunner(), cache: PreviewCache(dir: dir))
        XCTAssertNil(store.caches.value)
    }
}
