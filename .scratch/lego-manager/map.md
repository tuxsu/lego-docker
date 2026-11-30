# Lego Manager 设计访谈

## Notes

- 当前阶段：已在 `integration/lego-manager` 完成全部 13 张票据、最终双轴评审及修复，规格按代码/制品交付范围本地关闭；实施工作树已清理，没有创建远程 PR。真实 Linux/容器/ACME/发布验收保持未执行。
- 2026-11-30 初次检查时只有代理说明和既有 Docker SDK 研究记录，未见 Go 实现、go.mod 或测试代码。
- 本次规格生成时已出现 `internal/docker` Adapter 与测试制品，以及 `.scratch/lego-manager/issues/02-docker-sdk.md`；本轮未修改这些制品。票据记录的仓库外 fixture 验证不能代表完整项目通过，后续接入真实模块和日志后需重新验证。
- 图项目：E-lego-docker，Tier 2，初始 generation 为 2026-11-30T06:34:20Z。目录与已读文档核对无已记录缺口；`.git` 明确排除。
- 本次复核图 generation 为 2026-11-30T06:53:03Z；现有配置文档、规格、ADR、研究票据及抽查测试路径覆盖无已记录缺口。读取了 Docker mockClient、Label/StartedAt 和 argv/非零退出码测试的实际源码，未执行测试。

## Decisions-so-far

- 全部 13 张票据合入 `f578aef` 后完成[最终双轴评审](final-review.md)：规范轴无硬性违例，有 CLI 生命周期和重试资格两项重复逻辑建议；规格轴发现部署失败状态会抑制 run_on_start 启动续期检查。三项由同一名新实施代理修复为 `3cc2dab`，新合并代理快进合入 `2d4b44e`。最终完整普通/race（Manager 234.994s）、vet、格式/模块检查与三架构 Manager 交叉编译通过；工作树干净且合入确认后完成清理，规格关闭。真实 Linux/容器验收继续未执行。

- [13 中文操作文档与验收](issues/13-docs-and-acceptance.md) 已按 Windows 文档/示例/回归/验收制品范围完成，实现 `541f94a`，通过 `51840dc` 合入最新 root `2f93a09`（仅四行既有研究补充）。交付完整 README、四份 Staging 配置、环境模板、固定 Nginx/HAProxy 及可持续 99:99 权限、先预申请/独立业务目录 bootstrap、自定义镜像脚本契约、A–E/Linux 手册、全部 70 故事矩阵和交付报告；修正旧文档的待实现叙述。两个公开 Config/CLI/关联配置回归及 image/config 普通检查通过，验收包默认 race 2.605s、vet/gofmt/diff、文档链接/70 行校验通过。没有改生产 Go/依赖/镜像/CI，也不重复 228.458s 核心 race 或 39 APK 下载。真实 A–E、Docker/WSL/Linux/s6/挂载/TLS/ACME/发布及备份升级全部未执行，相关 checklist 保持未勾；spec 保持 claimed 交父任务最终评审。细节见 Answer、acceptance-matrix.md、delivery-report.md 和中央 validation。

- [12 CI 与发布](issues/12-ci-and-release.md) 已按本地交付范围完成，合入 root `484f5eb`（含 08–11）。Make 保留原构建入口，新增非修改式格式检查、全包 vet/test/race、三架构编译与 Workflow/离线镜像验收入口；普通 CI 只读、不登录不推送，复用 11 的构建和三平台离线脚本。发布仅手工稳定版本 tag，经同提交 CI 和 release environment 门禁后使用 GITHUB_TOKEN，以固定工具生成三架构 GHCR 镜像及 SBOM/provenance；真实保护规则需维护者配置。合并后全部普通测试（CLI 61.748 秒、Manager 47.326 秒）、image 默认 race（2.468 秒）、vet、actionlint、gofmt/diff 通过；未改生产 Go，复用已通过的完整组合 race，不重复执行。未运行 Make/Linux/Docker/WSL/远端 Workflow/缓存/发布/ACME，动态 checklist 继续未勾；维护者入口与精确边界见 Answer 和 `docs/ci.md`，13 继续保留未执行矩阵。

