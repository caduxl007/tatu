import Foundation

/// As três superfícies que o app sabe prever e executar.
enum Section: String, CaseIterable, Identifiable {
    case caches, projects, orphans
    var id: String { rawValue }
}

/// Idade mínima do purge (`--older-than`).
enum PurgeAge: String, CaseIterable, Identifiable {
    case week = "7d", month = "30d", quarter = "90d"
    var id: String { rawValue }
    var label: String {
        switch self {
        case .week: return "7 dias"
        case .month: return "30 dias"
        case .quarter: return "90 dias"
        }
    }
}

/// Última prévia de cada seção em disco (JSON cru do CLI + mtime). Só
/// serve para pintar a UI na hora ao abrir o app: chega VELHA, então
/// reescaneia e não autoriza ação (ADR-018). Corrompido = ignorado.
struct PreviewCache: Sendable {
    let dir: URL

    static var standard: PreviewCache {
        let base = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        return PreviewCache(dir: base.appendingPathComponent("TatuBar/previews", isDirectory: true))
    }

    private func url(_ s: Section) -> URL { dir.appendingPathComponent("\(s.rawValue).json") }

    func save(_ s: Section, _ data: Data, at date: Date) {
        let fm = FileManager.default
        try? fm.createDirectory(at: dir, withIntermediateDirectories: true)
        guard (try? data.write(to: url(s), options: .atomic)) != nil else { return }
        try? fm.setAttributes([.modificationDate: date], ofItemAtPath: url(s).path)
    }

    func load(_ s: Section) -> (data: Data, date: Date)? {
        guard let data = try? Data(contentsOf: url(s)),
              let attrs = try? FileManager.default.attributesOfItem(atPath: url(s).path),
              let date = attrs[.modificationDate] as? Date else { return nil }
        return (data, date)
    }
}

/// Valor carregado do CLI + quando + estado. Falha não apaga o valor
/// anterior, mas também não renova `updatedAt` (a ação depende dele).
struct Loadable<T> {
    var value: T?
    var updatedAt: Date?
    var isLoading = false
    var error: String?
}

enum Outcome: Equatable {
    case running(Section)
    case done(Section, String)
    case failed(Section, String)

    var section: Section {
        switch self {
        case .running(let s), .done(let s, _), .failed(let s, _): return s
        }
    }
}

/// Estado do app. Prévias são caras (walk de disco): ficam em cache e só
/// são refeitas quando velhas ou a pedido. Ações só com prévia FRESCA
/// (ADR-018): o CLI re-descobre na hora de agir, e o que o usuário
/// confirmou precisa ser o que ele acabou de ver.
@MainActor
final class TatuStore: ObservableObject {
    static let staleAfter: TimeInterval = 10 * 60
    static let actionMaxAge: TimeInterval = 5 * 60

    @Published var status = Loadable<StatusSnapshotDTO>()
    @Published var caches = Loadable<CleanPlanDTO>()
    @Published var projects = Loadable<PurgeDTO>()
    @Published var orphans = Loadable<OrphansDTO>()
    @Published var history = Loadable<[HistoryRecord]>()
    @Published private(set) var purgeAge: PurgeAge = .week
    @Published var outcome: Outcome?

    private let runner: TatuRunning
    private let cache: PreviewCache?
    let clock: () -> Date

    init(runner: TatuRunning = ProcessRunner(), clock: @escaping () -> Date = Date.init,
         cache: PreviewCache? = nil) {
        self.runner = runner
        self.clock = clock
        self.cache = cache
        restore(\.caches, .caches, CleanPlanDTO.self)
        restore(\.projects, .projects, PurgeDTO.self)
        restore(\.orphans, .orphans, OrphansDTO.self)
    }

    private func restore<T: Decodable>(_ kp: ReferenceWritableKeyPath<TatuStore, Loadable<T>>,
                                       _ s: Section, _ type: T.Type) {
        guard let (data, date) = cache?.load(s),
              let value = try? TatuJSON.decode(type, from: data) else { return }
        self[keyPath: kp] = Loadable(value: value, updatedAt: date)
    }

    // MARK: Leitura

    /// Ao abrir o popover: disco sempre (barato), prévias só se velhas.
    func refreshStale() async {
        await withTaskGroup(of: Void.self) { group in
            group.addTask { await self.loadStatus() }
            for s in Section.allCases where isStale(s) {
                group.addTask { await self.refresh(s) }
            }
        }
    }

    func refreshAll() async {
        await withTaskGroup(of: Void.self) { group in
            group.addTask { await self.loadStatus() }
            for s in Section.allCases { group.addTask { await self.refresh(s) } }
        }
    }

    func refresh(_ s: Section) async {
        let save: (Data) -> Void = { [cache, clock] data in cache?.save(s, data, at: clock()) }
        switch s {
        case .caches: await load(\.caches, CleanPlanDTO.self, previewArgs(s), timeout: 600, map: { $0 }, onData: save)
        case .projects: await load(\.projects, PurgeDTO.self, previewArgs(s), timeout: 300, map: { $0 }, onData: save)
        case .orphans: await load(\.orphans, OrphansDTO.self, previewArgs(s), timeout: 120, map: { $0 }, onData: save)
        }
    }

    func loadStatus() async {
        await load(\.status, StatusSnapshotDTO.self, ["status", "--json"], timeout: 20)
    }

    func loadHistory() async {
        await load(\.history, HistoryList.self, ["history", "--json"], timeout: 20, map: \.records)
    }

