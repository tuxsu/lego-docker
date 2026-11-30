# Lego Manager — Docker 自动化证书管理

Type: spec
Status: resolved
Updated: 2026-11-30

## Problem Statement

运维人员需要为多个域名和泛域名自动申请、续期和分发 TLS 证书，并让多个 Docker 容器在证书变化、容器重启或重建后及时获得正确文件和重载通知。单组环境变量的部署脚本难以表达多证书、多 DNS Provider 凭据、多 Label、多容器和多条命令，也难以可靠区分签发成功、部署失败和需要重试的任务。

用户需要一个基于官方 Lego CLI 的 Docker Certificate Orchestrator，能够单次执行后退出，也能长期运行，并在容器重建和镜像升级后复用持久化账户、证书及状态。工具应避免重复签发、不必要的重载、状态冲突和凭据泄露，同时保持代码容易理解、测试和维护。

## Solution

交付名为 lego-manager 的 Go 程序及 Alpine 多架构镜像，通过官方 Lego CLI 完成 ACME 操作，通过官方 Docker Go SDK 完成目标容器发现、证书复制及命令执行，通过 s6-overlay v3 管理容器生命周期，通过内部 Cron、Docker Events 和周期协调分别驱动续期检查与部署协调。

采用 YAML 表达受管证书和部署目标，使用 JSON 保存证书元数据、部署记录及调度状态，使用文件锁协调 daemon 与手动命令。默认单次运行并退出，长期运行显式使用 daemon。签发与部署独立处理失败；固定标准证书目录不引入版本管理，通用容器复制明确采用非事务语义。

本规格合成原始需求、两轮已回答的设计选择及本次新增的可维护性要求，不取消原始安全、日志、测试和交付要求。默认模式及强制续期范围以访谈结果覆盖原文冲突处。本次发布规格，不开始业务实现。

## User Stories

