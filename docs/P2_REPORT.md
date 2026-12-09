# KeyBox P2 验收报告

验收日期为 2026-12-09。环境为 Ubuntu 24.04.5 LTS（amd64）、Go 1.26.12、Fyne 2.8.4 和 Zenity 4.0.1。实际窗口测试在 Ubuntu 的隔离 X11 虚拟显示中执行 Linux 原生二进制。项目构建和安装步骤见 [README](../README.md#ubuntu-2404-桌面版)。

## 三个页面

### Encrypt

输入文本或经 GTK 对话框选择文件。可选择多个 X25519 接收者，并额外指定恢复公钥，也可以使用 scrypt 密码模式。二进制 age 保存为文件。ASCII Armor 可预览、复制或保存。

![KeyBox 加密页面，已选择两个接收者和一个恢复公钥并生成 Armor](screenshots/encrypt.png)

### Decrypt

接收粘贴的 ASCII Armor 或用户选定的 age 文件。支持选择多个私钥或输入密码。文本预览和复制在完成认证校验后启用，二进制或大文件可保存到用户选定的位置。

![KeyBox 解密页面，恢复私钥已通过验证并显示还原的示例文本](screenshots/decrypt.png)

### Keys

生成 X25519 密钥对，导入或导出标准 age 公钥与私钥。公钥和公私钥对分别显示为 **Public only** 与 **Key pair**。可保存名称和备注，查看或复制公钥，并核对 SHA-256 指纹。

![KeyBox 密钥管理页面，显示公钥条目、恢复密钥对、备注和指纹](screenshots/keys.png)

## 工程结构

| 路径 | 职责 |
| --- | --- |
| `cmd/keybox-gui/` | Fyne 桌面程序入口 |
| `internal/gui/` | 三个页面、Zenity 原生文件选择、后台工作和状态反馈 |
| `internal/keyring/` | X25519 密钥库、访问权限、并发打开保护、名称和备注 |
| `internal/safefile/` | CLI 与 GUI 共用的暂存、校验完成后提交及覆盖保护 |
| `cmd/keybox/`、`internal/cli/` | P1 命令行入口及操作 |
| `core/` | 两个前端直接调用的 P1 密码学接口 |
| `tests/terminal_test.py` | P1 真正的终端密码交互测试 |

GUI 在后台执行加解密、文件选择和密钥库写入，通过 Fyne 主循环更新状态。密钥库目录为 `0700`，密钥库文件和导出的私钥为 `0600`。GUI 在原生保存选择器返回已存在的目标后，另外显示替换确认。提交前会检查已确认的文件是否发生变化。

## P1 回归

| 检查 | 结果 |
| --- | --- |
| `core` 与 `internal/cli` 自动化测试 | 15 项顶层测试和 14 项子测试全部通过。核心语句覆盖率 83.8%，CLI 包 64.9%（共享提交逻辑位于 `internal/safefile`） |
| CLI Linux 静态构建与伪终端测试 | `CGO_ENABLED=0 go build -trimpath -o bin/keybox ./cmd/keybox` 成功。5 项真实密码提示、二进制文件、错误密码、取消与回显检查全部通过 |
| `go test -count=1 -race ./...` | P1 和 P2 全部通过 |
| `go vet ./...`、`go mod verify` | 均通过 |

P1 用例列表仍见 [P1 验收报告](../TEST_REPORT.md)。

## P2 自动化测试

命令为 `go test -count=1 -v -cover ./...`。新增 6 项 GUI 与操作层测试和 2 项密钥库测试，全部通过。GUI 包语句覆盖率 82.4%，密钥库包 78.6%。

| 测试 | 检查项 |
| --- | --- |
| `TestDesktopMultiRecipientAndVerifiedClipboard` | 多接收者和自我恢复，Armor 复制，验证前禁用明文复制，离页清除预览 |
| `TestDesktopPassphraseAndRejection` | 默认遮蔽输入，提交后清空输入，错误与正确密码分别验证 |
| `TestDesktopFilesAndOverwriteConfirmation` | 文件往返，取消覆盖时保留原文件，经确认后保存 |
| `TestDesktopKeyManager` | 生成密钥对，保存名称和备注，导出 0600 私钥，区分公钥条目 |
| `TestDecryptDoesNotReleaseTamperedContent` | 密文尾部篡改时保护预览与已有输出文件 |
| `TestPreviewBoundsAndFilesystemRace` | 拦截超限和二进制文本预览，以及确认后发生变化的目标 |
| `TestImportUpgradeExportAndReopen` | 导入、合并同一公钥和私钥、重开后保留标记、导出、独占锁和 0600 权限 |
| `TestVaultRejectsUnsafePermissionsAndMalformedData` | 拒绝权限过宽和畸形的密钥库，错误消息不回显密钥内容 |

## 原生窗口验证

- 用 GUI 生成恢复密钥，保存名称和备注，检查本地持久化与 0600 权限。用 GUI 为两个接收者和恢复密钥生成 ASCII Armor，并用 CLI 的 `inspect` 核对 age 头中含三个 X25519 stanza。
- 在实际 X11 会话中复制 Armor、在 Decrypt 中粘贴并解密，再从系统剪贴板读取复制的明文。结果和输入完全一致。
- 在实际 GTK 打开及保存对话框中选择输入文件、加密文件和解密目标。以 GUI 完成 262,144 字节文件的二进制 age 往返，恢复文件逐字节一致，权限为 0600。

## 尚未实现与当前限制

- 密钥删除、轮换、吊销或加密的应用内私钥库属于后续工作。P2 密钥库通过本机文件权限保护。
- 任务状态使用不定进度提示。没有百分比进度或任务中途取消操作。
- P2 验收目标为 Ubuntu 24.04 amd64。独立安装包、其它系统的桌面版构建及运行仍待验证。
- 内存预览上限为 4 MiB 文本和 8 MiB Armor。大文件通过文件输出处理。默认无覆盖提交仍要求目标文件系统支持硬链接。
