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

## 尚待整体实施后执行

全项目格式检查、vet、单元与协议 mock 集成、Manager 构建、三架构交叉编译，以及用户可见流程的回归。单个包通过不代表完整项目验收。

## 当前环境禁止或不可替代的验收

未执行任何 Docker 命令、Docker daemon 操作或 WSL。镜像构建、真实 Linux flock/断电持久性、s6 PID 1 和信号、真实挂载权限、三架构启动及真实 ACME 流程仍须 Linux 环境验证。后续提供可执行入口和准确交接，不自动访问生产 ACME。
