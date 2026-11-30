# 11: 通过同一多架构镜像运行单次任务或受监督 daemon

Type: task
Status: resolved
Blocked by: 07

**What to build:** 同一镜像默认执行一次后退出，也能显式运行受 s6 监督的 daemon；容器重建和镜像升级后通过持久化数据继续工作。

**规格关联：** 用户故事 1、10、11、51、60–62。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。镜像入口和 s6 只负责运行模式、监督及信号转发，复用 Manager 的业务 Interface；不在入口脚本重新实现签发、调度或重试，保持生命周期职责集中。

## Acceptance criteria

勾选表示当前 Windows 交付范围内已验证的制品；未勾的动态条目均已有实现和真实 Linux 验收入口，但尚未实际运行。本票按已批准的构建/验证制品交付范围 resolved，不把编译、静态断言或下载摘要当作 Linux 运行证明。

- [x] 多阶段构建采用官方 Go 构建镜像、官方 Lego 二进制和 Alpine 最终镜像；重新核实并固定版本与镜像摘要，s6 下载按架构验证 SHA256。
- [x] 支持 linux/amd64、linux/arm64、linux/arm/v7，尽量静态编译，使用 trimpath 和版本/Commit 注入。
- [ ] 最终镜像不包含编译工具链、Docker CLI、Python、Node.js、crond、凭据或不必要构建材料，不要求 privileged 或额外 init。
- [ ] s6 作为 PID 1 正确回收子进程；默认 once 完成后返回任务退出码，不额外启动 daemon；Compose 显式选择 daemon。
- [ ] daemon 异常退出可受监督恢复，永久配置错误不能形成高速重启；按所选 s6 实际版本使用受支持的 runtime bundle 机制。
- [ ] SIGTERM/SIGINT 传递、Manager 有界清理、子进程回收和容器停止时间配合，合理设置 STOPSIGNAL。
- [x] 明确只读根文件系统和必要可写运行目录；证书与状态持久化，示例挂载父目录，说明单文件 bind mount 的 inode 替换限制。
- [x] 提供可运行的 Linux 三架构构建/启动及 s6 生命周期检查，覆盖单次退出、daemon 持续运行、异常重启、信号和数据复用；本机未运行部分明确标注。

## 执行约束

当前 Windows 只编写构建与验证制品并执行适用 Go 交叉编译；禁止实际执行 Docker 命令、Docker daemon 操作或 WSL。真实镜像及 PID 1 验收留给 Linux。

## Comments

- 2026-11-30：ticket/11-images-and-s6 在 E:/lego-worktrees/11 从集成 9830f55b42b908eb6519ddf05984411a7d5af432 领取。仅实施 11；不执行 Docker/daemon/WSL/Linux 二进制/ACME/远程发布。测试 Seam 为公开 CLI 退出契约、镜像入口 argv/运行模式及真实 Linux s6 生命周期。最终无 runnable crond 的标准 APK 替代方案等待既有研究结果，先实现不受阻的构建及生命周期制品。

- 2026-11-30：固定镜像、s6 校验和及 runtime bundle 的官方依据已保存到 [构建研究](../research/build.md)。工作区外的详细候选脚本只按 `$1=daemon` 分支，并明确尚未验证 CLI 参数顺序；不能直接当作完成实现。需要核对全局参数位于命令前的 `--config /config/config.yaml daemon`，以及配置路径本身名为 `daemon` 的 `--config daemon issue`，避免任意包含 daemon 字样就错误启用监督服务。帮助命令也应结束后退出，不留服务或形成重启。
- argv 文件方案若被采用，Linux 回归必须验证空参数、空格、单引号、换行、尾随换行和 Shell 元字符逐字保留，不发生额外执行。候选脚本的安全引用及尾随标记做法仍需真实执行验证；不以静态文本匹配代替参数、退出码和进程行为检查。

## Answer

