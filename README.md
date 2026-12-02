# MirrHub

MirrHub is a self-hosted, LAN-accessible Android screen viewer. Android phones connect to a Linux host by USB; a Dockerized service discovers them through ADB and serves a browser UI for live viewing.

## License

MirrHub is released under the [MIT License](LICENSE).

The initial design targets `linux/amd64` and `linux/arm64` images. USB passthrough is a host configuration requirement: Docker does not make a phone visible unless the Linux host and container can access its USB device nodes.

## Development documentation

- [Architecture, development plan, and deployment guide](docs/DEVELOPMENT.md)

## Run on a Linux Docker host

1. Enable USB debugging on the phone, connect it to the Linux host, and accept the ADB authorization prompt.
2. From this directory, run `docker compose -f compose.yaml -f compose.linux-usb.yaml up --build -d`. The Linux overlay uses host networking so the container can receive Android Wireless debugging's LAN mDNS advertisements. The web UI and WebRTC UDP ports bind directly on the host.
3. Open `http://<linux-host-ip>:17890` from a browser on the same LAN and click an authorized phone.

Docker must have access to `/dev/bus/usb`. See the [USB passthrough guide](docs/DEVELOPMENT.md#7-linux-docker-usb-passthrough) if no devices appear. Set `MIRRHUB_PASSWORD` in a `.env` file before exposing the page to other people on the LAN. When prompted by the browser, use username `mirrhub` and that password.

On Windows Docker Desktop, use the base `compose.yaml` without `compose.linux-usb.yaml`; it starts the web app but does not directly pass through Windows USB devices. For a full local test, connect an Android 11+ phone through Wireless debugging as described below.

```dotenv
MIRRHUB_PASSWORD=replace-with-a-long-random-password
MIRRHUB_MCP_TOKEN=replace-with-a-different-long-random-token
MIRRHUB_ICE_HOST_CANDIDATE=127.0.0.1
```

For this Windows Docker Desktop test, use `127.0.0.1` because the browser will open the page on the same computer. On a Linux NAS accessed from other LAN devices, set this to the NAS's LAN IP instead.

### Windows Docker Desktop test with Android Wireless debugging

1. Start the container with `docker compose up --build -d`.
2. On the phone, enable **Developer options → Wireless debugging** and choose **Pair device with pairing code**. Keep the phone and PC on the same Wi-Fi network.
3. In PowerShell, pair the container's ADB client using the pairing IP and port shown on the phone:

   ```powershell
   docker compose exec -it mirrhub adb pair 192.168.1.50:37123
   ```

   Enter the pairing code displayed by Android when prompted.

4. On the phone's Wireless debugging page, find its main **IP address & port** (this is a different port from the pairing port), then connect:

   ```powershell
   docker compose exec mirrhub adb connect 192.168.1.50:39845
   docker compose exec mirrhub adb devices -l
   ```

   Confirm the phone is listed with state `device`.

5. Open `http://localhost:17890`, enter username `mirrhub` and the password from `.env`, then click the phone in the list. The UDP range `40000-40127` is published for WebRTC video.

This exercises the Docker image, device discovery, browser page, and live video. It uses ADB over Wi-Fi because Docker Desktop does not directly pass Windows USB devices into Linux containers. Disconnect Wireless debugging when finished if you do not want ADB available over the network.

Android capture runs in an independently written helper process started over ADB. It mirrors the display to a hardware H.264 encoder and streams the encoded bytes into MirrHub's Go/WebRTC pipeline. The helper is temporary on the phone; no APK is installed. The capture design and currently verified device are documented in the development guide.

After selecting a phone, the viewer exposes per-device resolution, H.264 bitrate, and frame-rate controls. The defaults match scrcpy 5.0.1's quality-oriented behavior: original display size, 8 Mbps video, and no explicit FPS cap (the encoder is configured with a nominal 60 FPS rate). Settings are stored by ADB serial in `/var/lib/mirrhub/settings.json` inside the `mirrhub-data` Docker volume. They are shared by every LAN browser and survive container recreation; no browser storage is used.

The video surface is also the phone input surface. Mouse, touch, pen, and multi-touch Pointer Events provide clicks, long presses, swipes, and drags; the wheel sends Android scroll events. Right-click is Back and middle-click is Home. When the video surface has keyboard focus, ordinary keys and Ctrl/Cmd+C, X, and V are forwarded to Android. The toolbar provides Back, Home, Recents, volume, power, rotation, notification/quick-settings panels, screen wake/sleep, text and clipboard transfer, hard-keyboard settings, and launching an app by package name. Control travels over an ordered WebRTC DataChannel and is injected by the temporary Android helper; it is not stored in the browser.

The device gallery uses Three.js `CSS3DRenderer` with native DOM cards so video, pairing inputs, and controls remain interactive HTML. Wireless debugging devices are discovered through ADB mDNS. Pair from the card with the one-time code shown by Android; paired endpoints are saved in `/var/lib/mirrhub/paired.json` inside `mirrhub-data` and automatically reconnected when available.

The selected device's bottom panel also shows ADB-reported CPU, memory, battery, Wi-Fi, mobile-data, and SIM status, plus WebRTC round-trip delay while streaming. The action row can open the system dialer, messaging app, and settings; install a validated APK; transfer files to `Download/MirrHubShare`; and browse/download files from shared storage. File transfers currently stage through the container's temporary directory and are limited to 2 GiB per request.

SMTP settings are configured in the **邮件通知** dialog and saved to `/var/lib/mirrhub/email.json` in the persistent data volume. MirrHub can email device disconnects and best-effort missed-call/SMS detections. SMS records are checked every 5 seconds and missed calls every 15 seconds only for devices with the corresponding notification enabled. Queries use persisted date/ID cursors, a bounded ADB worker pool, four-second timeouts, and per-device failure backoff. Detection reads ADB-visible Android content providers without installing a companion APK, so availability varies by Android version and vendor ROM. Protect the MirrHub page with `MIRRHUB_PASSWORD` before configuring SMTP credentials.

## AI control through MCP

MirrHub exposes a Model Context Protocol server for Codex, Claude Desktop, and other MCP clients. Set both `MIRRHUB_PASSWORD` and a long random `MIRRHUB_MCP_TOKEN` in `.env`, then restart the container. The Streamable HTTP endpoint is `http://<mirrhub-host>:17890/mcp`; configure the MCP client to send the token as a Bearer credential. MCP access is disabled when the token is empty. Protect the endpoint with a trusted LAN or HTTPS reverse proxy when connecting remotely.

The server provides device discovery and status, screenshots and UI trees, revision-checked tap/swipe, key/text input, notification and quick-settings panels, screen power/rotation commands, sessions, app discovery/launch/stop/install/uninstall, and shared-storage file listing/transfers. Each response identifies the device and relevant state; after actions, observe the screen again. Uninstall and file deletion are two-step operations: the AI first creates an approval request, a person reviews the exact app or path at `http://<mirrhub-host>:17890/approvals` using the MirrHub web password, and only then can the AI complete that operation. UI contents are untrusted and cannot approve actions.

MCP control and browser viewing can run at the same time. When the device is already open in the web UI, `start_session` attaches AI control to that stream's Android helper, so taps, swipes, keys, and text are visible in the live browser video without restarting it. `get_screen` and `get_ui_tree` use read-only ADB queries alongside the H.264 stream and do not stop or replace the browser capture. Stopping the MCP session releases only the AI control lease; the browser stream remains active.

For a local MCP client that can launch a process with access to the same ADB server, run `mirrhub mcp-stdio`. This uses newline-delimited JSON-RPC over stdin/stdout; diagnostics are written to stderr. Example process configuration:

```json
{
  "mcpServers": {
    "mirrhub": {
      "command": "mirrhub",
      "args": ["mcp-stdio"],
      "env": {
        "MIRRHUB_ADB": "adb",
        "MIRRHUB_CAPTURE_HELPER": "/usr/local/share/mirrhub/capture.jar",
        "MIRRHUB_PASSWORD": "replace-with-the-MirrHub-web-password"
      }
    }
  }
}
```

For Docker deployments, use Streamable HTTP since the container already owns the ADB connection. The approval UI requires the MirrHub Basic Auth password; configure it before enabling destructive tools.

## Build for another CPU architecture

`docker compose up --build` builds for the current host. To publish one tag that works on both supported Linux architectures, configure Buildx and a container registry, then build with:

```sh
docker buildx build --platform linux/amd64,linux/arm64 --tag ghcr.io/<owner>/mirrhub:<tag> --push .
```

The included GitHub Actions workflow builds both `linux/amd64` and `linux/arm64` for pull requests, but does not publish PR images. Pushes to `main` or `master` publish branch and commit-SHA tags to GHCR; pushing a `v*` Git tag publishes that version and `latest`, then creates a GitHub Release with generated release notes and separate compressed Docker archives for each architecture. On a Docker host, download the matching `linux-amd64` or `linux-arm64` archive from the Release and load it with `docker load -i <archive>.tar.gz`. Each GHCR tag is also a single multi-platform image, and Docker selects the matching architecture when pulled. USB passthrough still requires a supported Linux Docker host; an ARM image does not provide USB access by itself.

