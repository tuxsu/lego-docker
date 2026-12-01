# CI 与镜像发布

普通验证在 `.github/workflows/ci.yml`，发布在
`.github/workflows/release.yml`。二者使用同一份 Dockerfile、模块锁定文件和
11 的离线镜像验收脚本；不维护另一套 Manager 或镜像实现。

## 本地检查入口

在仓库根目录的 Linux 环境使用 Go 1.27.4、GNU Make 和 POSIX shell：

| 命令 | 行为 |
| --- | --- |
| `make format-check` | 用 `gofmt -l` 报告未格式化文件并失败，不修改源码 |
| `make vet` | `go vet ./...` |
| `make test` | 发现并运行全部包测试，默认每包超时 600 秒 |
| `make race` | 全部包 race；要求 cgo 和可用 C 编译器 |
| `make build` | CGO=0 构建宿主 Manager，默认输出 `dist/lego-manager` |
| `make cross-build` | 仅编译 Linux amd64、arm64、arm/v7 到各自的 `dist/` 子目录 |
| `make check` | 顺序执行上述六项；任一失败即失败 |
| `make workflow-check` | 固定 actionlint v1.7.11 检查全部 Workflow |
| `make image IMAGE=lego-manager:local` | 本机构建，不推送 |
| `make image-multi` | 三架构 OCI 归档 `build-output/lego-manager.tar`，不推送 |
| `make image-acceptance IMAGE=lego-manager:local` | 对已有镜像执行单平台离线验收 |
| `make image-acceptance-multi IMAGE=lego-manager:local` | 逐架构构建、加载并执行同一套离线验收 |

可用 `TEST_TIMEOUT=600s` 调整测试预算，`OUTPUT` 调整宿主二进制位置，
`VERSION`、`COMMIT`、`BUILD_DATE` 提供版本元数据。`ACTIONLINT` 可指向
已安装的同版本工具；默认 `go run` 在模块外解析固定工具版本，不修改项目依赖。
Workflow 检查启用 actionlint 自身的 YAML、表达式和依赖校验，
显式关闭其外部 ShellCheck 集成；这不代表 shell 或 Dockerfile 已实际执行。

Windows 可直接执行 `go test -timeout=600s ./...`、`go vet ./...` 和
`go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.11 -shellcheck= .github/workflows/ci.yml .github/workflows/release.yml`。
Windows 普通测试明确跳过的 Linux 专属用例不能算作通过；
Make 的 POSIX recipes 与镜像入口仍要求 Linux。不要为此启用 WSL 或本机 Docker。

## CI 覆盖和失败语义

分支 push 和 pull request 使用只读 `contents` 权限，不登录 GHCR。
Go job 在 Ubuntu 24.04 上安装固定 Go 1.27.4，执行 `make check`：
宿主完整测试和 race 发现后续新增包，也会执行 Linux 适用的真实文件锁、
原子读写和进程/信号测试。Lego、Docker SDK 外部边界仍由 mock/fixture 验证。
race 缺少 cgo/C 编译器会直接失败，不降级为普通测试。

镜像 job 固定 Buildx、BuildKit 和 QEMU 输入，先构建三平台 OCI 归档，
再运行 `tests/image/linux-multiarch.sh`，逐平台加载镜像并调用
`linux-acceptance.sh`。Linux amd64 在宿主运行，ARM 使用 CI 宿主 QEMU；
通过后只能报告相应的原生或仿真覆盖。构建、宿主测试、真实 s6/挂载/信号、
Manager 配合离线 Lego fixture 的范围在 job summary 分别记录。
任一命令非零即失败，失败前没有成功 summary；编译成功不替代运行验收。

离线验收使用单独 test-image targets，生产镜像不带 fixture，不读取生产
DNS 凭据，也不调用 ACME。当前没有配置自动 Staging/Pebble 或真实 DNS 测试；
未来如需联网验收，应另行显式启用 Staging 并隔离凭据。
固定输入及其来源见 [CI 研究](../.scratch/lego-manager/research/ci.md)、
[镜像契约](images.md)；基础镜像、s6、APK 下载校验沿用 Dockerfile 和 `build/`。

## 维护者发布步骤

发布只接受手工 `workflow_dispatch`；push/tag/PR 不会自行发布。
在实际发布前，维护者应完成以下配置和检查：

1. 将 Workflow 合入默认分支；配置 version tag 的仓库 ruleset，仅允许可信维护者
   创建或移动 tag。创建 `release` environment，限制部署到版本 tag，
   并按仓库策略设置审批。环境保护不是 YAML 自动创建的安全保证。
2. 确认仓库 Actions 和 GHCR 组织策略允许 `GITHUB_TOKEN` 发布包；
   已有包还要允许本仓库 Actions 写入。默认镜像名来自
   `ghcr.io/${github.repository}` 并转小写，可用可信仓库变量 `GHCR_IMAGE`
   指定完整 GHCR 路径，不含 tag/digest。不需要个人 Token。
3. 选择已经审查的稳定版本 tag，例如 `v1.2.3`。当前只支持三段稳定版本，
   不支持预发布/构建后缀。创建 tag 前，将 `internal/version/version.go`、
   Dockerfile 两个阶段和 Makefile 的默认版本同步为该 tag（当前为 `v1.0.0`）。
4. 在发布界面或工具中，显式选择该 tag 的 ref 手工执行 Release。
   选择分支时发布 job 会跳过。发布重新调用同一提交中的 CI；
   Go、race、三平台构建和离线运行全部成功后，才进入 `release` 环境门禁。
5. 门禁通过后，唯一具有 `packages: write` 的 publish job 使用
   `secrets.GITHUB_TOKEN` 登录 GHCR，再以同一提交的 Dockerfile 发布。
   验证 job 不继承发布凭据；Token 不通过 build args、缓存或镜像配置传递。

发布会生成 `latest`、`1.2.3` 和 `v1.2.3` 标签，不再生成 SHA 标签。
每次成功发布都会将 `latest` 更新为本次发布的镜像；三个标签指向同一 digest。
镜像附带 source、
revision、version、created 等 OCI labels。版本字段传入既有 Go ldflags；
创建时间取提交时间，避免将运行时间混入版本信息。
发布 job 使用 GHA v2 的独立 `release` 缓存作用域；PR CI 不导出远端镜像缓存，
不会写入发布缓存。Go 模块缓存由 setup-go 管理。

BuildKit 向发布 index 附加固定 scanner 生成的 SBOM 和 `mode=max`
provenance，无需 OIDC 或 GitHub attestations 写权限。摘要显示在发布
summary；维护者应按该 digest 检查三个运行平台和 SBOM/provenance 附件，
并在 Linux 再运行适用验收。附件会增加 `unknown/unknown` descriptors，
不能用“index 只能有三个 descriptors”作为断言。
同一 tag 重新发布可以覆盖标签；消费者需要不可变引用时应固定 digest。

## 当前验证边界

本轮只在 Windows 完成 Go 回归和 Workflow 静态检查，未触发远端工作流，
未执行 Docker/WSL/Linux 容器、缓存读写或 GHCR 推送。
仓库/包权限、保护规则、实际生成的多架构镜像及供应链附件仍须真实发布环境验收；
本文件描述可执行入口，不预先宣称这些结果通过。