- [11 多架构镜像与 s6](issues/11-images-and-s6.md) 已按 Windows 构建/验收制品范围完成；实现 `38264cd`、输入/说明修正 `87cad58`，通过 `280e05d` 合入最新 root `4b30bdf`，保留 08/09。固定三镜像 index、四个 s6 归档和三个架构各 13 个 APK；官方签名包先离线安装，仅本地 sh provider 放宽信任，再由 APK 卸载 BusyBox。默认 once、不可变 daemon bundle、0/78 停机及异常监督、原始 argv、HUP helper、只读挂载和持久数据都有实现。规范 Compose 服务为 `lego-manager`；`restart: "no"` 防止永久错误被 Engine 重启，但 Engine/宿主重启后须手工启动。全量普通测试（Manager 73.744 秒）、vet、模块/gofmt/diff、六个 Linux 交叉构建和 39 APK 文件字节核对通过；Linux APK 安装/s6/挂载/停止与全部容器验收均明确未执行，动态 checklist 未勾。12 可消费 Make targets、`tests/image/linux-multiarch.sh`、`linux-acceptance.sh` 和两个 test-image targets；不等待或改写 10 的 main 30 秒/日志重载实现，组合 race/运行验收留给最终集成。
- [10 统一安全日志与级别控制](issues/10-observability.md) 已完成；实施 `763bc42`、补强 `ba7784b`，通过 `4bb45f0` 合入最新 root `4b30bdf`。共享 Zap/AtomicLevel、上下文与 Cron 适配、仅 level 的 SIGHUP、30 秒退出预算和安全 Error/Unwrap 均落地；正式 red→green 修复跨行/分片及错误 END 的 PEM 泄漏、4096/8192 已知值边界泄漏、重复截断丢尾行和文件原因丢失。保留 08 ErrPermanent→CLI 78、持久重试和自动部署门控，保留 09 后台取消等待。最终全量普通测试（Manager 77.604 秒）、完整默认 Windows race（Manager 244.847 秒）、vet、模块校验、gofmt/diff、CGO=0 Linux 三架构主程序及测试二进制编译通过。Linux 实际 main HUP/满管道 30 秒回归已编写、未执行；11 仍负责实际 s6 控制/容器运行验收。未执行 Docker/WSL/生产 ACME、push/PR；未知秘密/实际 EOF 片段、保守 PEM 屏蔽和超时未刷新限制见 Answer 与 `docs/logging.md`。
- [08 持久化独立重试](issues/08-persistent-retries.md) 已完成；初版 `2e73314`，通过 `7b4d05f` 合入最新 root `39c11e4`。签发/部署分开保存 unknown/结果/次数/到期时间，封顶退避与 jitter、相关性恢复、Cron/手动/retry 合并、有界工作量和永久错误停止；部署单独重试不调用 ACME，证书恢复新材料后及时接续 Deploy。保留 09 最小生命周期 hook/取消等待和全部事件/漂移模块，并使自动 hint 遵守原有部署 gate；保留 10 safe error chain，以最小 ErrPermanent sentinel 向 11 暴露 CLI 78。首次 due、事件绕过 gate、材料交接 copies=0 的先红后绿证据均在 Answer。最终全量普通测试（Manager 48.745 秒）、完整默认 Windows race（Manager 221.107 秒）、vet、模块校验、gofmt/diff 及 CGO=0 Linux 三架构编译通过。未执行 Docker/WSL/生产 ACME、Linux 运行验收、push 或 PR；CLI/SDK 不暴露可靠 Retry-After，只使用配置退避，详见票据 Answer 与 `docs/daemon.md`。
- [09 事件和远端漂移](issues/09-events-and-drift.md) 已完成；独立分支 `ticket/09-events-and-drift` 从 `9830f55` 实施，并确认本地 integration 合并 Already up to date。单部署 worker/可选 listener、有界去重与合并、配置重连退避及恢复扫描、独立周期扫描均只调用既有 Deploy，不增加 Lego 调用；正常跳过先在单容器锁下限量读取远端实际内容，漂移后保留元数据重新复制/reload。发现失败保留相关当前记录，权威扫描清理旧容器。仅向 daemon.go 加一个生命周期 hook，保留 08/10/11 分工。全项目普通测试、vet、模块验证、gofmt/diff、完整默认 Windows race（Manager 202.022 秒）及 Linux 三架构交叉编译通过；最后增强的字节断言另经定向 race 验证。未执行 Docker/WSL/生产 ACME、push/PR 或 Linux 容器验收；非事务复制、TOCTOU、远端 Exec 终止不确定性仍保留，接口和真实验证范围见 Answer 与运维文档。
- [07 daemon 与共享锁](issues/07-daemon-and-locks.md) 已完成；实施 `afb2ad0`，通过 `21364c5` 合入最新集成 `5b702b8` 并保留双方 map 记录。严格五字段 Cron/时区/证书覆盖，启动复用与普通检查、不补跑；Manager 的 slot→证书→容器锁顺序集中，phase 结果独立，status 只读实际计划和已知部署。全项目普通测试、vet、模块校验、完整默认 Windows race（Manager 190.554 秒）、Linux 三架构和 Linux 测试二进制编译通过；最后合并仅文档，已核对代码完全相同，未重复检查。Linux 信号/flock/s6 运行验收未执行。08 持有 daemon/重试状态写集，09 通过既有 Deploy 接入事件/漂移；完整入口、结果结构和 Linux 执行命令见 Answer 与 `docs/daemon.md`。
- [06 单次收敛与部署幂等](issues/06-once-and-idempotency.md) 已完成；实施 `1505cb9`，合并最新集成 `05b0928`，保留 `status --output` 和 03 timeout 修正。默认/once 由 Manager 选择缺失申请或已有证书检查，CLI 随后部署；普通部署仅跳过身份、StartedAt、内容及规则指纹均相同的成功记录，force 绕过成功比较。失败隔离且不长期重试，部署失败不触发 ACME。全量普通测试、vet、模块验证、默认 Windows race（manager 167.823 秒）及 Linux 三架构交叉编译通过。未执行 Docker/WSL/真实 ACME 或 Linux 运行验收；07/08 调度重试、09 远端漂移和 10 日志保持分工，接口与限制见运维文档和票据 Answer。
- [04 CLI 契约补全](issues/04-renew-and-config-drift.md) 保持 resolved；`9be70d9` 将规范选项修正为 `status --output text|json`，公开 CLI 回归先红后绿，并明确验证非法值的诊断与非零退出。全部普通测试、vet 和定向 race 通过；同步运维文档与 Answer，不增加未发布的旧选项别名。
- [04 续期与配置变化](issues/04-renew-and-config-drift.md) 已完成；实施 `a39979d`，合并最新集成 `c6a9560` 并保留 03 的测试预算修正。新增 Manager Renew/Status 和 CLI renew/status，沿用材料校验、锁及发布恢复；原生资源缺失可安全重建，未知格式与未来 schema 拒绝覆盖。合并后普通测试、vet、完整 race 通过，模块校验及 Linux 三架构交叉编译通过。未操作 Docker/WSL/真实 ACME；部署、调度接入和 Linux 运行验收仍交后续票据。接口与限制见 `docs/issuance.md` 和票据 Answer。
- [05 已有证书部署](issues/05-force-deploy.md) 已完成并合并集成 `c6a9560`；公开 Manager.Deploy、deploy CLI 及 issue 后部署，复用 SDK 和共享日志/锁/原子状态。多目标局部失败隔离，slot→证书→单容器锁，schema 1 保存内容/规则指纹与尝试结果。全部测试、vet、默认 Windows race 及 Linux 三架构交叉编译通过；未执行真实 Docker/Linux 权限验收。06 幂等/cache、07 daemon/退避及 10 扩展流脱敏保持原分工；契约与非事务/Exec 不确定性见 `docs/deployment.md` 和票据 Answer。
- [03 单次申请与恢复](issues/03-issue-and-recover.md) 已完成；实施 `1240291`，通过 `368545a` 合并最新集成 `851d786`。公开 Manager Issue/Snapshot、Lego NativePath/Run、certificate Store/ReadNative/Parse；固定标准文件与单份恢复副本，Hook 不重锁，无 Docker 初始化。合并后测试、vet、模块验证通过，Linux 三架构交叉编译通过；race 缺 gcc，Linux 运行/权限及 ACME 验收未执行。初始化、挂载限制及接口详见 `docs/issuance.md` 和票据 Answer。
- [01 配置验证与 CLI 基础](issues/01-validate-config.md) 已完成；实施 `cdf658c`、合并集成 `426a6d0`。原始 YAML golden、全部 Go 测试、vet、模块验证及 Linux amd64/arm64/armv7 交叉编译通过。公开复用 config.Load/Secrets、cli.NewCommand/LoadConfig/Execute、logging.New/NewLineWriter；race 受缺少 gcc 限制，Linux 运行验收与扩展日志仍由后续票据负责。
- 实施基线为 `099da2c`，保留既有规格及 Docker 制品；实现分支为 `integration/lego-manager`，未触发任何远程发布。
- 共享存储原语已加入：可取消的跨进程锁、保留锁文件、0600 原子 JSON、同目录临时写入及 Linux 目录 fsync。Windows 已验证锁竞争、进程异常退出释锁和写入失败保留旧状态；并发读取下的原子 rename 与目录 fsync 属于待 Linux 验证的生产契约。
- 固定 Lego v5 源码补查确认参数必须放在 run 后；资源 JSON 决定初始化分支，Key Type 变化不会自动绕过续期时间。详见 `research/lego.md`，后续签发/恢复模块据此实现。
- 镜像输入已补充官方 Registry 与实际 archive 核查：Go 1.27.4、Alpine 3.24.4、Lego 5.8.2 三架构 index digest、s6 3.2.3.2 校验和、runtime bundle 语义及固定 CA/时区数据来源见 [构建研究](research/build.md)。尚未执行镜像构建或 Linux 生命周期测试。
- CI 的八个 Action 完整提交、Buildx 固定版本及 BuildKit/QEMU/SBOM scanner 的已核对 OCI index digest 见 [CI 研究](research/ci.md)。记录可信 tag 发布门禁、最小权限及缓存边界；尚未触发工作流或发布镜像。
- [示例镜像研究](research/examples.md) 固定 Nginx 1.30.8 与 HAProxy 3.4.8 的三架构 index/子 manifest，并校验实际运行用户、入口及停止信号。HAProxy 首次材料和持续部署必须与其 UID/GID 99 协调；示例的启动、TLS 与重载尚未在 Linux 执行。
- [Alpine 运行时研究](research/runtime.md) 确认基础 BusyBox 含可运行 cron applet。11 使用官方 Bash/工具包和仅声明 sh 链接的小包替代，不自编 BusyBox；三个架构的 13 包依赖闭包及 39 个 APK 原始摘要已实际获取。包安装、最终无 crond 和 s6 兼容性仍须 Linux 验收。

