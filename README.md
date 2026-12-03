# MirrHub

简体中文 | [English](README.en.md)

MirrHub 是一个自托管的 Android 手机管理与实时投屏服务。服务端常驻运行并维护设备连接，网页通过浏览器访问，可同时管理多台手机。

## 功能概览

- 支持 USB 调试和 Android 无线调试。
- 在网页中查看设备、投屏并进行控制。
- 支持多设备同时投屏，默认并发上限为 12。
- 设备配对、设置和通知配置保存在持久化数据目录中。
- 支持 Linux amd64 和 arm64；Windows Docker Desktop 通常通过 Android 无线调试连接手机。

## 使用说明

### 界面效果

下图展示了 MirrHub 的多设备页面：中间为当前主设备，左右为其他设备卡片；底部区域显示主设备状态和控制操作。

![MirrHub 多设备实时投屏界面](assets/screenshots/mirrhub-dashboard.png)

### 开始使用

1. 部署并启动服务后，浏览器访问 `http://<Docker主机IP>:17890/`。使用 `MIRRHUB_USERNAME` 和 `MIRRHUB_PASSWORD` 登录；未配置用户名时默认为 `mirrhub`。
2. 添加手机：无线调试点击底部的“扫描局域网”，在扫描结果中选择手机，再输入 Android“无线调试”配对页面上的配对码。也可以点“添加设备”手动填写 IP、连接端口和配对端口。配对成功后设备才会加入列表。Linux 上 USB 有线连接见下方连接说明。
3. 在设备卡片上点击播放按钮开始该设备的实时投屏。点击其他卡片会将它移动到主卡片位置；底部状态、设置和操作按钮始终对应当前主设备。每台设备可分别启动投屏，数量受服务端和页面中的并发上限共同限制。
4. 点击“全屏”放大主设备画面。点击“关闭投屏”结束当前主设备的投屏会话；设备仍保持连接，可再次开始投屏。
5. 在底部控制区操作主设备：可触摸或拖动画面，也可使用返回、主页、最近任务、音量、电源、旋转、亮屏、通知栏、安装 APK、文件传输和文件管理等按钮。所有操作都发送给当前主设备。
6. 点击“设置”调整当前主设备的画质和设备配置，也可在语言设置中切换中文或英语。画质、收件邮箱及通知类型按设备分别保存；邮件服务器配置为全局设置。修改某台设备的配置后切换设备，其他设备的独立配置不会被覆盖。

设备列表可左右拖动或使用鼠标滚轮切换。刷新页面后，列表中间的设备会成为主设备；已保存的配对设备与配置由服务端持久化，网页重新打开后仍可使用。

## 快速部署：Docker Compose

适用于 Linux 服务器、NAS、Windows Docker Desktop，以及只通过无线调试连接设备的场景。将以下内容保存为 `compose.yaml`：

```yaml
services:
  mirrhub:
    image: ghcr.io/zyiycn/mirrhub:latest
    container_name: mirrhub
    restart: unless-stopped
    ports:
      - "17890:17890/tcp"
      - "40000-40127:40000-40127/udp"
    volumes:
      - mirrhub-adb:/root/.android
      - mirrhub-data:/var/lib/mirrhub
    environment:
      MIRRHUB_HTTP_ADDR: "0.0.0.0:17890"
      MIRRHUB_USERNAME: "${MIRRHUB_USERNAME:-mirrhub}"
      MIRRHUB_PASSWORD: "${MIRRHUB_PASSWORD:?请先在.env中设置强密码}"
      MIRRHUB_MCP_TOKEN: ""
      MIRRHUB_MAX_SESSIONS: "12"
      MIRRHUB_WEBRTC_UDP_MIN: "40000"
      MIRRHUB_WEBRTC_UDP_MAX: "40127"
      MIRRHUB_ICE_HOST_CANDIDATE: "${MIRRHUB_ICE_HOST_CANDIDATE:-}"

volumes:
  mirrhub-adb:
  mirrhub-data:
```

将 `MIRRHUB_ICE_HOST_CANDIDATE` 改为运行 Docker 主机的局域网 IPv4 地址，确保浏览器所在设备可以访问该地址。只有在同一台电脑上打开网页时才可填 `127.0.0.1`。该值必须是 IP 地址，不能填域名。`MIRRHUB_PASSWORD` 用于网页身份验证；请设置强密码。只有需要 MCP 接口时才设置 `MIRRHUB_MCP_TOKEN`。

首次启动前，在同一目录创建 `.env` 文件，填写登录用户名和密码，例如：

```dotenv
MIRRHUB_USERNAME=admin
MIRRHUB_PASSWORD=replace-with-a-long-random-password
MIRRHUB_ICE_HOST_CANDIDATE=192.168.1.20
```

`MIRRHUB_USERNAME` 可自定义网页登录账户名，默认是 `mirrhub`；`MIRRHUB_PASSWORD` 是对应密码。`.env` 已加入忽略规则，不要把实际密码提交到仓库。

