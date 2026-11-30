# 官方 Docker Go SDK 验证与适配器契约

核实时间：2026-11-30。范围：`internal/docker`，只使用 Windows Go 与 HTTP/TLS mock；未调用本地 Docker、Docker CLI 或 WSL，也不依赖目标容器存在 shell。

## 版本结论

采用当前 Go module proxy 中的最新稳定版：

| 模块 | 版本 | 上游时间 / 来源 |
| --- | --- | --- |
| `github.com/moby/moby/client` | `v0.6.3` | `2026-11-13T13:19:17Z`，`client/v0.6.3`，提交 `2ca8f919108134b1d6e79ed95b1c55ffc32f9c2c` |
| `github.com/moby/moby/api` | `v1.57.0` | `2026-11-13T12:46:29Z`，`api/v1.57.0`，提交 `28396bf4817db0f6619d6656cded0877aae11293` |
| `github.com/containerd/errdefs` | `v1.0.0` | SDK 已使用的错误分类依赖，适配器直接用其 `IsNotFound` |

官方安装文档现在推荐 `github.com/moby/moby/client`，不是旧版 `github.com/docker/docker` 的 `+incompatible` 模块。SDK 自身的 `go.mod` 要求 Go 1.24，并明确依赖 API `v1.57.0`；本机 Go 1.27.1 满足要求。模块文件由父任务维护，本任务没有修改 `go.mod` 或 `go.sum`。

一手来源：

- 官方 SDK 安装说明：https://docs.docker.com/reference/api/engine/sdk/
- 官方文档源码：https://github.com/docker/docs/blob/main/content/reference/api/engine/sdk/_index.md
- 最新稳定版元数据：https://proxy.golang.org/github.com/moby/moby/client/@latest
- 完整 client 标签列表：https://proxy.golang.org/github.com/moby/moby/client/@v/list
- 最新 API 元数据：https://proxy.golang.org/github.com/moby/moby/api/@latest
- 完整 API 标签列表：https://proxy.golang.org/github.com/moby/moby/api/@v/list
- SDK 依赖与 Go 版本：https://github.com/moby/moby/blob/client/v0.6.3/client/go.mod

核实路径：agent-reach 的 dev 路由先尝试 `gh api`；本机 gh 未登录，GitHub REST 匿名配额也已用尽，遂使用官方 raw 源码和 Go proxy。通过 `go mod download -json <module>@<version>` 下载实际版本源码，读取签名，而不是凭旧版示例推断。未安装 agent-reach CLI，无法运行其更新检查。

## 真实签名与行为

以下方法均属于 `github.com/moby/moby/client`，`opts` 和结果类型也来自该模块：

```go
New(ops ...Opt) (*Client, error)
(*Client).Close() error
(*Client).ContainerList(ctx context.Context, options ContainerListOptions) (ContainerListResult, error)
(*Client).ContainerInspect(ctx context.Context, containerID string, options ContainerInspectOptions) (ContainerInspectResult, error)
(*Client).ContainerStatPath(ctx context.Context, containerID string, options ContainerStatPathOptions) (ContainerStatPathResult, error)
(*Client).CopyToContainer(ctx context.Context, containerID string, options CopyToContainerOptions) (CopyToContainerResult, error)
(*Client).CopyFromContainer(ctx context.Context, containerID string, options CopyFromContainerOptions) (CopyFromContainerResult, error)
(*Client).ExecCreate(ctx context.Context, containerID string, options ExecCreateOptions) (ExecCreateResult, error)
(*Client).ExecAttach(ctx context.Context, execID string, options ExecAttachOptions) (ExecAttachResult, error)
(*Client).ExecInspect(ctx context.Context, execID string, options ExecInspectOptions) (ExecInspectResult, error)
(*Client).Events(ctx context.Context, options EventsListOptions) EventsResult
```

`ContainerListResult.Items` 是 `[]container.Summary`；启动时间必须从 `ContainerInspectResult.Container.State.StartedAt` 取得，不能以容器创建时间代替。适配器再次检查所有标签及 inspect 的 Running 状态；发现容器在 list 和 inspect 之间被删除时跳过，对其他 inspect 错误保留失败。

`EventsResult.Messages` 与 `EventsResult.Err` 是只读 channel。SDK 将 EOF 也送至 Err，结束后由调用方重连；不能把第一条 EOF 当作永久停止监控。`ExecAttach` 本身启动非 detached exec，不再额外调用 `ExecStart`。

签名来源：

