import SwiftUI

struct MenuContentView: View {
    @StateObject private var watcher = StatusWatcher()
    @State private var plan: CleanPlanDTO?
    @State private var working = false
    @State private var lastResult: String?
    @State private var showConfirm = false

    var body: some View {
        VStack(spacing: 12) {
            header
            Divider()

            if !Tatu.isInstalled {
                notInstalled
            } else if working {
                ProgressView("Escaneando…")
                    .frame(maxWidth: .infinity, alignment: .center)
            } else if let plan {
                planList(plan)
                actions(plan)
            } else {
                Button("Escanear") { refresh() }
                    .frame(maxWidth: .infinity)
            }

            if let lastResult {
                Text(lastResult)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            Divider()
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
            Button("Limpar \(ByteCountFormatter.string(fromByteCount: plan?.totalFreed ?? 0, countStyle: .file))", role: .destructive) {
                runClean()
            }
            Button("Cancelar", role: .cancel) {}
        } message: {
            Text("Os itens do preview serão deletados. Caches rebuildáveis; a Lixeira não é usada. Revise com `tatu clean --dry-run` se em dúvida.")
        }
    }

    // MARK: Header (live via status --watch)

    private var header: some View {
        HStack(alignment: .firstTextBaseline) {
            VStack(alignment: .leading, spacing: 2) {
                if let disk = watcher.snapshot?.disks.first {
                    Text("Disco \(String(format: "%.0f%%", disk.usedPercent))")
                        .font(.headline)
                    Text("\(ByteCountFormatter.string(fromByteCount: Int64(disk.freeBytes), countStyle: .file)) livres")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                } else {
                    Text("Disco —").font(.headline).foregroundStyle(.secondary)
                }
            }
            Spacer()
            if let mem = watcher.snapshot?.memory {
                VStack(alignment: .trailing, spacing: 2) {
                    Text("RAM \(String(format: "%.0f%%", mem.usedPercent))").font(.headline)
                    Text(watcher.snapshot?.host ?? "").font(.caption2).foregroundStyle(.secondary)
                }
            }
        }
    }

    private var notInstalled: some View {
        VStack(spacing: 6) {
            Image(systemName: "exclamationmark.triangle")
                .foregroundStyle(.yellow)
            Text("binário tatu não encontrado")
                .font(.callout)
            Text("instale com curl -fsSL …/install.sh | bash\nou defina TATU_BIN")
                .font(.caption)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 10)
    }

    // MARK: Lista do plano (preview)

    private func planList(_ plan: CleanPlanDTO) -> some View {
        VStack(spacing: 4) {
            ForEach(plan.plan.filter { $0.error == nil && $0.size > 0 }, id: \.target.id) { item in
                HStack {
                    Text(item.target.label).lineLimit(1)
                    Spacer()
                    Text(ByteCountFormatter.string(fromByteCount: item.size, countStyle: .file))
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                }
                .font(.callout)
            }
            if plan.plan.contains(where: { $0.error != nil }) {
                Text("± itens recusados ficam de fora (fail-closed)")
                    .font(.caption2).foregroundStyle(.secondary)
            }
        }
    }

    private func actions(_ plan: CleanPlanDTO) -> some View {
        HStack(spacing: 8) {
            Button {
                refresh()
            } label: {
                Label("Reescanear", systemImage: "arrow.clockwise")
            }
            Spacer()
            Button {
                runPreview()
            } label: {
                Label("Preview", systemImage: "eye")
            }
            Button {
                showConfirm = true
            } label: {
                Label(
                    ByteCountFormatter.string(fromByteCount: plan.totalFreed, countStyle: .file),
                    systemImage: "trash"
                )
            }
            .tint(.red)
            .disabled(plan.totalFreed == 0)
        }
        .controlSize(.small)
    }

    private var footer: some View {
        HStack {
            Button("History") { openHistory() }
                .buttonStyle(.link)
                .controlSize(.small)
            Spacer()
            Button("Sair") { NSApplication.shared.terminate(nil) }
                .buttonStyle(.link)
                .controlSize(.small)
                .foregroundStyle(.secondary)
        }
    }

    // MARK: Ações

    /// O app NUNCA dispara limpeza sem o usuário ter visto o preview:
    /// --yes só sai depois do confirmationDialog (ADR-003 no lado da UI).
    private func refresh() {
        working = true
        lastResult = nil
        DispatchQueue.global().async {
            let p = Tatu.run(["clean", "--dry-run", "--json"], as: CleanPlanDTO.self, timeout: 300)
            DispatchQueue.main.async {
                self.plan = p
                self.working = false
            }
        }
    }

    private func runPreview() { refresh() }

    private func runClean() {
        guard let plan else { return }
        working = true
        DispatchQueue.global().async {
            let p = Tatu.run(["clean", "--yes", "--json"], as: CleanPlanDTO.self, timeout: 600)
            DispatchQueue.main.async {
                self.working = false
                if let p {
                    self.lastResult = "Liberado \(ByteCountFormatter.string(fromByteCount: p.totalFreed, countStyle: .file))"
                    self.plan = p
                } else {
                    self.lastResult = "Falha na limpeza — veja tatu history"
                }
            }
        }
        _ = plan
    }

    private func openHistory() {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        p.arguments = ["-a", "Terminal", Tatu.binaryPath, "history"]
        try? p.run()
    }
}