1. As an 运维人员, I want 无参数运行时完成一次自动检查并退出, so that 我可以把相同镜像用于初始化、计划任务和人工操作。
2. As an 运维人员, I want 使用 issue 只申请缺失或不符合配置的证书, so that 已满足需求的证书不会被重复签发。
3. As an 运维人员, I want 使用 once 完成缺失证书申请、续期检查和按需部署, so that 一条命令能够收敛当前状态。
4. As an 运维人员, I want 使用 renew 只检查已有证书, so that 续期操作不会意外初始化缺失证书。
5. As an 运维人员, I want 强制续期必须明确指定证书名称, so that 我不会误操作全部证书并触发 ACME 限流。
6. As an 运维人员, I want 使用 deploy 只分发现有证书并支持强制重新部署, so that 部署恢复不会产生 ACME 请求。
7. As an 运维人员, I want 单次命令处理完全部选中对象后汇总失败并返回非零, so that 自动化调用能够识别部分失败且不必等待长期重试。
8. As an 运维人员, I want 初始化时通过 no-deploy 完全跳过 Docker 访问, so that 没有 Docker Socket 也能申请证书。
9. As an 运维人员, I want daemon 在证书缺失时自动申请并持续运行, so that 我可以直接启动长期管理容器。
10. As an 运维人员, I want 先单次申请再启动 daemon 时复用同一份数据, so that 不会重复创建账户或重新签发。
11. As an 运维人员, I want 删除重建容器和升级镜像后仍保留账户、证书、私钥及状态, so that 生命周期管理不依赖某个容器实例。
12. As an 运维人员, I want 在 daemon 运行期间执行手动命令, so that 无需中断自动管理即可排查、续期或重新部署。
13. As an 运维人员, I want 使用名称筛选受管证书并查看文本或 JSON 状态, so that 可以定位单张证书的有效期、部署结果和下次检查时间。
14. As an 运维人员, I want validate 检查配置但不修改证书数据, so that 可以在运行任务前发现错误。
15. As an 运维人员, I want version 显示 Manager 与所用 Lego 等构建版本, so that 部署和故障报告可以追溯。
16. As an 运维人员, I want 配置任意数量的证书及每张证书的多个域名和泛域名, so that 一个 Manager 能够覆盖实际业务需求。
17. As an 运维人员, I want 每张证书独立选择 DNS Provider、凭据、ACME Server、Key Type 和 Cron, so that 不同租户和域名不会被单一设置限制。
18. As an 运维人员, I want 全局默认值能够被证书级配置覆盖, so that 配置可以保持简洁且支持必要差异。
19. As an 运维人员, I want 配置中的域名集合精确生效并移除已删除的 SAN, so that 新证书准确反映当前授权范围。
20. As an 运维人员, I want 环境变量引用缺失时明确报错并支持官方文件型凭据, so that 配置错误不会被静默隐藏且无需把密钥写入配置。
21. As an 运维人员, I want 未知字段、重复名称、非法路径和 Cron 在启动前被拒绝, so that 拼写错误及危险配置不会进入运行阶段。
22. As an 运维人员, I want 可能覆盖同一容器相同文件路径的部署规则被拒绝, so that 多证书部署不会依赖任务执行顺序。
23. As an 运维人员, I want CLI、环境变量和 YAML 的覆盖优先级明确, so that 同一个配置项的实际值可以预测。
24. As an 运维人员, I want 每张证书配置多个部署目标且每个目标匹配所有满足 AND Label 的运行中容器, so that 分发不局限于第一个容器。
25. As an 运维人员, I want 每个文件配置目标路径、权限和所有者, so that Nginx、HAProxy 及非 root 应用可以正确使用证书。
26. As an 运维人员, I want 部署后按顺序执行可信配置中的 argv 命令并指定执行用户, so that 检查通过后才重载应用。
27. As an 运维人员, I want 任一前置命令失败时停止该目标后续命令, so that 配置测试失败不会继续重载。
28. As an 运维人员, I want 单个目标或容器部署失败不阻断其他对象, so that 局部故障不会扩大为全局不可用。
29. As an 运维人员, I want 没有匹配容器时保留待部署状态, so that 可以先取得证书再启动业务容器。
30. As an 运维人员, I want 无变化时跳过重复复制与重载, so that 日常检查不会干扰业务。
31. As an 运维人员, I want 证书、私钥、规则、容器身份、启动时间或远端内容变化时重新部署, so that 新容器及发生漂移的文件能够恢复。
32. As an 运维人员, I want 新建、重启或重建容器后自动收到已有证书, so that 无需等待下一次续期。
33. As an 运维人员, I want Docker 断线期间仍正常申请和续期并在恢复后协调部署, so that Docker 故障不会改变证书签发流程。
34. As an 运维人员, I want Docker Events 丢失或断线后通过周期协调恢复正确状态, so that 正确性不依赖事件可靠送达。
35. As an 运维人员, I want 事件风暴被去重、合并并限制排队数量, so that Manager 的资源使用有界。
36. As an 运维人员, I want 使用指定时区和五段 Cron 安排每日或其他周期的续期检查, so that 运行时间符合运维窗口。
37. As an 运维人员, I want Lego 决定普通续期时机、ARI 和随机延迟, so that 定时触发不会变成强制签发。
38. As an 运维人员, I want renew_days 为零时采用 Lego 官方默认机制, so that 不会被错误映射为强制续期或到期当天才检查。
39. As an 运维人员, I want daemon 对签发失败和部署失败分别退避重试, so that 部署失败不会导致再次签发。
40. As an 运维人员, I want 有限的并发、任务超时和同证书互斥, so that 慢任务及重复触发不会耗尽资源。
41. As an 运维人员, I want 同一 Linux 主机共享数据的多个进程通过 flock 协调, so that 手动任务与后台任务不会破坏文件及状态。
42. As an 运维人员, I want 进程异常退出后由操作系统释放锁, so that 无需删除锁文件才能恢复。
43. As an 运维人员, I want 不同 ACME Server 的账户和证书数据隔离, so that Staging 与生产不会混用身份或结果。
44. As an 运维人员, I want 签发失败时保留已有有效证书, so that 临时故障不会主动销毁业务仍可使用的材料。
45. As an 运维人员, I want 原生 Lego 数据能够在缺失 Hook 元数据时自动重新导出, so that 既有证书也能被管理。
46. As an 运维人员, I want Hook 仅生成元数据和变化提示且不重新获取父进程锁, so that 回调不会部署容器或造成死锁。
47. As an 运维人员, I want 获取叶证书、证书链、完整链、私钥和组合 PEM 的固定标准输出, so that 应用不依赖 Lego 内部文件布局。
48. As an 运维人员, I want 导出前验证 PEM、链顺序、SAN、有效期和密钥匹配, so that 不会分发损坏或错误的证书。
49. As an 运维人员, I want 标准证书使用固定目录而不引入历史版本管理, so that 日常使用和维护保持简单。
50. As an 运维人员, I want 文件和 JSON 安全写入并在中断或损坏后恢复, so that 异常退出不会被误判成成功或直接触发新签发。
51. As an 运维人员, I want 明确知道固定目录和远端复制不提供跨文件事务, so that 可以评估应用在更新窗口内的读取行为。
52. As an 运维人员, I want 只读文件系统、符号链接及非法目录等失败得到准确报告, so that 部署故障可以诊断且不会绕过路径保护。
53. As an 运维人员, I want 远程 Docker 使用受验证的 TLS, so that 管理连接不会默认暴露在未加密网络上。
54. As an 运维人员, I want Docker Exec 检查真实退出码并明确超时不保证终止远端进程, so that 不会把请求成功或本地取消误判为命令成功。
55. As an 运维人员, I want 所有业务日志使用一致的 Zap 字段和 Console/JSON 格式, so that 人工排查与日志采集都能使用。
56. As an 运维人员, I want 调整日志级别时所有派生 Logger 同步变化且不开放未认证控制接口, so that 排查不需要牺牲安全性。
57. As an 运维人员, I want 凭据、私钥、认证头及敏感 URL 在日志和错误中得到统一保护, so that 外部程序输出也不轻易泄密。
58. As an 运维人员, I want Lego 和 Docker Exec 的输出实时消费并限制日志行长及缓冲, so that 超量输出不会阻塞子进程或耗尽内存。
59. As an 运维人员, I want 关键任务日志默认不采样且颜色和时间格式可配置, so that 故障证据完整且适合实际终端。
60. As an 运维人员, I want SIGTERM/SIGINT 触发停止新任务、等待退出及日志刷新, so that 容器可以优雅关闭。
61. As an 运维人员, I want s6 在 daemon 异常退出时监督恢复且不与单次任务重复启动, so that 同一镜像的各运行模式行为清楚。
62. As an 运维人员, I want 固定版本并校验下载文件的三架构镜像和可追溯构建信息, so that 升级和重建结果可审计。
63. As an 运维人员, I want 获取完整 Compose、环境模板、部署示例和中文操作文档, so that 可以完成首次申请、长期运行、手动恢复、备份及升级。
64. As an 维护者, I want 优先按 codebase-design 的深模块原则设计代码, so that 复杂行为集中在少量清晰 Interface 后并便于后续维护。
65. As an 维护者, I want 通过依赖注入和尽量少的高层 Seam 测试外部行为, so that Implementation 调整不会导致大量脆弱测试。
66. As an 维护者, I want CI 覆盖格式、静态检查、单元、集成、race 与构建, so that 变更能够被持续验证。
67. As an 维护者, I want 三架构发布支持 GHCR、版本及 SHA 标签、SBOM 与 Provenance, so that 镜像可以安全追溯且不硬编码个人凭据。
68. As an Windows 开发者, I want 当前工作只执行适用的 Go 检查并提供 Linux 验证步骤, so that 无需启动 Docker 或 WSL 也能推进开发。
69. As an 验收人员, I want 区分真实执行通过、mock 通过、失败和未执行的检查, so that 不会把交叉编译或隔离 fixture 结果误认为容器验收。
70. As an 安全维护者, I want 文档解释 Docker Socket 权限、可信配置、Staging 隔离及日志访问控制, so that 部署人员能够理解系统的实际权限和限制。

