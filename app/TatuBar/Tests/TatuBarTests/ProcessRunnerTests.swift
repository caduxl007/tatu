import XCTest
@testable import TatuBar

/// O timeout só mandava SIGTERM e depois esperava os pipes sem limite: um
/// processo que ignora TERM, ou um neto segurando o stdout, travava o app em
/// "Limpando…" (e `outcome == .running` bloqueia todas as ações).
final class ProcessRunnerTests: XCTestCase {
    func script(_ body: String) throws -> String {
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("tatu-\(UUID().uuidString).sh")
        try ("#!/bin/sh\n" + body).write(to: url, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: url.path)
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        return url.path
    }

    func testIgnoringSIGTERMIsKilled() throws {
        let path = try script("trap '' TERM\nwhile true; do sleep 0.1; done\n")
        let start = Date()
        let result = ProcessRunner.runBlocking(path: path, args: [], timeout: 1)
        XCTAssertEqual(result, .failure(.timeout))
        XCTAssertLessThan(Date().timeIntervalSince(start), 3.5, "timeout tem que matar de verdade (SIGKILL)")
    }

    func testGrandchildHoldingStdoutDoesNotStretchTimeout() throws {
        let path = try script("sleep 20 &\necho '{}'\nexit 0\n")
        let start = Date()
        _ = ProcessRunner.runBlocking(path: path, args: [], timeout: 1)
        XCTAssertLessThan(Date().timeIntervalSince(start), 3.5, "neto com o pipe aberto não pode prender o app")
    }

    func testStdinIsClosedAndNotATTY() throws {
        let path = try script("if [ -t 0 ]; then echo tty; else echo notty; fi\nread x || echo eof\n")
        guard case .success(let data) = ProcessRunner.runBlocking(path: path, args: [], timeout: 5) else {
            return XCTFail("falhou")
        }
        XCTAssertEqual(String(decoding: data, as: UTF8.self), "notty\neof\n")
    }

    func testNonZeroExitCarriesStderr() throws {
        let path = try script("echo 'error: purge: raiz insegura' >&2\nexit 1\n")
        let result = ProcessRunner.runBlocking(path: path, args: [], timeout: 5)
        guard case .failure(let e) = result else { return XCTFail("devia falhar") }
        XCTAssertEqual(e.message, "purge: raiz insegura")
    }
}
