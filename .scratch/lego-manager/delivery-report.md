# 交付报告

日期：2026-11-30。本报告汇总当前本地交付，**不表示真实生产运行验收通过**。最终规范/规格评审和修复已完成，spec.md 按代码及制品范围关闭；分轴结果见 [final-review.md](final-review.md)。

## 已实现及制品

01–12 已交付配置/CLI、存储锁与恢复、官方 Lego 子进程、证书标准化、单次/续期/部署、daemon/Cron、独立持久退避、Docker Events/漂移、统一日志与关闭、固定三架构镜像/s6、CI/受控发布定义；职责及实现提交可从 [map.md](map.md) 与对应票据 Answer 追溯。

13 增加完整中文 README、四份可公开加载的配置示例、环境模板、Nginx/HAProxy 固定摘要 Compose overlay、应用配置、自定义镜像脚本契约、A–E 与 Linux 验收手册、[全部 70 故事矩阵](acceptance-matrix.md)。同步移除旧文档中“重试/脱敏/helper 未完成”等过时叙述。没有修改生产 Go、模块依赖、Dockerfile、s6、Workflow 或既有离线业务流程。

实现提交 `541f94a`，通过 `51840dc` 合入最新集成 `2f93a09`；最后合并只带入既有示例研究的四行补充，代码/测试输入不变，因此不重复适用回归。本地文档相对链接检查通过，矩阵 1–70 各出现一次。

首次 TLS 启动明确先 `issue --no-deploy`，再复制材料到独立业务目录，不将 Manager 私有恢复材料挂给应用。HAProxy 初次与后续部署 PEM 均为 0600/99:99，配置检查后通过固定镜像的 master-worker SIGUSR2 契约 reload；Nginx 检查后 reload。官方镜像/架构/UID/入口证据复用已有 [research/examples.md](research/examples.md)，未重复联网研究。自定义 `/app/reload.sh` 明确需用户镜像预装，未声称官方应用有该脚本。

## 实际执行通过

本票据新增测试只通过公开 `config.Load`、`cli.Execute` 及现有 YAML 依赖：

- `TestPublishedExamplesUsePublicConfigurationAndCLI`：四份 YAML 均加载；安全 Staging；HAProxy 持续私钥所有权；validate 报告有效值且不创建数据；按名称查询 text/json；输出不含合成凭据。
- `TestPublishedServiceMountsMatchConfiguredDeployments`：服务有固定 digest、Label 与目标对应、目标文件处于可写目录挂载内、Nginx/HAProxy 配置实际引用同一路径。这是静态关联校验，**不声称应用配置语法或 Compose 运行通过**。
- 先红：测试明确发现原完整示例为生产 Server，以及两份新示例缺失。修正并添加制品后变绿。
- 最后定向普通回归：`go test -count=1 -timeout 60s ./tests/acceptance ./tests/image ./internal/config` 通过，分别 0.481s / 0.296s / 0.669s；验收包 vet、gofmt 与 diff 检查通过。
- 新增验收包默认 race：`go test -race -count=1 -timeout 120s ./tests/acceptance` 通过，2.605s。仅测试进程设置 CGO_ENABLED=1、使用之前核验过的外部 LLVM-MinGW Clang，finally 恢复 CGO/CC/PATH，不改 GORACE。

已集成核心代码的完整普通/race、39 APK 原始字节/SHA、官方 CLI help/version、交叉编译及 CI actionlint 的**历史实际结果**沿用 [validation.md](validation.md)。不为本次文档/示例变更重复 228.458s 核心 race 或 39 次下载。历史错误和修复仍保留，不能把早期环境缺失或已修复失败当作当前通过时省略的检查。

图证据为 root 项目 E-lego-docker，generation 2026-11-30T12:00:15Z。相关 29 个既有测试路径 coverage 无已记录缺口；新分支制品以直接源文件和实际测试为准。覆盖检查不证明图的全局完整性。

## 失败、未执行与限制

当前本票据没有遗留的已知失败测试。首次测试的预期红是已修复回归；第一次组合检查命令中 PowerShell exit-code 变量转义错误已更正，随后 vet/diff 和 race 使用有效命令通过，未将该次退出检查当成依据。

**真实 A–E 全部未执行。** 已有 Manager/进程/HTTP fixture 验证控制流和错误语义，但未验证官方 ACME 实际订单、真实 Docker Events/Exec、实际应用 TLS/reload、Linux flock/rename/fsync、s6 PID 1/信号、真实权限/只读目录挂载、三架构启动/原生 ARM、备份恢复升级及远程 CI/发布。Windows 未运行任何 Docker、WSL、Linux 程序或 Make POSIX recipe；没有生产 ACME、push、PR 或 Workflow dispatch。

交接入口：[docs/acceptance.md](../../docs/acceptance.md)、`tests/image/linux-multiarch.sh`、`tests/image/linux-acceptance.sh`、`docs/ci.md`。各动态步骤保留未执行，结果需包含平台/提交/镜像摘要/命令/退出码及受限日志；无法观察真实订单数时，不能声称“没有重复签发”。

保留设计边界：同 Linux 主机可靠本地文件系统；固定目录与 Docker TAR 均无跨文件事务/回滚保证；单文件 bind mount 不适合 inode 替换；Exec 超时不保证远端终止；可信配置/目标及残余 TOCTOU；Socket :ro 不限制 API 权限；脱敏不保证任意未知秘密；Compose restart=no 需要宿主运维启动策略。具体操作和风险在 README、ADR、运维文档中明示。

## 验收决策

13 的**文档、示例、关联回归、验收步骤和诚实报告范围**已按票据执行约束交付。最终双轴评审三项发现均已修复，实现 `3cc2dab` 经新合并代理合入 `2d4b44e`。最终全包普通测试与默认完整 race 通过，Manager 分别为 50.570s 和 234.994s；vet、格式、模块校验和三架构 Manager 交叉编译通过。全部实施工作树已在干净且合入后清理。

13 张票据和规格的代码/制品范围已经关闭。不能勾选 A–E 的真实运行结果，也不能以 resolved 代表生产可用性。仍需真实 Linux/受控 Staging 环境执行并补录证据，具体历史和最终检查见 [validation.md](validation.md)。
