# 12: 持续验证并生成可追溯的发布镜像

Type: task
Status: resolved
Blocked by: 11

**What to build:** 后续变更可在 CI 中持续验证，发布 Workflow 具备生成带版本、来源和供应链信息的三架构 GHCR 镜像的能力。

**规格关联：** 用户故事 62、66–69。

**编码要求：** 编码时尽量优先采用 mattpocock-skills:codebase-design 的设计原则，方便后续代码维护。CI 复用项目已有检查与构建入口，不重复维护另一套业务或构建逻辑；Interface 明确输入、产物和失败语义，不为少量命令引入通用流水线框架。

## Acceptance criteria

- [x] 提供可复现的格式检查、go vet、go test、race、Go 构建和三架构交叉编译入口；格式检查能报告差异而不是静默改完后通过。
- [ ] CI 的 Linux 环境运行适用的文件锁、镜像构建和真实容器生命周期检查；当前以及后续票据加入的测试均被正常发现。（入口已交付，未触发 Linux CI。）
- [ ] race 所需环境真实可用；未运行的架构或集成检查不能被命名为已通过，报告能够区分 mock、构建及真实运行。（Windows 定向 race 通过，Linux runner 环境与实际运行尚未验证；报告已区分。）
- [x] 发布 Workflow 与普通验证区分，支持 GHCR 参数化命名、版本/Tag/SHA 标签、缓存、OCI 标签、SBOM 和 Provenance。
- [x] 构建依赖、镜像及下载校验与镜像票据保持一致，凭据只使用平台安全配置，不硬编码个人账户或 Token。
- [x] 不自动触发生产 ACME 验证；需要真实 DNS 时仅允许显式配置 Staging，优先运行 mock/Pebble 验证。
- [x] 提供维护者能够执行的检查和发布说明，以及适用的 Workflow/构建定义静态检查结果。

## 执行约束

只交付 CI 与发布能力，不触发远程 Workflow 或实际镜像发布。当前 Windows 不执行 Docker 或 WSL；无法本地完成的 Linux 检查如实记录。

## Answer

按本票据执行约束完成 CI/发布定义及本地静态验证；上方涉及真实 Linux runner
运行的两项保留未勾选，不能将交付入口解释为运行验收通过。最终工作树已
fast-forward 合入 `484f5eb`，包含 08–11 和 10 最新组合验证记录；
没有修改生产 Go、Dockerfile、s6、离线验收脚本或模块依赖。

### 已交付

- Make 保留默认 `build` 和 11 的 image/image-multi/image-acceptance；
  新增不改源码的 format-check、vet、全包 test/race、聚合 check、
  三架构 cross-build、固定版本 workflow-check 和多平台离线验收别名。
  默认每包测试预算 600 秒，交叉编译只报告编译；没有引入通用流水线层。
- `ci.yml` 在分支/PR 使用只读权限；Go job 固定 1.27.4，全部包正常发现，
  Linux 专属 flock/原子读写/进程测试不被过滤，race 失败不降级。
  镜像 job 复用 11 的三平台 OCI 构建和逐平台加载/离线生命周期脚本。
  job summary 区分 Go mock、实际 Linux s6/挂载、QEMU ARM 和未执行 ACME。
- `release.yml` 仅手工 dispatch；版本 tag、同提交可复用 CI 全部通过、
  `release` environment 构成发布门禁。仅 publish job 获得 packages: write，
  使用自动 GITHUB_TOKEN 登录，其他 job 不继承凭据。稳定 `vN.N.N`、
  去 v 版本和完整 SHA 标签、可配置 GHCR_IMAGE、OCI labels、
  独立 GHA v2 release 缓存、固定 scanner SBOM 和 mode=max provenance
  均已定义；不生成 latest，不自动触发任何 ACME。
- 七种实际使用的 Action 均为研究记录中的完整提交；Buildx、BuildKit、
  QEMU 和 scanner 显式固定，基础镜像/s6/APK 校验沿用 11 的输入。
  `docs/ci.md` 说明本地入口、维护者发布、保护环境/tag/package 权限、
  覆盖边界与 digest 核验；`docs/images.md` 增加交叉链接。

### 实际验证

- 三个新增回归均先因缺少目标/Workflow 失败，再在实现后通过：
  `TestMakeChecksDiscoverAllPackagesWithoutFormattingSources`、
  `TestCIValidatesGoAndOfflineLinuxImagesWithoutPublication`、
  `TestReleaseRequiresValidatedManualTagAndKeepsCredentialsOutOfBuilds`。
  使用现有 YAML 依赖读取 Workflow，断言权限/门禁/固定提交/
  同 Dockerfile/三架构/供应链参数和复用项目入口。
- 合入 `484f5eb` 后，`go test -count=1 -timeout=600s ./...`
  全部通过：CLI 61.748 秒、Manager 47.326 秒、image 0.532 秒。
- `go test -race -count=1 -timeout=600s ./tests/image` 通过（2.468 秒）。
  仅调用进程启用 cgo，使用已有、已核验的 LLVM-MinGW Clang；
  未修改 GORACE。生产 Go 与 `ee9f680` 的已通过完整默认 race 相同，
  因此不重复 228.458 秒 Manager race。
- `go vet ./...`、全树 `gofmt -l .`、`git diff --check` 通过。
  实际运行固定 actionlint v1.7.11 对两份 Workflow 检查通过；
  明确禁用未安装的外部 ShellCheck，不能声称 shell 已执行。
- 最后补充默认 Make goal 的兼容性断言后，`go test -count=1 ./tests/image`
  再通过（0.681 秒），actionlint、定向 gofmt 和 diff 检查再次通过；
  没有重跑已完成的核心 runtime 检查。
- 图项目为 root `E-lego-docker`；独立 worktree 新增制品尚不在 root 图，
  变更以直接源码/定义核对和实际测试为准，不作全图完整性声明。

### 未执行与交接

Windows 未运行 Make/POSIX recipes、Docker/WSL、Linux 可执行文件、
实际 runner、缓存读写、GHCR 发布或生成后的 SBOM/provenance 检查。
没有触发远端 Workflow、push、PR、生产 ACME 或真实 DNS。
Linux amd64/arm64/arm/v7 镜像构建和运行、保护规则/包权限及实际附件
必须由真实 Linux/发布环境执行；13 应在最终验收矩阵继续保留这些未执行项。
维护者需要预先配置 tag ruleset 和 `release` environment 保护；
仅写 environment 名称并不会自动提供审批保护。ARM CI 运行使用 QEMU，
不能代表原生 ARM 硬件验收。标签可被重新发布覆盖，需要不可变引用时使用 digest。