2026-11-30，仅在 `E:/lego-worktrees/11` / `ticket/11-images-and-s6` 实施 11，从指定 `9830f55b42b908eb6519ddf05984411a7d5af432` 开始。实现提交 `38264cd`，输入 LF 和验收说明补充 `87cad58`；通过 `636e9e9` 合入 09 的集成 `39c11e4`，再通过 `280e05d` 合入当前 root `4b30bdf5ddde64d646c323fdf218cc9c62a5831f`，均无冲突。保留 08 的永久错误 CLI 78 和 09 的事件/漂移逻辑；不修改生产 Go、main、重试或日志业务，不实施 12 CI 或 13 README 套件。10 独立持有 Manager 30 秒有界退出，不阻塞本票制品交付。

### 构建和运行所有权

- `Dockerfile` 固定官方 Go 1.27.4 Alpine、Lego 5.8.2 和 Alpine 3.24.4 多架构 index 摘要；s6-overlay 3.2.3.2 的 noarch、x86_64、aarch64、arm 四个归档固定 SHA256。ARMv7 使用 `arm`，不误用 ARMv6 的 `armhf`。Lego、CA bundle、zoneinfo 直接取自固定官方 Lego 镜像。
- 原生构建阶段交叉编译 CGO=0、`-trimpath -buildvcs=false`、ARMv7 `GOARM=7`；沿用已有 `internal/version` 的 Version/Commit/BuildDate/LegoVersion 注入，不增加业务接口或 Go 依赖。显式 COPY 和 `.dockerignore` 排除工具链、Docker CLI、测试 fixture、实际配置和凭据。
- 基础 BusyBox 含 cron applet，因此必须卸载 BusyBox 本体。`build/runtime-apks.lock` 固定三个架构各 13 个官方 APK 的文件名、字节数及 SHA256。构建阶段校验下载，用固定基镜像 apk-tools 3.0.9-r0 的 `apk mkpkg` 创建本地 noarch `lego-manager-binsh` 1-r0：仅含 `/bin/sh -> /bin/bash`，精确依赖 Bash 5.3.9-r1，提供 `/bin/sh`、`cmd:sh=1-r0`，声明替代 busybox-binsh。
- 安装顺序为：使用基镜像签名密钥离线安装全部官方 APK → 仅本地 provider 使用 `--allow-untrusted` → `apk del --no-network busybox busybox-binsh`。不修改 APK 数据库、不用 broken-world override、不重编官方 Bash、不维护 BusyBox C fork。安装后检查 shell、实际裸命令和无 BusyBox/crond/crontab；**安装/文件系统检查仅已编写，Linux 尚未执行**。删除 merged rootfs 中可运行 BusyBox不表示擦除继承层历史。
- 镜像/二进制默认 once；Compose 规范服务名为 `lego-manager`，显式 `command: ["daemon"]`。入口只选择模式并转交原始 argv：全局参数消耗其值，区分 `--config /config/config.yaml daemon` 与 `--config daemon issue`，help/version 不留后台 daemon。daemon 参数写入私有 0700 目录内的 0600 引用文件，保留单引号和尾随换行；一次模式前台运行，daemon 仅由 s6 longrun 持有。
- 使用版本支持的不可变 `S6_RUNTIME_BUNDLEDIR` user/user2 运行束，未建立旧式 user bundle。daemon 退出 0 或永久配置错误 78 时写 s6 exitcode、halt 并从 finish 返回 125，其他异常由 s6 恢复。08 的 `ErrPermanent` → CLI 78 保持原有实现。
- Compose 明确选择 `restart: "no"`，有意不同于原示例 `unless-stopped`：后者会在 s6 已判定永久错误 78 后继续由 Docker 重启，无法按退出码排除该情况。代价是 **Engine/宿主重启后不会自动恢复此服务，需要操作员重新启动**；本票不承诺该自动恢复能力。进程异常恢复由仍运行的 s6 负责。
- TERM/INT 的一次模式信号转发和 daemon shutdown、35 秒 timeout-kill、5 秒 timeout-finish、3 秒最终清理、Compose 45 秒 grace 均已编写；30 秒 Manager cap 属于 10，当前组合尚不能宣称实测满足预算。HUP 不借助 PID 1 CMD 转发，而由 `/usr/local/bin/manager-log-reload` 对 `/run/service/lego-manager` 执行 `s6-svc -h`；实际日志重载由 10 提供。
- Compose 使用只读根、可执行且 0755 的 `/run` tmpfs、1777 `/tmp`、只读配置父目录 `/config` 和持久 `/data`，构建时 `/var/run -> /run`；无需 privileged、额外 init 或 Docker CLI。模板用 staging、关闭 Docker 集成及已有证书启动检查；`run_on_start: false` **不会阻止缺失证书在 daemon 启动时初始化**。单文件 bind mount 的旧 inode 限制及私钥目录保护写入 `docs/images.md`。