## Implementation Decisions

### 运行契约

- 无参数的二进制和 Docker 镜像均执行 once，完成后自动退出；Compose 显式指定 daemon。
- once 申请缺失或不符合配置的证书、检查已有证书续期并按需部署。
- issue 只初始化缺失或不符合配置的证书；不重复申请符合配置的已有证书。
- renew 只处理已有证书，不用来初始化缺失证书；不符合当前 Server 的旧原生数据不能冒充当前证书。
- renew --force 必须指定 --name；Manager 的 force 只由这个显式操作传给 Lego。
- deploy 使用已有有效快照；deploy --force 可以处理全部受管证书，且不发起 ACME 请求。
- 业务命令支持 --name；status 支持 text/json，validate 验证配置但不修改证书数据，hook 仅供内部回调。
- --no-deploy 完全跳过 Docker 初始化和访问；docker.enabled=false 同样允许签发独立工作。
- 单次命令执行一轮，尽力处理全部选中证书及容器，汇总失败后返回非零；不等待 Manager 的长期退避重试。Lego 自身的协议级行为仍由官方 CLI 控制。
- daemon 单张证书或单个容器失败不退出；永久配置错误明确失败，不在 s6 中高速重启。
- 共享数据保证范围为同一 Linux 主机、具备可靠 flock/rename/fsync 语义的本地文件系统，不承诺跨主机网络文件系统高可用。
- 交付平台为 linux/amd64、linux/arm64、linux/arm/v7。

### 编码设计与可维护性

编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则。这是本项目明确的编码和评审要求：优先用小而清晰的 Interface 隐藏复杂 Implementation，取得 Leverage 和 Locality；以实际维护收益判断设计，不为套用术语增加层次或文件。

采用 codebase-design 的 Module、Interface、Implementation、Seam、Adapter 术语。Interface 包括参数、调用约束、错误语义和锁所有权，不只指 Go interface 类型。

