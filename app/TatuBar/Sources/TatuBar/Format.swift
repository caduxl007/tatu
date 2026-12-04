import Foundation

/// UI formatting (en-US). Formatters are expensive: created once.
enum Fmt {
    private static let number: NumberFormatter = {
        let f = NumberFormatter()
        f.locale = Locale(identifier: "en_US")
        f.numberStyle = .decimal
        f.minimumFractionDigits = 0
        return f
    }()

    /// Base 1000 (like Finder). One decimal place below 100, whole number above:
    /// "108 GB", "14.6 GB" — a summary, not forensics.
    static func bytes(_ b: Int64) -> String {
        if b == 0 { return "0 KB" }
        let units = ["B", "KB", "MB", "GB", "TB", "PB"]
        var v = Double(b)
        var i = 0
        while v >= 1000 && i < units.count - 1 {
            v /= 1000
            i += 1
        }
        if v >= 999.5 && i < units.count - 1 { // 999.6 MB → 1 GB
            v /= 1000
            i += 1
        }
        number.maximumFractionDigits = (i <= 1 || v >= 100) ? 0 : 1
        return "\(number.string(from: NSNumber(value: v)) ?? "\(v)") \(units[i])"
    }

    /// "106.7 GB" → ("106.7", "GB"): big number, smaller unit.
    static func bytesParts(_ b: Int64) -> (value: String, unit: String) {
        let s = bytes(b)
        guard let space = s.lastIndex(where: { $0 == " " || $0 == "\u{00A0}" }) else { return (s, "") }
        return (String(s[..<space]), String(s[s.index(after: space)...]))
    }

    static func relative(_ date: Date, now: Date) -> String {
        let s = max(0, now.timeIntervalSince(date))
        switch s {
        case ..<60: return "just now"
        case ..<3600: return "\(Int(s / 60)) min ago"
        case ..<86400: return "\(Int(s / 3600)) h ago"
        default:
            let d = Int(s / 86400)
            return d == 1 ? "1 day ago" : "\(d) days ago"
        }
    }

    static func idle(days: Int) -> String {
        days == 1 ? "idle for 1 day" : "idle for \(days) days"
    }

    static func count(_ n: Int, _ singular: String, _ plural: String) -> String {
        "\(n) \(n == 1 ? singular : plural)"
    }

    static func percent(_ v: Double) -> String {
        String(format: "%.0f%%", v)
    }

    /// Short path for lists: ~ in place of the home directory.
    static func path(_ p: String) -> String {
        let home = NSHomeDirectory()
        return p.hasPrefix(home) ? "~" + p.dropFirst(home.count) : p
    }

    private static let timeFormatter: DateFormatter = {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US")
        f.dateFormat = "HH:mm"
        return f
    }()

    static func time(_ d: Date) -> String { timeFormatter.string(from: d) }
}
