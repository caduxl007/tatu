import Foundation

// MARK: - Contrato JSON do CLI (snake_case → camelCase no decoder)
//
// Go codifica slice vazio como `null`: todo array do contrato decodifica
// `null`/ausente como vazio, porque "nada a limpar" é o caso feliz.

enum TatuJSON {
    static func decode<T: Decodable>(_ type: T.Type, from data: Data) throws -> T {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        return try decoder.decode(type, from: data)
    }
}

extension KeyedDecodingContainer {
    func array<T: Decodable>(_ key: Key) throws -> [T] {
        try decodeIfPresent([T].self, forKey: key) ?? []
    }
}

struct StatusSnapshotDTO: Decodable, Sendable {
    struct Disk: Decodable, Sendable {
        let mountPoint: String
        let totalBytes: Int64
        let freeBytes: Int64
        let usedPercent: Double
        var usedBytes: Int64 { totalBytes - freeBytes }
    }
    let host: String
    let disks: [Disk]

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        host = try c.decode(String.self, forKey: .host)
        disks = try c.array(.disks)
    }
    private enum CodingKeys: String, CodingKey { case host, disks }

    /// Disco do sistema: "/" se existir, senão o primeiro.
    var rootDisk: Disk? { disks.first { $0.mountPoint == "/" } ?? disks.first }
}

struct CleanPlanDTO: Decodable, Sendable {
    struct Target: Decodable, Sendable {
        let id: String
        let kind: String
        let label: String
        let path: String
    }
    struct PlanItem: Decodable, Identifiable, Sendable {
        let target: Target
        let size: Int64
        let error: String?
        let whitelisted: Bool?
        var id: String { target.id }

        var isProtected: Bool { error != nil || whitelisted == true }

        /// Por que o item fica de fora, nas palavras de quem usa.
        var protectionReason: String? {
            if whitelisted == true { return "na sua whitelist" }
            if error != nil { return "fora das pastas que o tatu pode limpar" }
            return nil
        }
    }
    let dryRun: Bool
    let plan: [PlanItem]
    let totalFreed: Int64

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dryRun = try c.decode(Bool.self, forKey: .dryRun)
        plan = try c.array(.plan)
        totalFreed = try c.decode(Int64.self, forKey: .totalFreed)
    }
    private enum CodingKeys: String, CodingKey { case dryRun, plan, totalFreed }

    var active: [PlanItem] { plan.filter { !$0.isProtected && $0.size > 0 }.sorted { $0.size > $1.size } }
    var protected: [PlanItem] { plan.filter(\.isProtected) }
    var empty: [PlanItem] { plan.filter { !$0.isProtected && $0.size == 0 } }
}

struct PurgeDTO: Decodable, Sendable {
    struct Artifact: Decodable, Identifiable, Sendable {
        let project: String
        let name: String
        let path: String
        let size: Int64
        let idle: Int64 // time.Duration em nanossegundos
        let eligible: Bool
        let reason: String?
        var id: String { path }

        var idleDays: Int { Int(idle / 86_400_000_000_000) }
        var projectName: String { (project as NSString).lastPathComponent }
        var projectParent: String { (project as NSString).deletingLastPathComponent }

        /// Motivo de proteção (ADR-011/017) traduzido.
        var friendlyReason: String {
            guard let reason else { return "fica de fora" }
            let map: [(String, String)] = [
                ("active", "em uso recente"),
                ("contains .git", "tem repositório git próprio"),
                ("contains files tracked by git", "versionado no git do projeto"),
                ("contains untracked files", "arquivo novo não commitado"),
                ("no project file", "sem arquivo de projeto ao lado"),
                ("git tracking unverifiable", "git não pôde confirmar"),
                ("contains deployment key", "contém chave de deploy"),
                ("contains key material", "contém chave"),
                ("age unverifiable (unreadable", "subpasta ilegível — idade não verificável"),
                ("age unverifiable", "idade não verificável"),
            ]
            return map.first { reason.hasPrefix($0.0) }?.1 ?? reason
        }
    }
    let dryRun: Bool
    let artifacts: [Artifact]
    let total: Int64

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dryRun = try c.decode(Bool.self, forKey: .dryRun)
        artifacts = try c.array(.artifacts)
        total = try c.decodeIfPresent(Int64.self, forKey: .total) ?? 0
    }
    private enum CodingKeys: String, CodingKey { case dryRun, artifacts, total }

    var eligible: [Artifact] { artifacts.filter(\.eligible).sorted { $0.size > $1.size } }
    var excluded: [Artifact] { artifacts.filter { !$0.eligible } }
    var eligibleTotal: Int64 { eligible.reduce(0) { $0 + $1.size } }
    var projectCount: Int { Set(eligible.map(\.project)).count }
}

struct OrphansDTO: Decodable, Sendable {
    struct Orphan: Decodable, Identifiable, Sendable {
        let path: String
        let kind: String
        let size: Int64
        var id: String { path }

