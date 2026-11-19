import XCTest
@testable import TatuBar

/// O app procurava /usr/local/bin primeiro, mas os instaladores escrevem em
/// ~/.local/bin: um binário antigo em /usr/local/bin vencia para sempre.
final class BinaryResolutionTests: XCTestCase {
    let home = "/Users/teste"
    var local: String { "\(home)/.local/bin/tatu" }
    let brew = "/opt/homebrew/bin/tatu"
    let legacy = "/usr/local/bin/tatu"

    func resolve(env: [String: String] = [:], installed: [String: Date]) -> String {
        Tatu.resolveBinary(
            env: env,
            home: home,
            isExecutable: { installed[$0] != nil },
            modificationDate: { installed[$0] }
        )
    }

    func testEnvOverrideWins() {
        let got = resolve(env: ["TATU_BIN": "/tmp/dev/tatu"], installed: [legacy: .now])
        XCTAssertEqual(got, "/tmp/dev/tatu")
    }

    func testEmptyEnvIsIgnored() {
        XCTAssertEqual(resolve(env: ["TATU_BIN": ""], installed: [local: .now]), local)
    }

    func testNewestInstallWinsOverStaleLegacy() {
        let old = Date(timeIntervalSince1970: 1_000)
        let new = Date(timeIntervalSince1970: 2_000)
        XCTAssertEqual(resolve(installed: [legacy: old, local: new]), local)
        // reinstalar via sudo em /usr/local/bin também passa a valer
        XCTAssertEqual(resolve(installed: [legacy: new, local: old]), legacy)
    }

    func testTieFollowsInstallerOrder() {
        let same = Date(timeIntervalSince1970: 1_000)
        XCTAssertEqual(resolve(installed: [legacy: same, brew: same, local: same]), local)
        XCTAssertEqual(resolve(installed: [legacy: same, brew: same]), brew)
    }

    func testMissingDateStillUsable() {
        XCTAssertEqual(Tatu.resolveBinary(env: [:], home: home,
                                          isExecutable: { $0 == self.legacy },
                                          modificationDate: { _ in nil }), legacy)
    }

    func testNothingInstalledPointsAtInstallerDefault() {
        XCTAssertEqual(resolve(installed: [:]), local)
    }
}
