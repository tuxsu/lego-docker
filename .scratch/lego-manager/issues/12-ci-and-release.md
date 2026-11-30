# 12: 持续验证并生成可追溯的发布镜像

Type: task
Status: ready-for-agent
Blocked by: 11

**What to build:** 后续变更可在 CI 中持续验证，发布 Workflow 具备生成带版本、来源和供应链信息的三架构 GHCR 镜像的能力。

**规格关联：** 用户故事 62、66–69。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。CI 复用项目已有检查与构建入口，不重复维护另一套业务或构建逻辑；Interface 明确输入、产物和失败语义，不为少量命令引入通用流水线框架。

## Acceptance criteria

- [ ] 提供可复现的格式检查、go vet、go test、race、Go 构建和三架构交叉编译入口；格式检查能报告差异而不是静默改完后通过。
- [ ] CI 的 Linux 环境运行适用的文件锁、镜像构建和真实容器生命周期检查；当前以及后续票据加入的测试均被正常发现。
- [ ] race 所需环境真实可用；未运行的架构或集成检查不能被命名为已通过，报告能够区分 mock、构建及真实运行。
- [ ] 发布 Workflow 与普通验证区分，支持 GHCR 参数化命名、版本/Tag/SHA 标签、缓存、OCI 标签、SBOM 和 Provenance。
- [ ] 构建依赖、镜像及下载校验与镜像票据保持一致，凭据只使用平台安全配置，不硬编码个人账户或 Token。
- [ ] 不自动触发生产 ACME 验证；需要真实 DNS 时仅允许显式配置 Staging，优先运行 mock/Pebble 验证。
- [ ] 提供维护者能够执行的检查和发布说明，以及适用的 Workflow/构建定义静态检查结果。

## 执行约束

只交付 CI 与发布能力，不触发远程 Workflow 或实际镜像发布。当前 Windows 不执行 Docker 或 WSL；无法本地完成的 Linux 检查如实记录。
