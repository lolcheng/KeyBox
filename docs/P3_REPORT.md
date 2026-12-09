# KeyBox P3 验收报告

验收日期为 2026-12-09。环境为 Ubuntu 24.04.5 LTS（amd64）、Go 1.26.12、Fyne 2.8.4 和 Zenity 4.0.1。实际窗口测试使用 Ubuntu 原生二进制和隔离的 X11 虚拟显示。安装与日常操作见 [README](../README.md#ubuntu-2404-桌面版)。

## 功能和目录

| 路径 | 实现 |
| --- | --- |
| `internal/keyring/vault.go` | 由主密码保护的 age scrypt 密钥库、锁定会话、加密备份和验证后的恢复 |
| `internal/keyring/migration.go` | P2 原始数据的逐字节加密备份、验证迁移和中断恢复 |
| `internal/keyring/store.go` | 创建、导入、重命名、删除、标签、备注、可信状态、归档和轮换 |
| `internal/gui/vault.go`、`internal/gui/locale.go` | 创建和解锁、手动及自动锁定、备份恢复界面、英文和简体中文 |
| `internal/gui/keys_page.go` | SHA-256 指纹、密钥管理、明文私钥导出确认 |
| `internal/safefile/`、`core/` | 沿用 P2 的私有权限和暂存提交，以及 P1 的认证加解密 |
| `cmd/keybox/`、`cmd/keybox-gui/` | CLI 和桌面版的独立入口 |

轮换会在一次原子写入中创建新密钥并归档旧私钥。旧私钥仍可解密发给它的文件，新指纹的可信状态由用户重新核对。删除和归档只影响本地密钥库及接收者候选列表。

## 实际运行截图

### P2 迁移

![P2 迁移页面，提示先验证加密备份和新密钥库](screenshots/p3/migration.png)

### 锁定后

![密钥库锁定后的主密码解锁界面](screenshots/p3/locked.png)

### 密钥生命周期

![密钥管理页面，显示轮换后的密钥和已归档的旧密钥对](screenshots/p3/keys.png)

### 明文私钥导出确认

![导出私钥时明确提示目标文件包含未加密私钥](screenshots/p3/private-export.png)

### 简体中文设置

![中文设置页面，显示自动锁定和加密备份控件](screenshots/p3/settings-zh.png)

## 自动化测试结果

| 检查 | 结果 |
| --- | --- |
| P1 回归 | 15 项 Go 测试、14 项子测试，以及 5 项已编译 CLI 的伪终端测试全部通过 |
| P2 回归 | 8 项 GUI 与密钥库测试全部通过，保留原有场景并用加密会话初始化测试 |
| P3 测试 | 新增 9 项测试全部通过 |
| Go 竞态检测（分包执行） | 通过，并发读写及 GUI 后台任务未报告竞态 |
| 静态检查与构建 | `go vet ./...`、`go mod verify`、Ubuntu GUI 构建和 CLI 静态构建均通过 |

| P3 测试 | 主要验证 |
| --- | --- |
| `TestEncryptedVaultLockAndTamper` | 正确及错误主密码、密文篡改、锁定期间拒绝密钥操作、磁盘明文标记扫描 |
| `TestBackupRecoveryValidatesBeforeReplacing` | 加密备份、错误密码、损坏备份保留旧库、解锁时恢复保留主密码 |
| `TestP2MigrationBacksUpVerifiesAndResumes` | 旧数据逐字节保存、迁移备份可恢复、中断后完成验证、移除旧路径 |
| `TestMigrationInvalidBackupPreservesOriginal` | 无法验证备份时保留原文件，避免发布未经验证的新库 |
| `TestConcurrentUpdatesAndRotation` | 并发读写、更新不丢失、轮换和删除持久化、归档的旧私钥仍可解密 |
| `TestKilledProcessReleasesVaultAndPersistsCiphertext` | 对持有文件锁的进程执行强制终止，重新打开并解锁已提交的密钥库 |
| `TestLockHidesSensitiveViewsAndClearsOwnedClipboard` | 手动锁定清理界面和 KeyBox 持有的明文剪贴板，错误密码保持锁定 |
| `TestIdleLockDuringWorkSuppressesResult` | 自动锁定立即移除可见敏感数据，后台结果不会随后显示 |
| `TestPrivateExportDeclineAndChineseSettings` | 明文确认取消后不打开保存窗口，中英文切换和超时设置持久化 |

## 安全存储验证

- 在原生 GUI 中迁移包含测试私钥和备注的 P2 密钥库。新 `vault.age` 和 `keys.p2-backup.age` 均为 0600，均识别为 age scrypt。用真实终端密码提示将两份密文解密到测试进程内存。迁移备份与原 P2 文件逐字节一致，活动库保留相同的密钥记录。验证通过后，原 `keys.json` 路径已移除。
- 扫描验收环境的活动密钥库和加密备份，未发现测试主密码、私钥、公钥、名称或敏感备注的原始字节。新库仍可解锁、重命名并轮换密钥，原指纹的可信标记保留在归档条目，新指纹保持未验证。
- 用原生文件选择器导出加密备份，重新验证其 scrypt 格式、0600 权限和解密后的记录。随后从实际窗口恢复备份并确认替换，恢复后的记录与备份一致。在实际窗口中完成手动锁定和重新解锁。

锁定会丢弃应用的会话数据和密码缓冲区。明文私钥显式导出、历史 P2 副本、系统快照及第三方剪贴板管理仍是独立的数据路径。程序使用普通文件删除清理 P2 旧路径。
