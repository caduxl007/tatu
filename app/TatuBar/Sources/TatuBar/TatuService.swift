import Foundation

// MARK: - Binário

enum Tatu {
    /// Caminho do binário instalado (ver resolveBinary).
    static var binaryPath: String {
        let fm = FileManager.default
        return resolveBinary(
            env: ProcessInfo.processInfo.environment,
            home: NSHomeDirectory(),
            isExecutable: { fm.isExecutableFile(atPath: $0) },
            modificationDate: { (try? fm.attributesOfItem(atPath: $0))?[.modificationDate] as? Date }
        )
    }

    /// TATU_BIN (dev) vence. Senão, entre os binários instalados, o mais
    /// RECENTE: reinstalar em qualquer local passa a valer, e um binário
    /// antigo esquecido em /usr/local/bin não sombreia o que os instaladores
    /// (make install, install.sh) escrevem em ~/.local/bin. Empate segue a
    /// ordem dos instaladores; nada instalado aponta para ~/.local/bin.
    static func resolveBinary(
        env: [String: String],
        home: String,
        isExecutable: (String) -> Bool,
        modificationDate: (String) -> Date?
    ) -> String {
        if let override = env["TATU_BIN"], !override.isEmpty { return override }
        let candidates = [
            "\(home)/.local/bin/tatu",
            "/opt/homebrew/bin/tatu",
            "/usr/local/bin/tatu"
        ]
        var best: (path: String, date: Date)?
        for path in candidates where isExecutable(path) {
            let date = modificationDate(path) ?? .distantPast
            if best == nil || date > best!.date { best = (path, date) }
        }
        return best?.path ?? candidates[0]
    }

    static var isInstalled: Bool {
        FileManager.default.isExecutableFile(atPath: binaryPath)
    }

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
        let path = Tatu.binaryPath
        guard FileManager.default.isExecutableFile(atPath: path) else { return .failure(.notInstalled) }
        return await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                cont.resume(returning: Self.runBlocking(path: path, args: args, timeout: timeout))
            }
        }
    }

    private final class Box: @unchecked Sendable { var data = Data(); var timedOut = false }

    private static func runBlocking(path: String, args: [String], timeout: TimeInterval) -> Result<Data, TatuError> {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: path)
        p.arguments = args
        let out = Pipe(), err = Pipe(), input = Pipe()
        p.standardOutput = out
        p.standardError = err
        p.standardInput = input
        do { try p.run() } catch { return .failure(.launch(error.localizedDescription)) }
        input.fileHandleForWriting.closeFile()

        let stdout = Box(), stderr = Box(), state = Box()
        let group = DispatchGroup()
        for (pipe, box) in [(out, stdout), (err, stderr)] {
            group.enter()
            DispatchQueue.global(qos: .utility).async {
                box.data = pipe.fileHandleForReading.readDataToEndOfFile()
                group.leave()
            }
        }
        let killer = DispatchWorkItem {
            if p.isRunning { state.timedOut = true; p.terminate() }
        }
        DispatchQueue.global().asyncAfter(deadline: .now() + timeout, execute: killer)
        p.waitUntilExit()
        killer.cancel()
        group.wait()

        if state.timedOut { return .failure(.timeout) }
        guard p.terminationStatus == 0 else {
            return .failure(.failed(status: p.terminationStatus,
                                    stderr: String(decoding: stderr.data, as: UTF8.self)))
        }
        return .success(stdout.data)
    }
}
