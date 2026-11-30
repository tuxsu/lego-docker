# 11: 通过同一多架构镜像运行单次任务或受监督 daemon

Type: task
Status: claimed
Blocked by: 07

**What to build:** 同一镜像默认执行一次后退出，也能显式运行受 s6 监督的 daemon；容器重建和镜像升级后通过持久化数据继续工作。

**规格关联：** 用户故事 1、10、11、51、60–62。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。镜像入口和 s6 只负责运行模式、监督及信号转发，复用 Manager 的业务 Interface；不在入口脚本重新实现签发、调度或重试，保持生命周期职责集中。

## Acceptance criteria

- [ ] 多阶段构建采用官方 Go 构建镜像、官方 Lego 二进制和 Alpine 最终镜像；重新核实并固定版本与镜像摘要，s6 下载按架构验证 SHA256。
- [ ] 支持 linux/amd64、linux/arm64、linux/arm/v7，尽量静态编译，使用 trimpath 和版本/Commit 注入。
- [ ] 最终镜像不包含编译工具链、Docker CLI、Python、Node.js、crond、凭据或不必要构建材料，不要求 privileged 或额外 init。
- [ ] s6 作为 PID 1 正确回收子进程；默认 once 完成后返回任务退出码，不额外启动 daemon；Compose 显式选择 daemon。
- [ ] daemon 异常退出可受监督恢复，永久配置错误不能形成高速重启；按所选 s6 实际版本使用受支持的 runtime bundle 机制。
- [ ] SIGTERM/SIGINT 传递、Manager 有界清理、子进程回收和容器停止时间配合，合理设置 STOPSIGNAL。
- [ ] 明确只读根文件系统和必要可写运行目录；证书与状态持久化，示例挂载父目录，说明单文件 bind mount 的 inode 替换限制。
- [ ] 提供可运行的 Linux 三架构构建/启动及 s6 生命周期检查，覆盖单次退出、daemon 持续运行、异常重启、信号和数据复用；本机未运行部分明确标注。

## 执行约束

当前 Windows 只编写构建与验证制品并执行适用 Go 交叉编译；禁止实际执行 Docker 命令、Docker daemon 操作或 WSL。真实镜像及 PID 1 验收留给 Linux。

## Comments

- 2026-11-30：ticket/11-images-and-s6 在 E:/lego-worktrees/11 从集成 9830f55b42b908eb6519ddf05984411a7d5af432 领取。仅实施 11；不执行 Docker/daemon/WSL/Linux 二进制/ACME/远程发布。测试 Seam 为公开 CLI 退出契约、镜像入口 argv/运行模式及真实 Linux s6 生命周期。最终无 runnable crond 的标准 APK 替代方案等待既有研究结果，先实现不受阻的构建及生命周期制品。

- 2026-11-30：固定镜像、s6 校验和及 runtime bundle 的官方依据已保存到 [构建研究](../research/build.md)。工作区外的详细候选脚本只按 `$1=daemon` 分支，并明确尚未验证 CLI 参数顺序；不能直接当作完成实现。需要核对全局参数位于命令前的 `--config /config/config.yaml daemon`，以及配置路径本身名为 `daemon` 的 `--config daemon issue`，避免任意包含 daemon 字样就错误启用监督服务。帮助命令也应结束后退出，不留服务或形成重启。
- argv 文件方案若被采用，Linux 回归必须验证空参数、空格、单引号、换行、尾随换行和 Shell 元字符逐字保留，不发生额外执行。候选脚本的安全引用及尾随标记做法仍需真实执行验证；不以静态文本匹配代替参数、退出码和进程行为检查。
