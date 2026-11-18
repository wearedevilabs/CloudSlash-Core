// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

// Package ops is CloudSlash's shared operations layer: typed, UI-free
// operations that both the CLI (cobra) and the TUI (bubbletea) call.
//
// Rules for this package:
//   - No cobra, bubbletea, or lipgloss imports — operations never render.
//   - Operations return typed results; presentation belongs to the caller.
//   - Errors are returned, never printed.
package ops
