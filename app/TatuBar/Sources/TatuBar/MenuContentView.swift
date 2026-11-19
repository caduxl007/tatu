import SwiftUI

struct MenuContentView: View {
    @StateObject private var watcher = StatusWatcher()
    @State private var plan: CleanPlanDTO?
    @State private var working = false
    @State private var lastResult: String?
    @State private var lastResultGood = true
    @State private var showConfirm = false

    var body: some View {
        VStack(spacing: 10) {
            header
            if !Tatu.isInstalled {
                notInstalled
            } else {
                statusCards
                planSection
            }
            footer
        }
        .padding(14)
        .onAppear {
            watcher.start()
            refresh()
        }
        .onDisappear { watcher.stop() }
        .confirmationDialog("Limpar de verdade?",
                            isPresented: $showConfirm, titleVisibility: .visible) {
            Button("Limpar \(Self.humanBytes(plan?.totalFreed ?? 0))", role: .destructive) {
                runClean()
            }
            Button("Cancelar", role: .cancel) {}
        } message: {
            Text("Os itens do preview serão deletados (caches rebuildáveis, sem Lixeira). Em dúvida, revise `tatu clean --dry-run`.")
        }
    }

    // MARK: - Header (mascote + identidade + host)

    private var header: some View {
        HStack(spacing: 10) {
            Image(nsImage: TatuIcon.colorful)
                .interpolation(.none)
                .resizable()
                .frame(width: 44, height: 33)
            VStack(alignment: .leading, spacing: 1) {
                Text("tatu").font(.system(size: 16, weight: .bold, design: .rounded))
                Text(watcher.snapshot?.host ?? "limpeza segura para macOS")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            Spacer()
            if working {
                ProgressView().controlSize(.small)
            }
        }
    }

    private var notInstalled: some View {
        VStack(spacing: 6) {
            Image(systemName: "exclamationmark.triangle").foregroundStyle(.yellow)
            Text("binário tatu não encontrado").font(.callout)
            Text("curl -fsSL …/install.sh | bash\nou defina TATU_BIN")
                .font(.caption).foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity).padding(.vertical, 12)
    }

    // MARK: - Gauges de disco/RAM (live)

    private var statusCards: some View {
        HStack(spacing: 8) {
            if let disk = watcher.snapshot?.disks.first {
                gaugeCard(
                    title: "Disco",
                    value: disk.usedPercent,
                    detail: "\(Self.humanBytes(Int64(disk.freeBytes))) livres"
                )
            }
            if let mem = watcher.snapshot?.memory {
                gaugeCard(title: "RAM", value: mem.usedPercent, detail: pct(mem.usedPercent))
            }
        }
    }

    private func gaugeCard(title: String, value: Double, detail: String) -> some View {
        VStack(alignment: .leading, spacing: 5) {
            HStack {
                Text(title).font(.caption).foregroundStyle(.secondary)
                Spacer()
                Text(pct(value)).font(.caption).monospacedDigit().foregroundStyle(.secondary)
            }
            ProgressView(value: min(value, 100) / 100)
                .tint(Self.usageTint(value))
            Text(detail).font(.caption2).foregroundStyle(.tertiary)
        }
        .padding(10)
        .background(RoundedRectangle(cornerRadius: 10).fill(.quaternary.opacity(0.5)))
    }

    // MARK: - Plano (preview)

    private var planSection: some View {
        VStack(spacing: 8) {
            if let plan {
                VStack(spacing: 5) {
                    ForEach(plan.plan.filter { $0.error == nil && $0.size > 0 }, id: \.target.id) { item in
                        row(item)
                    }
                    if plan.plan.contains(where: { $0.error != nil }) {
                        Text("± itens recusados ficam de fora (fail-closed)")
                            .font(.caption2).foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .padding(10)
                .background(RoundedRectangle(cornerRadius: 10).fill(.quaternary.opacity(0.5)))

                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    VStack(alignment: .leading, spacing: 1) {
                        Text(Self.humanBytes(plan.totalFreed))
                            .font(.system(size: 20, weight: .semibold, design: .rounded))
                            .monospacedDigit()
                        Text(plan.totalFreed > 0 ? "elegíveis" : "nada a limpar")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button {
                        refresh()
                    } label: {
                        Image(systemName: "arrow.clockwise")
                    }
                    .help("Reescanear")
                    Button {
                        showConfirm = true
                    } label: {
                        Label("Limpar", systemImage: "trash")
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(.red)
                    .disabled(plan.totalFreed == 0 || working)
                }
            } else if !working {
                Button("Escanear") { refresh() }
                    .buttonStyle(.bordered)
                    .frame(maxWidth: .infinity)
            }

            if let lastResult {
                HStack(spacing: 4) {
                    Image(systemName: lastResultGood ? "checkmark.circle.fill" : "xmark.octagon.fill")
                        .foregroundStyle(lastResultGood ? .green : .red)
                    Text(lastResult)
                }
                .font(.caption)
                .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
    }

    private func row(_ item: CleanPlanDTO.PlanItem) -> some View {
        HStack(spacing: 8) {
            Circle()
                .fill(Self.kindColor(item.target.kind))
                .frame(width: 6, height: 6)
            Text(item.target.label).font(.callout).lineLimit(1)
            Spacer()
            Text(Self.humanBytes(item.size))
                .font(.callout).monospacedDigit()
                .foregroundStyle(.secondary)
        }
    }

    private var footer: some View {
        HStack {
            Button("histórico") { openHistory() }
                .buttonStyle(.link).controlSize(.small)
            Spacer()
            Button("sair") { NSApplication.shared.terminate(nil) }
                .buttonStyle(.link).controlSize(.small)
                .foregroundStyle(.secondary)
        }
    }

    // MARK: - Ações

    private func refresh() {
        working = true
        lastResult = nil
        DispatchQueue.global().async {
            let p = Tatu.run(["clean", "--dry-run", "--json"], as: CleanPlanDTO.self, timeout: 300)
            DispatchQueue.main.async {
                self.plan = p
                self.working = false
                if p == nil {
                    self.lastResult = "falha ao planejar — veja o terminal"
                    self.lastResultGood = false
                }
            }
        }
    }

    /// --yes só sai depois do confirmationDialog (preview-first na UI).
    private func runClean() {
        working = true
        DispatchQueue.global().async {
            let p = Tatu.run(["clean", "--yes", "--json"], as: CleanPlanDTO.self, timeout: 600)
            DispatchQueue.main.async {
                self.working = false
                if let p {
                    self.lastResult = "liberado \(Self.humanBytes(p.totalFreed))"
                    self.lastResultGood = true
                    self.plan = p
                } else {
                    self.lastResult = "falha na limpeza — veja tatu history"
                    self.lastResultGood = false
                }
            }
        }
    }

    private func openHistory() {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        p.arguments = ["-a", "Terminal", Tatu.binaryPath, "history"]
        try? p.run()
    }

    // MARK: - Formatação

    static func humanBytes(_ b: Int64) -> String {
        ByteCountFormatter.string(fromByteCount: b, countStyle: .file)
    }

    private func pct(_ v: Double) -> String { String(format: "%.0f%%", v) }

    static func usageTint(_ v: Double) -> Color {
        switch v {
        case ..<60: return .green
        case ..<85: return .orange
        default: return .red
        }
    }

    static func kindColor(_ kind: String) -> Color {
        switch kind {
        case "dev-cache": return .orange
        case "browser": return .blue
        case "logs": return .purple
        default: return .gray
        }
    }
}
