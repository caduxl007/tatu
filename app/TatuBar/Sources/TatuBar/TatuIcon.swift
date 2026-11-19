import AppKit

// Mascote pixel art do tatu — MESMA grade e paleta do ui/mascot.go,
// portadas para renderizar como NSImage via CGContext (buffer RGBA direto;
// NSBitmapImageRep.setColor com colorspace mal-formado não pinta nada —
// foi o bug do ícone invisível).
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

    /// Paleta em RGBA (uint8) — valores idênticos ao ui/mascot.go.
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

    /// Renderiza a grade como NSImage pixel art.
    /// Bitmap `pixel`x por célula; NSImage declarado em PONTOS = dimensão
    /// da grade (ex.: 24x18 pt com bitmap 2x = nítido em Retina).
    private static func render(colorful: Bool, pixel: Int) -> NSImage {
        let cols = grid[0].count
        let rows = grid.count
        let w = cols * pixel, h = rows * pixel

        var buf = [UInt8](repeating: 0, count: w * h * 4) // RGBA zerado = transparente
        for (y, row) in grid.enumerated() {
            for (x, ch) in row.enumerated() {
                let rgb: (r: UInt8, g: UInt8, b: UInt8)
                if colorful {
                    guard let c = palette[ch] else { continue }
                    rgb = c
                } else {
                    guard ch != "." else { continue }
                    rgb = (0, 0, 0) // silhueta: template usa a alpha
                }
                for dy in 0..<pixel {
                    for dx in 0..<pixel {
                        let px = x * pixel + dx
                        // buffer do CGContext: primeira linha em memória JÁ é
                        // o topo da imagem — sem flip (o flip deixava de cabeça pra baixo)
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

    /// Silhueta para a BARRA DE MENUS: template → segue o tema do sistema.
    static let menuBar: NSImage = {
        let img = render(colorful: false, pixel: 2)
        img.isTemplate = true
        return img
    }()

    /// Sprite colorido para o HEADER da janela (24x18 pt, bitmap 2x).
    static let colorful: NSImage = render(colorful: true, pixel: 2)
}
