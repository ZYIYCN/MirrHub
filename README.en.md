# MirrHub

[简体中文](README.md) | English

MirrHub is a self-hosted Android device management and live screen streaming service. The server runs continuously and maintains device connections. Open its web interface in a browser to manage and stream multiple phones at the same time.

## Features

- Supports USB debugging and Android Wireless debugging.
- View, stream, and control devices from a web browser.
- Supports concurrent streams; the default server limit is 12 devices.
- Device pairing, settings, and notification configuration are stored persistently.
- Supports Linux amd64 and arm64. Windows Docker Desktop generally connects to phones through Android Wireless debugging.

## How to use MirrHub

### Interface preview

The screenshot below shows the multi-device page. The centered card is the current main device; other devices appear on either side. The bottom panel shows the selected device's status and controls.

![MirrHub multi-device live streaming interface](assets/screenshots/mirrhub-dashboard.png)

### Getting started

1. After starting the service, open `http://<docker-host-ip>:17890/` in a browser. Sign in with `MIRRHUB_USERNAME` and `MIRRHUB_PASSWORD`. The username defaults to `mirrhub`.
2. Add a phone. For Wireless debugging, click **Scan LAN**, select the phone from the results, and enter the pairing code shown on Android's Wireless debugging pairing screen. You can also click **Add device** and enter its IP address, connect port, and pairing port manually. A phone is added to the list after pairing succeeds. For wired USB on Linux, see the connection section below.
3. Click the play button on a device card to start its live stream. Clicking another card moves it to the main position; the status, settings, and controls at the bottom always follow the current main device. You can stream multiple devices at once, subject to both the server and page concurrency limits.
4. Click **Fullscreen** to expand the main device's video. Click **Stop streaming** to end that device's current session. The device remains connected and can be streamed again.
5. Use the bottom control area to operate the main device. You can interact with the video by touch or drag, or use the Back, Home, Recents, volume, power, rotation, screen wake, notification shade, APK installation, file transfer, and file manager controls. All controls target the current main device.
6. Click **Settings** to change the main device's streaming quality and device configuration, or to switch the interface between Chinese and English. Quality, recipient email, and notification types are saved per device; SMTP server settings are global. Each device keeps its own configuration when you switch between cards.

Drag the device carousel horizontally or use the mouse wheel to switch devices. After a page refresh, the middle device becomes the main device. Pairings and configuration are persisted by the server and remain available when you reopen the page.

## Quick deployment with Docker Compose

Use this on Linux servers, NAS devices, Windows Docker Desktop, or whenever phones connect wirelessly. Save the following as `compose.yaml`:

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
      MIRRHUB_PASSWORD: "${MIRRHUB_PASSWORD:?Set a strong password in .env}"
      MIRRHUB_MCP_TOKEN: ""
      MIRRHUB_MAX_SESSIONS: "12"
      MIRRHUB_WEBRTC_UDP_MIN: "40000"
      MIRRHUB_WEBRTC_UDP_MAX: "40127"
      MIRRHUB_ICE_HOST_CANDIDATE: "${MIRRHUB_ICE_HOST_CANDIDATE:-}"

volumes:
  mirrhub-adb:
  mirrhub-data:
```

Set `MIRRHUB_ICE_HOST_CANDIDATE` to the Docker host's LAN IPv4 address, reachable from the browser's device. Use `127.0.0.1` only when the browser is on the same computer. This value must be an IP address, not a hostname. `MIRRHUB_PASSWORD` protects the web interface; set a strong password. Set `MIRRHUB_MCP_TOKEN` only if you use the MCP endpoint.

Before starting, create a `.env` file in the same directory, for example:

```dotenv
MIRRHUB_USERNAME=admin
MIRRHUB_PASSWORD=replace-with-a-long-random-password
MIRRHUB_ICE_HOST_CANDIDATE=192.168.1.20
```

`MIRRHUB_USERNAME` sets the web login account name and defaults to `mirrhub`. `MIRRHUB_PASSWORD` is its password. `.env` is ignored by Git; do not commit real credentials.

Start MirrHub from the directory containing `compose.yaml`:

```sh
docker compose pull
docker compose up -d
docker compose ps
docker compose logs -f mirrhub
```

Open `http://<docker-host-ip>:17890/` in a browser. Use the value of `MIRRHUB_USERNAME` as the username (`mirrhub` when unset) and the value of `MIRRHUB_PASSWORD` as the password. If the page cannot be reached, check that the host firewall allows TCP 17890 and UDP 40000–40127, and that Docker or the NAS actually publishes those ports.

