# FinallyShell SSH 会话实验

[English](README.md) · [实测结果和截图](RESULTS.md) · [跟踪 Issue](https://github.com/TooonyChen/finallyshell/issues/382)

这是 **NSGo 0.7.0** 与 **MyGo 0.11.1** 的可选桌面实验，不改正式客户端或其 Go 模块。两个窗口复用 FinallyShell 的 `sshx.Dial`、`OpenShell` 和主机密钥校验。分屏在同一条 SSH 连接上开独立的 PTY。支持单会话、左右／上下分屏、拖动分隔线、原生选区和剪贴板、终端内查找。不包括连接管理、多会话标签、SFTP 页面、设置、集成或正式打包。

## 构建与使用

用 Go 1.27.5 或更新版本，在本目录执行：[构建命令](README.md#build-and-use)。必须先核对主机密钥。默认使用系统 SSH agent，也可用 `-identity` 或私有 `-password-file`。用 `-lang zh-Hans` 切换简体中文。Linux 上 NSGo 需要 GTK 4.14+、Pango 和 Cairo。MyGo 若无缓存会下载固定版本的 libghostty-vt；NSGo 则内置自己的固定版本。两份二进制的内置文件不同。

## 在 Linux 复现

使用临时测试机器或账号，按[复现命令](README.md#reproduce-on-linux)生成一次性密钥、启动仅绑定本机回环地址的 SSH 测试服务器，并运行两组 Go 测试。测试使用真实 OS shell 的 PTY，不需要 root 或 sshd。原生体验请在独立 X11 显示中用 `native_probe.py` 跑两版。脚本发送实际键鼠事件，请不要在有人用的桌面运行。延迟是回环 SSH 的按键到色块画出时间，不是公网延迟或帧率；CPU 和 RSS 只统计桌面进程，不含测试服务器。

## 当前结果与限制

两版的实测均覆盖密钥登录、独立的两路 shell、上下／左右分屏、拖动改尺寸、查找、选区复制粘贴和未知主机密钥的拒绝。GTK 十六进制输入实测向远端发送「你好」，但没有验证拼音候选词窗口。Windows x64 和 macOS ARM64 均交叉编译成功，不代表运行验收。NSGo 0.7.0 有选区状态和剪贴板操作，但没有公开选区定位或拖动阶段 API，不能直接实现 #358 的选区悬浮按钮。此实验不足以替换正式 MyGo 客户端；Linux 虚拟显示不代表 Windows、macOS、真实拼音输入法或发布打包已经验收。可选的 Linux 测试服务器使用 [creack/pty](https://github.com/creack/pty)。