- 优先减少调用者必须理解的方法、参数、顺序约束和错误分支；将一致性、资源清理、重试等复杂性放进拥有该职责的 Module。
- 使用 deletion test 检查抽象：移除后若复杂性只是消失，说明可能只是透传层；若复杂性散落回多个调用者，才说明该 Module 提供了实际价值。
- 接受依赖而不是在业务逻辑深处隐式创建依赖；能返回明确结果的计算优先返回结果，由拥有副作用的 Module 执行写入、命令和日志。
- Interface 是调用方与测试共同使用的测试表面。优先验证外部行为，避免测试私有方法、内部调用顺序或与实现等形的细节。
- 先复用现有 Seam；只有行为确实需要替换时才增加 Seam。两种真实 Adapter 可以证明替换需求，不为假想的未来实现设计通用插件体系。
- Module 可以保留自己的内部 Seam，不将内部所有细节暴露给调用方；遵循 KISS、DRY、Context 优先、清晰所有权及错误链保留。
- 配置 Module：一次加载得到严格验证后的有效配置，隐藏默认值合并、环境变量展开、Cron 校验、凭据收集与冲突检测；不让每个调用方重新解释配置。
- 证书 Module：隐藏原生文件发现、PEM 与私钥校验、链去重、标准化输出、指纹和故障恢复；调用方得到完整有效快照或明确错误。
- Lego Module：隐藏 v5 参数与命名规则、隔离后的工作目录、进程环境、Hook、日志消费及子进程取消；调用方不解析日志文本判断是否签发。
- 部署 Module：一次协调隐藏容器发现、漂移检测、状态比较、复制、命令、部分失败和状态落盘；事件与 CLI 共用该行为。
- Manager Module：统一业务操作、任务隔离、锁顺序及结果汇总；CLI 和 scheduler 只选择操作，不复制签发或部署逻辑。
- 日志 Module：提供共享 AtomicLevel 的 Zap Logger、统一脱敏及有界流式输出适配；业务代码通过依赖注入使用派生 Logger。
- 只在确有可替换行为的 Seam 引入小 Interface，例如真实子进程与测试进程、时钟/等待、真实 Docker HTTP 与测试服务器。不得为每个文件增加透传 Interface 或空 Adapter。
- 存储原语与调度放在职责集中的包中；不为满足示例目录建立无行为的包。

### 配置与安全

- 同一个可配置值优先级为显式 CLI > 对应环境变量 > YAML > 内置默认值。
- 配置文件位置由 --config > CONFIG_FILE > 默认位置决定；数据位置由 --data-dir > DATA_DIR > storage.path > 默认位置决定。
- 时区为 TZ > timezone > UTC；日志级别及格式按上述优先级处理。text 为无颜色 console 的兼容别名。
- Docker host 由显式配置 docker.host > DOCKER_HOST > 默认 Unix Socket 决定；只采用白名单环境选项，不盲目继承会固定 API 的配置。
- 严格拒绝未知 YAML 字段、缺失环境引用、重复名称、非法证书名称、路径穿越、非法权限与 UID/GID、无效五段 Cron 和冲突目标路径。
- 多 Label 为 AND；规则之间不存在互斥 Label，且可能写入同一个目标路径时拒绝配置。还需校验文件与祖先目录冲突。
- 凭据从配置环境映射和 Provider 官方 _FILE 机制提供，不写入镜像、状态或日志。已加载敏感值加入统一脱敏；文件型凭据需要受限读取与错误处理。
- Label 仅用于匹配；执行命令只来自可信配置。远程 Docker TCP 必须采用受验证的 TLS，默认拒绝明文远程连接。
- 不增加默认开放的日志控制 HTTP 接口；SIGHUP 用于重新读取并验证日志级别后更新共享 AtomicLevel，其余配置变更要求重启。

### Lego 与证书

- 使用官方预编译 Lego，通过 exec.CommandContext 和 argv 调用，不引入 Lego 签发依赖。
- 设计阶段已核实的候选版本为 Lego v5.8.2、moby client v0.6.3、moby api v1.57.0、s6-overlay v3.2.3.2；它们属于候选版本，不表示完整依赖锁已经建立。
- 进入实现前继续核实并固定 Go 构建镜像、Alpine、Cobra、Cron、Zap、YAML、文件锁等实际版本、摘要和校验和；不得把“候选”当成完整构建锁。
- 从官方镜像复制已核实位置的 Lego 可执行文件到最终镜像配置约定的位置，不编译或修改 Lego。
- 使用显式 --cert.name。正常操作由 run 执行官方首次签发与续期判断，renew_days: 0 不传 --renew-days；正数才显式设置该阈值。
- force 映射为 --renew-force。配置域名集合精确生效，处理官方默认合并域名的行为，不能保留配置中已删除的 SAN。
- Server 身份参与原生存储隔离，避免 staging 与生产共享账户或证书；切换不删除旧有效快照。新配置只有在得到匹配的有效证书后才能更新标准输出。
- 证书校验包含 SAN、Key Type、证书与私钥匹配、有效期及链顺序；不能仅以文件存在或 Hook 成功判断有效。
- Hook 使用此版本的 LEGO_HOOK_* 变量及 MANAGER_CERT_NAME、MANAGER_DATA_DIR；校验路径属于合法原生证书目录，不能任意读取文件。
- Hook 不获取父进程证书锁，不部署容器；仅生成原子元数据和变化提示。Manager 在进程结束后检查实际数据，缺失 Hook 元数据可从原生文件重建。
- Hook 失败不等于 ACME 签发失败；父进程必须区分原生证书已保存、导出失败和部署失败，不能直接再次强制签发。

