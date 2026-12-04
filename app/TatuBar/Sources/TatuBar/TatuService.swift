import Foundation

// MARK: - Binary

enum Tatu {
    /// Path of the trusted binary, or nil if there is none (see resolveBinary).
    static var binaryPath: String? {
        #if DEBUG
        let allowEnv = true
        #else
        let allowEnv = false
        #endif
        return resolveBinary(env: ProcessInfo.processInfo.environment, home: NSHomeDirectory(),
                             allowEnvOverride: allowEnv, isTrustedExecutable: isTrustedExecutable)
    }

    /// FIXED order — the installers' location first. Modification date
    /// decides nothing (it can be forged). Only a candidate that passes
    /// `isTrustedExecutable` counts. `TATU_BIN` only in debug builds, and only
    /// as an absolute path (ADR-028).
    static func resolveBinary(
        env: [String: String],
        home: String,
        allowEnvOverride: Bool,
        isTrustedExecutable: (String) -> Bool
    ) -> String? {
        if allowEnvOverride, let override = env["TATU_BIN"], override.hasPrefix("/") {
            return override
        }
        let candidates = [
            "\(home)/.local/bin/tatu",
            "/opt/homebrew/bin/tatu",
            "/usr/local/bin/tatu"
        ]
        return candidates.first(where: isTrustedExecutable)
    }

    /// An executable that only you (or root) can replace: the file and the
    /// directories — the link's and the resolved target's — belong to the user
    /// or root and are not group/other-writable. `/opt/homebrew/bin` (admin
    /// group-writable) does not pass: another administrator could plant a `tatu`.
    static func isTrustedExecutable(_ path: String) -> Bool {
        let fm = FileManager.default
        guard fm.isExecutableFile(atPath: path) else { return false }
        let resolved = URL(fileURLWithPath: path).resolvingSymlinksInPath().path
        let uid = getuid()
        func safe(_ p: String, isDir: Bool) -> Bool {
            guard let a = try? fm.attributesOfItem(atPath: p),
                  let owner = (a[.ownerAccountID] as? NSNumber)?.uint32Value,
                  let mode = (a[.posixPermissions] as? NSNumber)?.uint16Value,
                  let type = a[.type] as? FileAttributeType else { return false }
            guard owner == uid || owner == 0, mode & 0o022 == 0 else { return false }
            return isDir ? type == .typeDirectory : type == .typeRegular
        }
        let linkDir = (path as NSString).deletingLastPathComponent
        let realDir = (resolved as NSString).deletingLastPathComponent
        return safe(resolved, isDir: false) && safe(realDir, isDir: true) && safe(linkDir, isDir: true)
    }

    static var isInstalled: Bool { binaryPath != nil }

    static let installCommand = "curl -fsSL https://raw.githubusercontent.com/caduxl007/tatu/main/install.sh | bash"
}

// MARK: - Execution

enum TatuError: Error, Equatable {
    case notInstalled
    case launch(String)
    case timeout
    case failed(status: Int32, stderr: String)
    case decode

    /// Message for the UI: the CLI's refusal, not a code.
    var message: String {
        switch self {
        case .notInstalled: return "The tatu command is not installed."
        case .launch(let why): return "Could not launch tatu: \(why)"
        case .timeout: return "tatu took too long and was stopped."
        case .decode: return "Unexpected response from tatu — update the app and the CLI together."
        case .failed(let status, let stderr):
            let line = stderr
                .split(whereSeparator: \.isNewline)
                .map { $0.trimmingCharacters(in: .whitespaces) }
                .last { !$0.isEmpty }
            guard var line else { return "tatu exited with an error (code \(status))." }
            if line.hasPrefix("error: ") { line.removeFirst("error: ".count) }
            return line
        }
    }
}

/// Boundary with the process: the store only knows this (tests inject it).
protocol TatuRunning: Sendable {
    func run(_ args: [String], timeout: TimeInterval) async -> Result<Data, TatuError>
}

/// Runs the binary off the main thread: pipes read in parallel (no
/// deadlock >64KB), no polling, stdin closed and NOT a TTY — if a command
/// ever goes out without --yes/--dry-run, the CLI gate refuses instead of
/// waiting for a typed confirmation that never comes.
struct ProcessRunner: TatuRunning {
    func run(_ args: [String], timeout: TimeInterval) async -> Result<Data, TatuError> {
        guard let path = Tatu.binaryPath else { return .failure(.notInstalled) }
        return await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                cont.resume(returning: Self.runBlocking(path: path, args: args, timeout: timeout))
            }
        }
    }

    private final class Box: @unchecked Sendable {
        private let lock = NSLock()
        private var _data = Data()
        private var _flag = false
        var data: Data {
            get { lock.withLock { _data } }
            set { lock.withLock { _data = newValue } }
        }
        var flag: Bool {
            get { lock.withLock { _flag } }
            set { lock.withLock { _flag = newValue } }
        }
    }

    /// After SIGTERM, how long to wait before SIGKILL.
    static let killGrace: TimeInterval = 1

    static func runBlocking(path: String, args: [String], timeout: TimeInterval) -> Result<Data, TatuError> {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: path)
        p.arguments = args
        let out = Pipe(), err = Pipe(), input = Pipe()
        p.standardOutput = out
        p.standardError = err
        p.standardInput = input
        do { try p.run() } catch { return .failure(.launch(error.localizedDescription)) }
        input.fileHandleForWriting.closeFile()

        let stdout = Box(), stderr = Box(), timedOut = Box()
        let pipes = DispatchGroup()
        for (pipe, box) in [(out, stdout), (err, stderr)] {
            pipes.enter()
            DispatchQueue.global(qos: .utility).async {
                box.data = pipe.fileHandleForReading.readDataToEndOfFile()
                pipes.leave()
            }
        }
        // A real deadline: SIGTERM at the limit, SIGKILL if ignored.
        let pid = p.processIdentifier
        let killer = DispatchWorkItem {
            guard p.isRunning else { return }
            timedOut.flag = true
            p.terminate()
            DispatchQueue.global().asyncAfter(deadline: .now() + killGrace) {
                if p.isRunning { kill(pid, SIGKILL) }
            }
        }
        DispatchQueue.global().asyncAfter(deadline: .now() + timeout, execute: killer)
        p.waitUntilExit()
        killer.cancel()
        // A grandchild inheriting stdout holds the pipe open after the child exits:
        // wait for the pipes with a limit, never forever.
        if pipes.wait(timeout: .now() + timeout + killGrace) == .timedOut {
            return .failure(.timeout)
        }
        if timedOut.flag { return .failure(.timeout) }
        guard p.terminationStatus == 0 else {
            return .failure(.failed(status: p.terminationStatus,
                                    stderr: String(decoding: stderr.data, as: UTF8.self)))
        }
        return .success(stdout.data)
    }
}