- 核心定位为 Lego CLI 的 Docker Certificate Orchestrator；不引入 Lego 签发库、不重新实现 ACME。
- 签发、部署协调、Docker 事件分离；事件和部署失败不能触发新签发。
- 运行目标为 Linux；当前 Windows 环境不运行任何 Docker 操作，也不使用 WSL。
- 交付架构包括 amd64、arm64、arm32；Lego 官方制品已核实支持 arm/v7，具体采用的 arm32 变体待第二轮确认。
- 使用 Go、官方 Lego 二进制、Docker Go SDK、s6-overlay v3、Alpine、Cobra、robfig/cron/v3、Zap、YAML、JSON 与 flock。
- CLI、daemon 和 Hook 共用持久化数据；Hook 不重新获取父进程持有的证书锁。
- 术语已记录至根目录 `GLOSSARY.md`。
- 第一轮五项均由用户确认：二进制及镜像默认为 once，完成后退出；Compose 显式 daemon；通用容器复制接受非事务更新；拒绝潜在覆盖冲突；共享数据保证限定同主机可靠本地文件系统；`renew --force` 必须指定 `--name`，`deploy --force` 可处理全部证书。
- 第二轮已确认：配置域名集合精确生效；单次命令只执行一轮并汇总失败；arm32 采用 linux/arm/v7。
- 用户否决版本管理的复杂性：不使用版本目录、当前版本链接切换或历史版本管理，改为固定标准证书目录。
- 用户新增明确编码要求：编码设计尽量优先采用 codebase-design 原则，方便后续维护；规格已写入深模块、小 Interface、真实 Seam、依赖注入、deletion test、外部行为测试及避免透传抽象的评审要求。
- 非事务远端部署的取舍记录于 `docs/adr/0001-container-copy-guarantees.md`。
- 依用户原始要求，`renew_days: 0` 表示不传 Lego 的 `--renew-days`，由官方默认策略判断；不能传显式零值改变其默认语义。
- 配置优先级、锁顺序、状态格式和深模块接口将在相关选择收敛后写入规格；不把尚未确认的推荐当成决定。

