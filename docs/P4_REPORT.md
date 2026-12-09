# KeyBox P4 跨平台验收报告

版本 `0.4.0-rc.1`。本地验收环境为 Ubuntu 24.04.5 LTS amd64、Go 1.26.8。桌面测试使用隔离的 X11、D-Bus 和临时密钥库。验收日期为 2026-12-09。

## 适配范围

| 复核对象 | 处理方式 |
| --- | --- |
| Zenity 和 GUI 文件路径 | 通过 `internal/platform` 选择文件和目标路径。Ubuntu 使用 XDG FileChooser portal，Windows 使用系统 PowerShell 调用 Windows Forms 公共对话框，macOS 使用系统 `osascript` 调用原生面板。原生接口不可用时，Fyne 只选择路径，不提前创建文件。覆盖仍由现有 KeyBox 确认和提交流程控制。 |
| 用户配置和权限 | Linux 保留原 XDG 配置位置。Windows 使用 LocalAppData，macOS 使用 Application Support。Linux 和 macOS 检查所有者与 `0700`/`0600`，macOS 额外检查扩展 ACL。Windows 在创建时设置只允许当前用户与 SYSTEM 的受保护 DACL，读取时验证所有者、访问列表与文件系统持久 ACL 能力。 |
| 暂存、无覆盖提交、锁 | 统一通过 `internal/platform` 操作。Linux/macOS 使用同目录暂存、硬链接或重命名提交以及 `flock`。Windows 使用同卷 `MoveFileEx`、`LockFileEx` 和已打开句柄的文件标识。暂存文件先按私有权限创建，解密校验成功后再提交。Windows 使用写入同步和提交边界权限检查，目录持久化仍需原生及故障验证。 |
| 剪贴板、锁定、退出 | 共用 Fyne 系统剪贴板和 P3.1 会话管理。取消选择沿用会话上下文。锁定及窗口关闭会清理应用持有的明文剪贴板和预览，并取消正在等待的选择。已经启动的文件任务按原有规则收尾。 |
| age 和密钥库 | `core/` 仍直接使用官方 age。密文格式、scrypt 密钥库载荷、P2 迁移及备份密码规则保持兼容。 |

