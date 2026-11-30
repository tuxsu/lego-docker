# Docker SDK research and adapter

Type: research
Status: resolved

Verify the current official Docker Go SDK and implement `internal/docker` with negotiated API versions, verified remote TLS, label selection, safe bounded tar reads/writes, direct argv exec with bounded drained logs, and reconnecting event hints.

Scope: `internal/docker`, this issue, and `.scratch/lego-manager/research/docker.md`. Do not change module files or the map. Use Windows HTTP mock tests only; do not invoke Docker or WSL.

## Comments

- 2026-11-30: Restored this claimed ticket because the current checkout does not contain the previously recorded issue or adapter files. Shared module files and `internal/logging` are also absent; integration validation must disclose that limitation.

## Answer

选择 `github.com/moby/moby/client v0.6.3` 与 `github.com/moby/moby/api v1.57.0`，均由官方 Go proxy 最新稳定版元数据与对应 tag 源码核实；SDK 要求 Go 1.24，当前 Go 1.27.1 可用。适配器直接使用 `github.com/containerd/errdefs v1.0.0` 分类容器删除竞态。

已产出可审阅制品：`internal/docker/client.go`、`archive.go`、`exec.go`、`events.go` 及对应 HTTP/TLS/hijack mock 测试；完整签名、一手来源、TLS 环境配置、权限语义、API 超时与部署降级见 [研究记录](../research/docker.md)。

关键结论：

- SDK 默认 API 协商；不应用会禁用协商的 `DOCKER_API_VERSION`。远端 TCP 必须配置受验证 TLS。
- tar header 保留各文件 UID/GID，`CopyUIDGID` 保持 false，避免 daemon 用容器 `Config.User` 覆盖所有权。
- 写前对 `/`、所有祖先与目标逐级 Stat，拒绝链接和错误类型；Read 上限 16 MiB；未声称跨 API 检查能消除敌对容器的 TOCTOU。
- Exec 直接 argv、非 TTY、逐命令检查退出码；两路日志各 64 KiB 后继续排空并 Close 冲刷尾行；本地超时关闭连接不代表杀死远程进程。
- Watch 的 start/restart/die/destroy 只给协调器队列提示，带 context、有限随机退避及重连扫描提示；不调用 ACME，周期性协调兜底。
- Docker archive 不是多文件事务，不能保证通用原子部署、回滚或跨容器同时发布。仅在复制与命令完整成功后记录该目标部署成功。

验证：Windows HTTP mock 的隔离模块 `go test -cover -timeout 30s ./internal/docker` 通过，覆盖率 90.3%；`go vet ./internal/docker` 通过。未调用 Docker、Docker CLI 或 WSL。未修改模块文件或地图，未创建分支或提交。

限制与交接：当前仓库缺共享模块及日志包，上述测试使用仓库外的日志契约 fixture；父任务在模块和真实 `internal/logging.NewLineWriter` 落地后须重新运行仓库测试和 vet。`CGO_ENABLED=0`，未运行 race detector；未进行真实 daemon 集成测试。这些不影响版本/协议研究结论，但不能视为整项目已通过集成检查。
