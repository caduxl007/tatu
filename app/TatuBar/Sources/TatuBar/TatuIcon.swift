import AppKit

// Armadillo (tatu) pixel-art mascot — SAME grid and palette as ui/mascot.go,
// ported to render as an NSImage via CGContext (raw RGBA buffer;
// NSBitmapImageRep.setColor with a malformed colorspace paints nothing —
// that was the invisible-icon bug).
enum TatuIcon {
    static let grid = [
        ".............AA...BB....",
        ".............ABA.BBB....",
        ".............ABA.BBB....",
        ".............ABABBB.....",
        "..........CCCKABBBBB....",
        ".......DDCCCCKBAAABBB...",
        "......EDKCCCCKAAFGABB...",
        ".....DEDKCCCCKAAFFAABB..",
        "....EDEEKCCCCCKAAAAAABB.",
        "....EDDEDKCCCCCKAAAAAAHH",
        "...DEEDEEKCCCCCKKKAAAAA.",
        "...DKEEDEDKCCCKBBI......",
        "...DDKEEDEDKKKBBB.......",
        ".E.DDDKEEDKBAAABJB......",
        "E.E.DDDKDKABBAA.BB......",
        "J....DDDKAAABBA.B.......",
        "JEDED...AABBBB..........",
        ".JEDE..AAAAA.BBB........",
    ]

    /// RGBA palette (uint8) — values identical to ui/mascot.go.
    static let palette: [Character: (r: UInt8, g: UInt8, b: UInt8)] = [
        "A": (236, 183, 115),
        "B": (201, 145, 89),
        "J": (158, 110, 72),
        "C": (204, 102, 62),
        "I": (178, 87, 54),
        "E": (200, 123, 74),
        "D": (83, 100, 120),
        "K": (34, 38, 46),
        "F": (56, 31, 27),
        "G": (255, 255, 255),
        "H": (243, 114, 93),
    ]

    /// Renders the grid as a pixel-art NSImage.
    /// Bitmap is `pixel`x per cell; NSImage is declared in POINTS = grid
    /// dimensions (e.g. 24x18 pt with a 2x bitmap = sharp on Retina).
    private static func render(colorful: Bool, pixel: Int) -> NSImage {
        let cols = grid[0].count
        let rows = grid.count
        let w = cols * pixel, h = rows * pixel

        var buf = [UInt8](repeating: 0, count: w * h * 4) // zeroed RGBA = transparent
        for (y, row) in grid.enumerated() {
            for (x, ch) in row.enumerated() {
                let rgb: (r: UInt8, g: UInt8, b: UInt8)
                if colorful {
                    guard let c = palette[ch] else { continue }
                    rgb = c
                } else {
                    guard ch != "." else { continue }
                    rgb = (0, 0, 0) // silhouette: template images use the alpha
                }
                for dy in 0..<pixel {
                    for dx in 0..<pixel {
                        let px = x * pixel + dx
                        // CGContext buffer: the first row in memory IS already
                        // the top of the image — no flip (flipping turned it upside down)
                        let py = y * pixel + dy
                        let i = (py * w + px) * 4
                        buf[i] = rgb.r; buf[i + 1] = rgb.g; buf[i + 2] = rgb.b; buf[i + 3] = 255
                    }
                }
            }
        }

        let ctx = CGContext(
            data: &buf, width: w, height: h, bitsPerComponent: 8,
            bytesPerRow: w * 4, space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        )!
        let cg = ctx.makeImage()!
        let rep = NSBitmapImageRep(cgImage: cg)

        let img = NSImage(size: NSSize(width: cols, height: rows))
        img.addRepresentation(rep)
        return img
    }

    /// Silhouette for the MENU BAR: template → follows the system theme.
    static let menuBar: NSImage = {
        let img = render(colorful: false, pixel: 2)
        img.isTemplate = true
        return img
    }()

    /// Colored sprite for the window HEADER (24x18 pt, 2x bitmap).
    static let colorful: NSImage = render(colorful: true, pixel: 2)
}