## Fog

### 第一轮：已解决

1. 默认模式：once，已确认，覆盖原需求 Dockerfile 章节的 CMD daemon。
2. 远程部署保证：接受通用 SDK 复制的非事务性；全部文件复制成功后才执行命令，失败不标记成功，保留本地有效快照。已确认。
3. 部署规则冲突：拒绝可能匹配同一容器且写入相同路径的规则，要求互斥 Label 或不同路径。已确认。
4. 多进程共享数据：同一 Linux 主机、可靠 flock/rename/fsync 本地文件系统；不承诺跨主机 NFS/SMB 高可用协调。已确认。
5. 强制签发范围：`renew --force` 必须带 `--name`；`deploy --force` 可以处理全部证书。已确认。

### 第二轮：已回答

6. SAN 集合：配置中的域名集合为权威集合，增加或删除域名都需要符合新集合，不默默保留已删除域名。已确认。
7. 本地证书发布：用户要求不做版本管理。规格采用固定目录、逐文件原子替换、Manager 读写互斥，以及一份仅用于故障恢复的备份。固定目录不能提供任意外部读取者的跨文件原子性，规格明确记录该限制。
8. 单次命令重试：一次执行一轮，汇总部分失败并返回非零；daemon 负责持久化退避重试。已确认。
9. arm32：linux/arm/v7，配合 linux/amd64 和 linux/arm64；不增加 arm/v6。已确认。

### 后续问题及调查

- Lego 稳定版、真实 CLI、Hook 变量、官方镜像路径及架构核实记录于 `research/lego.md`；后续实现仍需执行实际参数与输出适配测试。
- ACME Server 切换必须隔离原生状态并保留已有快照；旧快照不能被误认为符合新配置。符合原始要求，不需要以旧账户尝试新服务器。
- 后续设计需明确远端部署恢复策略、共享部署路径锁、配置变化处理及错误退出码。
- 用户本轮改为显式 to-spec 请求，按该技能直接合成和发布规格，不追加访谈，也不把 ready-for-agent 解释为本轮启动实现。
- Windows 上可运行的 Go 验证与 Linux 专属的 flock、s6、容器测试分别报告，不能以编译或 HTTP mock 冒充 Linux 容器验收。
- 完整规格见 `spec.md`，已按 to-spec 模板包含 Problem Statement、Solution、70 条 User Stories、Implementation Decisions、Testing Decisions、Out of Scope 和 Further Notes；不再保留待访谈确认的草案状态。
