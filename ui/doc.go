// Package ui fornece feedback de terminal animado (spinner, seções,
// picker multi-seleção): denso, uma tela, atualização ao vivo. TTY-aware
// — em pipe/JSON a animação é no-op e o spinner escreve em stderr, então
// stdout permanece parseável.
package ui
