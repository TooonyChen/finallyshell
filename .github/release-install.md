## Install

| System | File |
|---|---|
| macOS (Apple silicon) | `finallyshell-<version>-arm64.dmg` |
| macOS (Intel) | `finallyshell-<version>-amd64.dmg` |
| Windows (x64) | `finallyshell-setup-<version>-amd64.exe`, or the portable `finallyshell-<version>-windows-amd64.zip` |
| Debian, Ubuntu (x64) | `finallyshell_<version>_amd64.deb` |
| Arch Linux (x64) | `finallyshell-<version>-1-x86_64.pkg.tar.zst` |
| Other Linux (x64) | `finallyshell-<version>-linux-amd64.tar.gz` with `install.sh`: `sh install.sh` installs it in `~/.local` |
| Debian, Ubuntu (ARM64) | `finallyshell_<version>_arm64.deb` |
| Arch Linux ARM (ARM64) | `finallyshell-<version>-1-aarch64.pkg.tar.zst` |
| Other Linux (ARM64) | `finallyshell-<version>-linux-arm64.tar.gz` with `install.sh`: `sh install.sh` installs it in `~/.local` |

On Arch Linux and Arch Linux ARM, run `sudo pacman -U` followed by the path to the downloaded `.pkg.tar.zst` file. Launch Finallyshell from the application menu or run `finallyshell` in a terminal. For previews, the Arch package version omits the hyphen before `preview`: `0.6.1-preview.7` becomes `0.6.1preview.7`.

The macOS app is not notarized by Apple yet, so macOS blocks it the first time. After dragging it to Applications, run:

```sh
xattr -dr com.apple.quarantine /Applications/Finallyshell.app
```

or open System Settings, Privacy & Security, and click "Open Anyway". Windows SmartScreen may also warn about the unsigned installer: click "More info", then "Run anyway".

Check a download with `sha256sum -c --ignore-missing SHA256SUMS`.

Finallyshell is offered under the PolyForm Noncommercial License 1.0.0 or the PolyForm Internal Use License 1.0.0 (`LICENSE.txt`); `THIRD_PARTY_LICENSES.txt` lists the software it includes.

## Updates

Finallyshell checks for new versions and updates itself (Options › General › Updates), except for `.deb` and `.pkg.tar.zst` installations. To upgrade those, download and install the new package. Versions up to 0.2.0 cannot update themselves: install this release, or a later one, by hand once. The `update-*.json` and `.delta` files, and the `.tar.gz` of macOS and Windows, are the app's updates; you don't need to download them.

## 安装

| 系统 | 文件 |
|---|---|
| macOS（Apple 芯片） | `finallyshell-<版本>-arm64.dmg` |
| macOS（Intel 芯片） | `finallyshell-<版本>-amd64.dmg` |
| Windows（x64） | 安装程序 `finallyshell-setup-<版本>-amd64.exe`，或便携版 `finallyshell-<版本>-windows-amd64.zip` |
| Debian、Ubuntu（x64） | `finallyshell_<版本>_amd64.deb` |
| Arch Linux（x64） | `finallyshell-<版本>-1-x86_64.pkg.tar.zst` |
| 其他 Linux（x64） | `finallyshell-<版本>-linux-amd64.tar.gz` 和 `install.sh`：运行 `sh install.sh` 装到 `~/.local` |
| Debian、Ubuntu（ARM64） | `finallyshell_<版本>_arm64.deb` |
| Arch Linux ARM（ARM64） | `finallyshell-<版本>-1-aarch64.pkg.tar.zst` |
| 其他 Linux（ARM64） | `finallyshell-<版本>-linux-arm64.tar.gz` 和 `install.sh`：运行 `sh install.sh` 装到 `~/.local` |

在 Arch Linux 和 Arch Linux ARM 上，运行 `sudo pacman -U`，后接下载的 `.pkg.tar.zst` 文件路径。安装后可从应用菜单启动，也可在终端运行 `finallyshell`。预览版的 Arch 包版本号会省略 `preview` 前的连字符，例如 `0.6.1-preview.7` 写作 `0.6.1preview.7`。

macOS 版还没有经过 Apple 公证，第一次打开会被 macOS 拦下。把它拖进“应用程序”文件夹后，运行：

```sh
xattr -dr com.apple.quarantine /Applications/Finallyshell.app
```

或者在“系统设置 › 隐私与安全性”里点“仍要打开”。Windows 的 SmartScreen 可能会提示安装程序没有签名，点“更多信息”，再点“仍要运行”。

用 `sha256sum -c --ignore-missing SHA256SUMS` 校验下载的文件。

Finallyshell 以 PolyForm Noncommercial License 1.0.0 或 PolyForm Internal Use License 1.0.0 授权（`LICENSE.txt`）；`THIRD_PARTY_LICENSES.txt` 列出了它包含的软件。

## 更新

Finallyshell 会检查新版本并自行更新（选项 › 常规 › 更新），但 `.deb` 和 `.pkg.tar.zst` 安装包除外，需下载并安装新版软件包。0.2.0 及更早的版本不能自行更新：请手动安装一次这个版本或之后的版本。`update-*.json`、`.delta` 文件，以及 macOS 和 Windows 的 `.tar.gz`，是给应用自动更新用的，不需要下载。