- https://github.com/moby/moby/blob/client/v0.6.3/client/client.go
- https://github.com/moby/moby/blob/client/v0.6.3/client/container_list.go
- https://github.com/moby/moby/blob/client/v0.6.3/client/container_inspect.go
- https://github.com/moby/moby/blob/client/v0.6.3/client/container_copy.go
- https://github.com/moby/moby/blob/client/v0.6.3/client/container_exec.go
- https://github.com/moby/moby/blob/client/v0.6.3/client/system_events.go

## 连接、TLS 与超时

SDK `New` 默认自动协商 API；此版最大 API 为 `1.57`，最小为 `1.40`。`WithAPIVersionNegotiation` 已弃用且为 no-op。适配器保留默认协商，不导入会固定 API 版本的 `DOCKER_API_VERSION`，测试故意提供非法环境版本并验证协商到 mock 服务的 `1.52`。

显式 host 优先，其次 `DOCKER_HOST`，然后 SDK 平台默认 host。支持 `unix://`、`npipe://`、`tcp://`；不伪装支持 SSH 或 CLI context。

调用 `WithTLSClientConfigFromEnv()` 加载 `DOCKER_CERT_PATH` 下的 `ca.pem`、`cert.pem`、`key.pem`。该 SDK 选项在 `DOCKER_TLS_VERIFY` 为空时会设置 `InsecureSkipVerify`；因此适配器拒绝这样的 TCP TLS 配置。非 loopback 的 TCP 还必须同时提供证书目录与非空 `DOCKER_TLS_VERIFY`，加载错误立即返回。允许明文 TCP 的范围仅数值 loopback 与 `localhost`。验证证书由 Go TLS 在实际连接时完成，`New` 不声称已成功连接远端。

List/Put/Read 的 API 操作有 context deadline；exec 总命令序列有独立总超时，并对 create、attach 握手及 inspect 限制 API 时长。事件流不使用整个连接的固定 HTTP timeout，而是仅限制建连/响应头阶段，断流后重连。关闭劫持的 exec socket 可中断本地读取；**不保证远端 exec 进程被杀死**，不得将超时写作远端回滚或强制终止。

来源：https://github.com/moby/moby/blob/client/v0.6.3/client/client_options.go ，https://github.com/moby/moby/blob/client/v0.6.3/client/client.go

## Tar、权限、符号链接与读取

`Put` 只接受规范的绝对 POSIX 文件路径，拒绝 `..`、`.`、重复路径、反斜杠、NUL、根路径作为文件、文件/祖先冲突、负 UID/GID 与超出 `0777` 的权限位。单个文件至多 16 MiB。tar 只含缺失父目录与普通文件，不生成符号链接或硬链接；文件 Mode/UID/GID 写入 tar header，缺失目录采用 `0755` 和首个使用它的文件所有权。已存在目录不写入 tar，避免覆盖其权限。

写入之前逐级调用 `ContainerStatPath`：包含解包根 `/`、所有父目录和最终文件。拒绝任意已存在的符号链接、非目录祖先和非普通目标；不存在的目录才允许创建。使用 `CopyToContainer` 的 `DestinationPath: "/"` 与默认 `AllowOverwriteDirWithFile: false`，SDK 因而发送 `noOverwriteDirNonDir=true`。

**所有权细节：`CopyUIDGID` 保持 false。** 上游 `applyTarCopyUserOptions` 在容器 `Config.User` 非空时设置 `TarOptions.ChownOpts`，覆盖 tar 中原有 UID/GID。设置 `CopyUIDGID=true` 不能实现此任务要求的每个文件数字所有权。关闭该选项后让普通 tar 解包使用 header UID/GID，并由 daemon 处理 user-namespace 映射。此结论来自 daemon 源码，而非选项名称猜测：

- https://github.com/moby/moby/blob/client/v0.6.3/client/container_copy.go
- https://github.com/moby/moby/blob/client/v0.6.3/daemon/archive_unix.go
- https://github.com/moby/moby/blob/client/v0.6.3/daemon/archive_tarcopyoptions_unix.go
- https://github.com/moby/moby/blob/api/v1.57.0/api/types/container/container.go

`Read` 同样检查全部祖先并拒绝链接。`CopyFromContainer` 返回的是 tar，必须关闭 Content；适配器校验响应 PathStat 与 tar 中恰好一个、名称匹配的普通文件，并将解包数据限制为 16 MiB。压缩/PAX 解析的原始输入另有上限，防止元数据导致无界读取。测试包括恰好 16 MiB、超限、tar 符号链接、额外 entry、路径伪造与截断。

