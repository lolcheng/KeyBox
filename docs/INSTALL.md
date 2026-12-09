# 安装和构建 KeyBox 0.4.0-rc.1

KeyBox 是本地 age 加密工具。桌面程序提供加解密和加密密钥库，命令行提供流式文件操作。程序运行时无需联网。此版本为发布候选，原生验收范围见项目的 `docs/P4_REPORT.md`。

## Ubuntu 24.04 amd64

在下载目录运行 `sha256sum -c SHA256SUMS`。安装 `.deb` 后在应用列表打开 KeyBox，或运行 `keybox-gui`。终端命令为 `keybox`。

```bash
sudo apt install ./keybox_0.4.0~rc.1_amd64.deb
keybox --version
keybox-gui
```

也可解压 `.tar.gz`，从解压目录运行 `./keybox-gui` 和 `./keybox`。压缩包中的图形程序需要 Ubuntu 的图形运行库和桌面会话。文件选择器优先使用桌面 portal，在缺少可用 portal 时使用应用内选择器。中文显示需要系统中文字体，例如 `fonts-noto-cjk`。

## Windows 10/11 amd64

用 PowerShell 的 `Get-FileHash -Algorithm SHA256 -LiteralPath <文件>` 核对文件摘要。独立桌面 EXE 可直接启动。也可解压 ZIP 到本地目录，启动 `KeyBox.exe`，并在 Windows Terminal 或 PowerShell 中运行 `./cli/keybox.exe --version`。密钥库和敏感输出需放在具有访问控制列表的本地文件系统上。推荐使用默认 LocalAppData 下的 NTFS 分区。

候选包未做 Authenticode 签名。Windows Defender SmartScreen 或组织策略可能提示发布者未知或阻止启动。核对发行来源与摘要，并遵守设备的安全策略。保存时由 KeyBox 管理覆盖确认。

## macOS Apple Silicon 和 Intel

使用与机器架构匹配的发行物。Apple Silicon 使用 `arm64`，Intel 使用 `amd64`。运行 `shasum -a 256 -c SHA256SUMS`。打开 DMG 并将 `KeyBox.app` 拖入 Applications，或从 `*-app.zip` 解出应用。DMG 中另外包含 `cli/keybox`。使用 `file KeyBox.app/Contents/MacOS/KeyBox` 可核对程序架构。

打包脚本使用 ad-hoc 签名满足本机代码完整性要求，未配置 Developer ID 签名或 Apple 公证。Gatekeeper 可能对下载的候选包显示警告或阻止打开。仅使用经核验的发行物，并遵守设备的安全策略。跑桌面验收时需要已登录且可以显示窗口的图形会话。

SHA-256 用于核对下载文件内容。请通过可信的发行渠道取得对应的校验文件。

## 首次启动和存储位置

首次启动时设置主密码。日常使用请通过 **Settings / 设置** 导出加密备份，并保存创建该备份时使用的主密码。迁移电脑时在新机器恢复这份备份。明确确认后导出的私钥文件为明文，请放在受访问控制的本地目录。

| 平台 | 加密密钥库 |
| --- | --- |
| Linux | `${XDG_CONFIG_HOME:-$HOME/.config}/keybox/vault.age` |
| Windows | `%LOCALAPPDATA%\keybox\vault.age` |
| macOS | `~/Library/Application Support/keybox/vault.age` |

Linux 和 macOS 的库目录与库文件分别需要 `0700` 与 `0600`，并由当前用户所有。macOS 还会检查扩展 ACL。Windows 检查所有者及受保护 DACL，只允许当前用户和 SYSTEM。复制现有密钥库时可能改变权限，建议使用界面中的备份恢复流程。进程崩溃或被强制终止后，目标目录或系统临时目录可能保留受保护的暂存文件。

## 从源码构建

需 Go 1.26、Python 3.11 或更高版本以及适用平台的 C 工具链。依赖下载只发生在构建阶段。

Ubuntu 安装 `gcc pkg-config libgl1-mesa-dev xorg-dev` 后执行。

```bash
mkdir -p build
CGO_ENABLED=0 go build -trimpath -o build/keybox ./cmd/keybox
CGO_ENABLED=1 go build -trimpath -o build/keybox-gui ./cmd/keybox-gui
go test -count=1 ./...
python3 scripts/package_release.py --os linux --arch amd64 --bin build --out dist/linux-amd64
```

Windows 在 MSYS2 UCRT64 安装 `mingw-w64-ucrt-x86_64-gcc`，让 Go、Python 及 UCRT64 的 `gcc.exe` 可从同一 shell 访问，再执行以下 Bash 命令。

```bash
mkdir -p build
CGO_ENABLED=0 go build -trimpath -o build/keybox.exe ./cmd/keybox
CGO_ENABLED=1 go build -trimpath -ldflags='-H=windowsgui -extldflags=-static' -o build/keybox-gui.exe ./cmd/keybox-gui
CGO_ENABLED=1 go test -count=1 ./...
python scripts/package_release.py --os windows --arch amd64 --bin build --out dist/windows-amd64
```

macOS 安装 Xcode Command Line Tools，在目标架构的 macOS 主机上执行。

```bash
mkdir -p build
CGO_ENABLED=1 go build -trimpath -o build/keybox ./cmd/keybox
CGO_ENABLED=1 go build -trimpath -o build/keybox-gui ./cmd/keybox-gui
CGO_ENABLED=1 go test -count=1 ./...
python3 scripts/package_release.py --os darwin --arch "$(go env GOHOSTARCH)" --bin build --out "dist/darwin-$(go env GOHOSTARCH)"
```

各打包命令需要一个空的输出目录，并生成 `SHA256SUMS`。详细的 CLI 用法见源码根目录 `README.md`，或运行 `keybox -h`。