### Ports

| Port | Protocol | Purpose |
| --- | --- | --- |
| 17890 | TCP | Web interface and HTTP API |
| 40000–40127 | UDP | WebRTC live video and control media; 128 ports are reserved by default |

Do not publish ADB port 5037 to the LAN or Internet. If you change the WebRTC UDP range, update both `MIRRHUB_WEBRTC_UDP_*` variables, firewall rules, and the Compose port mapping.

### Environment variables

| Variable | Default | Description |
| --- | --- | --- |
| `MIRRHUB_USERNAME` | `mirrhub` | Web login account name; configurable |
| `MIRRHUB_PASSWORD` | Empty | Web sign-in password; set this for deployment |
| `MIRRHUB_MCP_TOKEN` | Empty | MCP endpoint token; optional |
| `MIRRHUB_ICE_HOST_CANDIDATE` | Automatic | Publicly announced host IPv4 address for WebRTC; set explicitly for access from other devices |
| `MIRRHUB_MAX_SESSIONS` | `12` | Maximum concurrent server-side streams |
| `MIRRHUB_MAX_SIZE` | `1920` | Default maximum video dimension |
| `MIRRHUB_MAX_FPS` | `30` | Default maximum frame rate |
| `MIRRHUB_BITRATE` | `12000000` | Default video bitrate in bits per second (12 Mbps) |
| `MIRRHUB_WEBRTC_UDP_MIN` | `40000` | First WebRTC UDP port |
| `MIRRHUB_WEBRTC_UDP_MAX` | `40127` | Last WebRTC UDP port |

The concurrency limit selected in the web interface cannot exceed `MIRRHUB_MAX_SESSIONS`. Recreate or update the service with `docker compose up -d` after changing Compose environment variables.

## Connecting Android devices

### Android Wireless debugging

Wireless debugging is suitable for Windows Docker Desktop and NAS devices that cannot pass USB devices through to containers. Enable “Wireless debugging” in Android Developer options, and make sure the phone and Docker host can reach each other on the LAN. In the web interface, scan for devices, select a device, and enter the pairing code shown on the phone's Wireless debugging pairing screen. A device appears in the list only after successful pairing.

You can also pair from inside the container. The pairing port and connection port are different ports shown by the phone:

```sh
docker compose exec -it mirrhub adb pair <phone-ip>:<pairing-port>
docker compose exec mirrhub adb connect <phone-ip>:<connect-port>
docker compose exec mirrhub adb devices -l
```

Do not confuse these phone ports with web port 17890 or the WebRTC UDP range.

### USB and wireless debugging together on Linux

One MirrHub container on a Linux Docker host can manage USB-connected devices and Android Wireless debugging devices at the same time. Wireless debugging uses the LAN; USB debugging uses the host's `/dev/bus/usb`. They can coexist. Windows Docker Desktop generally cannot map USB devices directly into its Linux container, so use Wireless debugging on Windows.

To enable both connection types on Linux/NAS, use the supplied `compose.linux-usb.yaml` overlay. It enables host networking so ADB can discover wireless devices on the LAN, and maps the host USB device nodes into the container. Start both files together:

```sh
docker compose -f compose.yaml -f compose.linux-usb.yaml up -d
```

This mode uses the host network, so TCP 17890 and UDP 40000–40127 listen directly on the NAS; no Compose `ports` mapping is used. Allow those ports in the NAS firewall. For a NAS GUI deployment, verify that it supports host networking, mapping `/dev/bus/usb`, and the device rule `c 189:* rwm`. If the GUI does not expose these options, use Compose through the NAS SSH/command line.

For a USB phone, enable USB debugging, connect it to the Linux host, and accept its RSA debugging authorization prompt. For a wireless phone, keep it on a reachable LAN, enable Wireless debugging, scan in the MirrHub web UI, select the phone, and enter the pairing code shown by Android. The pairing and connection ports are different. A wireless device appears in the list after pairing and is reconnected in the background afterward.