### 简化后的本地发布

按用户要求不做版本管理：没有版本列表、历史快照目录、版本链接切换或版本回滚命令。

- 标准输出固定在每张受管证书的标准目录，包含叶证书、签发者链、完整链、私钥和完整链加私钥的组合文件；稳定的运行时目录契约见 Further Notes。
- 先在临时位置完整生成和验证新文件，再在证书锁内逐个替换固定输出；私钥与 combined 默认 0600，普通证书文件默认 0644。
- 所有 Manager 读写遵循同一证书锁，部署读取时得到同一轮完整内容，不读取半写的单个文件。
- 仅保留一份有效恢复副本，用于任务中断、输出损坏或发布失败后的恢复；它不是用户可管理的历史版本功能，不无限积累文件。
- 状态提交与恢复检查配合处理异常退出；证书 JSON 仅在完整导出后更新。状态损坏不能直接触发新签发，应先检查有效原生文件与恢复副本。
- 原始私钥与证书从不因签发失败而主动删除。JSON 与私钥文件写入需处理权限、临时文件清理、fsync 及原子替换错误。
- 限制：逐文件替换不是跨文件事务。Manager 的锁不能约束外部业务进程；外部进程在发布期间分别打开证书与私钥，仍可能看到不同轮次。直接 bind mount 单个文件也可能因 inode 替换继续读取旧内容，示例应挂载父目录。

### 部署协调

- 使用 Docker Go SDK，保留 API 协商；复制只使用 archive/tar 与容器 archive 操作，执行只使用 Exec。
- 查询全部匹配的运行中容器，独立 inspect 容器 ID 和启动时间；匹配为空记录 pending，不影响签发。
- 比较证书/私钥/实际输出内容指纹、配置指纹、容器 ID、StartedAt、上次结果和 force；周期协调还检查远端文件内容漂移。
- 按用户确认采用非事务复制，遵循 ADR-0001。缺失目录通过受限 TAR 目录条目创建；校验父目录和最终目标，拒绝符号链接与非普通文件等危险路径。
- archive 请求不能消除目标容器并发修改路径的 TOCTOU；只支持可信受管容器，不能声称对恶意目标文件系统提供无竞态防护。
- 文件完整复制后按 argv 顺序执行命令，前一个失败立即停止本目标后续命令；其他目标及容器继续处理。
- 非 TTY Exec 正确解复用 stdout/stderr，限制缓冲及日志输出，持续消费流，并 inspect 最终退出码。
- Exec 取消或超时只能保证本地等待结束，不能保证远端进程终止；超时记录不确定结果，后续协调不能冒充远端命令已停止。
- 只有全部复制与命令成功才记录成功；失败状态保留错误、尝试次数和下次重试时间，不触发 ACME。

### 调度、事件与锁

- robfig/cron/v3 使用严格五段表达式与选定时区，每张证书独立覆盖；默认每日检查一次，不因触发 Cron 而强制签发。
- daemon 启动时无证书则申请；已有证书是否检查续期遵循 run_on_start。错过的 Cron 不逐条补跑；启动检查与后续计划负责恢复。
- ACME 任务与部署重试分别持久化。退避采用上限与抖动；可用时尊重 Retry-After，不能从不可靠的 CLI 日志臆造可靠协议字段。
- max_attempts: 0 在 daemon 表示持续重试，但退避间隔、内存、队列与同时运行数有界；永久配置错误不按临时错误无限重试。
- Docker 事件只提示部署协调，包含 start/restart/die/destroy；断线重连、去重和有界合并，定期全量协调补偿遗漏。
- 进程内限制加跨进程 flock；锁文件从不删除以表示解锁。
- 锁顺序统一为全局并发名额 → 单张证书锁 → 单个目标容器锁。一次只持一个证书锁和一个容器锁，释放后再处理下一个容器；读取 status 时不得反向取得锁。
- 容器锁跨证书、跨进程共享，避免同一容器同时执行多轮文件更新和重载。Hook 不进入锁链。
- 原生状态、标准证书、证书元数据、部署记录和调度状态的更新均由证书锁保护。损坏状态须恢复或明确报错，不能无声标为成功。
- JSON 状态具有明确的 schema 版本及升级/不兼容处理；不记录 DNS 凭据或私钥内容。证书元数据包含域名、有效期与指纹；每个部署目标和容器组合独立记录内容及规则指纹、容器身份和启动时间、结果、部署时间、尝试次数及脱敏错误；调度状态保存计划与重试信息。
- 旧容器部署记录需要有界清理；不能清理仍有关联或需要重试的当前部署结果。多个进程在读改写状态时保持同一锁的所有权。

