# 实施验证记录

日期：2026-11-30。Windows，Go 1.27.1 windows/amd64，CGO_ENABLED=0。本文件只记录实际执行，不把预期行为或后续 CI 当成已通过。

## 当前执行结果

| 检查 | 结果 | 范围 |
| --- | --- | --- |
| gofmt -w internal/storage | 已执行 | 共享存储代码与测试 |
| go test -count=1 -timeout 30s ./internal/storage | 通过 | 编码失败保留旧 JSON、锁竞争及取消、重复释锁、进程异常退出后释锁、文件权限/链接检查 |
| go vet ./internal/storage | 通过 | 当时的共享存储实现 |
| GOOS=linux GOARCH=amd64 go test -c ./internal/storage | 编译通过 | 仅生成 Linux 测试二进制，没有执行 |
| go test -race ./internal/storage | 未进入测试 | Go 报错：`go: -race requires cgo; enable cgo by setting CGO_ENABLED=1`；本机未找到 gcc/clang |
| 官方 Lego Windows zip 校验 | 通过 | 下载的 zip 与固定 v5.8.2 官方 checksum 一致 |
| 官方 Lego --version、run --help | 通过 | 仅版本及 CLI 表面，没有 ACME/DNS 请求 |

Windows 的打开文件替换不满足本项目 Linux 原子 rename 契约，`TestReadersNeverSeePartialJSON` 在 Windows 明确跳过，保留给 Linux CI 实际执行。Windows 目录 fsync 为开发兼容空操作，不声称具有生产断电持久性。

## 已合入票据的验证

- 01 在合并集成后的 `713a434` 通过全项目测试、vet、模块校验、diff 检查、Windows 构建及 Linux amd64/arm64/arm/v7 交叉编译。原始配置示例经公开 Load 接口回归。详细证据见对应票据 Answer。
- 03 在合并集成后的 `c3448d4` 通过全项目测试、vet、模块校验、diff 检查及 Linux 三架构交叉编译。测试进程验证签发、恢复、Hook、隔离、超时/后代清理、凭据保护及损坏处理；详细证据见对应票据 Answer。
- 03 显式启用 cgo 尝试 race 检查后，Go 报错 `cgo: C compiler "gcc" not found: exec: "gcc": executable file not found in %PATH%`。这不是 race 通过。

## 待修复缺陷的实际复现

在 `c3448d4` 使用临时 Go 程序和公开接口，只传入合成数据，观察到分行私钥 PEM 正文、跨 4096 字节截断边界的已知凭据前缀及超长已知凭据前缀仍可进入日志；缺失配置的错误链也未保留 os.ErrNotExist。普通输出仍正常保留。程序运行后已删除，结果已写入 10 的 Comments，必须由正式回归修复，不能算日志验收通过。

## 最终集成后仍需执行

其余票据和最终集成的格式检查、vet、单元与协议 mock 集成、Manager 构建、三架构交叉编译，以及用户可见流程的回归。早期票据通过不代表完整项目验收。

## 当前环境禁止或不可替代的验收

未执行任何 Docker 命令、Docker daemon 操作或 WSL。镜像构建、真实 Linux flock/断电持久性、s6 PID 1 和信号、真实挂载权限、三架构启动及真实 ACME 流程仍须 Linux 环境验证。后续提供可执行入口和准确交接，不自动访问生产 ACME。
