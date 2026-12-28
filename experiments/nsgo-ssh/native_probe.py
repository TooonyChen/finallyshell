#!/usr/bin/env python3
"""Probe the two 1080x650 Linux test windows on a dedicated X11 display.

Runs harmless shell commands only against the selected key-verified loopback
fixture. Do not run this script on a display where anyone is working.
"""
import argparse
import ctypes as C
import json
import os
from pathlib import Path
import statistics
import subprocess as S
import time


def run(*cmd, **kw):
    return S.check_output(cmd, timeout=7, **kw)


def xdo(*args):
    return run("xdotool", *map(str, args))


def poll(fn, timeout=5):
    until = time.monotonic() + timeout
    while time.monotonic() < until:
        result = fn()
        if result:
            return result
        time.sleep(.004)
    raise TimeoutError(f"condition didn't arrive in {timeout}s")


def proc(pid):
    # Seek past the parenthesized comm; fields after it start with field 3.
    stat = Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()
    clocks = os.sysconf("SC_CLK_TCK")
    return (int(stat[11]) + int(stat[12])) / clocks, int(stat[21]) * os.sysconf("SC_PAGESIZE") / 2**20


class Display:
    def __init__(self):
        self.x11 = C.CDLL("libX11.so.6")
        self.x11.XOpenDisplay.argtypes = [C.c_char_p]
        self.x11.XOpenDisplay.restype = C.c_void_p
        self.x11.XGetImage.argtypes = [C.c_void_p, C.c_ulong, C.c_int, C.c_int,
                                      C.c_uint, C.c_uint, C.c_ulong, C.c_int]
        self.x11.XGetImage.restype = C.c_void_p
        self.x11.XGetPixel.argtypes = [C.c_void_p, C.c_int, C.c_int]
        self.x11.XGetPixel.restype = C.c_ulong
        self.x11.XDestroyImage.argtypes = [C.c_void_p]
        self.x11.XCloseDisplay.argtypes = [C.c_void_p]
        self.display = self.x11.XOpenDisplay(None)
        if not self.display:
            raise RuntimeError("could not open X11 display")

    def close(self):
        self.x11.XCloseDisplay(self.display)

    def band(self, window, x=227, y=42, h=42):
        image = self.x11.XGetImage(self.display, window, x, y, 1, h, ~0, 2)
        if not image:
            return set()
        try:
            return {self.x11.XGetPixel(image, 0, i) & 0xffffff for i in range(h)}
        finally:
            self.x11.XDestroyImage(image)


def clipboard(text):
    S.run(["xclip", "-selection", "clipboard", "-i"], input=text.encode(), check=True,
          stdout=S.DEVNULL, stderr=S.DEVNULL, timeout=5)


def capture(w, name):
    S.run(["import", "-window", str(w), str(name)], check=True, timeout=6)


def read_clipboard():
    return run("xclip", "-selection", "clipboard", "-o").decode()


def key(*names):
    xdo("key", "--clearmodifiers", *names)


def click(w, x, y):
    xdo("mousemove", "--window", w, x, y, "click", 1)


def prepare(cmd):
    # Explicit clipboard paste matches both terminals' standard Linux binding.
    clipboard(cmd)
    key("ctrl+shift+v")
    time.sleep(.06)


def command(cmd):
    prepare(cmd)
    key("Return")


def wait_window(title):
    result = S.run(["xdotool", "search", "--onlyvisible", "--name", f"^{title}$"], capture_output=True, timeout=2)
    if result.returncode == 0:
        return int(result.stdout.splitlines()[0])
    return None


def marker(color):
    r, g, b = color >> 16, color >> 8 & 255, color & 255
    return f"printf '\\033[H\\033[48;2;{r};{g};{b}m                        \\033[0m'"


def verify_gtk_compose(d, w):
    # Drive the native GTK input context, not the clipboard. The SSH shell
    # paints a marker only if it receives exactly one UTF-8 copy of 你好.
    ok = 0xfca512
    check = r"""IFS= read -r composed; if [ "$composed" = "$(printf '\344\275\240\345\245\275')" ]; then """
    command(check + marker(ok) + "; fi")
    time.sleep(.18)
    for code in ("4f60", "597d"):
        key("ctrl+shift+u")
        xdo("type", "--clearmodifiers", "--delay", "35", code)
        key("space")
        time.sleep(.1)
    key("Return")
    poll(lambda: ok in d.band(w), 3)


def verify_split_down(d, w):
    ok = 0xad80ff
    key("Escape")
    time.sleep(.1)
    click(w, 425, 21)  # close the right pane
    time.sleep(.12)
    click(w, 330, 21)  # open the bottom pane
    time.sleep(.25)
    click(w, 290, 448)
    check = r"""set -- $(stty size); if [ "$1" -lt 28 ] && [ "$2" -gt 90 ]; then """
    command(check + marker(ok) + "; fi")
    poll(lambda: ok in d.band(w, y=290, h=92) and ok not in d.band(w), 3)


