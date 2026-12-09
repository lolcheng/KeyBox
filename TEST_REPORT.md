# KeyBox P1 验收报告

验证于 2026-12-09。环境为 Ubuntu 24.04.5 LTS、Linux amd64、Go 1.26.12。构建使用 `CGO_ENABLED=0`，生成的 Linux 可执行文件为静态链接。

## 验收结果

| 检查 | 结果 |
| --- | --- |
| `go test -count=1 -v -cover ./...` | 15 项顶层测试和 14 项子测试全部通过。核心语句覆盖率 83.8%，CLI 层 65.6% |
| `go test -count=1 -race ./...` | 全部通过，未报告数据竞争 |
| `python3 tests/terminal_test.py bin/keybox` | 5 项 Linux 伪终端测试全部通过，耗时 2.127 秒 |
| `go vet ./...` 和 `go mod verify` | 均通过，模块校验输出 `all modules verified` |
| 官方 age v1.4.0 互操作 | 公钥模式和密码模式均通过双向解密验证，输出与输入逐字节一致 |
| 运行期本地处理 | 用 `strace -f -e trace=network -e signal=none` 跟踪公钥模式的五条命令，未观察到网络系统调用 |
| 交叉编译 | Linux arm64、macOS arm64／amd64、Windows arm64／amd64 均成功生成目标平台的可执行文件 |

覆盖率来自 Go 测试。程序入口和真实终端通过编译后执行的验收用例验证。

## Go 测试明细

| 测试 | 检查项 | 结果 |
| --- | --- | --- |
| `TestX25519KeyImportExportAndRoundTrip` | 标准公私钥文件导入导出、X25519 文本往返 | 通过 |
| `TestMultipleRecipientsAndSenderRecovery` | Alice、Bob、发送者各自可解密，提供多个私钥时找到匹配者 | 通过 |
| `TestWrongPrivateKey` | 错误私钥返回明确错误，无明文输出 | 通过 |
| `TestScryptRoundTrip` | 正确密码、错误密码和空密码三个子测试 | 通过 |
| `TestArmorRoundTrip` | 官方 Armor 标识、Unicode 文本、CRLF 和粘贴引入的前置空行 | 通过 |
| `TestCiphertextTampering` | 头部 MAC 篡改、末尾块篡改、截断、附加二进制数据、附加 Armor 数据 | 通过 |
| `TestFileRoundTrip` | 空文件、非 UTF-8 二进制文件及 64 MiB 文件的 SHA-256 往返校验 | 通过 |
| `TestInspect` | 二进制和 Armor 的头部信息及畸形输入 | 通过 |
| `TestIOAndKeyErrorsAreRedacted` | 读写及密钥解析报错中无输入标记或私钥 | 通过 |
| `TestKeyFilesAndSelfRecovery` | CLI 私钥导出、三方独立解密、私钥文件权限 0600 | 通过 |
| `TestFileEncryptAndDecryptProtectExistingOutput` | 文件往返、已有目标的默认保护和显式替换 | 通过 |
| `TestTamperedCiphertextPublishesNoPlaintext` | 篡改后无新文件、旧文件被保留、标准输出为空、暂存文件清理 | 通过 |
| `TestOutputCreatedDuringWriteIsPreserved` | 写入过程中出现同名文件时保留该文件 | 通过 |
| `TestInvalidArgumentsDoNotEchoSecrets` | 非法参数、路径和密钥的错误消息不回显原始输入 | 通过 |
| `TestCLIHelpAndModeValidation` | 帮助输出、混用模式冲突和缺失密钥参数 | 通过 |

## 真实终端测试明细

| 测试 | 检查项 | 结果 |
| --- | --- | --- |
| `test_armored_text_and_wrong_passphrase` | 通过标准输入加密文本、真实终端无回显、正确密码解密、错误密码无输出 | 通过 |
| `test_binary_file` | 交互式 scrypt 模式加密和解密二进制文件 | 通过 |
| `test_confirmation_mismatch` | 两次输入不一致时退出，标准输出为空 | 通过 |
| `test_interrupt_restores_terminal_echo` | 输入过程中按 Ctrl+C 后退出码为 130，终端回显已恢复 | 通过 |
| `test_no_terminal_rejects_piped_passphrase` | 无控制终端时拒绝从管道读取密码 | 通过 |

## 实际加密与解密

使用 [README 的公钥模式步骤](README.md#公钥模式) 实测得到下列输出。演示文本为公开测试数据。

```text
-----BEGIN AGE ENCRYPTED FILE-----
Format: age-encryption.org/v1
Encoding: ASCII Armor
Recipients: X25519=1 scrypt=0 other=0
Header information only (unauthenticated).
你好，KeyBox！
Wrong identity result: keybox: no private key matches the ciphertext
Private key mode: 0600
```

二进制示例写入了 `00 ff 80` 和 ASCII 字节，用 Alice、Bob 以及发送者的私钥分别恢复。三份输出均通过 `cmp`。

```text
Format: age-encryption.org/v1
Encoding: binary
Recipients: X25519=3 scrypt=0 other=0
Header information only (unauthenticated).
alice restored the binary payload byte for byte
bob restored the binary payload byte for byte
sender restored the binary payload byte for byte
```

官方 age v1.4.0 使用同一份二进制测试数据，互操作结果如下。

| 加密方 | 解密方 | 格式 | 结果 |
| --- | --- | --- | --- |
| KeyBox | age | X25519 二进制 | 逐字节一致 |
| age | KeyBox | X25519 ASCII Armor | 逐字节一致 |
| KeyBox | age | scrypt ASCII Armor | 逐字节一致 |
| age | KeyBox | scrypt 二进制 | 逐字节一致 |

另外用文件方式验证了 128 MiB 的公钥加解密。使用 `/usr/bin/time` 各测量一次，结果可随设备和负载变化。

| 操作 | 峰值常驻内存 | 耗时 |
| --- | ---: | ---: |
| 加密 128 MiB | 3880 KiB | 0.10 秒 |
| 解密 128 MiB | 3880 KiB | 0.08 秒 |

还原文件通过 `cmp`。此测量适用于公钥模式，密码模式还需承担 scrypt 的内存开销。

## 尚待验证与当前限制

- Linux arm64、macOS 与 Windows 已交叉编译，各目标平台的原生运行和终端行为仍需验证。
- 默认的原子无覆盖提交要求文件系统支持硬链接。
- 解密会使用磁盘暂存，包含输出到标准输出的情况。强制终止或崩溃后可能遗留暂存文件。
- scrypt 解密的工作因子上限为 19。