Verify that USB devices are visible and authorized inside the container:

```sh
docker compose -f compose.yaml -f compose.linux-usb.yaml exec mirrhub adb devices -l
```

If the Linux host uses wireless devices only, the same host-network overlay is suitable even with no USB phone plugged in. If you prefer the base bridge network, ensure LAN multicast required for ADB wireless discovery can reach the container.

## NAS deployment notes

- Use `linux/amd64` on x86_64 NAS hardware and `linux/arm64` on ARM64. Docker normally selects the correct variant from the multi-architecture GHCR image.
- For USB and Wireless debugging together, use the `compose.linux-usb.yaml` overlay; one service discovers both types.
- USB-only use also requires USB passthrough. Wireless-only use can use the host-network overlay without a USB phone connected.
- Allow TCP 17890 and UDP 40000–40127 in the NAS firewall.
- When accessing the web interface from another LAN device, set `MIRRHUB_ICE_HOST_CANDIDATE` to the NAS LAN IP.

## Persistent data, upgrades, and removal

ADB keys are stored in the `mirrhub-adb` volume. Paired devices, per-device settings, and email configuration are stored in `mirrhub-data`. Keep these volumes when replacing or upgrading the image.

Upgrade to the latest release:

```sh
docker compose pull
docker compose up -d
```

To pin a release, use an image such as `ghcr.io/zyiycn/mirrhub:v1.0.0`. Check status and logs with:

```sh
docker compose ps
docker compose logs -f mirrhub
```

Stop the service while retaining data:

```sh
docker compose down
```

Use `docker compose down -v` only when you intend to permanently remove ADB keys, pairing information, and all persistent configuration.

## Build from source

Clone the repository and run these commands in the project directory:

```sh
docker compose build
docker compose up -d
```

The repository's `compose.yaml` builds from the checked-out source and is intended for development or custom builds. For a regular deployment, use the published GHCR image above. Publishers create multi-architecture images and GitHub Releases only by pushing a `v*` version tag; pushes to `main` or `master` do not publish stable images.

When a version tag matching `v*` is pushed, the release workflow builds `linux/amd64` and `linux/arm64` and publishes the GHCR image. Docker Hub is optional and disabled by default; it is enabled only when the Docker Hub username, target repository, and token are configured.

- GHCR: `ghcr.io/zyiycn/mirrhub:<version>` and `ghcr.io/zyiycn/mirrhub:latest`
- With Docker Hub configured: `<DOCKERHUB_IMAGE>:<version>` and `<DOCKERHUB_IMAGE>:latest`

Configure the following only if you want to publish images to your own Docker Hub repository. If you only use GHCR and GitHub Releases, you do not need to set any of them; leave them empty.

To enable Docker Hub publishing, configure these under **Settings → Secrets and variables → Actions** in the GitHub repository:

- Repository variable `DOCKERHUB_USERNAME`: a Docker Hub username with push access, for example `zyiycn`.
- Repository variable `DOCKERHUB_IMAGE`: target image in `namespace/repository` format, for example `zyiycn/mirrhub`.
- Repository secret `DOCKERHUB_TOKEN`: a Docker Hub Personal Access Token with **Read & Write** permission.

If any of the three settings is empty or missing, the workflow skips Docker Hub login and publishing while GHCR and GitHub Release continue normally. Forks do not inherit these variables or secrets, so they cannot push to your Docker Hub repository by default. Never put the token in repository files. After configuration, push a new version tag to publish, for example:

```sh
git tag v1.0.1
git push github v1.0.1
```

Version tags cannot be reused; increment the version if that tag already exists. The **Manual multi-architecture build** workflow only validates the build and does not publish images.

To validate the image build without publishing a release, open **Actions → Manual multi-architecture build → Run workflow** in the GitHub repository. This separate manual CI workflow builds both `linux/amd64` and `linux/arm64`, but does not push to GHCR, update `latest`, or create a GitHub Release. Production publishing remains restricted to `v*` version tags.

## Support and license

- Issues: [GitHub Issues](https://github.com/ZYIYCN/MirrHub/issues)
- Releases: [GitHub Releases](https://github.com/ZYIYCN/MirrHub/releases)
- License: MIT; see [LICENSE](LICENSE)
