import XCTest
@testable import TatuBar

/// A máquina de estados da barra decide quando o botão de confirmar existe.
/// Era o trecho de segurança do app sem teste nenhum.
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
        XCTAssertTrue(bar.model.primary.hasPrefix("Limpar "), bar.model.primary)
        XCTAssertEqual(bar.model.confirmDetail, "Não passa pela Lixeira")
    }

    func testStalePreviewOnlyOffersRefresh() async {
        let s = store()
        await s.refresh(.caches)
        now = now.addingTimeInterval(TatuStore.actionMaxAge + 1)
        let bar = s.actionBar(.caches, itemCount: 3)
        XCTAssertFalse(bar.confirms)
        XCTAssertEqual(bar.model.primary, "Atualizar prévia")
    }

    func testErrorOffersRetryNotConfirm() async {
        let r = FakeRunner()
        r.fail["clean"] = "error: whitelist ilegível"
        let s = store(r)
        await s.refresh(.caches)
        let bar = s.actionBar(.caches, itemCount: 0)
        XCTAssertFalse(bar.confirms)
        XCTAssertEqual(bar.model.primary, "Tentar de novo")
    }

    func testOrphansAreReversibleWording() async {
        let s = store()
        await s.refresh(.orphans)
        let bar = s.actionBar(.orphans, itemCount: 3)
        XCTAssertTrue(bar.confirms)
        XCTAssertEqual(bar.model.confirmTitle, "Mover 3 itens?")
        XCTAssertEqual(bar.model.confirmDetail, "Vão para a Lixeira")
    }
}

/// `doneMessage` lê a saída REAL de `--yes` (fixtures geradas com o CLI num
/// HOME temporário) — antes só havia fixtures de dry-run.
@MainActor
final class DoneMessageTests: XCTestCase {
    func testMessagesFromRealYesOutput() throws {
        XCTAssertEqual(TatuStore.doneMessage(.caches, try fixture("clean-yes")), "\(Fmt.bytes(4096)) liberados")
        XCTAssertEqual(TatuStore.doneMessage(.projects, try fixture("purge-yes")), "\(Fmt.bytes(2048)) liberados")
        XCTAssertEqual(TatuStore.doneMessage(.orphans, try fixture("orphans-yes")), "\(Fmt.bytes(1024)) na Lixeira")
    }
}