def main(a):
    if a.addr.rpartition(":")[0] not in {"127.0.0.1", "[::1]"}:
        raise SystemExit("probe only runs against a disposable loopback SSH server")
    title = f"FinallyShell · {a.kind}"
    d = Display()
    a.out.mkdir(parents=True, exist_ok=True)
    try:
        with (a.out / f"{a.kind}.log").open("w") as log:
            env = os.environ.copy()
            if a.gtk_compose:
                env["GTK_IM_MODULE"] = "gtk-im-context-simple"
            launched = time.perf_counter()
            app = S.Popen([a.binary, "-addr", a.addr, "-user", a.user, "-identity", a.key,
                           "-known-hosts", a.known_hosts, "-lang", a.lang], stdout=log, stderr=log, env=env)
            try:
                w = poll(lambda: wait_window(title))
                poll(lambda: 0x1d1f21 in d.band(w))
                startup = (time.perf_counter() - launched) * 1000
                xdo("windowfocus", "--sync", w)
                click(w, 245, 75)
                prepare(r"stty -echo; PS1=; printf '\033[?25l\033[2J\033[H'")
                key("Return")
                time.sleep(.18)
                if a.smoke:
                    # Selection, then verify the exact visible unique marker was copied.
                    prepare(r"printf '\033[2J\033[H]copy-proof[\r\n'")
                    key("Return")
                    time.sleep(.1)
                    clipboard("clipboard-sentinel")
                    xdo("mousemove", "--window", w, 213, 61, "mousedown", 1,
                        "mousemove", "--window", w, 315, 61, "mouseup", 1)
                    key("ctrl+shift+c")
                    time.sleep(.06)
                    copied = read_clipboard()
                    if "copy-proof" not in copied:
                        raise AssertionError(f"drag-selected copy not observed: {copied!r}")
                delays = []
                for i in range(a.samples):
                    color = (0xff00c9, 0x00e0ff)[i % 2]
                    cmd = marker(color)
                    prepare(cmd)
                    start = time.perf_counter()
                    key("Return")
                    poll(lambda: color in d.band(w))
                    delays.append((time.perf_counter() - start) * 1000)
                base_cpu, idle_rss = proc(app.pid)
                workload = r"""awk 'BEGIN { for (i=0;i<9000;i++) printf "\033[32m%05d\033[0m finallyshell alpha beta 0123456789 \342\224\200\342\224\200\n", i }'"""
                done_color = 0xff64a8
                prepare(f"{workload}; {marker(done_color)}")
                start = time.perf_counter()
                key("Return")
                peak = idle_rss
                def done():
                    nonlocal peak
                    peak = max(peak, proc(app.pid)[1])
                    return done_color in d.band(w)
                poll(done, 20)
                elapsed = time.perf_counter() - start
                cpu, rss = proc(app.pid)
                if a.gtk_compose:
                    verify_gtk_compose(d, w)
                if a.smoke:
                    command(r"printf '\033[?25h\033[2J\033[HLEFT SSH SHELL\nwindow (rows cols): '; stty size; printf 'trace-needle\ntrace-needle\n\344\275\240\345\245\275 FinallyShell\n'")
                    time.sleep(.15)
                    click(w, 253, 21)
                    time.sleep(.3)
                    click(w, 730, 100)
                    command(r"printf '\033[2J\033[HRIGHT SSH SHELL\nwindow (rows cols): '; stty size; printf '\ntrace-needle\ntrace-needle\n\344\275\240\345\245\275 FinallyShell\n'")
                    time.sleep(.15)
                    # Drag the vertical divider to resize both live PTYs.
                    xdo("mousemove", "--window", w, 640, 230, "mousedown", 1,
                        "mousemove", "--window", w, 710, 230, "mouseup", 1)
                    time.sleep(.2)
                    click(w, 760, 110)
                    command(r"printf 'resized (rows cols): '; stty size")
                    time.sleep(.14)
                    key("ctrl+f")
                    time.sleep(.15)
                    xdo("type", "--clearmodifiers", "trace-needle")
                    time.sleep(.22)
                    capture(w, a.out / f"{a.kind}-{a.lang}.png")
                    if a.split_down:
                        verify_split_down(d, w)
                return {
                    "backend": a.kind,
                    "gtk_unicode_compose": "passed" if a.gtk_compose else "not run",
                    "bottom_split": "passed" if a.split_down else "not run",
                    "startup_ms": round(startup, 2),
                    "key_to_visible_ms": [round(d, 2) for d in delays],
                    "median_key_to_visible_ms": round(statistics.median(delays), 2),
                    "workload_render_s": round(elapsed, 3),
                    "workload_process_cpu_s": round(cpu - base_cpu, 3),
                    "idle_rss_mib": round(idle_rss, 1),
                    "workload_peak_sampled_rss_mib": round(max(peak, rss), 1),
                }
            finally:
                if "w" in locals() and app.poll() is None:
                    try:
                        capture(w, a.out / f"{a.kind}-{a.lang}-last.png")
                    except S.SubprocessError:
                        pass
                app.terminate()
                try:
                    app.wait(timeout=4)
                except S.TimeoutExpired:
                    app.kill()
                    app.wait()
    finally:
        d.close()


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("kind", choices=["NSGo", "MyGo"])
    p.add_argument("binary")
    p.add_argument("--addr", required=True)
    p.add_argument("--user", required=True)
    p.add_argument("--key", required=True)
    p.add_argument("--known-hosts", required=True)
    p.add_argument("--lang", choices=["en", "zh-Hans"], default="en")
    p.add_argument("--out", type=Path, required=True)
    p.add_argument("--samples", type=int, default=12)
    p.add_argument("--smoke", action="store_true")
    p.add_argument("--gtk-compose", action="store_true", help="verify GTK Unicode hex composition (not Pinyin)")
    p.add_argument("--split-down", action="store_true", help="also close the right pane and open a bottom pane")
    args = p.parse_args()
    if args.split_down and not args.smoke:
        p.error("--split-down requires --smoke")
    if args.samples < 2:
        p.error("use at least 2 response samples")
    print(json.dumps(main(args), indent=2))
