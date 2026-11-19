import Foundation

// MARK: - Modelos (contrato JSON do CLI, snake_case)

struct CleanPlanDTO: Decodable {
    struct PlanItem: Decodable {
        struct Target: Decodable {
            let id: String
            let kind: String
            let label: String
            let path: String
        }
        let target: Target
        let size: Int64
        let error: String?
    }
    let dryRun: Bool
    let olderThan: String?
    let plan: [PlanItem]
    let totalFreed: Int64
}

struct StatusSnapshotDTO: Decodable {
    struct DiskDTO: Decodable { let mountPoint: String; let freeBytes: UInt64; let usedPercent: Double }
    struct MemoryDTO: Decodable { let usedPercent: Double; let totalBytes: UInt64; let usedBytes: UInt64 }
    let host: String
    let disks: [DiskDTO]
    let memory: MemoryDTO?
}

// MARK: - Serviço: executa o binário tatu e decodifica JSON

enum Tatu {
    /// Caminho do binário: variável de ambiente TATU_BIN (dev), senão os
    /// locais padrão de instalação.
    static var binaryPath: String {
        if let env = ProcessInfo.processInfo.environment["TATU_BIN"], !env.isEmpty { return env }
        let candidates = [
            "/usr/local/bin/tatu",
            "\(NSHomeDirectory())/.local/bin/tatu",
            "/opt/homebrew/bin/tatu"
        ]
        return candidates.first { FileManager.default.isExecutableFile(atPath: $0) }
            ?? "/usr/local/bin/tatu"
    }

    static var isInstalled: Bool {
        FileManager.default.isExecutableFile(atPath: binaryPath)
    }

    /// Executa e decodifica. Lê o pipe em paralelo (deadlock >64KB) e usa
    /// convertFromSnakeCase (o CLI emite dry_run, total_freed, …).
    static func run<T: Decodable>(_ args: [String], as type: T.Type, timeout: TimeInterval = 120) -> T? {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: binaryPath)
        proc.arguments = args
        let pipe = Pipe()
        proc.standardOutput = pipe
        proc.standardError = Pipe()

        var data = Data()
        var readerDone = false
        let reader = Thread {
            data = pipe.fileHandleForReading.readDataToEndOfFile()
            readerDone = true
        }
        reader.start()

        do { try proc.run() } catch { return nil }
        guard waitExit(proc, timeout: timeout) else {
            proc.terminate()
            return nil
        }
        guard proc.terminationStatus == 0 else { return nil }
        while !readerDone { Thread.sleep(forTimeInterval: 0.05) }

        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        return try? decoder.decode(T.self, from: data)
    }

    private static func waitExit(_ proc: Process, timeout: TimeInterval) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while proc.isRunning && Date() < deadline {
            Thread.sleep(forTimeInterval: 0.1)
        }
        return !proc.isRunning
    }
}

// MARK: - Watch NDJSON (status --watch)

/// Consome o stream `status --watch --interval Ns`: uma linha JSON por
/// snapshot. Degrada silenciosamente se o binário não existir.
final class StatusWatcher: ObservableObject {
    @Published var snapshot: StatusSnapshotDTO?
    private var proc: Process?

    func start(interval: TimeInterval = 3) {
        stop()
        let p = Process()
        p.executableURL = URL(fileURLWithPath: Tatu.binaryPath)
        p.arguments = ["status", "--watch", "--interval", String(format: "%.0fs", interval), "--json"]
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = Pipe()
        p.standardInput = Pipe()

        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        pipe.fileHandleForReading.readabilityHandler = { handle in
            let chunk = handle.availableData
            guard !chunk.isEmpty else {
                handle.readabilityHandler = nil
                return
            }
            // NDJSON: decodifica linhas completas
            if let nl = chunk.range(of: Data([0x0A])) {
                let line = chunk[..<nl.lowerBound]
                if let snap = try? decoder.decode(StatusSnapshotDTO.self, from: line) {
                    DispatchQueue.main.async { self.snapshot = snap }
                }
            }
        }
        do { try p.run() } catch { return }
        proc = p
    }

    func stop() {
        proc?.terminate()
        proc = nil
    }

    deinit { stop() }
}
