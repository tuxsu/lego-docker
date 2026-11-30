# Lego CLI 与官方镜像核实

核实日期：2026-11-30。研究过程仅访问官方源代码、发布页面及 Registry HTTP 接口，没有运行 Docker 或 WSL，也没有发起 ACME 请求。

## 版本与架构

- 当前稳定版：`v5.8.2`，发布时间为 2026-11-30 04:32:39 UTC。官方 `releases/latest` 重定向与发布页 Latest 标记均指向该版本。
- 官方镜像：`goacme/lego:v5.8.2`。研究时 Registry HTTP 接口返回的 image index digest 为 `sha256:35bc1a435059c2404229a97485668e74c1152dd0233fbe896bfc18c3961e6392`。
- 官方镜像可执行文件为 `/lego`，入口为 `ENTRYPOINT ["/lego"]`；Manager 最终镜像可以复制后放到配置默认路径 `/usr/bin/lego`。
- 官方发布配置及 Registry image index 包含 `linux/amd64`、`linux/arm64`、`linux/arm/v6`、`linux/arm/v7`。
- 这些是发布制品与源码核实；尚未在任何架构运行二进制，也未执行镜像构建。

## 参数与续期语义

- `run` 在命名证书资源不存在时申请，存在时执行官方续期判断。
- 显式 `--cert.name` 选择证书存储身份，不能假定 Manager 名称自动成为 Lego 文件名。
- `--domains` 可重复传入；实现使用独立 argv，不通过 Shell 拼接。
- 强制续期参数是 `--renew-force`。
- 阈值参数是 `--renew-days`。没有传该参数时使用按证书寿命计算的默认阈值及抖动；显式传零与不传不同，显式零使回退阈值落在到期时间。ARI 或配置变化仍可能使证书提前续期。
- Manager 的 `renew_days: 0` 按用户原始要求映射为不传 `--renew-days`，不是显式传零，更不是强制续期。
- Lego 默认把原证书域名与请求域名合并。要求配置域名集合精确生效时，必须考虑 `--force-cert-domains`，避免删掉的 SAN 被保留。
- 自定义名称、域名、Key Type、Server 等参数需以此版本的 flags 与实际命令层级生成，不能照抄 Lego v4 示例。

## 官方 Hook 环境变量

```text
LEGO_HOOK_ACCOUNT_ID
LEGO_HOOK_ACCOUNT_EMAIL
LEGO_HOOK_ACCOUNT_SERVER
LEGO_HOOK_CERT_NAME
LEGO_HOOK_CERT_NAME_SANITIZED
LEGO_HOOK_CERT_KEY_TYPE
LEGO_HOOK_CERT_DOMAINS
LEGO_HOOK_CERT_PATH
LEGO_HOOK_CERT_KEY_PATH
LEGO_HOOK_ISSUER_CERT_PATH
LEGO_HOOK_CERT_PEM_PATH
LEGO_HOOK_CERT_PFX_PATH
```

`LEGO_HOOK_CERT_DOMAINS` 使用逗号分隔。issuer、PEM、PFX 路径是否提供取决于相应输出是否可用或启用。不能要求所有变量始终存在。

Lego 先保存证书文件，再运行 Deploy Hook；Hook 失败会返回错误，但这不证明签发没有成功。Manager 必须检查实际有效数据并独立记录签发与后续导出/部署结果，不能因 Hook 失败直接强制重新签发。

官方 Hook 命令使用 `strings.Fields` 分词并直接执行，不采用 Shell 语法；固定无参数的可执行 Hook 脚本与内部环境变量比依赖引号转义更可靠。

## 官方来源

