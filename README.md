# KeyBox

KeyBox 是一个使用 Go 编写的本地加密工具。P1 提供命令行和加密核心，P2 增加 Fyne 桌面界面，P3 提供加密密钥库和高级密钥管理。加密、解密和密钥生成由官方 [age Go Library](https://pkg.go.dev/filippo.io/age@v1.4.0) 完成。项目位于 `github.com/FiloSottile/age`，其 Go 模块名是 `filippo.io/age`。

## P4 桌面发布候选

当前版本为 `0.4.0-rc.1`。目标平台为 Ubuntu 24.04 amd64、Windows 10/11 amd64 和 macOS Apple Silicon、Intel。各平台的下载校验、安装及源码构建步骤见 [安装说明](docs/INSTALL.md)。实际原生测试范围和发布状态见 [P4 验收报告](docs/P4_REPORT.md)。

在 Ubuntu 从源码启动桌面版，先安装 [Go 1.26 或更高版本](https://go.dev/doc/install)。GUI 运行时需要可用的桌面会话。

```bash
sudo apt-get update
sudo apt-get install gcc pkg-config libgl1-mesa-dev xorg-dev fonts-noto-cjk
go mod download
go build -trimpath -o bin/keybox-gui ./cmd/keybox-gui
./bin/keybox-gui
```

首次启动时设置主密码。如果检测到 P2 密钥库，解锁页会显示迁移操作。桌面版有以下页面。

- **Encrypt** 可输入文本或选择文件，为多个公钥加密，任选一个公钥作为恢复接收者，也可使用 scrypt 密码模式。ASCII Armor 可以先预览再复制或保存。二进制 age 直接保存为文件。
- **Decrypt** 可粘贴完整的 ASCII Armor 或打开 age 文件，从本地密钥库选择多个私钥，或输入密码。完整性校验成功后才显示文本、启用复制或提交文件。切换到别的页面会清除解密结果。
- **Keys / 密钥** 可生成、导入、导出、重命名和删除 X25519 密钥，设置备注、标签和指纹可信标记，并可轮换、归档或取消归档。指纹根据标准 `age1…` 公钥字符串计算，可信状态由用户在核对后手动标记。轮换保留并归档旧私钥，旧私钥仍可用于解密。归档公钥从新加密的候选列表中隐藏。要导出私钥，需确认将生成明文私钥文件。删除和归档属于本地操作，已经发出的密文仍可由持有对应私钥的人解密。
- **Settings / 设置** 可立即切换英文和简体中文，选择自动锁定时间（1、5、15、30、60 分钟或关闭），也可导出和恢复加密备份。

打开和保存优先使用各平台的系统文件选择器。系统选择器无法使用时，应用内选择器可输入完整路径或浏览目录。目标已存在时，KeyBox 会显示替换确认。窗口显示正在处理的操作，大文件使用流式处理。文本编辑器和明文预览上限均为 4 MiB，Armor 输入与预览上限为 8 MiB。超过上限时可改用文件方式。加解密由同一个 `core/` 包完成。

### 加密密钥库与迁移

各平台的密钥库路径和权限见 [安装说明](docs/INSTALL.md#首次启动和存储位置)。私钥、公钥、名称、信任状态、备注及标签一起使用 age scrypt 加密。应用只在解锁会话的内存中保留主密码和解密后的密钥。锁定会清除密钥列表、密码输入和明文预览，并清理仍由 KeyBox 持有的明文剪贴板内容。主动复制的明文可能已经被第三方剪贴板管理器保存。

可以手动锁定，关闭窗口时会锁定。自动锁定默认为在 KeyBox 内闲置 5 分钟。编辑、光标移动、滚动和页面操作会重置计时。锁定时关闭原生文件选择器，丢弃尚未确认的操作。已经开始写入的后台操作可以完成，迟到的明文预览不会显示。Go 运行时管理内存，清除界面与会话引用不等同于系统级内存擦除。

P2 迁移会先将原 `keys.json` 的**完整字节**保存为加密的 `keys.p2-backup.age`，解密核对后再发布并重新验证 `vault.age`，最后移除旧路径。两份加密文件通过验证前会保留旧原件。如果迁移中断，请使用同一个主密码继续。移除旧路径使用普通文件删除，历史快照、SSD 和用户自行复制的旧文件可能仍保留明文。

每份加密备份均使用创建当时的主密码，可独立恢复到空密钥库。即使活动库之后使用了不同的密码，旧备份仍要求原密码。恢复到已解锁的库时，恢复后的活动库使用当前会话密码。恢复到空库或锁定的库时，活动库采用备份密码。恢复已有密钥库会要求确认替换，备份完整性验证通过后才提交。当前界面没有单独的主密码修改入口。

安全复核和剩余风险见 [P3.1 复核报告](docs/P3.1_SECURITY_REVIEW.md)。原生截图和历史验收记录见 [P3 验收报告](docs/P3_REPORT.md) 和 [P2 验收报告](docs/P2_REPORT.md)。

## 命令行安装和构建

桌面发行包包含 CLI。在 Ubuntu 上可用 [Go 1.26 或更高版本](https://go.dev/doc/install) 单独构建 CLI。Windows 输出文件名用 `keybox.exe`。macOS 的 CLI 使用 cgo 调用系统 ACL 接口，构建步骤见 [安装说明](docs/INSTALL.md#从源码构建)。

```bash
go mod download
CGO_ENABLED=0 go build -trimpath -o bin/keybox ./cmd/keybox
./bin/keybox -h
```

首次构建可能需要下载模块。构建后的程序在本机运行，加解密无需联网，无遥测，也无需安装独立的 `age` 命令。下文假设仍在项目目录，示例密钥与密文保存在单独目录。

## 公钥模式

生成接收者的 X25519 密钥对。私钥写入 `-o` 指定的文件，标准输出只显示公钥。使用 `keyexport` 可以随时从私钥重新导出公钥。

```bash
demo=$(mktemp -d)
./bin/keybox keygen -o "$demo/alice.key"
./bin/keybox keyexport -i "$demo/alice.key" -o "$demo/alice.pub"
```

从管道加密文本，输出可复制的 ASCII Armor。解密会自动识别二进制 age 与 Armor。

```bash
printf '你好，KeyBox！\n' | ./bin/keybox encrypt --armor -R "$demo/alice.pub" -o "$demo/message.age"
./bin/keybox inspect "$demo/message.age"
./bin/keybox decrypt -i "$demo/alice.key" "$demo/message.age"
```

文件加密默认输出二进制 age，能够保留任意字节。下例把同一份密文加密给 Alice、Bob 以及发送者自己，三方均可独立解密。

```bash
./bin/keybox keygen -o "$demo/bob.key"
./bin/keybox keyexport -i "$demo/bob.key" -o "$demo/bob.pub"
./bin/keybox keygen -o "$demo/sender.key"
./bin/keybox keyexport -i "$demo/sender.key" -o "$demo/sender.pub"
printf '\000\377KeyBox\n' > "$demo/input.bin"
./bin/keybox encrypt -R "$demo/alice.pub" -R "$demo/bob.pub" \
  --self "$demo/sender.pub" -o "$demo/shared.age" "$demo/input.bin"
./bin/keybox decrypt -i "$demo/bob.key" -o "$demo/restored.bin" "$demo/shared.age"
./bin/keybox decrypt -i "$demo/sender.key" -o "$demo/recovered.bin" "$demo/shared.age"
cmp "$demo/input.bin" "$demo/restored.bin"
cmp "$demo/input.bin" "$demo/recovered.bin"
```

`-r` 接受单条 `age1…` 公钥，`-R` 接受一行一个公钥的文件，两者均可重复。每次解密可以提供多个 `-i` 文件，匹配其中一个私钥即可。省略输入路径或传入 `-` 时，从标准输入读取。省略 `-o` 或使用 `-o -` 时，加解密结果通过标准输出返回。选项放在输入路径之前。敏感文本适合通过文件或标准输入提供，直接写在 shell 命令里可能进入命令历史。

## 密码模式

`--passphrase` 从控制终端读取无回显的密码。加密时需输入两次确认，解密时只需输入一次。管道和重定向可继续用于传输明文或密文，密码由终端单独读取。

```bash
./bin/keybox encrypt --passphrase -o "$demo/password.age" "$demo/input.bin"
./bin/keybox decrypt --passphrase -o "$demo/password-restored.bin" "$demo/password.age"
cmp "$demo/input.bin" "$demo/password-restored.bin"

printf '密码模式示例\n' | ./bin/keybox encrypt --passphrase --armor -o "$demo/password-text.age"
./bin/keybox decrypt --passphrase "$demo/password-text.age"
```

密码模式使用 age 内置 scrypt，沿用官方加密工作因子 18。KeyBox 接受最高因子 19，以限制导入密文触发的计算和内存开销。密码模式和接收者公钥模式各自择一。遗忘密码后，需使用原始明文或其它备份。

## 密钥管理和输出

- 公钥可以交给发送者。使用前通过可信渠道核对公钥。私钥由持有者保管，能解密发给对应公钥的内容。生成和导出的私钥文件在 Linux 上为 `0600`。
- 可直接把已有的标准 age X25519 公钥文件交给 `-R`，或把私钥文件交给 `-i`。一行一个密钥，支持空行及以 `#` 开头的注释。下方命令把导入的私钥重新导出到指定文件，适合制作备份。

  ```bash
  ./bin/keybox keyexport --private -i "$demo/alice.key" -o "$demo/alice-backup.key"
  ```

- 保存至少一份受访问控制的私钥备份。只有在加密时通过 `--self` 或其它接收者参数加入自己的公钥，才可以用对应私钥恢复发送的密文。
- KeyBox 写文件时默认保护已有目标，显式指定 `--force` 才允许替换。Linux 和 macOS 的默认提交需要文件系统支持硬链接。Windows 使用同卷移动及访问控制列表。Shell 的 `>` 会独立处理重定向，需要覆盖保护时请使用 `-o`。
- 解密以流式方式校验数据，通过完整校验后才提交目标文件或写入标准输出。暂存明文需要相应的磁盘空间。写入文件时暂存于目标目录，输出到标准输出时暂存于系统临时目录。进程被强制终止或系统崩溃时，暂存文件可能遗留。清理使用系统的普通删除，SSD 上的历史数据可能仍然存在。
- `inspect` 只展示版本、编码及头部 stanza 类型数量。头部信息未通过身份验证，完整性以实际解密成功为准。X25519 公钥模式和 scrypt 密码模式是 P1 的兼容范围。

## 代码和测试

| 路径 | 职责 |
| --- | --- |
| `cmd/keybox/` | 程序入口、退出状态和错误输出 |
| `cmd/keybox-gui/` | Fyne 桌面程序入口 |
| `core/` | 密钥读写、流式加解密、Armor 识别和 age 元数据检查 |
| `internal/cli/` | 参数处理、终端密码输入和标准输出 |
| `internal/gui/` | 桌面界面、语言、会话锁定和后台操作 |
| `internal/keyring/` | 加密密钥库、锁定会话、备份迁移、指纹与密钥生命周期 |
| `internal/platform/` | 配置目录、原生文件选择、权限保护、原子提交与跨进程锁 |
| `internal/release/` | CLI、GUI 和打包共用版本 |
| `internal/safefile/` | CLI 与 GUI 共用的文件暂存与提交 |
| `scripts/`、`.github/workflows/desktop.yml` | 打包、原生测试证据和跨平台 age 互操作 |
| `tests/terminal_test.py` | 在 Linux 伪终端中测试已编译的 CLI |

CLI 和 GUI 都直接调用 `core` 中接收 `io.Reader` 和 `io.Writer` 的接口。调用解密核心时应在函数成功返回后发布结果，因为后续块仍可能校验失败。

```bash
go test -count=1 -v -cover ./...
go test -count=1 -race ./...
go vet ./...
go mod verify
python3 tests/terminal_test.py bin/keybox
```

实测环境、测试清单、互操作验证及现场演示见 [P1 测试报告](TEST_REPORT.md)。
