# MirrHub

简体中文 | [English](README.en.md)

MirrHub 是一个自托管的 Android 手机管理与实时投屏服务。服务端常驻运行并维护设备连接，网页通过浏览器访问，可同时管理多台手机。

## 功能概览

- 支持 USB 调试和 Android 无线调试。
- 在网页中查看设备、投屏并进行控制。
- 支持多设备同时投屏，默认并发上限为 12。
- 设备配对、设置和通知配置保存在持久化数据目录中。
- 支持 Linux amd64 和 arm64；Windows Docker Desktop 通常通过 Android 无线调试连接手机。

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
      MIRRHUB_PASSWORD: "请替换为强密码"
      MIRRHUB_MCP_TOKEN: ""
      MIRRHUB_MAX_SESSIONS: "12"
      MIRRHUB_WEBRTC_UDP_MIN: "40000"
      MIRRHUB_WEBRTC_UDP_MAX: "40127"
      MIRRHUB_ICE_HOST_CANDIDATE: "192.168.1.20"

volumes:
  mirrhub-adb:
  mirrhub-data:
```

将 `MIRRHUB_ICE_HOST_CANDIDATE` 改为运行 Docker 主机的局域网 IPv4 地址，确保浏览器所在设备可以访问该地址。只有在同一台电脑上打开网页时才可填 `127.0.0.1`。该值必须是 IP 地址，不能填域名。`MIRRHUB_PASSWORD` 用于网页身份验证；请设置强密码。只有需要 MCP 接口时才设置 `MIRRHUB_MCP_TOKEN`。

在 `compose.yaml` 所在目录启动：

```sh
docker compose pull
docker compose up -d
docker compose ps
docker compose logs -f mirrhub
```

浏览器打开 `http://<Docker主机IP>:17890/`，用户名填写 `mirrhub`，密码填写 `MIRRHUB_PASSWORD`。若无法访问，检查主机防火墙是否允许 TCP 17890 和 UDP 40000–40127，以及 NAS/Docker 是否实际发布了这些端口。

### 端口说明

| 端口 | 协议 | 用途 |
| --- | --- | --- |
| 17890 | TCP | 网页和 HTTP API |
| 40000–40127 | UDP | WebRTC 实时视频与控制媒体流，默认预留 128 个端口 |

不要将 ADB 的 5037 端口发布到局域网或公网。若修改 WebRTC UDP 范围，需同时修改两个 `MIRRHUB_WEBRTC_UDP_*` 环境变量、防火墙规则及 Compose 端口映射。

### 重要环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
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

### Linux/NAS USB 有线调试

USB 直连要求 Docker 主机本身运行 Linux，且容器可以访问主机 USB 设备。Windows Docker Desktop 的 Linux 虚拟机通常不能直接把 USB 设备映射给容器；此时请使用 Android 无线调试。

Linux 可在 Compose 服务中增加 host 网络和 USB 设备映射。项目提供的 `compose.linux-usb.yaml` 是覆盖配置示例；与基础文件一起启动：

```sh
docker compose -f compose.yaml -f compose.linux-usb.yaml up -d
```

此模式使用主机网络，因此不再单独配置 `ports` 映射。NAS 若通过图形界面部署，请确认其支持 host 网络、映射 `/dev/bus/usb`，以及设备规则 `c 189:* rwm`。若界面不支持，可通过 NAS 的 SSH/命令行使用 Compose。手机需启用 USB 调试并在手机上确认此电脑的 RSA 调试授权。

USB 模式下可在容器中确认设备：

```sh
docker compose -f compose.yaml -f compose.linux-usb.yaml exec mirrhub adb devices -l
```

## NAS 部署提示

- x86_64 NAS 选择 `linux/amd64` 镜像；ARM64 NAS 选择 `linux/arm64`。GHCR 的多架构镜像通常由 Docker 自动选择合适版本。
- 使用无线调试时，采用上面的端口映射 Compose 配置。
- 使用 USB 有线调试时，NAS 必须提供真正的 USB 设备直通能力，并使用 Linux USB 覆盖配置。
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

## 帮助与许可

- 问题反馈：[GitHub Issues](https://github.com/ZYIYCN/MirrHub/issues)
- 发布版本：[GitHub Releases](https://github.com/ZYIYCN/MirrHub/releases)
- 许可证：MIT，见 [LICENSE](LICENSE)
