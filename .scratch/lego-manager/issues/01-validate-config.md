# 01: 运行配置验证并报告有效的启动设置

Type: task
Status: claimed
Blocked by: None (can start immediately)

**What to build:** 运维人员可以通过 validate 检查完整配置，通过 version/help 了解版本和用法；后续业务命令使用同一份严格验证后的有效配置和安全日志入口。

**规格关联：** 用户故事 14–18、20–23、55、57、64、65、68、69、70。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。通过小 Interface 隐藏复杂 Implementation，接受依赖并复用现有 Seam；测试调用方可见行为，避免透传抽象和假想的扩展层。配置合并、凭据识别和冲突校验由拥有这些职责的 Module 集中处理。

## Acceptance criteria

- [ ] 建立可构建的 Go 命令入口，提供 validate、version、help；核实并固定本阶段实际使用的依赖版本，不将设计阶段候选版本当成已经完成的依赖锁。
- [ ] 支持规格中的完整配置结构、默认值和证书级覆盖，包括多个受管证书、独立 Provider/Server/凭据、调度重试和部署目标设置。
- [ ] CLI、环境变量、YAML 和默认值优先级符合规格；配置位置、数据位置、时区和 Docker host 的特殊优先级分别可验证。
- [ ] 拒绝未知 YAML 字段、缺失环境引用、重复或非法名称、非法路径/权限/UID/GID、无效五段 Cron 和无效时区。
- [ ] 对可能匹配同一容器的规则，拒绝重叠目标文件路径以及文件与祖先目录冲突；不能仅比较两个规则的 Label 是否完全相同。
- [ ] 支持 Provider 官方文件型凭据，受限读取并处理错误；敏感值供统一脱敏使用，不写入错误、日志或状态。
- [ ] 提供后续命令可注入的 Zap Logger，至少具备 Console/JSON、级别选择、凭据脱敏及正确退出刷新；业务代码不调用 Fatal/Panic/DPanic/os.Exit。完整可观察性由 10 继续交付。
- [ ] validate 不初始化 Docker、不执行 ACME、不改动证书数据；version/help 不要求业务配置存在，不披露敏感设置。
- [ ] 提供经 CLI 驱动的有效/无效配置、优先级及脱敏测试，以及最小使用说明；执行本环境可用的 Go 检查并准确记录结果。

## 执行约束

当前 Windows 环境不得执行 Docker 命令、Docker daemon 操作或 WSL；本票不启动生产 ACME 请求，不覆盖现有并行工作。

## Comments

- 2026-11-30: Claimed in `E:/lego-worktrees/01`, branch `ticket/01-validate-config`, baseline `099da2c`. Public config/CLI and logging seams are pre-agreed in the spec; validation is read-only and does not initialize Docker or invoke Lego.
- 2026-11-30: Implemented strict version 1 configuration, effective certificate policies, bounded provider file credentials, conservative cross-rule path conflict checks, CLI validate/version/help, injected redacting Zap logger/shared level, bounded output writers, and minimal usage/interface documentation. Direct official Go proxy queries pinned this stage's dependencies, including `github.com/gofrs/flock v0.13.2` for the parent storage foundation. Red/green public-seam tests were run incrementally; CLI/logging/existing Docker HTTP mocks, focused config tests, vet, formatting, Windows build, and real `go run validate` against the parent's exact example have passed. The golden fixture test awaits the required integration merge before final full checks; ticket remains claimed until those checks finish.
