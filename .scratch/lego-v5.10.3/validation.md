# Lego v5.10.3 升级验证

2026-12-22，Windows amd64，Go 1.27.1，Manager 基线 `75795f8405fec4e7ecffddd1cc42805131adbf40`。目标为 [GitHub Latest v5.10.3](https://github.com/go-acme/lego/releases/tag/v5.10.3)，发布于 2026-12-14。

## 版本证据

| 输入 | 基线 | 升级候选 |
| --- | --- | --- |
| 实测 `lego --version` | `lego version 5.8.2 windows/amd64` | `lego version 5.10.3 windows/amd64` |
| lego.exe SHA-256 | `7ba114767a0c807a4267465aafcbb07ca1d39b830180875b48c81f52176316c1` | `73029398d87a666f6a3f1632d033a6ba720ff6a540e40e5950294ed24a9c9eb9` |
| goacme/lego 多架构索引 | `sha256:35bc1a435059c2404229a97485668e74c1152dd0233fbe896bfc18c3961e6392` | `sha256:0fa29493509862be957ae838f71b1694dc62f57bd39deedad339b9d62d43bbf3` |

[官方校验表](https://github.com/go-acme/lego/releases/download/v5.10.3/lego_5.10.3_checksums.txt)与下载的 Windows amd64 ZIP 的 SHA-256 均为 `05a5433f6d64b1d8998e9cea2a18c78cbae1741a08ff3e2be4c34d33d88883d3`。[Docker Hub 索引](https://hub.docker.com/v2/repositories/goacme/lego/tags/v5.10.3)包含 linux/amd64、linux/arm64 和 linux/arm/v7。[上游镜像构建文件](https://github.com/go-acme/lego/blob/v5.10.3/buildx.Dockerfile)包含 /lego、ca-certificates 和 tzdata。

升级前 Dockerfile 镜像、Dockerfile 与 Makefile 的 LegoVersion、tests/image/contracts_test.go 与 tests/image/linux-acceptance.sh 期望值均为 5.8.2。

## 兼容性

- 对照 [v5.8.2 至 v5.10.3 差异](https://github.com/go-acme/lego/compare/v5.8.2...v5.10.3)及实测 `lego run --help`、`lego accounts recover --help`，Manager 使用的参数可用。[默认密钥类型](https://github.com/go-acme/lego/blob/v5.10.3/cmd/internal/flags/flags.go)改为 EC384。Manager 显式传入配置值，省略配置时传 EC256，实测收到上游警告。
- 核对[账户路径](https://github.com/go-acme/lego/blob/v5.10.3/cmd/internal/storage/storage_accounts.go)、[账户恢复](https://github.com/go-acme/lego/blob/v5.10.3/cmd/cmd_accounts_recover.go)、[证书资源](https://github.com/go-acme/lego/blob/v5.10.3/cmd/internal/storage/certificate.go)和[部署钩子](https://github.com/go-acme/lego/blob/v5.10.3/cmd/internal/hook/metadata.go)，现有字段与路径匹配。
- 本地 HTTPS 模拟 CA 与官方 CLI 执行 EAB 注册和复用。分别用 v5.10.3 全程运行、v5.8.2 首次注册后切换 v5.10.3。两组均在轮换 EAB 凭据并改变密钥类型参数后保留原账户密钥字节，同一账户仅注册一次，独立身份使用不同密钥。
- `accounts recover` 在远端存在与缺失两种情况下各查询一次。存在时恢复同一公钥身份，私钥序列化字节变化。缺失时命令失败，原密钥字节保留。Manager 在独立目录恢复，仅替换经验证的账户 JSON。
- `go test -timeout=600s ./internal/manager -run 'Test.*Account|Test.*EAB'` 通过。该测试使用项目 fixture。官方 CLI 实验脚本在本机忽略目录 `build-output/lego-v5.10.3/`。

## 首次初始化失败

本地 HTTPS Directory 返回 400 时，分别运行两版 `lego run`，均请求一次并退出 1。v5.8.2 留下 account.json 和密钥，v5.10.3 [在客户端初始化失败时清理未注册账户](https://github.com/go-acme/lego/blob/v5.10.3/cmd/internal/root/process_register.go)。另一次 503 实验在 10 秒截止时仍在重试，不能用于判断正常退出后的清理行为。

用 `go build -o build-output/lego-v5.10.3/manager.exe ./cmd/manager` 构建基线，配置候选 lego.exe，连续两次执行 `issue --no-deploy`。回环 HTTP 地址使 Lego 首次以 `HTTPS is required` 退出，使用记录存在，账户密钥缺失。第二次 Manager 报 `shared account private key is unavailable`。[ADR 0002](../../docs/adr/0002-ca-account-identity.md) 要求保护曾使用的身份。仅凭目录缺失无法区分初始化失败与原账户丢失。

## 升级决定及复验

采用 v5.10.3 多架构索引，Dockerfile 的 `LEGO_IMAGE` 同时供构建与镜像验收使用。GitHub Actions 按日检查稳定版本，发起 PR 并触发 CI，由人工审核合并。默认密钥类型改为 EC384，显式配置优先。

首次使用时仅对退出码 1、完整 JSON 末条错误明确为 `registration: set up client: ` 且原生账户目录已清空的情况撤销使用记录。注册请求结果不明、进程中断和曾使用的账户继续执行 ADR 0002。原回归用例在修复前第二次申请报密钥缺失，修复后允许重试。保留账户文件的模拟错误复用同一账户。

Windows 上使用 GNU Make 的 `build` 目标构建，实测 Manager 报告 `lego: 5.10.3`。同一回环 HTTP 配置连续两次调用官方 CLI，均进入客户端初始化并以 `HTTPS is required` 失败，两次都未留下账户使用记录。真实 CA、DNS 签发及续期未执行。

本地临时 Git 仓库模拟 GitHub 和 Docker Hub 响应，覆盖同版本、回退、候选版、已有 PR、无效摘要、新版及分支已推送后的重试。新版分支仅修改 Dockerfile，调度 CI 和创建 PR 的参数通过断言。