**显式降级：** `ContainerStatPath` 与 `CopyToContainer` 是分开的 API 调用，检查无法消除目标容器并发修改路径造成的 TOCTOU；可信标签仅选择目标，不使恶意目标文件系统可信。此适配器适用于受管、受信任的目标容器，不提供对敌对容器的 race-free 防护。需要强保证时应增加容器内受控 helper，使用目录 fd 和防跟随打开方式，或改变部署协议；不应声称远程 archive API 能提供此性质。

## Exec 输出与事件提示

每个命令保持 argv 数组，顺序执行，不拼接 shell；全序列预先验证空命令。使用配置的 User、非 TTY、stdout/stderr attach。解复用 Docker 的八字节 stream header，并以 `io.CopyN` 流式转发，避免按远端声明的整帧尺寸分配内存；两路各最多向 `logging.NewLineWriter(logger, stream)` 写入 64 KiB，超出部分继续从连接排空。调用 Close 冲刷末尾无换行输出。流截断、未知 stream 与 daemon system-error frame 均失败；读取结束后 inspect Running/ExitCode，非零退出停止后续命令。

SDK 官方说明非 TTY 输出使用复用流，可用 `stdcopy.StdCopy`。本实现遵守同一 wire format，但使用固定大小复制缓冲；官方 StdCopy 会按 frameSize 扩展缓冲，因此不用于这里的有界内存目标。

来源：https://github.com/moby/moby/blob/client/v0.6.3/client/container_exec.go ，https://github.com/moby/moby/blob/api/v1.57.0/api/pkg/stdcopy/stdcopy.go ，https://github.com/moby/moby/blob/client/v0.6.3/client/container_attach.go

`Watch` 订阅 container 的 start/restart/die/destroy，callback 只给父协调器事件提示；适配器不导入或调用 ACME。每次未超时的连接尝试返回后还给出一次重新扫描提示，以补偿断连窗口；SDK 的 Events 在 HTTP 失败时同样异步返回 Err，因此失败尝试也可能提示扫描，callback 不代表连接成功。父层用有界合并队列接收提示，不能在 callback 内运行证书申请或阻塞部署。事件没有持久游标和可靠传递保证，正确性仍由周期性全量协调兜底。重连指数退避从 500 ms 到 30 s，上半区随机抖动使实际等待处于每级 `[backoff/2, backoff]`；等待、握手和流读取都能随 context 结束。

## 多文件原子性结论

`CopyToContainer` 是 archive 解包，不是多文件事务；单次 tar 成功不等于消费者从未看见中间状态，出错可能已经改写部分文件。没有 shell、容器内 helper 或应用约定时，不能承诺跨任意路径、挂载点、容器的原子提交、回滚、所有容器同时更新或超时杀死远端进程。

可实现的生产语义是：只在完整复制和所有命令均成功后记录该容器部署成功；失败不标记成功，保留证书快照以便重试/漂移协调，独立目标分别报告结果。若应用支持版本目录加单一指针切换，可另设计受控原子发布协议；这不是现有 API 的通用保证，也没有在本任务引入额外实现。

上游解包实现：https://github.com/moby/moby/blob/client/v0.6.3/daemon/archive_unix.go

## 验证制品

实现与测试只位于 `internal/docker`，外加本研究记录和研究票据。测试以 `httptest` 提供 Docker API、TLS 和 HTTP hijack mock，不启动真实 Docker 或 WSL。

验证结果：

- Go `1.27.1 windows/amd64`。
- `go test -cover -timeout 30s ./internal/docker`：通过，`90.3% of statements`。
- `go vet ./internal/docker`：通过。
- `gofmt` 已执行；`git diff --check` 通过。
- 本机 `CGO_ENABLED=0`，没有运行 race detector。

**验证边界：** 当前 checkout 缺少 `go.mod`、`go.sum` 与共享 `internal/logging`，而本任务不得修改这些文件。上述命令在 `%TEMP%/lego-docker-sdk-check-20261130` 的隔离模块中执行，复制了本任务的实际 `internal/docker` 源码和测试，依赖为上表固定 SDK 版本及 zap `v1.28.0`。该隔离模块提供一个遵守 `NewLineWriter(*zap.Logger, string) io.WriteCloser`、逐行写日志并在 Close 冲刷尾行的验证 fixture；它不属于仓库实现。测试验证了适配器的 HTTP/TLS、tar、协议解复用、超限持续排空、日志尾行 Close、非零退出停止、context socket 关闭和重连行为，**没有证明共享日志包的实际实现**。父任务补齐模块和真实日志实现后必须在仓库重跑测试和 vet；此集成检查仍待完成。