    func setPurgeAge(_ age: PurgeAge) async {
        guard age != purgeAge else { return }
        purgeAge = age
        projects = Loadable() // a prévia antiga era de outra idade: não vale
        await refresh(.projects)
    }

    func isStale(_ s: Section) -> Bool {
        guard let at = updatedAt(s) else { return true }
        return clock().timeIntervalSince(at) > Self.staleAfter
    }

    func isLoading(_ s: Section) -> Bool {
        switch s {
        case .caches: return caches.isLoading
        case .projects: return projects.isLoading
        case .orphans: return orphans.isLoading
        }
    }

    func error(_ s: Section) -> String? {
        switch s {
        case .caches: return caches.error
        case .projects: return projects.error
        case .orphans: return orphans.error
        }
    }

    func updatedAt(_ s: Section) -> Date? {
        switch s {
        case .caches: return caches.updatedAt
        case .projects: return projects.updatedAt
        case .orphans: return orphans.updatedAt
        }
    }

    /// Bytes que a ação da seção liberaria segundo a prévia.
    func amount(_ s: Section) -> Int64? {
        switch s {
        case .caches: return caches.value?.totalFreed
        case .projects: return projects.value?.eligibleTotal
        case .orphans: return orphans.value?.orphans.reduce(0) { $0 + $1.size }
        }
    }

    var reclaimable: Int64 {
        Section.allCases.compactMap(amount).reduce(0, +)
    }

    var isBusy: Bool {
        status.isLoading || Section.allCases.contains(where: isLoading)
    }

    // MARK: Ação

    /// Prévia existe, sem erro, não está recarregando, tem algo e tem
    /// menos de `actionMaxAge`.
    func canAct(_ s: Section) -> Bool {
        if case .running = outcome { return false }
        guard error(s) == nil, !isLoading(s), let at = updatedAt(s),
              let amount = amount(s), amount > 0 else { return false }
        return clock().timeIntervalSince(at) <= Self.actionMaxAge
    }

    func previewIsFresh(_ s: Section) -> Bool {
        guard let at = updatedAt(s) else { return false }
        return clock().timeIntervalSince(at) <= Self.actionMaxAge
    }

    func perform(_ s: Section) async {
        guard canAct(s) else { return }
        outcome = .running(s)
        let result = await runner.run(actionArgs(s), timeout: 900)
        switch result {
        case .success(let data):
            outcome = .done(s, Self.doneMessage(s, data))
        case .failure(let e):
            outcome = .failed(s, e.message)
        }
        history.updatedAt = nil // novo registro no oplog
        await withTaskGroup(of: Void.self) { group in
            group.addTask { await self.refresh(s) }
            group.addTask { await self.loadStatus() }
        }
    }

    func clearOutcome() { outcome = nil }

    // MARK: Argumentos (contrato com o CLI)

    func previewArgs(_ s: Section) -> [String] {
        switch s {
        case .caches: return ["clean", "--dry-run", "--json"]
        case .projects: return ["purge", "--dry-run", "--json", "--older-than", purgeAge.rawValue]
        case .orphans: return ["uninstall", "--leftovers", "--dry-run", "--json"]
        }
    }

    func actionArgs(_ s: Section) -> [String] {
        switch s {
        case .caches: return ["clean", "--yes", "--json"]
        case .projects: return ["purge", "--yes", "--json", "--older-than", purgeAge.rawValue]
        case .orphans: return ["uninstall", "--leftovers", "--yes", "--json"]
        }
    }

    static func doneMessage(_ s: Section, _ data: Data) -> String {
        switch s {
        case .caches:
            let freed = (try? TatuJSON.decode(CleanPlanDTO.self, from: data))?.totalFreed ?? 0
            return "\(Fmt.bytes(freed)) liberados"
        case .projects:
            let freed = (try? TatuJSON.decode(PurgeDTO.self, from: data))?.total ?? 0
            return "\(Fmt.bytes(freed)) liberados"
        case .orphans:
            let o = try? TatuJSON.decode(OrphansDTO.self, from: data)
            let base = "\(Fmt.bytes(o?.freed ?? 0)) na Lixeira"
            guard let errs = o?.errors.count, errs > 0 else { return base }
            return base + " · " + Fmt.count(errs, "item ficou", "itens ficaram")
        }
    }

    // MARK: Carga genérica

    private func load<D: Decodable, T>(_ kp: ReferenceWritableKeyPath<TatuStore, Loadable<T>>,
                                       _ type: D.Type, _ args: [String], timeout: TimeInterval,
                                       map: @escaping (D) -> T, onData: ((Data) -> Void)? = nil) async {
        guard !self[keyPath: kp].isLoading else { return }
        self[keyPath: kp].isLoading = true
        let result = await runner.run(args, timeout: timeout)
        var l = self[keyPath: kp]
        l.isLoading = false
        switch result {
        case .success(let data):
            if let decoded = try? TatuJSON.decode(type, from: data) {
                l.value = map(decoded)
                l.updatedAt = clock()
                l.error = nil
                onData?(data)
            } else {
                l.error = TatuError.decode.message
            }
        case .failure(let e):
            l.error = e.message
        }
        self[keyPath: kp] = l
    }

    private func load<T: Decodable>(_ kp: ReferenceWritableKeyPath<TatuStore, Loadable<T>>,
                                    _ type: T.Type, _ args: [String], timeout: TimeInterval) async {
        await load(kp, type, args, timeout: timeout, map: { $0 })
    }
}
