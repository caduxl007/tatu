import XCTest
@testable import TatuBar

/// O app executa o binário com `--yes`: quem consegue colocar um `tatu` no
/// caminho escolhido executa código com os privilégios do usuário (ADR-028).
/// "Mais recente vence" deixava um binário plantado (data forjada) num
/// diretório gravável por outros administradores vencer o instalado.
final class BinaryResolutionTests: XCTestCase {
    let home = "/Users/teste"
    var local: String { "\(home)/.local/bin/tatu" }
    let brew = "/opt/homebrew/bin/tatu"
    let legacy = "/usr/local/bin/tatu"

    func resolve(env: [String: String] = [:], trusted: Set<String>, debug: Bool = false) -> String? {
        Tatu.resolveBinary(env: env, home: home, allowEnvOverride: debug,
                           isTrustedExecutable: { trusted.contains($0) })
    }

    func testInstallerLocationWinsRegardlessOfDates() {
        XCTAssertEqual(resolve(trusted: [local, brew, legacy]), local)
    }

    func testFixedOrderWhenInstallerLocationMissing() {
        XCTAssertEqual(resolve(trusted: [brew, legacy]), brew)
        XCTAssertEqual(resolve(trusted: [legacy]), legacy)
    }

    func testUntrustedCandidateIsSkipped() {
        // ~/.local/bin/tatu existe mas falha a checagem (dono/permissão)
        XCTAssertEqual(resolve(trusted: [legacy]), legacy)
    }

    func testNothingTrustedMeansNotInstalled() {
        XCTAssertNil(resolve(trusted: []))
    }

    func testEnvOverrideOnlyInDebug() {
        XCTAssertEqual(resolve(env: ["TATU_BIN": "/tmp/dev/tatu"], trusted: [local], debug: true), "/tmp/dev/tatu")
        XCTAssertEqual(resolve(env: ["TATU_BIN": "/tmp/dev/tatu"], trusted: [local], debug: false), local)
    }

    func testEnvOverrideMustBeAbsolute() {
        XCTAssertEqual(resolve(env: ["TATU_BIN": "relativo/tatu"], trusted: [local], debug: true), local)
    }

    /// Checagem real de dono/permissão contra arquivos temporários.
    func testTrustCheckRejectsGroupOrOtherWritable() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        let bin = dir.appendingPathComponent("tatu").path
        FileManager.default.createFile(atPath: bin, contents: Data("#!/bin/sh\n".utf8))
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: dir.path)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: bin)
        XCTAssertTrue(Tatu.isTrustedExecutable(bin))

        try FileManager.default.setAttributes([.posixPermissions: 0o775], ofItemAtPath: bin)
        XCTAssertFalse(Tatu.isTrustedExecutable(bin), "arquivo gravável pelo grupo")
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: bin)
        try FileManager.default.setAttributes([.posixPermissions: 0o777], ofItemAtPath: dir.path)
        XCTAssertFalse(Tatu.isTrustedExecutable(bin), "pasta gravável por outros")
    }
}
