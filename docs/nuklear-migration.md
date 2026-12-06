# Nuklear migration

The native entry point is `cmd/osu-chart-native`. It uses the Go Nuklear
bindings, GLFW and OpenGL 2.1. The existing Wails entry point remains available
on this branch for comparison while native parity is checked.

## Cases to verify

| Area | Cases |
| --- | --- |
| Startup | Missing, valid, malformed and legacy credentials. Keep the old working client and file when a save fails. |
| Settings | Mask and reveal the secret, paste credentials, submit with Enter, prevent concurrent saves, show the result, open OAuth setup. |
| Players | Empty list, whitespace, duplicate names and aliases, failed profile/history requests, empty history, retry, remove and clear. |
| Modes | Four default and per-player modes, rapid changes, loading feedback, cache expiration and eviction, late replies after removal. |
| Chart | All 13 metrics, decimal score strings, missing values, invalid dates, unordered and singleton series, rank inversion, independent nearest timestamps, legend hiding, scroll zoom and drag pan. |
| Window | Narrow and high-DPI windows, keyboard and clipboard, minimize/restore, missing OpenGL support, repeated navigation, close during requests. |
| Contact | Bundled background and avatar, responsive parallax that settles, reduced motion, external links and Discord clipboard feedback. |
| Resources | Keep network work off the render thread. Retain one chart model per selected metric, release removed histories and player textures, reuse draw buffers, wait for events when idle. |
| Packaging | Build a Windows x64 binary with CGO. Verify runtime DLL dependencies and the minimum OpenGL version before replacing the public release. |

## Build on Windows

Install Go 1.23.12 and a 64-bit MinGW GCC toolchain. From PowerShell:

```powershell
$env:CGO_ENABLED = '1'
go build -buildvcs=false -tags opengl2 -o build/bin/osu-chart-native.exe ./cmd/osu-chart-native
go test -tags opengl2 ./internal/native/... ./backend/...
```

Run the executable yourself to check window rendering, real input, live API
behavior, and native graphics memory. Headless tests exercise the Go model and
Nuklear draw commands without opening a window.

The bindings are pinned to upstream commit `f0bd027f267b`. Both published
tags generate invalid cgo enum references with the tested toolchain. The
OpenGL renderer uses the binding's low-level draw commands with reusable
buffers and byte offsets scaled to the index size. MinGW emits warnings in
the pinned dependency's font-baking C code.

The native Settings page supports pasting the secret while masked. Select
**Show / edit secret** for direct editing. The chart uses a scrollable
legend and pages long hover lists with Page Up and Page Down. Contact starts
with the Windows animation preference and provides a Reduce motion control.

The bundled Nuklear font covers a limited set of glyphs. The input and backend
preserve UTF-8 usernames. Broader glyph coverage, native screen reader
integration, and the UI checks in the Window row still need verification
before switching the primary release.
