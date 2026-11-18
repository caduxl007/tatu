// CleanBar — app de menu bar que consome o CLI `tatu` via JSON.
// Compilar com Xcode: ver app/README.md
import SwiftUI

@main
struct CleanBarApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate

    var body: some Scene {
        MenuBarExtra("CleanBar", systemImage: "sparkles") {
            MenuContentView()
        }
        .menuBarExtraStyle(.window)
    }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
        // LSUIElement = true no Info.plist: sem dock icon
    }
}

// MARK: - Model

struct CleanPlan: Decodable {
    struct PlanItem: Decodable {
        struct Target: Decodable {
            let id: String
            let label: String
            let path: String
        }
        let target: Target
        let size: Int64
        let error: String?
    }
    let dryRun: Bool
    let plan: [PlanItem]
    let totalFreed: Int64
}

struct StatusSnapshot: Decodable {
    struct Disk: Decodable {
        let mountPoint: String
        let freeBytes: UInt64
        let usedPercent: Double
    }
    struct Memory: Decodable {
        let usedPercent: Double
    }
    let disks: [Disk]
    let memory: Memory?
}

// MARK: - Service (chama o binário tatu)

enum Tatu {
    static let path = Bundle.main.object(forInfoDictionaryKey: "TatuBinaryPath") as? String ?? "/usr/local/bin/tatu"

    static func run<T: Decodable>(_ args: [String], as type: T.Type) -> T? {
        let proc = Process()
        proc.executableURL = URL(fileURLWithPath: path)
        proc.arguments = args
        let pipe = Pipe()
        proc.standardOutput = pipe
        proc.standardError = Pipe()

        // Lê o pipe em paralelo ANTES de esperar: se o stdout passar do
        // buffer do pipe (~64KB), o processo bloqueia escrevendo enquanto
        // esperamos — deadlock resolvido só no timeout de 30s.
        var data = Data()
        var readerDone = false
        let reader = Thread {
            data = pipe.fileHandleForReading.readDataToEndOfFile()
            readerDone = true
        }
        reader.start()

        guard try? proc.run(), proc.waitUntilExitWithTimeout() else {
            proc.terminate()
            return nil
        }
        guard proc.terminationStatus == 0 else { return nil }
        while !readerDone { Thread.sleep(forTimeInterval: 0.05) }

        // O CLI emite snake_case (dry_run, total_freed, mount_point…)
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        return try? decoder.decode(T.self, from: data)
    }
}

extension Process {
    func waitUntilExitWithTimeout(timeout: TimeInterval = 30) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while isRunning && Date() < deadline {
            Thread.sleep(forTimeInterval: 0.1)
        }
        if isRunning {
            terminate()
            return false
        }
        return true
    }
}

// MARK: - UI

struct MenuContentView: View {
    @State private var plan: CleanPlan?
    @State private var status: StatusSnapshot?
    @State private var loading = false
    @State private var lastRun: String?

    var body: some View {
        VStack(spacing: 12) {
            header

            if let plan {
                ForEach(plan.plan.filter { $0.error == nil && $0.size > 0 }, id: \.target.id) { item in
                    HStack {
                        Text(item.target.label)
                        Spacer()
                        Text(ByteCountFormatter.string(fromByteCount: item.size, countStyle: .file))
                            .foregroundStyle(.secondary)
                    }
                    .font(.callout)
                }
            } else if loading {
                ProgressView("Scanning…")
            }

            HStack(spacing: 8) {
                Button("Preview") { run(dryRun: true) }
                    .disabled(loading)
                Button("Clean") { run(dryRun: false) }
                    .disabled(loading || plan == nil)
                    .tint(.red)
            }
            if let lastRun {
                Text(lastRun).font(.caption).foregroundStyle(.secondary)
            }
        }
        .padding(16)
        .frame(width: 300)
        .onAppear { refresh() }
    }

    private var header: some View {
        HStack {
            if let disk = status?.disks.first {
                VStack(alignment: .leading) {
                    Text("Disk \(String(format: "%.0f%%", disk.usedPercent)) used")
                        .font(.headline)
                    Text("\(ByteCountFormatter.string(fromByteCount: Int64(disk.freeBytes), countStyle: .file)) free")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            Spacer()
            if let mem = status?.memory {
                Text("RAM \(String(format: "%.0f%%", mem.usedPercent))")
                    .font(.caption).foregroundStyle(.secondary)
            }
        }
    }

    private func refresh() {
        loading = true
        DispatchQueue.global().async {
            let s = Tatu.run(["status", "--json"], as: StatusSnapshot.self)
            let p = Tatu.run(["clean", "--dry-run", "--json"], as: CleanPlan.self)
            DispatchQueue.main.async {
                self.status = s
                self.plan = p
                self.loading = false
            }
        }
    }

    private func run(dryRun: Bool) {
        loading = true
        lastRun = nil
        DispatchQueue.global().async {
            // Real clean exige --yes (contrato de confirmação do CLI).
            // O app só envia --yes depois que o usuário viu o preview e
            // apertou o botão Clean — o consentimento é da UI, a execução é do CLI.
            var args = ["clean"]
            args.append(dryRun ? "--dry-run" : "--yes")
            args.append("--json")
            let p = Tatu.run(args, as: CleanPlan.self)
            DispatchQueue.main.async {
                self.plan = p
                self.loading = false
                if let p {
                    let verb = dryRun ? "Would free" : "Freed"
                    self.lastRun = "\(verb) \(ByteCountFormatter.string(fromByteCount: p.totalFreed, countStyle: .file))"
                }
            }
        }
    }
}
