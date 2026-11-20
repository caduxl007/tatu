import Foundation

// MARK: - Binário

enum Tatu {
    /// Caminho do binário confiável, ou nil se não há (ver resolveBinary).
    static var binaryPath: String? {
        #if DEBUG
        let allowEnv = true
        #else
        let allowEnv = false
        #endif
        return resolveBinary(env: ProcessInfo.processInfo.environment, home: NSHomeDirectory(),
                             allowEnvOverride: allowEnv, isTrustedExecutable: isTrustedExecutable)
    }

    /// Ordem FIXA — o local dos instaladores primeiro. Data de modificação
    /// não decide nada (é forjável). Só vale candidato que passa em
    /// `isTrustedExecutable`. `TATU_BIN` só em build de debug, e só caminho
    /// absoluto (ADR-028).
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

    /// Executável que só você (ou o root) pode trocar: arquivo e pastas —
    /// a do link e a do destino resolvido — pertencem ao usuário ou ao root
    /// e não são graváveis por grupo/outros. `/opt/homebrew/bin` (grupo
    /// admin gravável) não passa: outro administrador plantaria um `tatu`.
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

// MARK: - Execução

enum TatuError: Error, Equatable {
    case notInstalled
    case launch(String)
    case timeout
    case failed(status: Int32, stderr: String)
    case decode

    /// Mensagem para a UI: a recusa do CLI, não um código.
    var message: String {
        switch self {
        case .notInstalled: return "O comando tatu não está instalado."
        case .launch(let why): return "Não deu para abrir o tatu: \(why)"
        case .timeout: return "O tatu demorou demais e foi interrompido."
        case .decode: return "Resposta inesperada do tatu — atualize o app e o CLI juntos."
        case .failed(let status, let stderr):
            let line = stderr
                .split(whereSeparator: \.isNewline)
                .map { $0.trimmingCharacters(in: .whitespaces) }
                .last { !$0.isEmpty }
            guard var line else { return "O tatu terminou com erro (código \(status))." }
            if line.hasPrefix("error: ") { line.removeFirst("error: ".count) }
            return line
        }
    }
}

/// Fronteira com o processo: a store só conhece isto (testes injetam).
protocol TatuRunning: Sendable {
    func run(_ args: [String], timeout: TimeInterval) async -> Result<Data, TatuError>
}

/// Roda o binário fora da main thread: pipes lidos em paralelo (sem
/// deadlock >64KB), sem polling, stdin fechado e NÃO-TTY — se algum dia um
/// comando sair sem --yes/--dry-run, o portão do CLI recusa em vez de
/// esperar um "SIM" que nunca vem.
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

    /// Depois do SIGTERM, quanto esperar antes do SIGKILL.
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
        // Prazo de verdade: SIGTERM no limite, SIGKILL se ignorar.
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
        // Neto herdando o stdout segura o pipe aberto depois que o filho sai:
        // espera os pipes com limite, nunca para sempre.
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
