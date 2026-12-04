// Package ui provides animated terminal feedback (spinner, sections,
// multi-select picker and pixel art banner/mascot): dense, one screen,
// live updates. TTY-aware — on a pipe/JSON the animation and the mascot
// become no-ops/plain text and the spinner writes to stderr, so stdout
// stays parseable.
package ui
