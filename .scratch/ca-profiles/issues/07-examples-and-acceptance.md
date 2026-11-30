# 07: 使用示例、恢复指引与整体验收

**What to build:** 用户能够根据完整示例配置多 CA 和 EAB，理解共享账户的备份、切换与恢复方式，并获得整个功能的可复核验收记录。

Blocked by: 03, 04, 05, 06

Type: task

Status: claimed

Spec: [具名多 CA 配置与共享 ACME 账户](../spec.md)

User stories: 54–58; integration coverage: 1–53.

## Acceptance criteria

- [ ] 提供完整新配置和环境变量／Secret 文件示例，展示显式 CA、未指定时使用第一项、多证书共享账户、独立 DNS 凭据及 key_type／renew_days 覆盖；不把真实凭据写入仓库或镜像。
- [ ] 文档明确名称、完整地址和邮箱的身份作用，顺序调整、EAB 更新、重启生效及旧配置不兼容的行为；不把固定邮箱当作所有 CA 接受注册的保证。
- [ ] 提供共享账户与证书材料的备份恢复指引，以及账户损坏、配置冲突和 CA 切换失败时的排查操作，不建议删除有效材料来绕过问题。
- [ ] 示例通过公开配置／CLI 验证，现有示例、可执行 fixture 及验收入口均与新模型一致；不为文档另造一套业务逻辑或测试框架。
- [ ] 对完整规格 58 条用户故事建立实现与测试归属记录，能够追溯各票的局部证据；此票不替代 01–06 随行为交付的测试。
- [ ] 验证 EAB 与共享账户共同使用、EAB 更新后复用、账户恢复与 EAB 来源组合、身份切换后旧任务失效，以及跨进程冲突保护下的部署／只读行为。
- [ ] 保留默认 once、no-deploy 无 Docker 初始化、官方续期、Hook 恢复、部署幂等与独立重试、日志刷新／脱敏和未知状态模式的既有保证。
- [ ] 按变更执行格式检查、vet、普通与 race 测试、构建及 linux/amd64、linux/arm64、linux/arm/v7 交叉编译；记录命令、代码版本、环境与实际结果，复用旧验证时说明适用依据。
- [ ] 真实 Linux、本地文件系统、官方 Lego 与测试 CA、镜像和 s6 验证分别记录通过、失败、编译检查或未执行；当前 Windows 不运行任何 Docker 命令／Docker daemon 操作、WSL 或真实签发，不自动触发生产 CA、发布或工作流。
- [ ] 对同一基线与集成提交完成独立 Standards／Spec 代码审查并处理发现；Standards 显式评估 codebase-design 维护性，Spec 逐项检查需求、遗漏与越界，分别保存结论和验证证据。

## Maintainability and review

- [ ] 以实际调用和修改成本检查小 Interface 是否隐藏账户、凭据、来源匹配及锁的复杂度；规则应集中维护，调用方不应重复推断账户身份。
- [ ] 复用现有公开 CLI／Manager Seam 和真实进程／HTTP Adapter；新增抽象通过 deletion test，必要抽象不以代码行数或 Module 数量作为替代证明。
- [ ] 审查遵循仓库编码标准与协作流程，记录具体 Module／Interface、影响的调用方、问题或无实质发现；代码格式和机械验收由工具检查，设计判断与 Spec 结论保持可归因。

## Verification

直接依赖 03、04、05、06；01 和 02 已被这些依赖覆盖，不增加冗余直接阻塞。验收可复用各票已验证且内容／环境仍适用的证据，组合行为必须单独证明。报告中的未执行项保持未执行，不能因文档完成而标为通过。

## Comments

2026-12-01：07 implementer 在 `E:/lego-ca-worktrees/07`／`ca/07-examples-and-acceptance` 认领；HEAD 为集成基线 `8c68c88d8888fc38ccba3c3362ea48499a31eea2`，工作树干净，祖先检查通过。按已授权的公开 CLI／Manager、真实子进程和 Docker HTTP fixture Seam 验收；不运行 Docker、WSL、Linux 产物或真实 CA。实现完成后仍保留 claimed，最终独立 Standards／Spec 审查由 parent 完成。

2026-12-01：整体验收前发现独立镜像 fixture 的账户格式尚未跟进共享账户。`tests/image/fixture/main.go` 的 `issueOffline` 只写 `accounts/offline.json`，内容为 `{"offline":true}`，没有原生账户身份、注册信息或账户私钥。现有测试直接调用该 helper 并检查占位文件保留，没有经过 Manager 的账户预检，因此不能证明首次运行后的账户复用。此为源码核对发现，尚未运行 Linux 验收。

本票需要先通过同一独立 fixture 和公开 CLI／Manager 入口复现首次运行后再次检查的失败，再更新 fixture 的固定 Lego v5 原生账户结构并验证复用。保留镜像 fixture 与主 Manager fixture 的独立性，不以仅更新占位 JSON 或重复私有路径计算代替行为证明；Windows 可执行的回归与尚未执行的 Linux／s6 验收分别记录。