        var bundleID: String {
            let name = (path as NSString).lastPathComponent
            for ext in [".plist", ".savedState"] where name.hasSuffix(ext) {
                return String(name.dropLast(ext.count))
            }
            return name
        }

        /// Rótulo pela PASTA onde está (o `kind` do CLI agrupa WebKit e
        /// Containers como "container").
        var locationLabel: String {
            switch ((path as NSString).deletingLastPathComponent as NSString).lastPathComponent {
            case "Preferences": return "Preferências"
            case "Containers": return "Container"
            case "WebKit": return "Dados web"
            case "Caches": return "Cache"
            case "Application Support": return "Dados"
            case "Saved Application State": return "Estado salvo"
            case "Logs": return "Logs"
            default: return kindLabel
            }
        }

        var kindLabel: String {
            switch kind {
            case "preference": return "Preferências"
            case "container": return "Container"
            case "cache": return "Cache"
            case "data": return "Dados"
            case "log": return "Logs"
            default: return kind.capitalized
            }
        }
    }
    let dryRun: Bool
    let orphans: [Orphan]
    let freed: Int64
    let errors: [String]

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        dryRun = try c.decode(Bool.self, forKey: .dryRun)
        orphans = (try c.array(.orphans) as [Orphan]).sorted { $0.size > $1.size }
        freed = try c.decodeIfPresent(Int64.self, forKey: .freed) ?? 0
        errors = try c.array(.errors)
    }
    private enum CodingKeys: String, CodingKey { case dryRun, orphans, freed, errors }
}

struct HistoryRecord: Decodable, Identifiable, Equatable, Sendable {
    let time: String
    let mode: String // dry-run | trash | permanent | skipped
    let action: String
    let path: String
    let bytes: Int64
    let reason: String?
    var id: String { time + path + mode }
    var date: Date? { TatuDate.parse(time) }
    var isPreview: Bool { mode == "dry-run" }
}

/// `history --json` é um array — ou `null` sem registros.
struct HistoryList: Decodable, Sendable {
    let records: [HistoryRecord]
    init(from decoder: Decoder) throws {
        let c = try decoder.singleValueContainer()
        records = c.decodeNil() ? [] : try c.decode([HistoryRecord].self)
    }
}

// MARK: - Datas do Go (RFC 3339 com 0…9 dígitos de fração)

enum TatuDate {
    private static let withFraction: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f
    }()
    private static let plain: ISO8601DateFormatter = {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime]
        return f
    }()

    /// Normaliza a fração para 3 dígitos (o formatter não aceita 6 ou 9).
    static func parse(_ s: String) -> Date? {
        guard let dot = s.firstIndex(of: ".") else { return plain.date(from: s) }
        var end = s.index(after: dot)
        while end < s.endIndex, s[end].isNumber { end = s.index(after: end) }
        let digits = s[s.index(after: dot)..<end]
        let ms = String((digits + "000").prefix(3))
        return withFraction.date(from: s[..<dot] + "." + ms + s[end...])
    }
}

// MARK: - Histórico agrupado por dia

struct HistoryDay: Identifiable {
    let start: Date
    let title: String
    let records: [HistoryRecord]
    /// Início do dia, não o título: "19 de nov." se repete a cada ano.
    var id: Date { start }

    private static let dayFormatter: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "pt_BR")
        f.setLocalizedDateFormatFromTemplate("d MMM")
        return f
    }()
    private static let dayYearFormatter: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "pt_BR")
        f.setLocalizedDateFormatFromTemplate("d MMM y")
        return f
    }()

    static func group(_ records: [HistoryRecord], includePreviews: Bool, now: Date,
                      calendar: Calendar = .current, limit: Int = 300) -> [HistoryDay] {
        let dated = records
            .filter { includePreviews || !$0.isPreview }
            .compactMap { r in r.date.map { (r, $0) } }
            .sorted { $0.1 > $1.1 }
            .prefix(limit)
        var days: [HistoryDay] = []
        var current: (start: Date, items: [HistoryRecord])?
        let today = calendar.startOfDay(for: now)
        func title(_ start: Date) -> String {
            switch calendar.dateComponents([.day], from: start, to: today).day ?? 0 {
            case 0: return "Hoje"
            case 1: return "Ontem"
            default:
                let sameYear = calendar.component(.year, from: start) == calendar.component(.year, from: now)
                let f = sameYear ? dayFormatter : dayYearFormatter
                f.timeZone = calendar.timeZone
                return f.string(from: start)
            }
        }
        for (r, d) in dated {
            let start = calendar.startOfDay(for: d)
            if current?.start == start {
                current?.items.append(r)
            } else {
                if let c = current { days.append(HistoryDay(start: c.start, title: title(c.start), records: c.items)) }
                current = (start, [r])
            }
        }
        if let c = current { days.append(HistoryDay(start: c.start, title: title(c.start), records: c.items)) }
        return days
    }
}
