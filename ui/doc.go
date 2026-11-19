// Package ui fornece feedback de terminal animado (spinner, seções,
// picker multi-seleção e banner/mascote pixel art): denso, uma tela,
// atualização ao vivo. TTY-aware — em pipe/JSON a animação e o mascote
// viram no-op/texto puro e o spinner escreve em stderr, então stdout
// permanece parseável.
package ui
