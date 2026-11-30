# 可复现镜像输入与 s6 生命周期核查

核查时间：2026-11-30，Asia/Shanghai。研究通过官方发布源、Docker Registry HTTP 和 Windows 文件校验完成；没有执行 Docker、Docker daemon、WSL 或 Linux 二进制。以下是已验证输入及实现约束，不代表镜像已构建或生命周期验收已通过。

## 固定镜像

| 镜像 | 多平台 index digest |
| --- | --- |
| alpine:3.24.4 | sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf |
| golang:1.27.4-alpine3.24 | sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 |
| goacme/lego:v5.8.2 | sha256:35bc1a435059c2404229a97485668e74c1152dd0233fbe896bfc18c3961e6392 |

三个 index 都包含 linux/amd64、linux/arm64 和 linux/arm/v7。Registry 原始响应体 SHA256 与 Docker-Content-Digest 一致，不能把单个 amd64 manifest 的摘要误用作多平台 FROM。

| 镜像 | amd64 child | arm64 child | arm/v7 child |
| --- | --- | --- | --- |
| Alpine | sha256:0f49f331d9212aff11b932863be4eb01cdf962969aa86dab7d1ee21ac6f5f52b | sha256:1829893486be257df5049ab3b7fc95afbd0fc09d89803cbc580bda1ba5386b29 | sha256:d8d3f7634d0afcb22c20139248d0255a89cf7807c2e96a7c7ff0ab0217ef557b |
| Go | sha256:ea30e25680a5470bac02b08bb0e0a735fb75bd0ab7d431b9b95ee0abef362586 | sha256:e8e55b7bf3a0faeba720580aa7e4acc04d516e424a5b275eee4f55e98f28dffd | sha256:98c04012f4416e4057c9f1a103990ad42e8c99a548fa22c1e0a10246ea573293 |
| Lego | sha256:ad0670a12cc55dee590491160f031d6c9fe7f293a1aeb330e8414457382e6798 | sha256:95441d4251ae4e74c994859694dfee5b67e1e48a2d43ae8aa51d190e6c67262b | sha256:fc9144cb7e874651fec37833f4d7d6cc0e73d4350f1bc7422a53f879df296e11 |

Go 构建阶段运行于 BUILDPLATFORM，使用 CGO_ENABLED=0、GOTOOLCHAIN=local、trimpath、buildvcs=false，按 TARGETARCH 设置 GOARCH；arm/v7 明确 GOARM=7，拒绝其他 ARM 变体。宿主机 Go 1.27.1 的交叉编译不能冒充 Go 1.27.4 镜像构建通过。

Lego 来源阶段采用目标平台，复制 /lego 到最终 /usr/bin/lego。固定 image digest 冻结已有层，不意味着重新构建上游使用浮动依赖的 Dockerfile 会得到相同结果。

官方来源：

- https://go.dev/dl/?mode=json
- https://alpinelinux.org/releases.json
- https://raw.githubusercontent.com/docker-library/official-images/master/library/alpine
- https://raw.githubusercontent.com/docker-library/official-images/master/library/golang
- https://raw.githubusercontent.com/docker-library/golang/6aa5c5f09346fb65fdefa941a23eb3cb25ba7b1a/1.27/alpine3.24/Dockerfile
- https://raw.githubusercontent.com/go-acme/lego/v5.8.2/buildx.Dockerfile
- https://registry-1.docker.io/v2/library/alpine/manifests/3.24.4
- https://registry-1.docker.io/v2/library/golang/manifests/1.27.4-alpine3.24
- https://registry-1.docker.io/v2/goacme/lego/manifests/v5.8.2

## s6-overlay 下载

版本固定为 3.2.3.2。实际下载 archive 与官方 .sha256 sidecar，并使用 Get-FileHash SHA256 比较通过：

| Archive | SHA256 |
| --- | --- |
| s6-overlay-noarch.tar.xz | 5379750ed30a84bbd2e2dd74847ba6b5bd29cd0b2e3ea2ec58049b57eb2eda12 |
| s6-overlay-x86_64.tar.xz | e6befcc96a437a3831386ecfc51808c5d3e939dc5fe3c02ae9284599e8aa2408 |
| s6-overlay-aarch64.tar.xz | b17f17a82e7a515c682a91edaf2ffdabb73f891981b6c1fd712115693a2f8b4c |
| s6-overlay-arm.tar.xz | 9fc621c84370ab8fdf72dee51ba16c85a882d01bd2f3b388f8e1ee6bc03e00d3 |

