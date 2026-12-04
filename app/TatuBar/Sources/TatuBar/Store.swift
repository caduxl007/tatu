import Foundation

/// The three surfaces the app knows how to preview and execute.
enum Section: String, CaseIterable, Identifiable {
    case caches, projects, orphans
    var id: String { rawValue }
}

/// Minimum purge age (`--older-than`).
enum PurgeAge: String, CaseIterable, Identifiable {
    case week = "7d", month = "30d", quarter = "90d"
    var id: String { rawValue }
    var label: String {
        switch self {
        case .week: return "7 days"
        case .month: return "30 days"
        case .quarter: return "90 days"
        }
    }
}

/// Last preview of each section on disk (raw CLI JSON + mtime). It only
/// serves to paint the UI right away when the app opens: it arrives STALE, so
/// it rescans and authorizes no action (ADR-018). Corrupted = ignored.
struct PreviewCache: Sendable {
    let dir: URL

    static var standard: PreviewCache {
        let base = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask)[0]
        return PreviewCache(dir: base.appendingPathComponent("TatuBar/previews", isDirectory: true))
    }

    /// One file per (section, arguments): the Projects preview for 90 days
    /// never reappears under 7 days.
    func fileURL(_ s: Section, args: [String]) -> URL {
        let key = args.joined(separator: "_").filter { $0.isLetter || $0.isNumber || $0 == "_" || $0 == "-" }
        return dir.appendingPathComponent("\(s.rawValue)-\(key).json")
    }

    func save(_ s: Section, args: [String], _ data: Data, at date: Date) {
        let fm = FileManager.default
        try? fm.createDirectory(at: dir, withIntermediateDirectories: true)
        let u = fileURL(s, args: args)
        guard (try? data.write(to: u, options: .atomic)) != nil else { return }
        try? fm.setAttributes([.modificationDate: date], ofItemAtPath: u.path)
    }

    func load(_ s: Section, args: [String]) -> (data: Data, date: Date)? {
        let u = fileURL(s, args: args)
        guard let data = try? Data(contentsOf: u),
              let attrs = try? FileManager.default.attributesOfItem(atPath: u.path),
              let date = attrs[.modificationDate] as? Date else { return nil }
        return (data, date)
    }
}

/// Value loaded from the CLI + state. `updatedAt` = when it was MEASURED (display
/// only; may come from disk). `actionableAt` = measured IN THIS run of the
/// app — the only thing that authorizes an action (ADR-018/022). `args` = the
/// arguments that produced the value: the action requires them to match the current ones.
struct Loadable<T> {
    var value: T?
    var updatedAt: Date?
    var actionableAt: Date?
    var isLoading = false
    var error: String?
    var args: [String]?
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

/// App state. Previews are expensive (disk walk): they stay cached and are
/// only redone when stale or on request. Actions only with a FRESH preview
/// (ADR-018): the CLI rediscovers at action time, and what the user
/// confirmed must be what they just saw.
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

    /// Preview from disk: paints the UI right away, never authorizes (actionableAt
    /// stays nil) and is for the current age/arguments or it doesn't appear.
    private func restore<T: Decodable>(_ kp: ReferenceWritableKeyPath<TatuStore, Loadable<T>>,
                                       _ s: Section, _ type: T.Type) {
        let args = previewArgs(s)
        guard let (data, date) = cache?.load(s, args: args),
              let value = try? TatuJSON.decode(type, from: data) else { return }
        self[keyPath: kp] = Loadable(value: value, updatedAt: date, args: args)
    }

    // MARK: Reading

    /// When the popover opens: disk always (cheap), previews only if stale.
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
        // during the section's action the preview would measure the middle of the
        // operation; the action already re-measures when it finishes
        if case .running(s) = outcome { return }
        let args = previewArgs(s)
        let save: (Data) -> Void = { [cache, clock] data in cache?.save(s, args: args, data, at: clock()) }
        // a result for arguments that are no longer the current ones (age changed
        // midway) is discarded without touching the state
        let current: () -> Bool = { [unowned self] in self.previewArgs(s) == args }
        switch s {
        case .caches: await load(\.caches, CleanPlanDTO.self, args, timeout: 600, map: { $0 }, onData: save, isCurrent: current)
        case .projects: await load(\.projects, PurgeDTO.self, args, timeout: 300, map: { $0 }, onData: save, isCurrent: current)
        case .orphans: await load(\.orphans, OrphansDTO.self, args, timeout: 120, map: { $0 }, onData: save, isCurrent: current)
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
        projects = Loadable() // the old preview was for another age: it doesn't count
        await refresh(.projects)
    }