### 交给 12 的固定接口

- `make build`、`make test`、`make image`、`make image-multi`、`make image-acceptance`；构建变量 `VERSION`、`COMMIT`、`BUILD_DATE`、`IMAGE`、`PLATFORMS`。`image-multi` 导出 `build-output/lego-manager.tar` OCI 制品，不 push。
- 三架构入口：`sh tests/image/linux-multiarch.sh [image-prefix]`。循环 amd64、arm64、arm/v7，用 Buildx `--load` 后逐架构执行验收；要求宿主已有原生或预配置运行支持，不安装模拟器、不用 privileged。
- 已构建单架构入口：`ACCEPTANCE_PLATFORM=linux/amd64 sh tests/image/linux-acceptance.sh [image]`。`tests/image/Dockerfile` 接收 `MANAGER_IMAGE`，提供 `manager-acceptance`（只加入 offline Lego）和 `lifecycle-acceptance`（另外替换 Manager）两个 target；生产镜像不包含 fixture。
- 脚本检查真实 s6 once 0/7/78、daemon 0/78 不重启、异常恢复、参数逐字保留及权限、TERM/INT、35 秒强杀、子进程清理/PID 1 回收、HUP 实际 PID、真实 Manager help/version/config-78、运行中 Lego 子进程取消、证书/账户/状态跨重建复用、只读挂载和排除工具。实际 Manager 原子替换配置后的日志级别更新和 PID 不变也有断言。使用离线证书生成器，不访问 ACME。
- 保留 `docker compose run --rm lego-manager validate` / `issue` 的规范服务名兼容；监督进程日志重载入口是 `docker compose exec lego-manager /usr/local/bin/manager-log-reload`。这些是交付给 Linux 的命令，本机未执行。

### 已执行验证与未执行边界

- 实际使用 tdd 与 codebase-design 技能：先红后绿验证缺失运行束、缺失 runtime 构建制品；最终规范服务名修正也先将公开 Compose 契约测试改为 `lego-manager`，看到断言失败，再修正配置。所有权止于构建/入口/s6，不在 shell 重写业务。
- 合入 08/09 后，`go test ./... -count=1 -timeout 600s` 全部通过，Manager 73.744 秒，镜像契约 7.809 秒，offline fixture 5.159 秒；`go vet ./...`、`go mod verify`、新增 Go 的 gofmt 和 `git diff --check` 通过。
- 宿主 Go 1.27.1 Windows/amd64 将 Manager **和** fixture 分别 CGO=0 交叉编译到 Linux amd64、arm64、arm/v7，共六个二进制；未执行这些 Linux 二进制。镜像内固定 Go 1.27.4 尚未实际运行。
- 39 个 lock 输入逐项与既有官方下载 metadata、真实下载文件长度及 SHA256 对照通过；仅读取文件字节，没有安装或执行 APK。完整输入来源在 `research/build.md`、`research/runtime.md`。
- 图 Tier 2 用于原有 CLI/version 契约；最终 worktree 路径 coverage 返回 outside_project，因此新制品依靠 worktree 实际源码、公开 CLI/配置测试和输入字节校验，没有把 root 图覆盖当作新代码完整证明。
- 按本轮交接安排，不等待 10、不新跑最终组合完整 race；该项交回 10 合入后的集成检查。08/09 自己的 race 结果不记为本票 race 证明。
- **未执行 Docker 命令、Docker daemon、WSL、Linux 可执行文件、真实 APK 安装、s6/PID 1、三架构容器启动、实际挂载/停止时序、真实 ACME、push 或 PR。** 动态 checklist 保留未勾，必须在 Linux 真正运行上述入口，尤其确认 provider 的 APK 文件替换/依赖处理、去 BusyBox 后的 s6 shell/裸工具兼容，以及 10 的退出/日志重载组合契约。
