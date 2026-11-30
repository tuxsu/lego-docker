# 04: 检查续期并使证书准确匹配配置变化

Type: task
Status: resolved
Blocked by: 03

**What to build:** 运维人员可以检查已有证书续期、显式强制续期，并在域名、Key Type 或 Server 改变后取得匹配当前配置的证书；状态命令准确展示已有结果。

**规格关联：** 用户故事 4、5、13、19、37、38、43–46。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。续期与首次申请复用 Lego/证书 Module 的真实行为，不在各命令重复实现参数、材料校验和恢复；Interface 明确“检查无更新”、材料不匹配及失败的结果语义。

## Acceptance criteria

- [x] renew 只处理已有证书；缺失证书不通过该命令初始化，不把其他 Server 的旧材料误判成当前已有证书。
- [x] 普通检查保留官方 ARI、生命周期与随机延迟机制；renew_days 为零时不传 --renew-days，正数才传指定阈值。
- [x] renew --force 必须提供 --name，并映射为所选 Lego 的明确强制续期参数；普通检查和配置检查不能隐式强制续期。
- [x] 配置域名精确生效，覆盖所选 Lego 默认合并域名的行为，删除的 SAN 不会残留；Key Type 和 Server 变化也需取得匹配材料。
- [x] 切换配置不删除旧有效快照；只有新材料通过完整验证后才更新标准输出和元数据。
- [x] Hook 失败但原生证书已保存时，区分签发、导出和部署结果，优先恢复材料，不重复强制签发。
- [x] status 支持名称筛选及 text/json，展示名称、域名、有效期、指纹和当前已知部署/调度状态；尚无计划或记录时明确表示未知或未配置，不伪造成功。
- [x] CLI/Manager 测试覆盖未到续期、正常更新、缺失材料、force 约束、SAN 删除、Key Type/Server 变化和保存后 Hook 失败；通过最终材料和调用次数验证，不依赖日志文本。

## 执行约束

不自动访问生产 ACME；当前 Windows 不执行 Docker 或 WSL。复用前序故障恢复及锁，不引入证书版本管理。

## Answer

实施提交 `a39979d`，在独立 worktree `E:/lego-worktrees/04`、分支 `ticket/04-renew-and-config-drift` 完成；随后合并最新集成 `c6a9560`，保留 03 恢复正常测试预算的修正。没有实现 deploy、once 或 daemon，也没有改动 05 的部署模块。

### 行为和接口

- 新增 `(*manager.Manager).Renew(ctx context.Context, name string, force bool) error`。空名称选择全部已有证书，force 必须指定名称；缺失材料和其他 Server 的旧材料不会初始化。每张证书沿用超时、锁、结构校验与发布恢复。
- 普通检查交给官方 `run`，零阈值不传 `--renew-days`，正数传指定值；只有显式 force 添加 `--renew-force`。保留 ARI、默认生命周期和随机延迟，使用 `--force-cert-domains` 精确更新 SAN。
- 同 Server 的 Key Type 变化使用隔离的原生目录；新目录存在不完整材料时拒绝覆盖。Server 变化通过 issue 在隔离目录申请，renew 明确拒绝。失败不替换旧有效标准输出。
- 原生 JSON 缺失时，仅从经过验证的实际材料重建 id/domains/keyType，不编造 ACME URL。已知官方 JSON 原样保留；损坏、未知字段、名称/域名/Key Type 不一致均拒绝。缺失或损坏原生 PEM 不用已发布快照冒充可续期状态。
- 签发进程非零退出但保存了新的有效材料时恢复并导出；只有原来未变材料时仍报告失败。导出失败直接返回，不再次访问 ACME。部署由 05 接入，当前不伪造部署成功。
- 新增 `(*manager.Manager).Status(ctx context.Context, name string) ([]manager.CertificateStatus, error)` 与 `status --name --output text|json`，展示实际证书元数据、配置匹配和明确的 unknown/not_configured 部署/调度摘要。状态读取不调用 ACME 或 Docker，JSON 的 stdout 不混入日志。
- 新增只返回元数据的 `certificate.InspectNative`、`(*certificate.Store).Inspect`，以及 `lego.Renew`、`lego.PrepareRenewal`；现有 New/Issue/Snapshot/Run/NativePath 接口保持兼容。过期或不匹配材料可以检查，不能因此变成可部署 Snapshot。
- Recover/Inspect/Publish 独立检查 schema_version；即使未来状态含不兼容字段类型，也在写入前拒绝，保留原字节。接口和恢复边界详见 `docs/issuance.md`。

### 验证

- CLI/Manager 加真实 fixture 子进程验证未到续期、更新、force 范围、阈值、缺失材料、过期材料、SAN 删除、Key Type/Server 变化、保存前后失败、JSON 修复/拒绝、状态筛选和旧快照保留；依据最终材料、指纹、原生 JSON 字节、argv 与调用次数断言。
- 增加未来 schema 含不兼容字段、损坏原生材料但标准快照仍有效、导出失败不得调用 ACME，以及 Key Type 新目录不完整不得初始化的回归。
- 合并 `c6a9560` 后，`go test ./... -count=1`、`go vet ./...` 和 `git diff --check` 通过；`go mod verify` 通过。
- 使用工作区外 LLVM-MinGW Clang 23.1.6，临时设置 CGO_ENABLED/CC/PATH 并在 finally 恢复。合并测试修正后，默认退出延迟下 `go test -race -count=1 -timeout 180s ./...` 全部通过，manager 包 64.401 秒。此前默认 race 的第二次签发超时已由集成修正；本次最终通过不依赖 `GORACE=atexit_sleep_ms=0`。
- `CGO_ENABLED=0` 的 Linux amd64、arm64、arm/v7 交叉编译通过。图验证采用 Tier 2；根项目索引用于基线关系，新 worktree 文件缺少索引时直接读取和测试，没有作全仓完整性结论。

### 限制和交接

未执行 Docker 命令、daemon 操作、WSL 或真实 ACME。Windows 测试与 Linux 交叉编译不能证明真实 Linux flock、权限、fsync、镜像启动和容器部署；这些仍需后续环境验收。

05 可复用 Renew/Status 与已有 Snapshot，替换 CLI 中 Docker 启用时要求 `--no-deploy` 的临时入口约束。部署和持久化调度记录尚未接入，因此 status 明确返回未知或未配置。原生 PEM 缺失时需要运维恢复；未来资源格式需显式适配后才能续期，不能绕过校验重新申请。10 已记录的日志缺陷仍由其票据处理。

### Follow-up：status --output

- `9be70d9` 修正原始 CLI 契约：公开选项为 `status --output text|json`，默认 text，移除未发布的 `--format`。同步所有受影响的 CLI 调用及运维文档，票据保持 resolved。
- TDD 先将公开 `cli.Execute` 的 JSON 回归改为 `--output json`，观察到退出非零、`error: invalid command flag or value`；仅替换选项注册、读取及错误提示后同一回归通过。
- text/json 回归验证实际状态内容与名称筛选；`--output xml` 必须退出非零、stdout 为空，且 stderr 明确包含 `status output must be text or json`，避免未知选项误报被当作有效的值校验测试。
- 跟进提交基于已集成的 `5414c66`，合并检查时 integration 为该提交且已全部包含。`go test ./... -count=1`、`go vet ./...`、`git diff --check` 均通过；使用前述临时 Clang 环境执行 `go test -race ./internal/manager -run "TestStatus|TestNamedCLIForceAndStatus" -count=1 -timeout 180s` 通过，manager 包 7.793 秒。没有扩展至部署或其他行为。