    /// Re-measure? No measurement in this run (nothing, or disk only) = yes.
    /// A date in the future (clock went back, restored backup cache) too.
    func isStale(_ s: Section) -> Bool {
        guard let at = actionableAt(s) else { return true }
        let age = clock().timeIntervalSince(at)
        return age < 0 || age > Self.staleAfter
    }

    func actionableAt(_ s: Section) -> Date? {
        switch s {
        case .caches: return caches.actionableAt
        case .projects: return projects.actionableAt
        case .orphans: return orphans.actionableAt
        }
    }

    func previewArgsMatch(_ s: Section) -> Bool {
        let args: [String]?
        switch s {
        case .caches: args = caches.args
        case .projects: args = projects.args
        case .orphans: args = orphans.args
        }
        return args == previewArgs(s)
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

    /// Bytes the section's action would free according to the preview.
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

    // MARK: Action

    /// A preview exists, has no error, is not reloading, has something in it and is
    /// younger than `actionMaxAge`.
    func canAct(_ s: Section) -> Bool {
        if case .running = outcome { return false }
        guard error(s) == nil, !isLoading(s), previewIsFresh(s),
              let amount = amount(s), amount > 0 else { return false }
        return true
    }

    /// Measured IN THIS run, less than `actionMaxAge` ago (never in the future),
    /// with the current arguments.
    func previewIsFresh(_ s: Section) -> Bool {
        guard let at = actionableAt(s), previewArgsMatch(s) else { return false }
        let age = clock().timeIntervalSince(at)
        return age >= 0 && age <= Self.actionMaxAge
    }

    func perform(_ s: Section) async {
        if case .running = outcome { return }
        guard canAct(s) else {
            outcome = .failed(s, "Refresh the preview before acting — the confirmation only covers what you just saw.")
            return
        }
        outcome = .running(s)
        let result = await runner.run(actionArgs(s), timeout: 900)
        switch result {
        case .success(let data):
            outcome = .done(s, Self.doneMessage(s, data))
        case .failure(let e):
            outcome = .failed(s, e.message)
        }
        history.updatedAt = nil // new oplog record
        await withTaskGroup(of: Void.self) { group in
            group.addTask { await self.refresh(s) }
            group.addTask { await self.loadStatus() }
        }
    }

    func clearOutcome() { outcome = nil }

    // MARK: Arguments (contract with the CLI)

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
            return "\(Fmt.bytes(freed)) freed"
        case .projects:
            let freed = (try? TatuJSON.decode(PurgeDTO.self, from: data))?.total ?? 0
            return "\(Fmt.bytes(freed)) freed"
        case .orphans:
            let o = try? TatuJSON.decode(OrphansDTO.self, from: data)
            let base = "\(Fmt.bytes(o?.freed ?? 0)) in the Trash"
            guard let errs = o?.errors.count, errs > 0 else { return base }
            return base + " · " + Fmt.count(errs, "item left behind", "items left behind")
        }
    }

    // MARK: Generic loading

    private func load<D: Decodable & Sendable, T>(_ kp: ReferenceWritableKeyPath<TatuStore, Loadable<T>>,
                                       _ type: D.Type, _ args: [String], timeout: TimeInterval,
                                       map: @escaping (D) -> T, onData: ((Data) -> Void)? = nil,
                                       isCurrent: (() -> Bool)? = nil) async {
        guard !self[keyPath: kp].isLoading else { return }
        self[keyPath: kp].isLoading = true
        let result = await runner.run(args, timeout: timeout)
        // decode off the main thread (the history grows without bound) and
        // ONLY THEN read/write the state — nothing read before an await is written back
        var decoded: D?
        if case .success(let data) = result {
            decoded = await Task.detached(priority: .userInitiated) {
                try? TatuJSON.decode(type, from: data)
            }.value
        }
        if let isCurrent, !isCurrent() { return } // superseded: don't touch the state
        var l = self[keyPath: kp]
        l.isLoading = false
        switch result {
        case .success(let data):
            if let decoded {
                l.value = map(decoded)
                l.updatedAt = clock()
                l.actionableAt = l.updatedAt
                l.args = args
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

    private func load<T: Decodable & Sendable>(_ kp: ReferenceWritableKeyPath<TatuStore, Loadable<T>>,
                                    _ type: T.Type, _ args: [String], timeout: TimeInterval) async {
        await load(kp, type, args, timeout: timeout, map: { $0 })
    }
}
