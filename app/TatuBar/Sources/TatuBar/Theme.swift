import SwiftUI

/// Paleta tirada do mascote pixel art (ui/mascot.go / TatuIcon): o casco,
/// as placas e a cauda. Texto usa as cores semânticas do sistema para
/// acompanhar claro/escuro sobre o vidro; a paleta é só acento.
enum Tone {
    /// Casco (C). Espaço usado; ações PERMANENTES.
    static let shell = Color(red: 204 / 255, green: 102 / 255, blue: 62 / 255)
    /// Placas (A). O que pode voltar com segurança.
    static let plate = Color(red: 236 / 255, green: 183 / 255, blue: 115 / 255)
    /// Couro (B).
    static let clay = Color(red: 201 / 255, green: 145 / 255, blue: 89 / 255)
    /// Cauda (D). Ações REVERSÍVEIS (Lixeira).
    static let slate = Color(red: 83 / 255, green: 100 / 255, blue: 120 / 255)
}

/// Escala tipográfica: Rounded para números e títulos (conversa com o
/// pixel art), Text no corpo, Mono só para caminhos de arquivo de verdade.
enum TypeScale {
    static let display = Font.system(size: 30, weight: .semibold, design: .rounded)
    static let displayUnit = Font.system(size: 15, weight: .semibold, design: .rounded)
    static let title = Font.system(size: 15, weight: .semibold, design: .rounded)
    static let row = Font.system(size: 13, weight: .medium)
    static let amount = Font.system(size: 13, weight: .semibold, design: .rounded)
    static let body = Font.system(size: 12)
    static let caption = Font.system(size: 11)
    static let captionStrong = Font.system(size: 11, weight: .semibold)
    static let path = Font.system(size: 10, design: .monospaced)
}

enum Metrics {
    static let width: CGFloat = 360
    static let height: CGFloat = 440
    static let gutter: CGFloat = 14
    static let rowRadius: CGFloat = 10
    static let groupRadius: CGFloat = 14
}

/// Movimento: curto e amortecido; nada pisca. Reduce Motion vira opacidade.
enum Motion {
    static let nav = Animation.spring(response: 0.34, dampingFraction: 0.86)
    static let morph = Animation.spring(response: 0.32, dampingFraction: 0.8)
    static let meter = Animation.spring(response: 0.7, dampingFraction: 0.9)
}