在 `compose.yaml` 所在目录启动：

```sh
docker compose pull
docker compose up -d
docker compose ps
docker compose logs -f mirrhub
```

浏览器打开 `http://<Docker主机IP>:17890/`，用户名填写 `MIRRHUB_USERNAME`（未设置时为 `mirrhub`），密码填写 `MIRRHUB_PASSWORD`。若无法访问，检查主机防火墙是否允许 TCP 17890 和 UDP 40000–40127，以及 NAS/Docker 是否实际发布了这些端口。

### 端口说明

| 端口 | 协议 | 用途 |
| --- | --- | --- |
| 17890 | TCP | 网页和 HTTP API |
| 40000–40127 | UDP | WebRTC 实时视频与控制媒体流，默认预留 128 个端口 |

不要将 ADB 的 5037 端口发布到局域网或公网。若修改 WebRTC UDP 范围，需同时修改两个 `MIRRHUB_WEBRTC_UDP_*` 环境变量、防火墙规则及 Compose 端口映射。

### 重要环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `MIRRHUB_USERNAME` | `mirrhub` | 网页登录账户名，可自定义 |
| `MIRRHUB_PASSWORD` | 空 | 网页登录密码；部署时应设置 |
| `MIRRHUB_MCP_TOKEN` | 空 | MCP 接口令牌；按需设置 |
| `MIRRHUB_ICE_HOST_CANDIDATE` | 自动 | WebRTC 对外通告的主机 IPv4 地址；跨设备访问时建议明确设置 |
| `MIRRHUB_MAX_SESSIONS` | `12` | 服务端并发投屏上限 |
| `MIRRHUB_MAX_SIZE` | `1920` | 默认视频最大尺寸 |
| `MIRRHUB_MAX_FPS` | `30` | 默认最大帧率 |
| `MIRRHUB_BITRATE` | `12000000` | 默认视频码率，单位 bit/s（12 Mbps） |
| `MIRRHUB_WEBRTC_UDP_MIN` | `40000` | WebRTC UDP 起始端口 |
| `MIRRHUB_WEBRTC_UDP_MAX` | `40127` | WebRTC UDP 结束端口 |

页面可调整的投屏并发限制不能超过服务端 `MIRRHUB_MAX_SESSIONS`。修改 Compose 环境变量后执行 `docker compose up -d` 使设置生效。

## 手机连接方式

### Android 无线调试

无线调试适用于 Windows Docker Desktop 和无法把 USB 设备直通到容器的 NAS。先在手机开发者选项中启用“无线调试”，并保证手机与 Docker 主机处于可互通的局域网。网页中扫描设备后，选择设备并输入手机“无线调试”配对页面显示的配对码。配对成功后，设备才会加入列表。

也可以在容器中通过 ADB 命令配对。配对端口和连接端口是手机显示的两个不同端口：

```sh
docker compose exec -it mirrhub adb pair <手机IP>:<配对端口>
docker compose exec mirrhub adb connect <手机IP>:<连接端口>
docker compose exec mirrhub adb devices -l
```

请勿把上述端口与网页端口 17890 或 WebRTC UDP 端口混淆。

### Linux 同时连接 USB 有线和无线调试设备

Linux Docker 主机可以让同一个 MirrHub 容器同时管理 USB 有线设备和 Android 无线调试设备，不需要运行两个容器。无线调试走局域网，USB 调试走主机的 `/dev/bus/usb`；两种连接可并存。Windows Docker Desktop 通常无法把 USB 设备直接映射到 Linux 容器，因此 Windows 上使用无线调试。

在 Linux/NAS 上同时启用两种方式时，使用项目提供的 `compose.linux-usb.yaml` 覆盖配置。它做两件事：使用 host 网络以便 ADB 在局域网发现无线调试设备，并把 USB 设备节点映射进容器。与基础文件一起启动：

```sh
docker compose -f compose.yaml -f compose.linux-usb.yaml up -d
```

此模式使用主机网络，网页 TCP 17890 和 WebRTC UDP 40000–40127 会直接监听在 NAS 主机上，因此不配置 Compose `ports` 映射；仍需在 NAS 防火墙中放行这些端口。NAS 若通过图形界面部署，请确认其支持 host 网络、映射 `/dev/bus/usb`，以及设备规则 `c 189:* rwm`。若界面不支持，可通过 NAS 的 SSH/命令行使用上述 Compose 命令。

连接 USB 手机：启用手机的“USB 调试”，插入 Linux 主机，并在手机上确认该主机的 RSA 调试授权。连接无线手机：手机与 NAS 位于互通的局域网，启用“无线调试”，在 MirrHub 网页扫描设备，选择手机并输入配对页面显示的配对码。配对端口和之后的连接端口不同；配对成功的设备才会加入列表。之后服务会在后台重连。