### 日志和退出

- 日志 Module 集中处理 Zap 配置、Console/JSON Encoder、共享 AtomicLevel、统一字段与脱敏 Core；统一使用依赖注入的 *zap.Logger，不并行引入其他业务日志框架。
- 默认 console/info/auto color、关键任务不采样；JSON 禁色，非 TTY auto 禁色；支持原始要求的时间、Caller、名称及 Stack Trace 设置。
- Lego 两路输出并发持续消费，限制行长与缓冲；Docker 输出同样有界，可禁用命令原始输出。不默认记录完整命令 argv。
- 脱敏覆盖 With、子 Logger、字段、消息、error、外部输出及已知凭据值；不以字段名规则代替源头控制。
- 根 Logger 绑定 service 和 version；使用 Named/With 形成任务及 Module 上下文。证书、任务、操作、目标、容器、流、退出码和重试字段统一命名，不能直接记录完整配置。
- 时间编码支持 RFC3339、RFC3339Nano 及自定义 Go Layout；级别大小写、Caller、Logger 名称、Stack Trace 和 auto/always/never 颜色均可配置；JSON 必须无 ANSI 颜色。
- 脱敏 Core 正确实现 With、Check、Write、Sync，外部凭据值出现在消息或 error 中也应替换；明确不保证识别未知形式的所有敏感数据。
- 不把 Lego stderr 全部视为错误，不以输出文本作为唯一成功证据；实时消费 stdout/stderr 并检查最终进程退出码。
- Cron Logger 接入 Zap；业务日志 stdout，Zap 内部错误 stderr，不创建持久化日志文件。
- SIGTERM/SIGINT 后停止新任务、Cron 和事件流，取消或等待任务、等待 Goroutine、输出结果、Sync 并关闭资源，再由入口决定退出码。
- 仅针对已知标准流的无害 Sync 错误做精确处理；业务代码不调用 Fatal/Panic/DPanic/os.Exit。
- s6 负责 PID 1、子进程回收与 daemon 监督；单次模式不注册 daemon。采用所选版本实际支持的 runtime bundle 选择机制，避免要求改写镜像中的服务定义；明确必要的可写运行时目录和只读根文件系统限制。
- Manager 对 Lego 子进程执行超时与信号取消，并清理其子进程；容器 stop grace period 与任务等待上限配合，不能无限阻塞关闭。

### 交付

- 多阶段 Dockerfile、Compose、完整中文 README、示例配置、环境文件模板、Nginx/HAProxy/多证书示例、Makefile、CI 与发布 Workflow。
- 所有依赖与镜像版本固定，s6 下载按架构验证 SHA256；最终镜像不包含编译工具链、Docker CLI、Python、Node.js 或 crond。
- 发布 Workflow 支持三个已选架构、GHCR 参数化命名、Tag/SHA 标签、缓存、OCI 标签、SBOM 与 Provenance；不自动触发发布。
- 使用官方 Go 镜像交叉编译，尽可能 CGO_ENABLED=0，采用 trimpath 和版本/Commit 注入；不把配置凭据加入构建上下文或镜像。最终镜像合理配置 STOPSIGNAL，不要求 privileged 或额外 init。
- 文档覆盖首次申请、once、daemon、数据复用、配置与优先级、DNS Provider、文件型凭据、多证书、多 Label、多目标、Cron/时区、Nginx/HAProxy/自定义命令、状态、续期、强制部署、Staging、备份恢复、升级和排障。
- 安全文档明确 Docker Socket 基本等同宿主机高权限，挂载为只读不能限制 Docker API 写操作；配置来自可信来源且不能被不可信容器修改；业务首次启动缺证书需预申请和持久化挂载；s6 系统日志不一定采用 Zap；日志访问与保留由 Docker Logging Driver 或外部系统管理。

## Testing Decisions

### 测试原则与 Seam

- 好的测试穿过调用方使用的 Interface，断言退出码、证书/状态产物、部署次数、目标命令结果及资源释放等外部行为，不复制 Implementation 或仅断言私有方法的调用顺序。
- 首选最高的业务 Seam：通过 CLI 或 Manager 操作覆盖一次完整申请、续期检查或部署协调。Mock Lego 进程和 Docker HTTP 测试服务器位于外部依赖 Seam，不为每个包分别设计一套庞大 mock Interface。
- 优先复用现有 Seam。纯粹的配置解析、PEM 转换、TAR 编码、退避计算和日志行为可在其公开 Interface 上做直接测试；并发、取消和故障恢复通过可控制的进程、HTTP 流、时钟及真实临时文件验证。
- 既有参考：仓库已有 Docker Adapter 与 HTTP mock 测试；mockClient 通过 httptest 模拟 API 协商，已有 Label/StartedAt 测试以及 argv、非零退出码、后续命令停止和输出刷新测试。优先复用这种通过真实协议驱动 Adapter 的方式，不重复建立等价替身。
- 本次仅核对上述测试源码，没有执行测试。现有研究票据描述的仓库外隔离模块及日志 fixture 结果不能视为当前项目集成通过；真实模块和日志接入后须重新验证。

