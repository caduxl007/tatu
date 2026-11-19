import AppKit

// Mascote pixel art do tatu — MESMA grade e paleta do ui/mascot.go,
// portadas para renderizar como NSImage:
//   - menuBar: silhueta template (isTemplate) — adapta ao tema claro/escuro
//   - colorful: sprite colorido para dentro da janela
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

    static let palette: [Character: NSColor] = [
        "A": NSColor(red: 236/255, green: 183/255, blue: 115/255, alpha: 1),
        "B": NSColor(red: 201/255, green: 145/255, blue: 89/255, alpha: 1),
        "J": NSColor(red: 158/255, green: 110/255, blue: 72/255, alpha: 1),
        "C": NSColor(red: 204/255, green: 102/255, blue: 62/255, alpha: 1),
        "I": NSColor(red: 178/255, green: 87/255, blue: 54/255, alpha: 1),
        "E": NSColor(red: 200/255, green: 123/255, blue: 74/255, alpha: 1),
        "D": NSColor(red: 83/255, green: 100/255, blue: 120/255, alpha: 1),
        "K": NSColor(red: 34/255, green: 38/255, blue: 46/255, alpha: 1),
        "F": NSColor(red: 56/255, green: 31/255, blue: 27/255, alpha: 1),
        "G": NSColor(red: 1, green: 1, blue: 1, alpha: 1),
        "H": NSColor(red: 243/255, green: 114/255, blue: 93/255, alpha: 1),
    ]

    /// Renderiza a grade como NSImage pixel art.
    private static func render(colorful: Bool, pixel: Int) -> NSImage {
        let cols = grid[0].count
        let rows = grid.count
        let w = cols * pixel, h = rows * pixel
        let rep = NSBitmapImageRep(
            bitmapDataPlanes: nil, pixelsWide: w, pixelsHigh: h,
            bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true,
            isPlanar: false, colorSpaceName: .deviceRGB,
            bytesPerRow: 0, bitsPerPixel: 0
        )!
        for (y, row) in grid.enumerated() {
            for (x, ch) in row.enumerated() {
                guard ch != "." else { continue } // pixels não setados ficam transparentes
                let c = colorful ? (palette[ch] ?? .black) : .black
                for dy in 0..<pixel {
                    for dx in 0..<pixel {
                        rep.setColor(c, atX: x * pixel + dx, y: h - 1 - (y * pixel + dy))
                    }
                }
            }
        }
        let img = NSImage(size: NSSize(width: w, height: h))
        img.addRepresentation(rep)
        return img
    }

    /// Silhueta para a BARRA DE MENUS: template → segue o tema do sistema.
    static let menuBar: NSImage = {
        // 2px por pixel: ~48x36px nítido em Retina (o bitmap é 2x; para
        // menu bar usamos direto essa resolução)
        let img = render(colorful: false, pixel: 2)
        img.isTemplate = true
        return img
    }()

    /// Sprite colorido para o HEADER da janela.
    static let colorful: NSImage = render(colorful: true, pixel: 2)
}
