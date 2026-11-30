# 不含可运行 crond 的 Alpine 运行时

核验日期：2026-11-30。仅处理官方源码、HTTP 字节和归档元数据，没有执行 Docker、daemon、WSL、Linux 二进制或 APK 安装。

## 固定基础镜像的实际情况

`research/build.md` 固定的 Alpine 3.24.4 三个基础层均包含 BusyBox 1.37.0-r31、`/bin/sh`、crond 和 crontab 的链接。固定 aports commit `c3ef5d10e6ef6528852c51f0564963e2f8c1be19` 的配置启用 CROND 和 CRONTAB；BusyBox dispatcher 不依赖链接也能调用这两个 applet。因此只删链接不能满足最终运行时不包含 crond 的要求。

s6-overlay 3.2.3.2 的实际 `/init` 使用 `/bin/sh -e`，其余脚本也需要 POSIX shell。已检查脚本中使用了普通命令 cat、mkdir、rm、tty；当前入口方案另使用 chmod、sed。不能删除 BusyBox 后把 execlineb 当作 POSIX sh。

标准 dash/dash-binsh 0.5.13.1-r2 在三个架构均显式依赖 busybox；yash 同样依赖它。Bash 本身不依赖 BusyBox，但需要合法的 `/bin/sh` provider。直接假装已有替代文件就等同于包管理依赖一致，也不完整。

## 采用官方二进制的小方案

为 11 提供的方案，不是 Linux 安装通过证明：

1. 保留固定官方 Alpine 最终基础镜像。
2. 安装固定 SHA256 的官方 Bash、coreutils、sed 及完整依赖闭包，先保持原有 `/bin/sh`，并保留官方 APK 签名验证。
3. 使用基础镜像自带的 `apk mkpkg` 生成一个仅包含 `/bin/sh -> /bin/bash` 的本地包。其 depends 为固定 Bash，provides 为 `/bin/sh cmd:sh=1-r0`，replaces 为 busybox-binsh。它只声明一个链接及其归属，不改官方 Bash 二进制，不引入 C 编译工具链。
4. 仅对这个本地生成包单独使用允许未签名包的安装步骤，再通过包管理器移除 busybox/busybox-binsh。不得对整批官方下载包绕过签名验证，不手改包数据库或靠 force-broken-world 掩盖依赖。
5. 保留 GNU 工具满足已核实的脚本命令；不假定移除 BusyBox 后仍有 ps、grep 等其他 applet。实际安装顺序、文件所有权迁移和脚本行为交 Linux 验证。

这是替换 s6 已经需要的 shell 和基础工具，不新增 Python/Node 语言运行时。最终合并文件系统不再有可运行 crond；不会声称覆盖或白化文件能够删除继承的官方 OCI 基础层历史字节。

## 实际下载与闭包证据

对三个固定基础层重新计算原始 SHA256 后，解析实际 APK 已安装数据库。三个架构均有 apk-tools 3.0.9-r0、musl 1.2.6-r3、libcrypto3/libssl3 3.5.9-r0、alpine-baselayout 3.7.2-r1。已有库作为依赖满足项，不无故升级。

按每个架构实际 APKINDEX 的 D/p 字段，从 Bash/coreutils/sed 解析闭包；排除将被删除的 BusyBox，用本地包承接 `/bin/sh`。三个架构各得到下列 13 个官方包。39 个 APK 均实际下载，记录原始 SHA256、大小、来源 URL 和依赖；未把目录索引或 APKINDEX 摘要误当作 APK 摘要。

| 包 | 固定版本 |
| --- | --- |
| acl-libs | 2.3.2-r1 |
| bash | 5.3.9-r1 |
| coreutils、coreutils-env、coreutils-fmt、coreutils-sha512sum | 9.11-r0 |
| libattr | 2.5.2-r2 |
| libncursesw、ncurses-terminfo-base | 6.6_p20260516-r0 |
| readline | 8.3.3-r1 |
| sed | 4.9-r2 |
| skalibs-libs | 2.15.0.0-r0 |
| utmps-libs | 0.1.3.3-r0 |

| APKINDEX 架构 | 原始 SHA256 |
| --- | --- |
| x86_64 | bbba96da956403cb6149ee1a550e705b532aa2b0798613ad056802d2d7eb3a01 |
| aarch64 | d81585b2abe10bd3607c1789adc04f0e23048301150ed5b178052556103827eb |
| armv7 | dfa94ea614488e6cfa2d0837bce68aeedeaeb06f8b4d8a0473b3d33025b4189a |

仓库外研究原始清单为 `E:/lego-runtime-package-research/packages.json`，清单 SHA256 为 `8f029427cb9bf45fe766932aa7b8ef81dc0deb60ec8a6cd2302b412ee40de9e0`。它已交给 11，将所需 APK 输入及逐文件摘要落实在仓库构建锁文件中；交付不应依赖这个 Windows 外部路径。临时研究脚本和下载包没有加入运行镜像。

## 已核对的真实接口

固定 apk-tools v3.0.0 文档和实现已包含 `apk mkpkg --files PATH --output FILE --info KEY:VALUE`，name/version 为必填，支持 arch、depends、provides、replaces 等包元数据。基础镜像实际版本为 3.0.9-r0；这不是凭当前文档猜旧版本接口。

- https://raw.githubusercontent.com/alpinelinux/apk-tools/v3.0.0/doc/apk-mkpkg.8.scd
- https://raw.githubusercontent.com/alpinelinux/apk-tools/v3.0.0/doc/apk-package.5.scd
- https://raw.githubusercontent.com/alpinelinux/apk-tools/v3.0.0/src/app_mkpkg.c
- https://raw.githubusercontent.com/alpinelinux/aports/c3ef5d10e6ef6528852c51f0564963e2f8c1be19/main/busybox/busyboxconfig
- https://raw.githubusercontent.com/alpinelinux/aports/c3ef5d10e6ef6528852c51f0564963e2f8c1be19/main/busybox/APKBUILD
- APKINDEX：`https://dl-cdn.alpinelinux.org/alpine/v3.24/main/<arch>/APKINDEX.tar.gz`
- APK：`https://dl-cdn.alpinelinux.org/alpine/v3.24/main/<arch>/<name>-<version>.apk`

Context7 只提供较近版本概览，具体接口结论来自上述固定 tag 的原始源码。尚未验证 APK 签名安装、provider 安装/删除事务、Bash 执行 s6 脚本、ELF 依赖闭合、最终文件系统无替代 BusyBox、副本清理或三架构生命周期；这些必须保留可执行 Linux 验收，不能以 HTTP 下载代替。