### 必测行为

- 配置：YAML、默认合并、覆盖优先级、环境引用及缺失值、未知字段、重复名称、Provider 文件型凭据、Cron/时区、名称/目标路径/权限及覆盖冲突。
- Lego：固定版本真实参数、名称和多域名、域名删除、默认 renew_days 不传阈值、force 范围、超时和取消、进程非零退出、stdout/stderr 并发消费、超长输出及 Hook 保存后失败的恢复。
- 证书：叶证书和中间链解析及去重、链顺序、SAN 精确集合、有效期、Key Type、私钥匹配、五种输出、内容指纹、发布中断及上一份有效材料保留。
- 存储：flock 跨进程互斥、异常退出释锁、固定锁顺序、JSON 原子写入、损坏/缺失状态恢复、并发读改写、Server 隔离和不同命令复用数据。
- 部署：全部 Label 匹配和多个运行容器、多个目标、权限/UID/GID 的 TAR、目录创建、路径及链接拒绝、只读失败、内容漂移、幂等性、force、证书/私钥/规则/容器身份/启动时间变化。
- Exec：argv 无 Shell 展开、指定用户、顺序执行、前置失败后不继续、最终退出码、非 TTY 流解复用、超量输出持续排空和本地超时的不确定远端结果。
- 调度与事件：一次执行不长期重试、并发限制、Cron 不强制签发、run_on_start、下次执行时间、停机不逐条补跑、失败隔离、指数退避和抖动、重连、事件合并与周期协调。
- 日志：使用 Zap zaptest/observer 等测试级别过滤、共享动态级别、Console/JSON、时间、颜色、名称、Caller、Stack Trace、With/子 Logger、敏感字段和值、error、外部流、截断、默认不采样、多 Goroutine、Sync 错误及优雅退出刷新。
- 业务集成：无证书申请、已有数据复用、未到续期不签发、续期后部署、部署失败独立恢复、Docker 不可用时继续签发及恢复后部署、新容器使用现有证书、daemon 与手动命令竞争同一证书。
- Linux 容器集成：单次退出码且无后台 daemon、daemon 持续运行、s6 异常重启和永久配置错误处理、信号传递、子进程回收、优雅关闭及三架构镜像启动。

### 执行要求与验收

- 提供真实可运行测试。可用环境执行 go fmt、go vet、go test、go test -race、Go 构建及三架构交叉编译；race 不能运行时记录实际工具链原因，不能省略后伪称通过。
- 当前 Windows 不执行任何 Docker 命令、Docker daemon 操作或 WSL。Docker build、真实 Linux flock、s6 PID 1/信号、挂载权限和实际容器验收留给 Linux 环境，交付完整测试及执行说明。
- 本地 mock 或 Pebble 优先；需要真实 DNS 时只在显式配置的 Staging 环境执行，不自动对生产 ACME 批量签发。
- GitHub CI 提供格式检查、vet、test、race、Go 构建与 Docker 构建；发布 Workflow 单独负责镜像发布，当前任务不触发远程运行。
- 验收 A：先 validate 和 issue --no-deploy，再启动 daemon，复用账户和证书，不重复签发，随后按计划检查并部署。
- 验收 B：直接 daemon，自动申请缺失证书、复用已有证书并长期运行。
- 验收 C：daemon 运行时手动 once、renew、deploy --force、status，任务不重复签发且不破坏状态。
- 验收 D：新增带匹配 Label 的业务容器，收到现有证书及目标命令，不发起签发。
- 验收 E：Cron 仅触发官方续期判断，有更新时导出并部署，单个部署失败独立重试。
- 最终报告区分已实现、实际执行通过、失败和未执行的项目；不把 HTTP mock、隔离 fixture 或交叉编译称作真实容器验收。

## Out of Scope

- 证书历史版本管理、版本目录、当前版本链接切换、版本列表和用户管理的回滚命令；一份故障恢复备份仅满足原始恢复要求。
- 通用远端跨文件事务、跨容器同时提交、强制保证失败回滚、保证 API 超时终止远端进程，以及对恶意目标容器文件系统的无竞态保护。
- 跨主机 NFS/SMB 的分布式锁和高可用选主。
- Fork/修改 Lego、使用 Lego Library 实现签发或重复实现官方 ARI/续期算法。
- Docker CLI、Python/Node.js 运行时、Linux crond、systemd、数据库、privileged 容器或默认明文远程 Docker。
- ARMv6、Windows 容器和 Windows 生产运行支持；当前 Windows 开发不运行 Docker 或 WSL。
- 默认开放的日志管理 HTTP 接口、未要求的通用插件框架或全配置热重载。
- 自动生产 ACME 压测、实际发布镜像、创建 Git 提交或启动实施；这些不属于本次规格生成动作。