amd64 使用 x86_64，arm64 使用 aarch64，arm/v7 使用 arm。上游 armhf 对应 arm/v6，不能因为 Alpine 的命名习惯而选错。后续构建必须内置上述预期值，不只在每次构建时同时下载可变 archive 和 sidecar。

版本来源与下载前缀：

- https://raw.githubusercontent.com/just-containers/s6-overlay/v3.2.3.2/README.md
- https://github.com/just-containers/s6-overlay/releases/download/v3.2.3.2/

## s6 运行模式

同一版本 rc.init 读取 S6_RUNTIME_BUNDLEDIR，默认 /etc/s6-overlay/user-bundles.d，与服务定义一起编译 /run/s6/db。使用不可变的 once 与 daemon 两套 user/user2 bundle 选择服务，不要求入口改写 /etc。

不能创建旧式 /etc/s6-overlay/s6-rc.d/user：该目录触发兼容分支，覆盖 runtime bundle 的选择。once 的 user/user2 bundle 为空，把 Manager argv 交给 /init 前台 CMD；CMD 结束后 s6 采用其退出码关闭容器。daemon bundle 包含 Manager longrun，/init 必须没有前台 CMD，否则 CMD 返回会关闭监督树。

服务 run 脚本 exec 前台 Manager；finish 配合永久配置错误退出码 78、容器结果文件和退出 125，避免重启循环。瞬时故障仍由监督处理。实现必须与 CLI 实际参数顺序及退出码保持一致，明确停止等待上限及可写 /run；这些脚本尚需真实 Linux 验收。

once 的 S6_CMD_RECEIVE_SIGNALS=1 将 TERM/QUIT/INT/USR1/USR2/PWR/WINCH 转发给 CMD，不包含 HUP。daemon 不使用该 CMD 转发，PID 1 通过正常关闭流程向 longrun 发送其 down signal，默认 TERM。因此日志重载不能仅向容器 PID 1 发 HUP 后就假定 Go 已收到；须选择实际控制被监督 Manager 的方式，并在 Linux 验证。

源码：

- https://github.com/just-containers/s6-overlay/blob/v3.2.3.2/layout/rootfs-overlay/package/admin/s6-overlay-%40VERSION%40/etc/s6-linux-init/skel/rc.init
- https://github.com/just-containers/s6-overlay/blob/v3.2.3.2/conf/versions
- https://raw.githubusercontent.com/just-containers/s6-overlay/v3.2.3.2/README.md

## 无需浮动 APK 的数据与解压来源

已下载并校验三个 Alpine rootfs 层，安装记录均为 BusyBox 1.37.0-r31，aports commit c3ef5d10e6ef6528852c51f0564963e2f8c1be19。该版本配置启用 FEATURE_SEAMLESS_XZ、UNXZ、XZCAT、TAR 及 TAR_AUTODETECT；MMU 构建的 tar -J 使用内置 XZ 解码器。官方 BusyBox 源码和配置 SHA512 与 APKBUILD 一致，因此无需额外安装浮动 xz 包来解压 s6。

已按三个固定 Lego child manifest 下载并校验安装层及最终 COPY 层，确认最终镜像包含：

- /etc/ssl/certs/ca-certificates.crt：普通文件，178791 字节、118 个 PEM 证书，SHA256 5961c0a3c65459931c023e0075c09733f09aea4ca439cb85bc4a08bb4f3f568b。
- /usr/share/zoneinfo：623 个后代条目，包括 349 个普通文件与 254 个硬链接；硬链接目标均在该树内，应复制完整目录。
- CA 包版本 20261020-r0，tzdata 2026f-r0；后续 COPY 层没有删除或覆盖上述路径。

最终镜像只复制 CA 文件、完整 zoneinfo 目录及 Lego 二进制，不复制上游整套文件系统或 git。这样无需从浮动 APK 仓库安装 CA/tzdata；更新这些数据需要有意更新来源 image pin。

来源：

- https://raw.githubusercontent.com/alpinelinux/aports/c3ef5d10e6ef6528852c51f0564963e2f8c1be19/main/busybox/APKBUILD
- https://raw.githubusercontent.com/alpinelinux/aports/c3ef5d10e6ef6528852c51f0564963e2f8c1be19/main/busybox/busyboxconfig
- https://busybox.net/downloads/busybox-1.37.0.tar.bz2

## 验证边界

已核实官方版本、原始 Registry manifest 摘要、实际 archive 校验和、包构建配置、层内文件内容与链接目标。未执行 BusyBox、Dockerfile、TLS 请求、Go 时区加载或 s6 生命周期测试；不能把以上研究称为 Linux 镜像运行通过。
