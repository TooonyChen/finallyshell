# Native Linux experiment results

[Test procedure](README.md#reproduce-on-linux) · [Raw measurements](evidence/) · [Tracking issue #382](https://github.com/TooonyChen/finallyshell/issues/382)

**Recommendation: keep MyGo in production.** NSGo supports a usable native
terminal session, but the measured build and memory costs are higher, the
latency result is not conclusive, and its public selection API does not yet
cover the anchored toolbar required by #358.

## Same-host comparison

Both implementations reuse the same FinallyShell SSH code, open separate
PTY channels against the same key-verified local fixture, and render the same
1080 × 650 session layout. Tests ran serially on Linux x86_64, AMD EPYC 9V45,
Go 1.27.5, Xvfb X11; NSGo used GTK with the Cairo renderer. The MyGo baseline is
a matched **session-only runner** pinned to FinallyShell's MyGo v0.11.1, not the
whole shipping app. Both frameworks use libghostty-vt but at their own pinned
revisions. No network latency, downloading dependencies, framebuffer capture
costs outside the app, or CI build time is attributed to either app.

| Measurement | NSGo v0.7.0 | MyGo v0.11.1 |
|---|---:|---:|
| Cold Go cache build (downloaded modules, `go build -p 4`) | 28.27 s | 14.03 s |
| Warm Go cache build (same command) | 0.07 s | 0.06 s |
| Launch → initial terminal paint, en | 230.72 ms | 139.79 ms |
| Launch → initial terminal paint, zh-Hans | 113.61 ms | 103.45 ms |
| Enter → visible ANSI marker, median of 12, en | 17.16 ms | 24.35 ms |
| Enter → visible ANSI marker, median of 12, zh-Hans | 21.00 ms | 23.03 ms |
| 9,000-line burst → completion paint, en | 50 ms | 40 ms |
| 9,000-line burst → completion paint, zh-Hans | 44 ms | 25 ms |
| Desktop process CPU for burst, en | 0.08 s | 0.05 s |
| Desktop process CPU for burst, zh-Hans | 0.08 s | 0.03 s |
| Idle → sampled peak RSS, en | 100.4 → 111.0 MiB | 68.4 → 77.4 MiB |
| Idle → sampled peak RSS, zh-Hans | 102.4 → 112.7 MiB | 41.6 → 50.2 MiB |

The table is the initial comparable pass, with one launch per locale and
one cold/warm build pair. Locale labels identify runs, not causes. In two
[follow-ups](evidence/compose/) ([clipboard-guarded run](evidence/guarded-retest/)),
English run medians were 22.91 and 16.62 ms for NSGo vs 24.80 and 22.60 ms
for MyGo. In one Chinese-locale retest MyGo led (24.61 vs 25.85 ms). English
idle RSS remained 100.2–100.5 MiB NSGo vs 68.1–68.6 MiB MyGo. Startup
rank reversed in the guarded retest, with other builds running, so it
is not a reliable distinction. The startup probe measures UI readiness after launch
with dependencies available, not a first install. Its background pixel can
appear before the initial shell prompt. Enter latency includes scheduling and
4 ms polling. CPU resolution is 10 ms on this host, and the batch completion
marker does not prove that each of its 9,000 lines rendered individually.
These runs are a directional sanity check, not a platform-wide performance
claim. The executable sizes are not directly comparable: NSGo embeds its
pinned terminal library; MyGo downloads its pinned library if missing.

## Live checks and actual screenshots

- Local builds and test runs for both backends. Both connected using the
  production SSH implementation, verified known hosts, executed separate
  commands over two PTYs, checked independent dimensions with `stty size`,
  and rejected a fixture host missing from known hosts. No hosted CI.
- In both real X11 apps: X11 drag-selection → keyboard copy transferred
  the expected marker to the X11 clipboard, with a separate sentinel to rule out the earlier clipboard contents; keyboard paste delivered shell
  commands; side-by-side split opened two live shells; dragging the divider
  produced visibly narrower terminal dimensions; Find highlighted two
  matches in the right pane. Closing that pane and splitting down opened a
  live bottom PTY, confirmed by its position and changed `stty size`.
- GTK's native Unicode hex composition (Ctrl+Shift+U) initially sent the
  shortcut and raw hex characters to the NSGo PTY. Letting GTK handle the
  shortcut fixed it in this runner. The terminal in both variants then
  committed exactly one UTF-8 你好 to the remote shell without using the
  clipboard for those characters.
- Both branches of the runner also cross-compiled for `windows/amd64` and
  `darwin/arm64` with `CGO_ENABLED=0`. This is **not** a Pinyin candidate-window
  test, a Windows/macOS runtime test, or a packaging/signing test. No claim
  of complete font, clipboard, HiDPI, or FinallyShell UX parity.

| Actual test window, same 1080 × 650 size | Screenshots |
|---|---|
| NSGo | [English](evidence/NSGo-en.png) · [简体中文](evidence/NSGo-zh-Hans.png) |
| MyGo | [English](evidence/MyGo-en.png) · [简体中文](evidence/MyGo-zh-Hans.png) |

![NSGo: two real shell panes and highlighted search results](evidence/NSGo-en.png)

![MyGo: equivalent shell panes and highlighted search results](evidence/MyGo-en.png)