## Further Notes

- 本规格已发布到项目本地 Markdown issue tracker，ready-for-agent 表示规格可被领取，不表示业务代码已完成或验收通过。
- 第一轮确认默认 once、接受远端非事务复制、拒绝覆盖冲突、仅保证单机可靠文件系统、强制续期必须指定名称；第二轮确认精确 SAN、一次执行一轮、ARMv7，并要求移除版本管理复杂性。
- 本地固定文件方案是依据“不要版本管理”和原始安全恢复要求作出的最小合成：保留临时文件、逐文件原子替换、锁和一份恢复备份，不追加版本管理机制。
- 最初检查时未见 Go 实现；本次生成规格时仓库已经有 Docker Adapter 及测试制品，尚缺完整项目接入。后续实施应先检查和复用现有制品，不覆盖其他工作或直接沿用隔离验证结论。
- 领域术语遵循根领域词汇表；通用容器复制遵循 ADR-0001。本规格不冻结源码目录和文件拆分，由深模块设计和实际复用决定。
- 先前为继续 grilling 提出的设计确认等待由本次显式 to-spec 请求取代：直接合成并发布规格，不再追加访谈或确认问题。

以下为稳定的运行时使用契约，不是要求源码采用特定布局：

| 用途 | 契约 |
| --- | --- |
| 默认配置文件 | `/config/config.yaml` |
| 默认持久化根目录 | `/data` |
| Lego 原生数据 | `/data/lego/<name>/` 下按 ACME Server 身份隔离 |
| 标准证书目录 | `/data/certificates/<name>/`，固定目录，不使用版本链接 |
| 标准文件 | `cert.pem`、`chain.pem`、`fullchain.pem`、`privkey.pem`、`combined.pem` |
| 状态目录及文件 | `/data/state/<name>/` 中的 `certificate.json`、`deployments.json`、`scheduler.json` |
| 证书锁 | `/data/locks/<name>.lock`；容器锁使用同一持久化锁命名空间 |
| 默认 Docker Socket | `unix:///var/run/docker.sock` |
| 官方镜像 Lego 来源 | `/lego`，复制到最终镜像 `/usr/bin/lego` |
| 默认日志 | Console、info、auto 颜色；text 为无颜色 Console 别名 |
| 目标架构 | `linux/amd64`、`linux/arm64`、`linux/arm/v7` |

标准文件含义：cert 为叶证书；chain 为不含叶证书的签发者链；fullchain 为叶证书加去重后的中间链；privkey 为匹配私钥；combined 为完整链加私钥。部署配置的 cert、chain、fullchain、key、pem 分别映射到这些内容。

全局 CLI 参数包含 config、data-dir、log-level、log-format；对应环境变量包含 CONFIG_FILE、DATA_DIR、TZ、LOG_LEVEL、LOG_FORMAT。证书级覆盖 email、server、dns、key_type、renew_days 和 cron；部署配置包含 labels、files、commands、exec_user。日志配置还需表达原始要求中的时间、Caller、Stack Trace、颜色及输出控制。

完整示例配置必须保留用户提出的 scheduler/retry、storage、lego、docker、defaults、certificates 结构，包括调度超时及并发、退避参数、Docker API/Exec 超时、重连与周期协调设置，以及每张证书和每个目标的独立配置。

## Answer

2026-11-30，用户后续显式调用 implement-spec，实施已在 `integration/lego-manager` 完成；本规格生成阶段的“不启动实施”范围由该后续调用取代。13 张本地票据均 resolved，全部 70 条故事的实现和测试归属见 [acceptance-matrix.md](acceptance-matrix.md)。

最终双轴评审以 `099da2c` 为基线：规范轴两项维护性建议、规格轴一项启动续期缺陷均由新实施代理修复。实现 `3cc2dab`，经新合并代理合入 `2d4b44e`；完整普通测试、默认完整 race、vet、模块/格式检查和三架构 Manager 交叉编译通过，实施工作树已清理。详细证据见 [final-review.md](final-review.md)、[validation.md](validation.md) 和 [delivery-report.md](delivery-report.md)。

resolved 表示 Windows 约束下的代码、测试与交付制品完成。没有执行 Docker、WSL、真实 Linux/s6/挂载、真实 ACME、远程 CI 或镜像发布；真实 A–E 和生产运行验收仍须按 [验收手册](../../docs/acceptance.md) 在 Linux 完成，不能将本状态视为生产验收通过。
