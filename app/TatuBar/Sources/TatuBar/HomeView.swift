import SwiftUI

/// Visão geral: quanto disco há, quanto volta com segurança, e onde.
struct HomeView: View {
    @EnvironmentObject private var store: TatuStore
    let open: (Route) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            header
            hero
                .padding(.horizontal, Metrics.gutter + 4)
                .padding(.top, 10)
            sections
                .padding(.horizontal, Metrics.gutter - 4)
                .padding(.top, 18)
            Spacer(minLength: 0)
            promise
        }
    }

    /// A promessa do produto, onde o olho termina a leitura.
    private var promise: some View {
        Label("Nada sai sem prévia e confirmação", systemImage: "lock.shield")
            .font(TypeScale.caption)
            .foregroundStyle(.tertiary)
            .frame(maxWidth: .infinity)
            .padding(.bottom, 12)
    }

    // MARK: Identidade

    private var header: some View {
        HStack(spacing: 10) {
            Image(nsImage: TatuIcon.colorful)
                .interpolation(.none)
                .resizable()
                .frame(width: 32, height: 24)
                .accessibilityHidden(true)
            VStack(alignment: .leading, spacing: 0) {
                Text("tatu").font(TypeScale.title)
                Text(headerLine)
                    .font(TypeScale.caption)
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .help(store.status.value?.host ?? "")
            }
            Spacer(minLength: 6)
            IconButton(symbol: "arrow.clockwise", label: "Atualizar tudo (⌘R)", spinning: store.isBusy) {
                Task { await store.refreshAll() }
            }
            .keyboardShortcut("r", modifiers: .command)
            .disabled(store.isBusy)
            moreMenu
        }
        .padding(.horizontal, Metrics.gutter)
        .padding(.top, 12)
    }

    private var headerLine: String {
        if store.isBusy { return "verificando…" }
        guard let last = Section.allCases.compactMap(store.updatedAt).min() else { return "limpeza segura para macOS" }
        return "verificado " + Fmt.relative(last, now: store.clock())
    }

    private var moreMenu: some View {
        Menu {
            Button("Mostrar o log de operações no Finder") { OpLog.reveal() }
            Divider()
            Button("Sair do tatu") { NSApplication.shared.terminate(nil) }
                .keyboardShortcut("q", modifiers: .command)
        } label: {
            Image(systemName: "ellipsis")
                .font(.system(size: 12, weight: .semibold))
                .frame(width: 28, height: 28)
                .contentShape(Circle())
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .tatuGlass(Circle(), interactive: true)
        .help("Mais")
        .accessibilityLabel("Mais opções")
    }

    // MARK: Tese: o disco

    @ViewBuilder
    private var hero: some View {
        if let disk = store.status.value?.rootDisk {
            let parts = Fmt.bytesParts(disk.freeBytes)
            let critical = disk.totalBytes > 0 && Double(disk.freeBytes) / Double(disk.totalBytes) < 0.10
            VStack(alignment: .leading, spacing: 4) {
                HStack(alignment: .firstTextBaseline, spacing: 4) {
                    Text(parts.value).font(TypeScale.display).monospacedDigit()
                    Text(parts.unit + " livres").font(TypeScale.displayUnit).foregroundStyle(.secondary)
                }
                Text("de \(Fmt.bytes(disk.totalBytes)) · \(Fmt.percent(disk.usedPercent)) em uso")
                    .font(TypeScale.caption)
                    .foregroundStyle(critical ? AnyShapeStyle(Tone.shell) : AnyShapeStyle(.secondary))
                    .monospacedDigit()
                ShellMeter(total: disk.totalBytes, used: disk.usedBytes, reclaimable: store.reclaimable)
                    .padding(.top, 10)
                reclaimLine.padding(.top, 8)
            }
        } else if let error = store.status.error {
            ErrorNote(message: error) { Task { await store.loadStatus() } }
        } else {
            VStack(alignment: .leading, spacing: 10) {
                RoundedRectangle(cornerRadius: 6).fill(Color.primary.opacity(0.07)).frame(width: 150, height: 30)
                BandsShape(count: ShellMeter.bands, gap: 2.5).fill(Color.primary.opacity(0.07)).frame(height: 16)
            }
            .accessibilityLabel("Carregando disco")
        }
    }

    private var reclaimLine: some View {
        HStack(spacing: 6) {
            Circle().fill(Tone.plate).frame(width: 7, height: 7)
            if store.reclaimable > 0 {
                (Text(Fmt.bytes(store.reclaimable)).fontWeight(.semibold)
                 + Text(" podem voltar com segurança"))
                    .font(TypeScale.body)
                    .monospacedDigit()
            } else if Section.allCases.allSatisfy({ store.amount($0) != nil }) {
                Text("Nada a recuperar agora").font(TypeScale.body)
            } else {
                Text("Medindo o que pode voltar…").font(TypeScale.body).foregroundStyle(.secondary)
            }
        }
    }

    // MARK: Portas

    private var sections: some View {
        ContentGroup {
            NavRow(symbol: "shippingbox.fill", tint: Tone.shell, title: "Caches",
                   subtitle: cachesSubtitle, amount: amount(.caches),
                   loading: store.caches.isLoading, attention: store.caches.error != nil) { open(.section(.caches)) }
            InsetDivider()
            NavRow(symbol: "hammer.fill", tint: Tone.clay, title: "Projetos",
                   subtitle: projectsSubtitle, amount: amount(.projects),
                   loading: store.projects.isLoading, attention: store.projects.error != nil) { open(.section(.projects)) }
            InsetDivider()
            NavRow(symbol: "app.dashed", tint: Tone.slate, title: "Apps removidos",
                   subtitle: orphansSubtitle, amount: amount(.orphans),
                   loading: store.orphans.isLoading, attention: store.orphans.error != nil) { open(.section(.orphans)) }
            InsetDivider()
            NavRow(symbol: "clock.arrow.circlepath", tint: .gray, title: "Histórico",
                   subtitle: "O que o tatu já fez nesta máquina") { open(.history) }
        }
    }

    private func amount(_ s: Section) -> String? {
        store.amount(s).map(Fmt.bytes)
    }

    private var cachesSubtitle: String {
        if store.caches.error != nil { return "Não deu para medir — abra para ver" }
        guard let plan = store.caches.value else { return "Caches que os apps recriam" }
        return Fmt.count(plan.active.count, "local", "locais") + " · rebuildáveis"
    }

    private var projectsSubtitle: String {
        if store.projects.error != nil { return "Não deu para medir — abra para ver" }
        guard let p = store.projects.value else { return "node_modules, builds parados" }
        return Fmt.count(p.eligible.count, "artifact", "artifacts") + " parados há +\(store.purgeAge.label)"
    }

    private var orphansSubtitle: String {
        if store.orphans.error != nil { return "Não deu para medir — abra para ver" }
        guard let o = store.orphans.value else { return "Sobras de apps desinstalados" }
        return Fmt.count(o.orphans.count, "sobra", "sobras") + " · vão para a Lixeira"
    }
}

enum OpLog {
    static let url = URL(fileURLWithPath: NSHomeDirectory())
        .appendingPathComponent("Library/Logs/tatu/operations.log")

    static func reveal() {
        if FileManager.default.fileExists(atPath: url.path) {
            NSWorkspace.shared.activateFileViewerSelecting([url])
        } else {
            NSWorkspace.shared.open(url.deletingLastPathComponent().deletingLastPathComponent())
        }
    }
}
