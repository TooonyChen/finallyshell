# FinallyShell SSH session experiment

[简体中文](README.zh-CN.md) · [Measurements and screenshots](RESULTS.md) · [Tracking issue](https://github.com/TooonyChen/finallyshell/issues/382)

This opt-in desktop runner compares **NSGo 0.7.0** with **MyGo 0.11.1**. The
production UI and Go module are unchanged. Both windows use the same
FinallyShell `sshx.Dial`/`OpenShell` and known-hosts handling; splits open
another PTY channel on the existing SSH connection. Both expose one session,
horizontal and vertical splits with resizable panes, native selection and
clipboard actions, and an in-pane find bar. It does not migrate the
connection manager, tab management, SFTP UI, settings, integrations, or
production packaging.

## Build and use

From this directory, using Go 1.27.5 or later:

```sh
go build -o /tmp/nsgo-ssh .
go build -tags mygo -o /tmp/mygo-ssh .
/tmp/nsgo-ssh -addr example.com:22 -user me \
  -known-hosts "$HOME/.ssh/known_hosts" -identity "$HOME/.ssh/id_ed25519"
```

Use an already-verified host key. The experiment will not accept new host
keys when they are missing. Omit `-identity` to use the system SSH agent
(including for passphrase-protected keys), or use a private `-password-file`.
Use `-lang zh-Hans` for Simplified Chinese. On Linux, NSGo requires GTK
4.14+, Pango and Cairo; MyGo downloads its pinned libghostty-vt on first
run if it is not already cached. NSGo bundles its own pinned build. The
two executables therefore include different packaged bits.

## Reproduce on Linux

Use a disposable test machine/account. This creates an SSH server bound only
to `127.0.0.1`, with an ephemeral key pair and normal OS shell PTYs. It does
not need root or a running sshd. The client will not send test commands to a
non-loopback address.

```sh
d=$(mktemp -d)
ssh-keygen -q -t ed25519 -N '' -f "$d/host"
ssh-keygen -q -t ed25519 -N '' -f "$d/client"
printf '[127.0.0.1]:39035 ' > "$d/known_hosts"
cat "$d/host.pub" >> "$d/known_hosts"
go build -o "$d/ssh-fixture" ./cmd/ssh-fixture
TMPDIR="$d" "$d/ssh-fixture" -host-key "$d/host" -authorized-key "$d/client.pub" &
fixture=$!
trap 'kill "$fixture" 2>/dev/null || true; rm -rf "$d"' EXIT
export EXPERIMENT_SSH_ADDR=127.0.0.1:39035 EXPERIMENT_SSH_USER=fixture
export EXPERIMENT_SSH_KEY="$d/client" EXPERIMENT_SSH_KNOWN_HOSTS="$d/known_hosts"
go test -race -v ./...
go test -race -v -tags mygo ./...
```

To reproduce the native X11 measurements, use a dedicated display (for
example, `xvfb-run -a --server-args='-screen 0 1440x900x24'`) and install
`python3`, `xdotool`, `xclip`, ImageMagick's `import` and the Linux runtime
dependencies. The probe sends real X11 keyboard and pointer events; don't
run it on a display used by anyone else. Keep the fixture above running and
substitute your backend's executable:

```sh
GDK_BACKEND=x11 GSK_RENDERER=cairo python3 native_probe.py NSGo /tmp/nsgo-ssh \
  --addr "$EXPERIMENT_SSH_ADDR" --user "$EXPERIMENT_SSH_USER" \
  --key "$EXPERIMENT_SSH_KEY" --known-hosts "$EXPERIMENT_SSH_KNOWN_HOSTS" \
  --out /tmp/ssh-probe --smoke --split-down --gtk-compose
```

For the baseline, use `MyGo /tmp/mygo-ssh`; pass `--lang zh-Hans` for
the Simplified Chinese render. `--split-down` additionally checks a bottom
PTY after closing the horizontal split. `--gtk-compose` exercises GTK's
hex Unicode input and checks the exact committed Chinese text over SSH
(not a Pinyin test). Compare from matching host and display conditions.
Latency measures Enter-to-painted ANSI color marker on loopback, not internet RTT
or frame rate. The CPU and RSS probes measure the desktop process, not the
SSH server, after the terminal opens.

## Status and limits

The live SSH integration tests exercise verified key login, two distinct
shell channels, each channel's PTY resize, and rejection of an unknown key.
NSGo v0.7.0 has selection state and clipboard actions but not a public
selection anchor or drag phase. That is not enough to implement the
anchored toolbar requested in #358. Keep production MyGo while evaluating
the experiment; it is not a replacement by itself. A virtual Linux display
does not verify native Windows and macOS behavior, real Pinyin IME or
packaging. Cross-compilation checks are recorded in [the results](RESULTS.md). The optional fixture uses [creack/pty](https://github.com/creack/pty)
only on Linux.