可在容器中检查 USB 设备是否已授权：

```sh
docker compose -f compose.yaml -f compose.linux-usb.yaml exec mirrhub adb devices -l
```

如果 Linux 主机只连接无线设备，也可以使用这个 host 网络覆盖配置；它同时映射 USB，但无需插入 USB 手机。若坚持使用基础 bridge 网络，需确保 ADB 无线设备发现所需的局域网组播能够到达容器。

## NAS 部署提示

- x86_64 NAS 选择 `linux/amd64` 镜像；ARM64 NAS 选择 `linux/arm64`。GHCR 的多架构镜像通常由 Docker 自动选择合适版本。
- USB 和无线设备要同时使用时，采用上面的 `compose.linux-usb.yaml` 配置；同一服务会发现两种连接。
- 只用 USB 时同样需要 USB 直通；只用无线时可使用 host 网络配置，不必插入 USB 设备。
- 在 NAS 防火墙中放行网页 TCP 17890 和 WebRTC UDP 40000–40127。
- 局域网其他设备访问网页时，`MIRRHUB_ICE_HOST_CANDIDATE` 填 NAS 的局域网 IP。

## 数据持久化、升级与卸载

ADB 密钥保存在 `mirrhub-adb` 卷中；已配对设备、每台设备的设置和邮件配置等保存在 `mirrhub-data` 卷中。更换镜像或升级时不要删除这些卷。

升级到最新发布版本：

```sh
docker compose pull
docker compose up -d
```

固定使用某个版本时，将镜像改为例如 `ghcr.io/zyiycn/mirrhub:v1.0.0`。查看运行状态和日志：

```sh
docker compose ps
docker compose logs -f mirrhub
```

停止服务但保留数据：

```sh
docker compose down
```

只有确认要永久删除 ADB 密钥、配对信息和所有持久化配置时，才使用 `docker compose down -v`。

## 从源码构建

克隆仓库后，在项目目录运行：

```sh
docker compose build
docker compose up -d
```

仓库中的 `compose.yaml` 默认从当前源码构建，适合开发或自行构建。面向普通部署建议使用上面的 GHCR 发布镜像。发布者仅通过推送 `v*` 版本标签触发多架构镜像和 GitHub Release 发布；向 `main` 或 `master` 推送不会发布稳定镜像。

每次推送符合 `v*` 格式的版本标签，发布工作流会构建 `linux/amd64` 和 `linux/arm64`，并发布 GHCR 镜像。Docker Hub 是可选目标，默认不推送；只有配置了 Docker Hub 用户名、目标仓库和 Token 后才会启用。

- GHCR：`ghcr.io/zyiycn/mirrhub:<版本号>` 和 `ghcr.io/zyiycn/mirrhub:latest`
- 配置 Docker Hub 后：`<DOCKERHUB_IMAGE>:<版本号>` 和 `<DOCKERHUB_IMAGE>:latest`

只有需要把镜像发布到你自己的 Docker Hub 仓库时，才需要配置以下项目。如果只使用 GHCR 和 GitHub Release，这些项目全部不需要设置，保持为空即可。

要启用 Docker Hub 发布，在 GitHub 仓库 **Settings → Secrets and variables → Actions** 中设置：

- Repository variable `DOCKERHUB_USERNAME`：有权推送目标仓库的 Docker Hub 用户名，例如 `zyiycn`。
- Repository variable `DOCKERHUB_IMAGE`：目标镜像名，格式为 `命名空间/仓库名`，例如 `zyiycn/mirrhub`。
- Repository secret `DOCKERHUB_TOKEN`：Docker Hub 中创建的 **Read & Write** Personal Access Token。

三项都留空或缺少任意一项时，工作流会跳过 Docker Hub 登录和推送，GHCR 与 GitHub Release 流程照常运行。Fork 仓库不会继承原仓库的这些变量和 secret，因此不会向你的 Docker Hub 仓库推送。不要将 Token 写进仓库文件。设置完成后，推送新版本标签即可触发发布，例如：

```sh
git tag v1.0.1
git push github v1.0.1
```

版本标签不可复用；若该标签已存在，请递增版本号。GitHub Actions 中的 **Manual multi-architecture build** 仅验证构建，不发布镜像。

需要在不发布版本的情况下验证镜像构建时，可进入 GitHub 仓库的 **Actions → Manual multi-architecture build → Run workflow** 手动运行独立 CI。手动 CI 会构建 `linux/amd64` 和 `linux/arm64`，但不会推送 GHCR、更新 `latest` 或创建 GitHub Release。正式发布仍只能由 `v*` 版本标签触发。

## 帮助与许可

- 问题反馈：[GitHub Issues](https://github.com/ZYIYCN/MirrHub/issues)
- 发布版本：[GitHub Releases](https://github.com/ZYIYCN/MirrHub/releases)
- 许可证：MIT，见 [LICENSE](LICENSE)
