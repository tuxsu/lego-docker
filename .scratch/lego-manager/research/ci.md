# CI 与发布构建输入核验

日期：2026-11-30。只通过官方文档、GitHub 和 Registry 的只读 HTTPS/Git
接口核验，没有运行 Docker、访问 Docker daemon、使用 WSL、触发 CI 或发布镜像。
本记录是 12 的实施输入，不表示工作流或镜像已经通过验收。

## 固定 Action

研究代理检查各官方仓库的 releases/latest、精确 Git tag ref 及固定提交的
action.yml；以下八个提交与所选稳定发布一致。原始详细记录位于工作区外
`E:/lego-ci-research.md`，后续实施只需依赖本文件及列出的官方来源。

| Action | 所选版本 | 完整提交 |
| --- | --- | --- |
| actions/checkout | v7.0.1 | 3d3c42e5aac5ba805825da76410c181273ba90b1 |
| actions/setup-go | v7.1.0 | d8cbb8045d7f43706b9177cceb36c1f91a6644d5 |
| actions/upload-artifact | v7.0.2 | cf430e030ddbb5b0abf93d22962f4752f3646cd9 |
| docker/setup-qemu-action | v4.4.0 | 99012661954931238ded8c8b007157a8430204e1 |
| docker/setup-buildx-action | v4.4.1 | f87e5991a6d7451dcb8d9637bfbc97413f497069 |
| docker/login-action | v4.8.0 | 8aa5831fb8d48d8f76594c7ddde61ae58019f550 |
| docker/metadata-action | v6.2.0 | dc802804100637a589fabce1cb79ff13a1411302 |
| docker/build-push-action | v7.4.0 | c3c9e263c25d99ce0380d002d59b67737d91b0dc |

在 uses 中使用完整提交。上述 Action 使用 Node 24，官方文档要求兼容的
runner；这是 CI runner 的工具，不加入 Manager 最终镜像。
upload-artifact 仅在确实需要保留验收结果时使用，不因核验过就强制加入流程。

## 固定构建工具

父代理补查四个官方仓库的 releases/latest，分别选出 Buildx v0.39.1、
BuildKit v0.35.1、binfmt deploy/v10.2.3-68 与 scanner v1.13.0。
三个镜像通过 Registry 获取原始 OCI index 字节，计算 SHA256 并与
Docker-Content-Digest 响应头及 Docker Hub tag 信息交叉核对，结果一致：

| 工具 | 固定输入 | Action 参数 |
| --- | --- | --- |
| Buildx | v0.39.1 | setup-buildx 的 version |
| BuildKit | moby/buildkit:v0.35.1@sha256:baf6138eb8c37644800c7c913fba051e840ebb9ba13eaf92d92ef9a1712d0b4c | driver-opts 的 image |
| QEMU/binfmt | tonistiigi/binfmt:qemu-v10.2.3-68@sha256:400a4873b838d1b89194d982c45e5fb3cda4593fbfd7e08a02e76b03b21166f0 | setup-qemu 的 image |
| SBOM scanner | docker/buildkit-syft-scanner:1.13.0@sha256:a190379321cf51fba8c284a1834555b55e7bf58d577d574db23370461defc430 | build-push 的 sbom |

固定 build-push 源码确认 sbom 为字符串，按 `type=sbom,${inputs.sbom}` 传递。
因此 sbom 输入使用 `generator=docker/buildkit-syft-scanner:1.13.0@sha256:a190379321cf51fba8c284a1834555b55e7bf58d577d574db23370461defc430`，
provenance 使用 `mode=max`。sbom/provenance 快捷输入优先于 attests 中的同类
条目；不能同时设置 sbom=true，再期待 attests 中的 generator 覆盖默认值。

三个 index 均列出 linux/amd64、linux/arm64 和 linux/arm/v7，也有其他平台及
unknown/unknown 附件；这些信息不是实际启动验证。固定 Action 提交不会自动
固定下载的 Buildx、BuildKit、QEMU 或 scanner，因此上述工具输入也要显式设置。
Go 使用构建研究核验的 1.27.4，不能仅因 go.mod 的语言版本为 1.26.0 就选用
旧编译器。运行时基础镜像及 s6 输入仍以 [build.md](build.md) 为准。

## 权限、缓存与发布边界

- workflow 默认 contents: read；PR 构建不登录 GHCR、不推送镜像。
- 仅可信发布 tag 的 job 获得 packages: write，并使用自动 GITHUB_TOKEN；
  不需要为 BuildKit 的镜像附件申请 id-token: write 或 attestations: write。
- 发布必须有针对同一 tag 提交的测试门禁；不从不可信 PR 的特权事件推广制品。
- 默认镜像路径来自仓库元数据，允许可信配置覆盖；metadata Action 规范化
  owner/image 的大小写，发布使用其 tags/labels 输出，不硬编码用户名。
- 保留版本 tag、SHA tag、OCI labels，固定三种运行架构；多架构 index
  可包含额外 attestation descriptors，不以“只能有三个 descriptors”判失败。
- GHA cache 使用 v2；release 与 PR 的写入权限/作用域分离，不缓存凭据或配置。
  PR cache-only 构建不等于保留镜像、SBOM 或 provenance。
- 真正的生命周期验收需另有可运行的单平台镜像；多架构构建成功不能证明
  三种架构都运行过。GHCR 包访问权限及组织策略必须在实际发布环境验证。

## 官方来源

- 八个 Action 的官方仓库、上述发布 tag 与对应提交下的 action.yml；
  例如 [build-push 固定输入定义](https://github.com/docker/build-push-action/blob/c3c9e263c25d99ce0380d002d59b67737d91b0dc/action.yml)
  及 [固定参数解析实现](https://github.com/docker/build-push-action/blob/c3c9e263c25d99ce0380d002d59b67737d91b0dc/src/context.ts)。
- [Buildx v0.39.1](https://github.com/docker/buildx/releases/tag/v0.39.1)、
  [BuildKit v0.35.1](https://github.com/moby/buildkit/releases/tag/v0.35.1)、
  [binfmt deploy/v10.2.3-68](https://github.com/tonistiigi/binfmt/releases/tag/deploy/v10.2.3-68)、
  [scanner v1.13.0](https://github.com/docker/buildkit-syft-scanner/releases/tag/v1.13.0)。
- Docker Hub 对应 tag API 与 `registry-1.docker.io/v2/<repository>/manifests/<tag>`；
  本次核对只获取元数据，没有拉取或运行构建工具镜像。
- [Builder 版本固定](https://github.com/docker/docs/blob/main/content/manuals/build/ci/github-actions/configure-builder.md)、
  [SBOM generator](https://github.com/docker/docs/blob/main/content/manuals/build/metadata/attestations/sbom.md)、
  [GHA cache](https://github.com/docker/docs/blob/main/content/manuals/build/cache/backends/gha.md)、
  [GitHub 权限](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#permissions)。

未执行工作流解析/运行、镜像构建、缓存读写、平台启动或远端发布；
没有验证实际生成的 SBOM/provenance 内容，不能把本记录当作这些检查通过。

## 12 实施时的静态检查工具

固定 actionlint v1.7.11；官方 Git tag 经只读
`git ls-remote` 核对为完整提交 `393031adb9afb225ee52ae2ccd7a5af5525e03e8`。
工具通过 `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.11` 调用，
不引入项目依赖。没有将该选择声明为当前最新版本。
两份 Workflow 已在 Windows 通过 actionlint；外部 ShellCheck 未启用。
这只是静态语法/表达式检查，不改变上文镜像、Linux、缓存及远端发布未执行的边界。