Linux 和 GitHub 的接口依据分别见 [XDG FileChooser](https://flatpak.github.io/xdg-desktop-portal/docs/doc-org.freedesktop.portal.FileChooser.html) 和 [GitHub 托管 Runner](https://docs.github.com/en/actions/reference/runners/github-hosted-runners)。Windows 提交接口见 [MoveFileExW](https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-movefileexw)。

## 构建与原生运行状态

| 目标 | 构建与发行物 | 原生证据 |
| --- | --- | --- |
| Ubuntu 24.04 amd64 | 本机构建 CLI 和 GUI；生成 `.tar.gz` 和 `.deb`；检查包内容、桌面入口、版本及 SHA-256。 | 通过自动回归、隔离原生 Fyne 窗口和真实 GTK 打开/保存对话框测试。 |
| Windows 10/11 amd64 | 用 MinGW 交叉编译 CLI 和 GUI；生成独立 GUI `.exe` 以及含 CLI 的 `.zip`。检查 PE 架构、导入的系统 DLL、ZIP 和 SHA-256。 | 缺少 Windows 10/11 主机。ACL、文件锁、系统对话框、终端密码、密文互操作与截图仍待原生验收。 |
| macOS Apple Silicon | 已配置 native Runner 的 CLI、GUI、ad-hoc 签名 `.app` ZIP 和 DMG 打包步骤。 | 缺少 macOS 和 Apple SDK，本地无此架构的应用包及截图。 |
| macOS Intel | 已配置独立 Intel Runner 和相同的发布流程。 | 缺少 macOS 和 Apple SDK，本地无此架构的应用包及截图。 |

本地发行物在 `dist/linux-amd64/` 和 `dist/windows-amd64/`，校验文件在各目录及 `dist/SHA256SUMS`。安装、构建和各平台安全提示见 [安装说明](INSTALL.md)。

## 实测场景

| 检查 | 结果 |
| --- | --- |
| `go test -count=1 -v -cover ./...` | Ubuntu 的 42 项顶层测试及 14 项子测试全部通过。保留 P1–P3.1 原有场景，新增平台暂存与无覆盖提交、本地 portal 路径、无关 D-Bus 信号和关闭窗口清除敏感状态回归。核心、CLI、GUI、密钥库、平台层的覆盖率分别为 83.8%、63.7%、77.4%、78.9%、38.1%。 |
| P1 CLI 伪终端 | 5 项通过，覆盖密码输入无回显、错误密码、确认不一致、取消后恢复终端和二进制文件。 |
| GUI 与密钥库回归 | Ubuntu 通过公钥和私钥导入导出、覆盖取消与确认、归档、备份恢复、迁移、空闲锁定、敏感数据清除及写入中断测试。 |
| Ubuntu 桌面会话 | 原生窗口完成密钥库创建、锁定和备份恢复、Armor 加解密、系统剪贴板、中英文切换和自动锁定。实际 GTK 文件选择器打开后由锁定关闭，密钥库字节保持一致；重新解锁和生成密钥后，使用 GTK 保存对话框写出了 `0600` 加密备份。 |
| 大文件与互操作脚本 | Ubuntu CLI 生成同一份 8 MiB 二进制及 Armor 测试密文，解密数据和重新加密回读数据的 SHA-256 一致。Windows 与 macOS 的互操作矩阵尚未运行。 |
| 静态检查 | `go vet ./...`、`go mod verify`、打包及测试脚本语法、CI YAML 结构均通过。 |
| 数据竞争检查 | 核心、CLI、GUI、密钥库和平台层分组通过 `go test -race`。添加窗口关闭处理后，单独重跑了 GUI 的关闭及原生选择取消场景。 |

Ubuntu 原生截图使用临时测试数据。[英文解密界面](screenshots/p4/linux-amd64/verified-decrypt.png) · [中文设置](screenshots/p4/linux-amd64/settings-zh.png) · [锁定界面](screenshots/p4/linux-amd64/vault-locked.png) · [GTK 文件选择器](screenshots/p4/linux-amd64/native-open-dialog.png)

## 多平台工作流与发布门槛

[GitHub Actions 工作流](../.github/workflows/desktop.yml) 为 Ubuntu amd64、Windows amd64、macOS arm64 和 macOS Intel 配置了原生构建、Go 回归、桌面检查及打包。第二阶段在每种主机上回读所有架构回传的 age 密文。CI 测试只上传短期有效的合成数据和专用临时私钥。工作目录缺少 Git 仓库和可触发的远程仓库，当前未运行托管流水线。

发布验收还需要在实际 Windows 10、Windows 11 以及两种 macOS 上启动发行包，执行以下场景并留截图。Windows 托管 Runner 使用 Windows Server，客户端 Windows 仍需单独验收。

1. 创建临时密钥库，锁定后验证密码、预览和应用剪贴板清除，重新解锁。不同进程同时打开同一密钥库时只允许一个写会话。
2. 使用原生对话框导入和导出公私钥，检验明文导出确认及私有权限。备份并在空密钥库恢复。Windows 检查 NTFS 权限和访问出错路径，macOS 检查 APFS 扩展 ACL。
3. 选择包含空格和中文名称的文件，验证打开、保存、取消、锁定时关闭选择器、拒绝覆盖、确认覆盖和大文件往返。使用同一批测试密文互相解密，核对内容摘要。
4. 切换中英文，检查系统剪贴板、自动锁定及窗口关闭行为。核对 macOS `.app`、DMG 及两种系统的未签名提示，保存验收截图。

## 发布前待完善事项

| 事项 | 方案评估 |
| --- | --- |
| 异常退出时的明文暂存 | 继续使用受保护的暂存及认证后提交。下一步评估 Linux 的匿名暂存文件和 Windows 的句柄关闭删除语义，以兼容原子发布为前提。对必须命名的暂存，可在受控目录中记录归属并在确认无活跃进程后清理。任意用户目标目录需要单独设计，按 `.keybox-*` 通配扫描删除有误删和竞态风险。普通删除仍可能留下快照或 SSD 历史数据。 |
| 主密码修改 | 现有设置保持原状。可在独占锁和重新验证旧密码后，用官方 age scrypt 将原版本载荷加密为新暂存文件，重新打开验证，再原子替换。写入或验证失败应保持旧密码和旧版密钥库可用。既有备份各自继续使用创建时密码。 |

剩余风险包括跨平台文件系统和电源中断的差异、外部剪贴板历史，以及在临时明文写入过程中强制终止。Linux portal 在隔离 X11 会话中未绑定父窗口，窗口堆叠与焦点在不同桌面环境下仍需补验。P3.1 的其他风险与设计前提见 [安全复核](P3.1_SECURITY_REVIEW.md)。
