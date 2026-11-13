# CleanBar (menu bar app)

App SwiftUI (macOS 13+) que vive na barra de menus e consome o binário `tatu` via JSON.

## Build

1. Instale o CLI:
   ```sh
   make install   # copia bin/tatu para /usr/local/bin
   ```
2. Abra o Xcode, crie um App macOS novo (SwiftUI, "App" lifecycle) chamado `CleanBar`,
   substitua o `CleanBarApp.swift` gerado pelo deste diretório.
3. No Info.plist:
   - `LSUIElement = YES` (sem ícone no Dock)
   - `TatuBinaryPath = /usr/local/bin/tatu` (opcional; é o default)
4. Assinatura: para uso próprio, "Sign to Run Locally" basta. Para distribuir:
   Developer ID + notarização + (futuro) helper privilegiado via SMAppService.

## Contrato com o CLI

O app nunca deleta nada por conta própria — todo trabalho passa pelo `tatu`,
que valida caminhos, roteia para Trash quando configurado e registra no
operations.log. O app é só camada de apresentação.