- 发布页：https://github.com/go-acme/lego/releases/tag/v5.8.2
- 参数名：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/flags/names.go
- 参数定义：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/flags/flags.go
- run：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/cmd_run.go
- 续期：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/cmd_run_renew.go
- 续期时钟：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/clock/renewclock.go
- Hook metadata：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/hook/metadata.go
- Hook 执行：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/hook/hook.go
- Hook 管理：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/hook/manager.go
- 官方镜像构建：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/buildx.Dockerfile
- 发布架构：https://raw.githubusercontent.com/go-acme/lego/v5.8.2/.goreleaser.yml
- Registry：https://registry-1.docker.io/v2/goacme/lego/manifests/v5.8.2

## 未验证项

尚未将以上候选版本和摘要写入 Dockerfile 或版本锁；尚未做 CLI 执行、Hook 回调、签发、续期或各架构启动测试。所有实现必须在后续测试中覆盖参数和错误处理。

## 实施前源码补查

2026-11-30 再次直接读取固定 v5.8.2 标签源码，未运行 Lego 或发起 ACME：

- 根命令只注册配置相关 flag。`run` 的参数由 `CreateRunFlags` 注册，包括 path、server、email、dns、key-type、cert.name、deploy-hook 等。调用形状应为 `lego run --path ... --cert.name ...`，不能沿用旧版本的 `lego --path ... run`。
- `cmd/internal/storage/storage_certificates.go` 及 reader/writer 确认原生文件仍在 `<path>/certificates/<sanitized-name>.crt`、`.key`、`.issuer.crt`、`.json`。Manager 限制的安全名称不应发生重写。
- `run` 依据资源 `.json` 是否存在区分首次申请与续期，不只是依据 `.crt`。资源 JSON 损坏会直接报错。已有有效 PEM 缺资源时不能不加判断地调用 run，否则可能重复申请。
- `renewProcessor.hasChanged` 只比较 Profile；相同 SAN 的 Key Type 改变不会自动绕过续期时间检查。实现必须使新 Key Type 成为独立的当前原生身份，或以不隐式设置 renew-force 的明确初始化策略处理，同时保留旧有效标准材料。
- `certificate.Resource` 的持久字段为 id、domains、keyType、preferredChain、profile、certUrl、certStableUrl；Certificate、PrivateKey、IssuerCertificate、CSR 都是 `json:"-"`。恢复资源如有必要，只能根据已验证材料及可信身份生成最小字段，不能声称恢复未知 ACME URL。
- 原生 Save 顺序为证书、issuer、key、资源 JSON，然后 Hook。任何部分失败都需要重新检查完整匹配材料；原生文件不能被视为事务发布。
- 参数还接受 `LEGO_RENEW_FORCE`、`LEGO_RENEW_DAYS`、`LEGO_CERT_NAME` 等环境变量。Manager 构造子进程环境时必须过滤会改变 CLI 行为的继承环境，避免普通检查被外部 `LEGO_RENEW_FORCE=true` 变成强制续期；Provider 凭据通过明确的证书配置注入。

补充来源：

- https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/storage/storage_certificates.go
- https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/storage/storage_certificates_reader.go
- https://raw.githubusercontent.com/go-acme/lego/v5.8.2/cmd/internal/storage/storage_certificates_writer.go
- https://raw.githubusercontent.com/go-acme/lego/v5.8.2/certificate/certificates.go

## 官方 Windows 二进制核对

已从官方 Release 下载 `lego_v5.8.2_windows_amd64.zip`，并与同一版本官方 `lego_5.8.2_checksums.txt` 核对，SHA256 为 `56034ce9625107393068ccc738900fd6fe82b253ca468410d5a161681f121938`。制品位于仓库外 `E:/lego-cli-verification`。

实际执行 `lego.exe --version` 输出 `lego version 5.8.2 windows/amd64`；实际执行 `lego.exe run --help` 确认本笔记列出的参数及 `LEGO_*` 环境来源。没有执行签发、续期、DNS 或 Docker 操作。这只能证明当前 Windows 制品的版本及命令行表面，不能代替 Linux 镜像运行或 ACME 集成验收。
