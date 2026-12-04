import XCTest
@testable import TatuBar

/// The app runs the binary with `--yes`: whoever can place a `tatu` on the
/// chosen path runs code with the user's privileges (ADR-028).
/// "Most recent wins" let a planted binary (forged date) in a directory
/// writable by other administrators beat the installed one.
final class BinaryResolutionTests: XCTestCase {
    let home = "/Users/test"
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
        // ~/.local/bin/tatu exists but fails the check (owner/permissions)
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
        XCTAssertEqual(resolve(env: ["TATU_BIN": "relative/tatu"], trusted: [local], debug: true), local)
    }

    /// Real owner/permission check against temporary files.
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
        XCTAssertFalse(Tatu.isTrustedExecutable(bin), "file writable by the group")
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: bin)
        try FileManager.default.setAttributes([.posixPermissions: 0o777], ofItemAtPath: dir.path)
        XCTAssertFalse(Tatu.isTrustedExecutable(bin), "directory writable by others")
    }
}
