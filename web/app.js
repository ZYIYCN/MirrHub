import * as THREE from 'three';
import {CSS3DObject, CSS3DRenderer} from 'three/addons/renderers/CSS3DRenderer.js';
import liquidGL from './liquidGL.js';
import {initializeI18n, getLanguage, setLanguage} from './i18n.js';

await initializeI18n();

const galleryViewport = document.querySelector('#gallery-viewport');
const galleryRoot = document.querySelector('#gallery-root');
const galleryEmpty = document.querySelector('#gallery-empty');
const scanButton = document.querySelector('#scan-button');
const serviceNode = document.querySelector('#service-status');
const deviceDock = document.querySelector('#device-dock');
const deviceDockVisual = document.querySelector('.device-dock-visual');
const deviceDockGlass = document.querySelector('.device-dock-glass');
const pairDialog = document.querySelector('#pair-dialog');
const pairForm = document.querySelector('#pair-form');
const pairCode = document.querySelector('#pair-code');
const pairError = document.querySelector('#pair-error');
const pairDeviceHint = document.querySelector('#pair-device-hint');
const addDeviceButton = document.querySelector('#add-device-button');
const deviceSettingsButton = document.querySelector('#device-settings-button');
const deviceSettingsDialog = document.querySelector('#device-settings-dialog');
const fullscreenButton = document.querySelector('#fullscreen-button');
const fullscreenDialog = document.querySelector('#device-fullscreen-dialog');
const fullscreenPreviewHost = document.querySelector('#fullscreen-preview-host');
const mobileMoreButton = document.querySelector('#mobile-more-button');
const mobileMoreDialog = document.querySelector('#mobile-more-dialog');
const mobileStatusHost = document.querySelector('#mobile-status-host');
const mobileSystemCommand = document.querySelector('#mobile-system-command');
let fullscreenCardState = null;
const addDeviceDialog = document.querySelector('#add-device-dialog');
const addDeviceForm = document.querySelector('#add-device-form');
const addDeviceError = document.querySelector('#add-device-error');
const addDeviceConnectButton = document.querySelector('#add-device-connect-button');
const scanDialog = document.querySelector('#scan-dialog');
const scanStage = document.querySelector('#scan-stage');
const scanProgress = document.querySelector('#scan-progress');
const scanPercent = document.querySelector('#scan-percent');
const scanResults = document.querySelector('#scan-results');
const scanDeviceList = document.querySelector('#scan-device-list');
const scanResultsCount = document.querySelector('#scan-results-count');
const scanAgainButton = document.querySelector('#scan-again-button');
const streamBadge = document.querySelector('#stream-badge');
const currentName = document.querySelector('#viewer-device-name');
const resolutionNode = document.querySelector('#stream-resolution');
const maxSizeInput = document.querySelector('#setting-max-size');
const bitrateInput = document.querySelector('#setting-bitrate');
const maxFpsInput = document.querySelector('#setting-max-fps');
maxFpsInput.closest('.settings-fields').insertAdjacentHTML('afterend', '<label class="audio-forward-toggle"><input id="setting-audio-enabled" type="checkbox"><span data-audio-label>传输音频流到浏览器</span></label><p class="audio-forward-note" data-audio-note>开启后，支持的 Android 播放声音会改由浏览器输出；关闭后声音继续从手机播放。浏览器可能要求点击页面后才开始播放声音。</p>');
const deviceAudioInput = document.querySelector('#setting-audio-enabled');
function updateAudioSettingLanguage() {
  const english = getLanguage() === 'en';
  document.querySelector('[data-audio-label]').textContent = english ? 'Stream audio to browser' : '传输音频流到浏览器';
  document.querySelector('[data-audio-note]').textContent = english
    ? 'When enabled, supported Android playback is output by the browser. When disabled, sound stays on the phone. Your browser may require a click before playing audio.'
    : '开启后，支持的 Android 播放声音会改由浏览器输出；关闭后声音继续从手机播放。浏览器可能要求点击页面后才开始播放声音。';
  document.querySelector('#save-settings-button').textContent = english ? 'Save settings' : '保存设置';
}
const saveSettingsButton = document.querySelector('#save-settings-button');
updateAudioSettingLanguage();
const settingsStatus = document.querySelector('#settings-status');
const maxConcurrentInput = document.querySelector('#setting-max-concurrent');
const saveConcurrencyButton = document.querySelector('#save-concurrency-button');
const concurrencyStatus = document.querySelector('#concurrency-status');
const toastRegion = document.querySelector('#toast-region');
let toastTimer = 0;
const systemCommand = document.querySelector('#system-command');
document.querySelector('.control-row').append(systemCommand);
const emailForm = document.querySelector('#email-form');
const fileDialog = document.querySelector('#file-dialog');
const transferDialog = document.querySelector('#transfer-dialog');
const installDialog = document.querySelector('#install-dialog');
const inputPermissionDialog = document.querySelector('#input-permission-dialog');
const installPermissionDialog = document.querySelector('#install-permission-dialog');
const webRTCUnsupportedDialog = document.querySelector('#webrtc-unsupported-dialog');
const webRTCSupportDetail = document.querySelector('#webrtc-support-detail');
let fileDialogPath = '';
let selectedTransferFiles = [];
let selectedAPK = null;
let installInProgress = false;
let settingsLoadRequest = 0;
const inputPermissionPrompted = new Set();
const installPermissionPrompted = new Set();

const androidKeycodes = {
  Escape: 4, Backspace: 67, Enter: 66, NumpadEnter: 66, Tab: 61, Space: 62,
  ArrowUp: 19, ArrowDown: 20, ArrowLeft: 21, ArrowRight: 22,
  PageUp: 92, PageDown: 93, Delete: 112, Insert: 124,
  Comma: 55, Period: 56, Backquote: 68, Minus: 69, Equal: 70,
  BracketLeft: 71, BracketRight: 72, Backslash: 73, Semicolon: 74,
  Quote: 75, Slash: 76,
  F1: 131, F2: 132, F3: 133, F4: 134, F5: 135, F6: 136,
  F7: 137, F8: 138, F9: 139, F10: 140, F11: 141, F12: 142
};
for (let index = 0; index < 26; index += 1) androidKeycodes[`Key${String.fromCharCode(65 + index)}`] = 29 + index;
for (let index = 0; index < 10; index += 1) androidKeycodes[`Digit${index}`] = 7 + index;

const sessions = new Map();
const startingSessions = new Set();
let active = null;
let knownDevices = [];
let scanCandidates = [];
let centerIndex = 0;
let centerKey = '';
let pairingEndpoint = '';
let pairingAddress = '';
let manualConnectEndpoint = '';
let isRefreshing = false;
let telemetryRequest = 0;
let lastDeviceError = '';
let lastDeviceState = null;
let isScanning = false;
let carouselScene = new THREE.Scene();
let carouselCamera = new THREE.PerspectiveCamera(35, 1, 1, 5000);
let carouselRenderer = new CSS3DRenderer();
let carouselWebGLRenderer = null;
let carouselObjects = [];
let dockGlass = null;
let carouselDragging = false;
let carouselStartX = 0;
let carouselStartIndex = 0;
let carouselStartOffset = 0;
let carouselDragOffset = 0;
let carouselMoved = false;
let carouselAnimationFrame = 0;

function initializeCarouselShellRenderer() {
  try {
    const renderer = new THREE.WebGLRenderer({alpha: true, antialias: true, powerPreference: 'high-performance'});
    renderer.domElement.className = 'device-shell-renderer';
    renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.5));
    renderer.setClearColor(0x000000, 0);
    renderer.outputColorSpace = THREE.SRGBColorSpace;
    renderer.toneMapping = THREE.ACESFilmicToneMapping;
    renderer.toneMappingExposure = 1.08;
    renderer.shadowMap.enabled = true;
    renderer.shadowMap.type = THREE.PCFShadowMap;

    const ambientLight = new THREE.HemisphereLight(0xd8dde6, 0x05070c, 1.05);
    const keyLight = new THREE.DirectionalLight(0xffffff, 3.2);
    keyLight.position.set(0, 620, 900);
    keyLight.target.position.set(0, 0, -100);
    keyLight.castShadow = true;
    keyLight.shadow.mapSize.set(2048, 2048);
    keyLight.shadow.camera.left = -1400;
    keyLight.shadow.camera.right = 1400;
    keyLight.shadow.camera.top = 900;
    keyLight.shadow.camera.bottom = -900;
    keyLight.shadow.camera.near = 200;
    keyLight.shadow.camera.far = 2400;
    keyLight.shadow.bias = -0.00015;
    keyLight.shadow.normalBias = 1.5;

    const leftFillLight = new THREE.DirectionalLight(0xb9c2cf, 0.52);
    leftFillLight.position.set(-720, -140, 280);
    leftFillLight.target.position.set(0, 0, -70);
    const rightFillLight = new THREE.DirectionalLight(0xb9c2cf, 0.52);
    rightFillLight.position.set(720, -140, 280);
    rightFillLight.target.position.set(0, 0, -70);

    const shadowPlane = new THREE.Mesh(
      new THREE.PlaneGeometry(5000, 2600),
      new THREE.ShadowMaterial({color: 0x000000, opacity: 0.28})
    );
    shadowPlane.position.z = -240;
    shadowPlane.receiveShadow = true;
    shadowPlane.material.depthWrite = false;

    carouselScene.add(
      ambientLight,
      keyLight,
      keyLight.target,
      leftFillLight,
      leftFillLight.target,
      rightFillLight,
      rightFillLight.target,
      shadowPlane
    );
    galleryRoot.prepend(renderer.domElement);
    document.documentElement.classList.add('device-shell-webgl');
    return renderer;
  } catch (error) {
    console.warn('WebGL device shells are unavailable; using the CSS depth fallback.', error);
    document.documentElement.classList.add('device-shell-fallback');
    return null;
  }
}

carouselWebGLRenderer = initializeCarouselShellRenderer();
carouselRenderer.domElement.className = 'css3d-renderer';
galleryRoot.appendChild(carouselRenderer.domElement);

const deviceShellFaceMaterial = new THREE.MeshPhysicalMaterial({
  color: 0x101722,
  metalness: 0.42,
  roughness: 0.48,
  clearcoat: 0.45,
  clearcoatRoughness: 0.32
});
const deviceShellEdgeMaterial = new THREE.MeshPhysicalMaterial({
  color: 0x242c38,
  metalness: 0.36,
  roughness: 0.62,
  clearcoat: 0.16,
  clearcoatRoughness: 0.58
});

function createRoundedShellGeometry(width, height, depth, radius, bevel) {
  const halfWidth = width / 2;
  const halfHeight = height / 2;
  const shape = new THREE.Shape();
  shape.moveTo(-halfWidth + radius, -halfHeight);
  shape.lineTo(halfWidth - radius, -halfHeight);
  shape.quadraticCurveTo(halfWidth, -halfHeight, halfWidth, -halfHeight + radius);
  shape.lineTo(halfWidth, halfHeight - radius);
  shape.quadraticCurveTo(halfWidth, halfHeight, halfWidth - radius, halfHeight);
  shape.lineTo(-halfWidth + radius, halfHeight);
  shape.quadraticCurveTo(-halfWidth, halfHeight, -halfWidth, halfHeight - radius);
  shape.lineTo(-halfWidth, -halfHeight + radius);
  shape.quadraticCurveTo(-halfWidth, -halfHeight, -halfWidth + radius, -halfHeight);

  const geometry = new THREE.ExtrudeGeometry(shape, {
    depth,
    steps: 1,
    curveSegments: 8,
    bevelEnabled: true,
    bevelSegments: 4,
    bevelSize: bevel,
    bevelThickness: bevel
  });
  geometry.computeBoundingBox();
  geometry.translate(0, 0, -(geometry.boundingBox?.max.z || depth) - 0.8);
  geometry.computeVertexNormals();
  return geometry;
}

function updateDeviceShell(object, cardWidth, cardHeight) {
  if (!carouselWebGLRenderer) return;
  const shortEdge = Math.min(cardWidth, cardHeight);
  const faceInset = 2;
  const depth = THREE.MathUtils.clamp(shortEdge * 0.07, 12, 22);
  const radius = THREE.MathUtils.clamp(shortEdge * 0.035, 10, 18);
  const bevel = THREE.MathUtils.clamp(shortEdge * 0.009, 2.2, 3.4);
  const dimensions = [cardWidth - faceInset * 2, cardHeight - faceInset * 2, depth, radius, bevel].map(Math.round);
  const signature = dimensions.join(':');
  let shell = object.userData.shell;
  if (shell?.userData.signature === signature) return;

  const geometry = createRoundedShellGeometry(...dimensions);
  if (!shell) {
    shell = new THREE.Mesh(geometry, [deviceShellFaceMaterial, deviceShellEdgeMaterial]);
    shell.castShadow = true;
    shell.receiveShadow = true;
    object.add(shell);
    object.userData.shell = shell;
  } else {
    shell.geometry.dispose();
    shell.geometry = geometry;
  }
  shell.userData.signature = signature;
}

function renderCarouselScene() {
  if (carouselWebGLRenderer) carouselWebGLRenderer.render(carouselScene, carouselCamera);
  carouselRenderer.render(carouselScene, carouselCamera);
}

document.querySelector('#email-settings-host').append(emailForm);
document.querySelector('.email-recipient-heading span')?.remove();
document.querySelector('#email-form > .dialog-note')?.remove();
document.querySelector('.device-settings-sections').insertAdjacentHTML('afterbegin', '<section class="settings-section device-config-section"><h3>设备配置</h3><div class="settings-fields"><label class="wide">设备 IP 地址<input id="setting-device-ip" type="text" inputmode="url" placeholder="10.0.0.116"></label><label>连接端口<input id="setting-connect-port" type="number" min="1" max="65535" inputmode="numeric" placeholder="43559"></label><label>配对端口<input id="setting-pairing-port" type="number" min="1" max="65535" inputmode="numeric" placeholder="37123"></label></div><div class="settings-actions"><span id="device-config-status" class="settings-status">选择设备</span><button type="button" id="re-pair-device-button" class="command-button">保存并重新配对</button></div></section>');
document.querySelector('.device-danger-section').insertAdjacentHTML('beforebegin', '<section class="settings-section language-settings-section"><h3>语言设置</h3><div class="settings-fields settings-fields-single"><label>界面语言<select id="setting-language"><option value="zh-CN">中文</option><option value="en">English</option></select></label></div><div class="settings-actions"><span id="language-settings-status" class="settings-status">已保存</span></div></section>');
document.querySelector('#setting-language').value = getLanguage();
document.querySelector('#setting-language').addEventListener('change', async event => {
  const status = document.querySelector('#language-settings-status');
  status.textContent = '正在保存…';
  try {
    await setLanguage(event.currentTarget.value);
    updateAudioSettingLanguage();
    status.textContent = '已保存';
  } catch (error) {
    status.textContent = error.message;
    event.currentTarget.value = getLanguage();
  }
});

function initializeDockGlass() {
  if (dockGlass || !deviceDockGlass || deviceDock.classList.contains('hidden')) return;
  if (!deviceDock.offsetWidth || !deviceDock.offsetHeight) return;
  try {
    dockGlass = liquidGL({
      target: '.device-dock-glass',
      snapshot: '.gallery-viewport',
      resolution: Math.min(1.25, window.devicePixelRatio || 1),
      engine: 'auto',
      zIndex: 21,
      content: false,
      refraction: 0.012,
      aberration: 0,
      bevelDepth: 0.065,
      bevelWidth: 0.1,
      frost: 2,
      shadow: false,
      specular: false,
      reveal: 'none',
      interaction: 'none',
      tint: 'rgba(8, 14, 24, 0.28)'
    });
    const rendererCanvas = deviceDock.querySelector(':scope > canvas[data-liquid-ignore]');
    if (rendererCanvas && deviceDockVisual) deviceDockVisual.prepend(rendererCanvas);
    document.documentElement.classList.add('liquid-glass-ready');
  } catch (error) {
    console.warn('LiquidGL initialization failed; using the CSS glass fallback.', error);
    document.documentElement.classList.add('liquid-glass-fallback');
  }
}

let dockOverflowFrame = 0;
function updateDockOverflow() {
  cancelAnimationFrame(dockOverflowFrame);
  dockOverflowFrame = requestAnimationFrame(() => {
    const scrollable = deviceDock.scrollHeight > deviceDock.clientHeight + 1;
    deviceDock.classList.toggle('dock-scrollable', scrollable);
    if (!scrollable) deviceDock.scrollTop = 0;
  });
}

const dockGlassObserver = new MutationObserver(() => requestAnimationFrame(initializeDockGlass));
dockGlassObserver.observe(deviceDock, {attributes: true, attributeFilter: ['class']});
const dockOverflowObserver = new ResizeObserver(updateDockOverflow);
dockOverflowObserver.observe(deviceDock);
deviceDock.querySelectorAll(':scope > .dock-heading, :scope > .device-status-row, :scope > .control-toolbar').forEach(element => dockOverflowObserver.observe(element));
window.addEventListener('resize', updateDockOverflow);
updateDockOverflow();
carouselCamera.position.z = 1050;

function browserDiagnostics() {
  return {
    url: location.href,
    origin: location.origin,
    secureContext: window.isSecureContext,
    rtcPeerConnection: typeof window.RTCPeerConnection,
    webkitRTCPeerConnection: typeof window.webkitRTCPeerConnection,
    documentMode: document.documentMode || null,
    edgeChromium: /Edg\//.test(navigator.userAgent),
    userAgentBrands: navigator.userAgentData?.brands?.map(({brand, version}) => ({brand, version})) || [],
    userAgent: navigator.userAgent
  };
}

function logInfo(event, details = {}) {
  console.info(`[MirrHub] ${event}`, details);
}

function logError(event, details = {}, error = undefined) {
  console.error(`[MirrHub] ${event}`, details, error || '');
}

function updateVideoLayout(session) {
  const width = session.video.videoWidth;
  const height = session.video.videoHeight;
  if (width && height) {
    session.videoResolution = `${width} × ${height}`;
    session.videoAspectRatio = width / height;
    if (active === session) resolutionNode.textContent = session.videoResolution;
    requestAnimationFrame(() => {
      layoutCarousel();
      updateFullscreenPreviewLayout();
    });
  }
}

function createSessionViewer(session) {
  const stage = document.createElement('div');
  stage.className = 'session-viewer';
  stage.tabIndex = 0;
  stage.setAttribute('aria-label', `${session.serial} 手机画面`);
  const player = document.createElement('video');
  player.className = 'session-video';
  player.autoplay = true;
  player.playsInline = true;
  player.muted = true;
  const overlay = document.createElement('div');
  overlay.className = 'session-overlay';
  overlay.innerHTML = '<span class="loader"></span><span class="session-message">正在连接手机并启动实时画面…</span>';
  const audioEnableButton = document.createElement('button');
  audioEnableButton.type = 'button';
  audioEnableButton.className = 'audio-enable-button';
  audioEnableButton.textContent = getLanguage() === 'en' ? 'Enable browser audio' : '点击启用浏览器声音';
  audioEnableButton.hidden = true;
  audioEnableButton.addEventListener('click', () => activateAudioOutput(session));
  player.addEventListener('click', () => activateAudioOutput(session));
  stage.append(player, overlay, audioEnableButton);
  session.viewer = stage;
  session.video = player;
  session.overlay = overlay;
  session.audioEnableButton = audioEnableButton;
  setupSessionInput(session);
}

function setSettingsStatus(message, failed = false) {
  settingsStatus.textContent = message;
  settingsStatus.classList.toggle('error', failed);
}

function showToast(message, state = '') {
  if (!message) return;
  clearTimeout(toastTimer);
  toastRegion.className = `toast-region${state ? ` ${state}` : ''}`;
  toastRegion.textContent = message;
  // Restart the entrance transition when a new message replaces the current one.
  void toastRegion.offsetWidth;
  toastRegion.classList.add('visible');
  toastTimer = window.setTimeout(() => {
    toastRegion.classList.remove('visible');
  }, state === 'error' ? 4000 : 2400);
}

function setControlStatus(message, state = '') {
  active?.viewer?.classList.toggle('control-ready', state === 'ready');
  showToast(message, state);
}

function webRTCPeerConnection() {
  const PeerConnection = window.RTCPeerConnection || window.webkitRTCPeerConnection;
  return typeof PeerConnection === 'function' ? PeerConnection : null;
}

function showWebRTCUnsupported(detail = 'RTCPeerConnection: unavailable') {
  webRTCSupportDetail.textContent = detail;
  if (!webRTCUnsupportedDialog.open) webRTCUnsupportedDialog.showModal();
}

function requireWebRTC() {
  const PeerConnection = webRTCPeerConnection();
  if (PeerConnection) return PeerConnection;
  logError('浏览器未提供可构造的 RTCPeerConnection', browserDiagnostics());
  showWebRTCUnsupported(`RTCPeerConnection: ${typeof window.RTCPeerConnection}`);
  return null;
}

function showInputPermissionHelp(session, message) {
  if (!/INJECT_EVENTS|Injecting input events requires/i.test(message || '')
      || inputPermissionPrompted.has(session.serial)) return;
  inputPermissionPrompted.add(session.serial);
  if (!inputPermissionDialog.open) inputPermissionDialog.showModal();
}

function showInstallPermissionHelp(serial, message) {
  if (!/INSTALL_FAILED_USER_RESTRICTED|INSTALL_FAILED_ABORTED|install(?:ation)? canceled by user|user[_ -]restricted.*install|install.*(?:restricted|not allowed|not enabled)|拒绝.{0,20}安装|安装.{0,20}拒绝/i.test(message || '')
      || installPermissionPrompted.has(serial)) return;
  installPermissionPrompted.add(serial);
  if (!installPermissionDialog.open) installPermissionDialog.showModal();
}

function sendControl(message, transient = false, session = active) {
  const channel = session?.control;
  if (!session?.controlReady || !channel || channel.readyState !== 'open') {
    if (!transient) setControlStatus('控制通道未就绪', 'error');
    return false;
  }
  if (transient && channel.bufferedAmount > 256 * 1024) return false;
  channel.send(JSON.stringify(message));
  return true;
}

function pressAndroidKey(keycode, metaState = 0, session = active) {
  sendControl({type: 'key', action: 0, keycode, repeat: 0, metaState}, false, session);
  sendControl({type: 'key', action: 1, keycode, repeat: 0, metaState}, false, session);
}

function pointerPosition(event, session = active) {
  const rect = session.video.getBoundingClientRect();
  const displayX = Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width));
  const displayY = Math.max(0, Math.min(1, (event.clientY - rect.top) / rect.height));
  if (session.video.closest('.device-card.phone-rotate-video')) {
    // The mobile card rotates the landscape frame 90 degrees clockwise.
    return {x: displayY, y: 1 - displayX};
  }
  return {x: displayX, y: displayY};
}

function sendPointer(event, action, session = active) {
  const position = pointerPosition(event, session);
  const pressure = action === 1 || action === 3 ? 0 : (event.pressure || 1);
  return sendControl({
    type: 'touch', action, pointerId: event.pointerId,
    x: position.x, y: position.y, pressure
  }, action === 2, session);
}

function androidMetaState(event) {
  let state = 0;
  if (event.shiftKey) state |= 1;
  if (event.altKey) state |= 2;
  if (event.ctrlKey) state |= 4096;
  if (event.metaKey) state |= 65536;
  if (event.getModifierState?.('CapsLock')) state |= 1048576;
  return state;
}

async function pasteBrowserClipboard() {
  try {
    const text = await navigator.clipboard.readText();
    sendControl({type: 'set-clipboard', text, paste: true});
    setControlStatus('已粘贴到手机', 'ready');
  } catch (error) {
    setControlStatus('浏览器剪贴板不可用', 'error');
    logError('读取浏览器剪贴板失败', {}, error);
  }
}

function setupControlChannel(session) {
  const channel = session.control;
  channel.onopen = () => {
    if (active === session) setControlStatus('等待手机控制器');
  };
  channel.onclose = () => {
    session.controlReady = false;
    if (active === session) setControlStatus('控制通道已关闭', 'error');
  };
  channel.onerror = error => {
    session.controlReady = false;
    if (active === session) setControlStatus('控制通道异常', 'error');
    logError('WebRTC 控制通道异常', {serial: session.serial}, error);
  };
  channel.onmessage = async event => {
    let message;
    try { message = JSON.parse(event.data); } catch (_) { return; }
    if (message.type === 'ready') {
      session.controlReady = true;
      if (active === session) setControlStatus('可操作', 'ready');
    } else if (message.type === 'audio-mode') {
      session.audioEnabled = message.message === 'enabled';
      if (session.audioEnabled) activateAudioOutput(session);
      else {
        session.audioContext?.close().catch(() => {});
        session.audioContext = null;
        session.audioExpectedPTS = undefined;
        session.audioNextTime = undefined;
        setAudioEnableButton(session, false);
      }
    } else if (message.type === 'audio-error') {
      session.audioEnabled = false;
      session.audioContext?.close().catch(() => {});
      session.audioContext = null;
      setAudioEnableButton(session, false);
      const detail = message.message || 'Android 不允许采集系统播放音频';
      if (active === session) setControlStatus(`音频流不可用：${detail}`, 'error');
      logError('Android 音频流采集失败', {serial: session.serial, message: detail});
    } else if (message.type === 'clipboard') {
      if (active === session) {
        const text = message.text || '';
        try { await navigator.clipboard.writeText(text); } catch (_) {}
        setControlStatus('已读取手机剪贴板', 'ready');
      }
    } else if (message.type === 'error') {
      if (active === session) setControlStatus(message.message || '操作失败', 'error');
      logError('手机控制操作失败', {serial: session.serial, message: message.message});
      showInputPermissionHelp(session, message.message);
    }
  };
}

function setAudioEnableButton(session, visible) {
  if (!session.audioEnableButton) return;
  session.audioEnableButton.hidden = !visible;
}

async function activateAudioOutput(session) {
  if (!session.audioEnabled) return;
  const AudioContextClass = window.AudioContext || window.webkitAudioContext;
  if (!AudioContextClass) {
    logError('浏览器不支持音频输出', {serial: session.serial});
    return;
  }
  if (!session.audioContext) session.audioContext = new AudioContextClass({sampleRate: 48000});
  if (session.audioContext.state !== 'running') {
    try { await session.audioContext.resume(); } catch (_) {}
  }
  setAudioEnableButton(session, session.audioContext.state !== 'running');
}

function receiveAudioPacket(session, data) {
  if (!session.audioEnabled || !(data instanceof ArrayBuffer) || data.byteLength <= 8) return;
  const context = session.audioContext;
  if (!context || context.state !== 'running') {
    setAudioEnableButton(session, true);
    return;
  }
  const view = new DataView(data);
  const pts = view.getUint32(0) * 4294967296 + view.getUint32(4);
  const pcm = new DataView(data, 8);
  const sampleFrames = Math.floor(pcm.byteLength / 4);
  if (!sampleFrames) return;
  if (session.audioExpectedPTS !== undefined && pts + 1_000_000 < session.audioExpectedPTS) {
    resetAudioSchedule(session, context, pts);
  }
  if (session.audioExpectedPTS !== undefined && pts < session.audioExpectedPTS - 1_000) return;
  if (session.audioNextTime && (session.audioNextTime < context.currentTime - 0.04 || session.audioNextTime - context.currentTime > 0.16)) {
    resetAudioSchedule(session, context, pts);
  }
  let gapUs = session.audioExpectedPTS === undefined ? 0 : Math.max(0, pts - session.audioExpectedPTS);
  if (gapUs > 120_000) {
    resetAudioSchedule(session, context, pts);
    gapUs = 0;
  }
  const startAt = Math.max(context.currentTime + 0.015, session.audioNextTime || context.currentTime + 0.04) + gapUs / 1_000_000;
  const buffer = context.createBuffer(2, sampleFrames, 48000);
  const left = buffer.getChannelData(0);
  const right = buffer.getChannelData(1);
  for (let index = 0; index < sampleFrames; index++) {
    left[index] = pcm.getInt16(index * 4, true) / 32768;
    right[index] = pcm.getInt16(index * 4 + 2, true) / 32768;
  }
  const source = context.createBufferSource();
  source.buffer = buffer;
  source.connect(context.destination);
  if (!session.audioSources) session.audioSources = new Set();
  session.audioSources.add(source);
  source.onended = () => session.audioSources?.delete(source);
  source.start(startAt);
  session.audioNextTime = startAt + buffer.duration;
  session.audioExpectedPTS = pts + sampleFrames * 1_000_000 / 48000;
}

function resetAudioSchedule(session, context, pts) {
  for (const source of session.audioSources || []) {
    try { source.stop(); } catch (_) {}
  }
  session.audioSources?.clear();
  session.audioNextTime = context.currentTime + 0.04;
  session.audioExpectedPTS = pts;
}

async function loadDeviceSettings(serial) {
  const updateDock = selectedSerial() === serial;
  const request = updateDock ? ++settingsLoadRequest : 0;
  if (updateDock) {
    setSettingsStatus('读取中');
    saveSettingsButton.disabled = true;
  }
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/settings`, {cache: 'no-store'});
    const settings = await response.json();
    if (!response.ok) throw new Error(settings.error || '无法读取画质设置');
    if (selectedSerial() === serial) {
      maxSizeInput.value = String(settings.maxSize);
      bitrateInput.value = String(settings.bitrate / 1_000_000);
      maxFpsInput.value = String(settings.maxFps);
      deviceAudioInput.checked = Boolean(settings.audioEnabled);
      setSettingsStatus('容器已同步');
    }
    return settings;
  } finally {
    if (updateDock && request === settingsLoadRequest && selectedSerial() === serial) saveSettingsButton.disabled = false;
  }
}

async function saveDeviceSettings() {
  const serial = knownDevices[centerIndex]?.serial;
  if (!serial) return;
  const bitrateMbps = Number(bitrateInput.value);
  const settings = {
    maxSize: Number(maxSizeInput.value),
    bitrate: Math.round(bitrateMbps * 1_000_000),
    maxFps: Number(maxFpsInput.value),
    audioEnabled: deviceAudioInput.checked
  };
  if (!Number.isFinite(bitrateMbps) || bitrateMbps < 0.5 || bitrateMbps > 50) {
    setSettingsStatus('码率范围 0.5–50', true);
    bitrateInput.focus();
    return;
  }

  saveSettingsButton.disabled = true;
  setSettingsStatus('保存中');
  if (sessions.has(serial) && selectedSerial() === serial) setControlStatus('正在重建视频', 'ready');
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/settings`, {
      method: 'PUT',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(settings)
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '无法保存画质设置');
    logInfo('设备画质设置已保存到容器', {serial, ...payload});
    if (selectedSerial() === serial) setSettingsStatus('已保存');
    if (!sessions.has(serial)) {
      if (selectedSerial() === serial) setSettingsStatus('已保存到容器');
      renderDevices();
    }
  } catch (error) {
    logError('保存设备画质设置失败', {serial, settings}, error);
    if (selectedSerial() === serial) setSettingsStatus(error.message, true);
  } finally {
    saveSettingsButton.disabled = !selectedSerial();
  }
}

function setConcurrencyStatus(message, failed = false) {
  concurrencyStatus.textContent = message;
  concurrencyStatus.classList.toggle('error', failed);
}

async function loadConcurrencyLimit() {
  try {
    const response = await fetch('/api/settings/concurrency', {cache: 'no-store'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '无法读取并发限制');
    maxConcurrentInput.value = String(payload.maxConcurrentSessions);
    setConcurrencyStatus('已同步');
  } catch (error) {
    setConcurrencyStatus(error.message, true);
  }
}

async function saveConcurrencyLimit() {
  const limit = Number(maxConcurrentInput.value);
  if (!Number.isInteger(limit) || limit < 1 || limit > 64) {
    setConcurrencyStatus('请输入 1–64', true);
    maxConcurrentInput.focus();
    return;
  }
  saveConcurrencyButton.disabled = true;
  setConcurrencyStatus('保存中');
  try {
    const response = await fetch('/api/settings/concurrency', {
      method: 'PUT',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({maxConcurrentSessions: limit})
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '无法保存并发限制');
    maxConcurrentInput.value = String(payload.maxConcurrentSessions);
    setConcurrencyStatus('已保存');
  } catch (error) {
    setConcurrencyStatus(error.message, true);
  } finally {
    saveConcurrencyButton.disabled = false;
  }
}

function phoneIcon() {
  return '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="6.5" y="2.5" width="11" height="19" rx="2.2" stroke="currentColor" stroke-width="1.5"/><path d="M10 5h4M10.5 18.5h3" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></svg>';
}

function esc(value) {
  return String(value || '').replace(/[&<>"']/g, char => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[char]));
}

function iconMarkup(name, className = 'button-icon') {
  return `<img class="${className}" src="/assets/icons/${name}.svg" alt="">`;
}

async function refreshDevices() {
  if (isRefreshing) return;
  isRefreshing = true;
  try {
    const response = await fetch('/api/devices', {cache: 'no-store'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '无法读取 ADB 设备');
    const nextDevices = payload.devices || [];
    const nextKey = JSON.stringify(nextDevices.map(({serial,state,endpoint,pairingEndpoint,paired,name})=>[serial,state,endpoint,pairingEndpoint,paired,name]));
    knownDevices = nextDevices;
    for (const serial of sessions.keys()) {
      if (!knownDevices.some(device => device.serial === serial && ['device','streaming'].includes(device.state))) {
        stopViewer(serial);
      }
    }
    lastDeviceError = '';
    if (lastDeviceState !== nextKey) {
      renderDevices();
      lastDeviceState = nextKey;
    }
    serviceNode.textContent = 'ADB 服务正常 · 已配对设备自动连接';
  } catch (error) {
    serviceNode.textContent = 'ADB 连接异常';
    if (lastDeviceError !== error.message) {
      logError('读取设备列表失败', {url: location.href}, error);
      lastDeviceError = error.message;
    }
    if (!knownDevices.length) {
      galleryEmpty.classList.add('visible');
      galleryEmpty.querySelector('p').textContent = error.message;
    }
  } finally {
    isRefreshing = false;
  }
}

function renderDevices() {
  if (fullscreenCardState) closeDeviceFullscreen();
  const previous = carouselObjects;
  carouselObjects = [];
  for (const object of previous) {
    object.userData.shell?.geometry.dispose();
    carouselScene.remove(object);
    object.element.remove();
  }
  galleryEmpty.classList.toggle('visible', knownDevices.length === 0);
  if (knownDevices.length === 0) {
    centerIndex = 0;
    centerKey = '';
    active = null;
    deviceDock.classList.remove('hidden');
    deviceDock.classList.add('empty-dock');
    currentName.textContent = '未选择设备';
    renderCarouselScene();
    return;
  }
  deviceDock.classList.remove('empty-dock');
  if (!centerKey) centerIndex = Math.floor(knownDevices.length / 2);
  centerIndex = Math.max(0, Math.min(centerIndex, knownDevices.length - 1));
  if (centerKey) {
    const index = knownDevices.findIndex(device => device.serial === centerKey || device.endpoint === centerKey || device.pairingEndpoint === centerKey);
    if (index >= 0) centerIndex = index;
  }
  const selected = knownDevices[centerIndex];
  centerKey = selected.serial || selected.endpoint || selected.pairingEndpoint || '';
  active = sessions.get(selected?.serial) || null;
  if (!selected?.serial || !['device', 'streaming'].includes(selected.state)) {
    for (const id of ['status-cpu','status-memory','status-battery','status-wifi','status-mobile','status-sim','status-latency']) setStatusValue(id, selected ? '离线' : '不可用');
  }
  knownDevices.forEach((device, index) => {
    const element = document.createElement('article');
    const connected = ['device', 'streaming'].includes(device.state) && !!device.serial;
    const session = sessions.get(device.serial);
    const isViewing = !!session;
    const title = device.model || device.name || device.product || device.serial || device.endpoint || device.pairingEndpoint || 'Android 设备';
    const connectedText = session ? (session.videoReady ? '实时投屏' : '连接中') : connected ? '已连接' : device.paired ? '已配对 · 等待连接' : '发现新设备';
    element.className = `device-card${index === centerIndex ? ' center-card' : ''}${isViewing ? ' streaming-card' : ''}`;
    let previewContent;
    if (!device.paired) {
      previewContent = `<button type="button" class="pair-card-action" data-action="pair" aria-label="配对设备" title="配对设备">${iconMarkup('add')}</button>`;
    } else if (connected && isViewing) {
      previewContent = '';
    } else if (connected) {
      previewContent = `<button type="button" class="view-card-action" data-action="view" aria-label="查看设备" title="查看设备">${iconMarkup('play')}</button>`;
    } else {
      previewContent = `<button type="button" class="view-card-action connect-card-action" data-action="connect" aria-label="连接设备" title="连接设备">${iconMarkup('rotate')}</button>`;
    }
    element.innerHTML = `<div class="card-topline"><div class="card-title-wrap"><div class="card-name">${esc(title)}</div><div class="card-address">${esc(device.endpoint || device.pairingEndpoint || device.serial || '')}</div></div><span class="card-state">${device.paired ? '<i class="green-dot"></i>' : ''}${connectedText}</span></div><div class="card-preview" data-preview="${index}">${previewContent}</div>`;
    const preview = element.querySelector(`[data-preview="${index}"]`);
    if (session?.viewer) {
      session.cardState = element.querySelector('.card-state');
      session.cardState.textContent = session.lastError ? '投屏异常' : session.videoReady ? '实时投屏' : '连接中';
      preview.replaceChildren(session.viewer);
    }
    const object = new CSS3DObject(element);
    object.userData = {index, card: device};
    carouselScene.add(object);
    carouselObjects.push(object);
    element.addEventListener('click', event => {
      if (carouselMoved) {
        carouselMoved = false;
        return;
      }
      const action = event.target.closest('[data-action]')?.dataset.action;
      if (action === 'pair') {
        event.stopPropagation();
        openPairDialog(device);
        return;
      }
      if (action === 'view') {
        event.stopPropagation();
        selectCenter(index, true);
        return;
      }
      if (action === 'connect') {
        event.stopPropagation();
        connectPairedDevice(device, event.target.closest('[data-action="connect"]'));
        return;
      }
      selectCenter(index, false);
    });
  });
  if (knownDevices[centerIndex]?.paired) {
    deviceDock.classList.remove('hidden');
    deviceDock.classList.remove('empty-dock');
    setDockDevice(knownDevices[centerIndex]);
  } else {
    deviceDock.classList.remove('hidden');
    deviceDock.classList.add('empty-dock');
    currentName.textContent = '未配对设备';
  }
  layoutCarousel();
}

function openDeviceFullscreen() {
  const object = carouselObjects[centerIndex];
  if (!object || fullscreenCardState || !fullscreenDialog || !fullscreenPreviewHost) return;
  const preview = object.element.querySelector('.card-preview');
  if (!preview) return;
  const placeholder = document.createComment('device-card-preview');
  const parent = preview.parentNode;
  parent.insertBefore(placeholder, preview);
  fullscreenCardState = {preview, placeholder, parent, device: knownDevices[centerIndex], index: centerIndex};
  preview.classList.add('fullscreen-preview');
  updateFullscreenPreviewLayout();
  fullscreenPreviewHost.append(preview);
  document.querySelector('#fullscreen-device-name').textContent = object.element.querySelector('.card-name')?.textContent || 'Android 设备';
  document.querySelector('#fullscreen-device-address').textContent = object.element.querySelector('.card-address')?.textContent || '';
  document.querySelector('#fullscreen-device-state').textContent = object.element.querySelector('.card-state')?.textContent || '';
  fullscreenDialog.showModal();
  if (typeof fullscreenDialog.requestFullscreen === 'function') {
    fullscreenDialog.requestFullscreen().catch(() => {});
  }
}

function restoreDeviceFullscreenPreview() {
  if (!fullscreenCardState) return;
  const {preview, placeholder, parent} = fullscreenCardState;
  preview.classList.remove('fullscreen-preview', 'phone-rotate-video');
  preview.style.removeProperty('--fullscreen-aspect');
  preview.style.removeProperty('--fullscreen-video-width');
  preview.style.removeProperty('--fullscreen-video-height');
  if (placeholder.parentNode) placeholder.replaceWith(preview);
  else parent.append(preview);
  fullscreenCardState = null;
  requestAnimationFrame(layoutCarousel);
}

function isPhoneLayout() {
  return window.matchMedia('(max-width: 640px), (max-width: 960px) and (max-height: 600px) and (orientation: landscape)').matches;
}

function updateFullscreenPreviewLayout() {
  if (!fullscreenCardState) return;
  const {preview, device} = fullscreenCardState;
  const session = sessions.get(device?.serial);
  const videoAspectRatio = session?.videoAspectRatio || 1080 / 2400;
  const rotateLandscapeVideo = isPhoneLayout() && videoAspectRatio > 1;
  const displayAspectRatio = rotateLandscapeVideo ? 1 / videoAspectRatio : videoAspectRatio;
  preview.style.setProperty('--fullscreen-aspect', String(displayAspectRatio));
  preview.classList.toggle('phone-rotate-video', rotateLandscapeVideo);
  if (!rotateLandscapeVideo) {
    preview.style.removeProperty('--fullscreen-video-width');
    preview.style.removeProperty('--fullscreen-video-height');
  }
  requestAnimationFrame(() => {
    if (fullscreenCardState?.preview !== preview || !rotateLandscapeVideo) return;
    preview.style.setProperty('--fullscreen-video-width', `${preview.clientHeight}px`);
    preview.style.setProperty('--fullscreen-video-height', `${preview.clientWidth}px`);
  });
}

function closeDeviceFullscreen() {
  restoreDeviceFullscreenPreview();
  if (fullscreenDialog?.open) fullscreenDialog.close();
  if (document.fullscreenElement === fullscreenDialog) {
    document.exitFullscreen().catch(() => {});
  }
}

function layoutCarousel() {
  if (!carouselObjects.length) { renderCarouselScene(); return; }
  const width = galleryViewport.clientWidth;
  const height = galleryViewport.clientHeight;
  const phoneLayout = isPhoneLayout();
  const galleryBounds = galleryViewport.getBoundingClientRect();
  const dockTop = deviceDock.classList.contains('hidden')
    ? height
    : Math.max(0, Math.min(height, deviceDock.getBoundingClientRect().top - galleryBounds.top));
  const availableHeight = Math.max(180, dockTop);
  const compactLayout = phoneLayout;
  const tabletLayout = width <= 1050;
  const preferredHeight = height * (compactLayout ? 0.58 : tabletLayout ? 0.66 : 0.7);
  const cardHeight = Math.round(Math.max(180, Math.min(preferredHeight, availableHeight * (compactLayout ? 0.84 : 0.9))));
  const verticalOffset = (height - dockTop) / 2;
  carouselRenderer.setSize(width, height);
  carouselWebGLRenderer?.setSize(width, height, false);
  carouselCamera.aspect = width / Math.max(1, height);
  const verticalFOV = THREE.MathUtils.degToRad(carouselCamera.fov);
  carouselCamera.position.z = height / (2 * Math.tan(verticalFOV / 2));
  carouselCamera.updateProjectionMatrix();
  const continuousCenter = Math.max(0, Math.min(carouselObjects.length - 1, centerIndex - carouselDragOffset));
  const metrics = carouselObjects.map((object, index) => {
    const offset = index - continuousCenter;
    const magnitude = Math.abs(offset);
    const scale = carouselScale(magnitude);
    const angle = carouselAngle(offset);
    const session = sessions.get(object.userData.card.serial);
    const videoAspectRatio = session?.videoAspectRatio || 1080 / 2400;
    const rotateLandscapeVideo = phoneLayout && videoAspectRatio > 1;
    const aspectRatio = rotateLandscapeVideo ? 1 / videoAspectRatio : videoAspectRatio;
    const cardWidth = Math.max(phoneLayout ? 72 : 120, cardHeight * aspectRatio);
    object.element.style.height = `${cardHeight}px`;
    object.element.style.width = `${Math.round(cardWidth)}px`;
    object.element.style.setProperty('--phone-video-width', `${cardHeight}px`);
    object.element.style.setProperty('--phone-video-height', `${Math.round(cardWidth)}px`);
    object.element.style.setProperty('--card-specular-x', `${50 - Math.sin(angle) * 34}%`);
    object.element.classList.toggle('phone-rotate-video', rotateLandscapeVideo);
    object.rotation.set(0, -angle, 0);
    object.scale.setScalar(scale);
    updateDeviceShell(object, cardWidth, cardHeight);
    // Leave a small safety margin for CSS perspective and borders while
    // accounting for the narrower projection of cards turned toward center.
    const projectedFactor = Math.max(0.72, Math.abs(Math.cos(angle)));
    return {offset, magnitude, scale, halfWidth: cardWidth * scale * projectedFactor / 2};
  });
  const gap = Math.max(32, width * 0.025);
  const minimumSpacing = Math.min(width < 640 ? 290 : 400, Math.max(230, width * 0.3));
  const spacings = metrics.slice(0, -1).map((metric, index) => Math.max(minimumSpacing, metric.halfWidth + metrics[index + 1].halfWidth + gap));
  const anchor = Math.min(metrics.length - 1, Math.floor(continuousCenter));
  const nextAnchor = Math.min(metrics.length - 1, anchor + 1);
  const progress = continuousCenter - anchor;
  const rawPositions = new Array(metrics.length).fill(0);
  for (let index = anchor + 1; index < metrics.length; index++) {
    rawPositions[index] = rawPositions[index - 1] + spacings[index - 1];
  }
  for (let index = anchor - 1; index >= 0; index--) {
    rawPositions[index] = rawPositions[index + 1] - spacings[index];
  }
  const interpolatedCenter = rawPositions[anchor] + (rawPositions[nextAnchor] - rawPositions[anchor]) * progress;
  carouselObjects.forEach((object, index) => {
    const {offset, magnitude} = metrics[index];
    const centerProgress = Math.max(0, 1 - magnitude);
    const shadowProgress = centerProgress * centerProgress * (3 - 2 * centerProgress);
    // At the center rotation is exactly zero; every card turns continuously
    // with the drag and side cards face inward toward the center.
    object.position.set(rawPositions[index] - interpolatedCenter, verticalOffset, -magnitude * 48);
    object.element.style.boxShadow = `0 ${18 + 6 * shadowProgress}px ${48 + 14 * shadowProgress}px rgba(0,0,0,${0.28 + 0.08 * shadowProgress})`;
    object.element.classList.toggle('center-card', index === centerIndex);
    object.element.style.pointerEvents = magnitude <= 2 ? 'auto' : 'none';
  });
  renderCarouselScene();
}

function carouselAngle(offset) {
  const magnitude = Math.abs(offset);
  const angle = 46 * (1 - Math.exp(-1.05 * magnitude));
  return Math.sign(offset) * THREE.MathUtils.degToRad(angle);
}

function carouselScale(magnitude) {
  return magnitude <= 1
    ? 1 - magnitude * 0.1
    : magnitude <= 2
      ? 0.9 - (magnitude - 1) * 0.08
      : Math.max(0.66, 0.82 - (magnitude - 2) * 0.07);
}

function carouselSpread(width = galleryViewport.clientWidth) {
  const center = carouselObjects[centerIndex];
  if (!center) return Math.max(230, width * 0.3);
  const gap = Math.max(32, width * 0.025);
  const minimumSpacing = Math.min(width < 640 ? 290 : 400, Math.max(230, width * 0.3));
  const centerHalf = center.element.offsetWidth / 2;
  const step = neighborIndex => {
    const neighbor = carouselObjects[neighborIndex];
    if (!neighbor) return null;
    const offset = neighborIndex < centerIndex ? -1 : 1;
    const projectedFactor = Math.max(0.72, Math.abs(Math.cos(carouselAngle(offset))));
    const scale = carouselScale(1);
    return Math.max(minimumSpacing, centerHalf + neighbor.element.offsetWidth * scale * projectedFactor / 2 + gap);
  };
  const left = step(centerIndex - 1);
  const right = step(centerIndex + 1);
  if (left == null) return right ?? 400;
  if (right == null) return left;
  return (left + right) / 2;
}

function commitCenter(index, view = false) {
  const next = knownDevices[index];
  if (!next) return;
  centerIndex = index;
  carouselDragOffset = 0;
  centerKey = next.serial || next.endpoint || next.pairingEndpoint;
  active = sessions.get(next.serial) || null;
  layoutCarousel();
  if (next.paired) {
    deviceDock.classList.remove('hidden', 'empty-dock');
    setDockDevice(next);
  } else {
    deviceDock.classList.remove('hidden');
    deviceDock.classList.add('empty-dock');
    currentName.textContent = '未配对设备';
  }
  if (view && next.serial && ['device','streaming'].includes(next.state)) startViewerAfterWake(next.serial);
}

async function startViewerAfterWake(serial) {
  if (!requireWebRTC()) return;
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/intent`, {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({intent: 'screen-on'})
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '无法发送亮屏命令');
  } catch (error) {
    logError('投屏前亮屏失败，继续启动实时投屏', {serial}, error);
  }
  await startViewer(serial, {select: false});
}

function animateCenter(index, view = false) {
  index = Math.max(0, Math.min(knownDevices.length - 1, index));
  if (!knownDevices[index]) return;
  if (carouselAnimationFrame) cancelAnimationFrame(carouselAnimationFrame);
  const startOffset = carouselDragOffset;
  const targetOffset = centerIndex - index;
  const distance = Math.abs(targetOffset - startOffset);
  if (distance < 0.001) {
    carouselAnimationFrame = 0;
    commitCenter(index, view);
    return;
  }
  const startedAt = performance.now();
  const duration = Math.min(650, 280 + distance * 100);
  const frame = now => {
    const progress = Math.min(1, (now - startedAt) / duration);
    const eased = 1 - Math.pow(1 - progress, 3);
    carouselDragOffset = startOffset + (targetOffset - startOffset) * eased;
    layoutCarousel();
    if (progress < 1) {
      carouselAnimationFrame = requestAnimationFrame(frame);
      return;
    }
    carouselAnimationFrame = 0;
    commitCenter(index, view);
  };
  carouselAnimationFrame = requestAnimationFrame(frame);
}

function selectCenter(index, view) {
  if (index < 0 || index >= knownDevices.length) return;
  animateCenter(index, view);
}

async function setDockDevice(device) {
  currentName.textContent = device.model || device.name || device.serial || device.endpoint || 'Android 手机';
  for (const id of ['status-cpu','status-memory','status-battery','status-wifi','status-mobile','status-sim','status-latency']) {
    setStatusValue(id, device.serial ? '读取中' : '不可用');
  }
  setSettingsStatus(device.serial ? '正在读取设备参数' : '等待设备连接');
  saveSettingsButton.disabled = !device.serial;
  deviceAudioInput.disabled = !device.serial;
  const selectedSession = sessions.get(device.serial);
  document.querySelector('#stop-button').classList.toggle('hidden', !selectedSession);
  streamBadge.className = 'stream-badge';
  streamBadge.innerHTML = selectedSession
    ? `<span class="green-dot"></span>${selectedSession.videoReady ? '实时投屏' : '连接中'}`
    : '<i class="green-dot"></i>未投屏';
  resolutionNode.textContent = selectedSession?.videoResolution || '等待视频流';
  setControlStatus(selectedSession?.controlReady ? '可操作' : selectedSession ? '控制通道连接中' : '', selectedSession?.controlReady ? 'ready' : '');
  if (!device.serial || !['device','streaming'].includes(device.state)) {
    for (const id of ['status-cpu','status-memory','status-battery','status-wifi','status-mobile','status-sim','status-latency']) setStatusValue(id, '不可用');
    return;
  }
  try {
    await loadDeviceSettings(device.serial);
    await refreshTelemetry(device.serial);
  } catch (error) {
    if (selectedSerial() === device.serial) setSettingsStatus(error.message, true);
  } finally {
    requestAnimationFrame(layoutCarousel);
  }
}

function selectedSerial() {
  const device = knownDevices[centerIndex];
  return device && ['device', 'streaming'].includes(device.state) ? device.serial : '';
}

function centerDeviceSerial() {
  return knownDevices[centerIndex]?.serial || '';
}

function centerDeviceIdentifier() {
  const device = knownDevices[centerIndex];
  return device?.serial || device?.endpoint || device?.pairingEndpoint || '';
}

function endpointParts(endpoint) {
  if (!endpoint) return {ip:'', port:''};
  const split = endpoint.lastIndexOf(':');
  if (split < 0) return {ip:endpoint.replace(/^\[|\]$/g, ''), port:''};
  return {ip:endpoint.slice(0, split).replace(/^\[|\]$/g, ''), port:endpoint.slice(split + 1)};
}

async function refreshTelemetry(serial = selectedSerial()) {
  if (!serial || knownDevices[centerIndex]?.serial !== serial) return;
  const request = ++telemetryRequest;
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/status`, {cache:'no-store'});
    const status = await response.json();
    if (!response.ok) throw new Error(status.error || '读取手机状态失败');
    if (request !== telemetryRequest || selectedSerial() !== serial) return;
    setStatusValue('status-cpu', status.cpuPercent == null ? '不可用' : `${status.cpuPercent}%`);
    setStatusValue('status-memory', status.memoryPercent == null ? '不可用' : `${status.memoryPercent}%`);
    setStatusValue('status-battery', status.batteryPercent == null ? '不可用' : `${status.batteryPercent}%${status.charging ? ' · 充电' : ''}`);
    setStatusValue('status-wifi', status.wifi || '不可用');
    setStatusValue('status-mobile', formatMobileDataState(status.mobileData));
    setStatusValue('status-sim', formatSIMState(status.sim));
    const latency = await readWebRTCLatency(serial);
    if (request !== telemetryRequest || selectedSerial() !== serial) return;
    setStatusValue('status-latency', latency == null ? '未投屏' : `${latency} ms RTT`);
  } catch (error) {
    if (request !== telemetryRequest || selectedSerial() !== serial) return;
    for (const id of ['status-cpu','status-memory','status-battery','status-wifi','status-mobile','status-sim']) setStatusValue(id, '不可用');
    setStatusValue('status-latency', active?.serial === serial ? '读取失败' : '未投屏');
  } finally {
    if (request === telemetryRequest) telemetryRequest = 0;
  }
}

function formatMobileDataState(state) {
  return ({connected:'已连接', disabled:'已关闭', disconnected:'未连接', enabled_not_connected:'已开启 · 未连接'})[state] || '不可用';
}

function formatSIMState(state) {
  if (!state || state === 'unknown') return '不可用';
  const labels = {loaded:'已就绪', ready:'已就绪', absent:'无卡', not_ready:'未就绪', pin_required:'需 PIN', puk_required:'需 PUK', network_locked:'网络锁定', perm_disabled:'已停用', card_io_error:'读卡错误', card_restricted:'受限'};
  const parts = state.split(',').map((value, index) => {
    const key = value.trim().toLowerCase().replaceAll(' ', '_');
    return `卡${index + 1} ${labels[key] || value.trim()}`;
  });
  return parts.join(' · ');
}

function setStatusValue(id, value) {
  const node = document.getElementById(id);
  if (node) node.textContent = value;
}

async function readWebRTCLatency(serial) {
  if (active?.serial !== serial || !active.pc) return null;
  try {
    const stats = await active.pc.getStats();
    let rtt = null;
    stats.forEach(report => {
      if (report.type === 'candidate-pair' && report.state === 'succeeded' && report.nominated && Number.isFinite(report.currentRoundTripTime)) {
        rtt = report.currentRoundTripTime;
      }
    });
    return rtt == null ? null : Math.round(rtt * 1000);
  } catch {
    return null;
  }
}

async function openSystemIntent(intent) {
  const serial = selectedSerial();
  if (!serial) return setControlStatus('请先选择在线手机', 'error');
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/intent`, {method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({intent})});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '无法打开系统应用');
    setControlStatus('已发送启动命令', 'ready');
  } catch (error) {
    setControlStatus(error.message, 'error');
  }
}

function openFeatureDialog(dialog) {
  if (!selectedSerial()) {
    setControlStatus('请先选择在线手机', 'error');
    return;
  }
  dialog.showModal();
}

async function loadPhoneFiles(nextPath = '') {
  const serial = selectedSerial();
  if (!serial) return;
  fileDialogPath = nextPath;
  const list = document.querySelector('#file-list');
  const error = document.querySelector('#file-error');
  list.replaceChildren();
  error.textContent = '正在读取目录…';
  renderFileBreadcrumb();
  try {
    const query = new URLSearchParams({path: nextPath});
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/files?${query}`, {cache:'no-store'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '读取目录失败');
    error.textContent = '';
    const entries = payload.entries || [];
    if (nextPath) {
      const up = document.createElement('button');
      up.type = 'button';
      up.className = 'file-entry file-entry-directory file-entry-up';
      const upCopy = document.createElement('span');
      upCopy.className = 'file-entry-copy';
      const upName = document.createElement('strong');
      upName.textContent = '返回上一级';
      const upMeta = document.createElement('small');
      upMeta.textContent = '上级目录';
      const upArrow = document.createElement('img');
      upArrow.className = 'file-entry-action';
      upArrow.setAttribute('aria-hidden', 'true');
      upArrow.src = '/assets/icons/chevron-left.svg';
      upArrow.alt = '';
      upCopy.append(upName, upMeta);
      up.append(upArrow, upCopy);
      up.addEventListener('click', () => loadPhoneFiles(nextPath.split('/').slice(0, -1).join('/')));
      list.appendChild(up);
    }
    entries.sort((a,b) => Number(b.isDir)-Number(a.isDir) || a.name.localeCompare(b.name));
    for (const entry of entries) {
      const row = document.createElement(entry.isDir ? 'button' : 'div');
      row.className = `file-entry${entry.isDir ? ' file-entry-directory' : ''}`;
      if (entry.isDir) row.type = 'button';
      const copy = document.createElement('span');
      copy.className = 'file-entry-copy';
      const name = document.createElement('strong');
      name.className = 'file-name';
      name.textContent = entry.name;
      const meta = document.createElement('small');
      const kind = document.createElement('span');
      kind.textContent = entry.isDir ? '文件夹' : formatBytes(entry.size);
      meta.appendChild(kind);
      const date = formatFileDate(entry.modTime);
      if (date) {
        const separator = document.createElement('span');
        separator.className = 'file-meta-separator';
        separator.textContent = '|';
        const modified = document.createElement('time');
        modified.dateTime = entry.modTime;
        modified.textContent = date;
        meta.append(separator, modified);
      }
      copy.append(name, meta);
      row.appendChild(copy);
      if (entry.isDir) {
        const arrow = document.createElement('img');
        arrow.className = 'file-entry-action';
        arrow.setAttribute('aria-hidden', 'true');
        arrow.src = '/assets/icons/chevron-right.svg';
        arrow.alt = '';
        row.appendChild(arrow);
        row.addEventListener('click', () => loadPhoneFiles([nextPath, entry.name].filter(Boolean).join('/')));
      } else {
        const download = document.createElement('a');
        const downloadPath = [nextPath, entry.name].filter(Boolean).join('/');
        download.href = `/api/devices/${encodeURIComponent(serial)}/files/download?${new URLSearchParams({path:downloadPath})}`;
        download.className = 'download-file';
        download.innerHTML = iconMarkup('download');
        download.title = '下载';
        download.setAttribute('aria-label', `下载 ${entry.name}`);
        row.appendChild(download);
      }
      list.appendChild(row);
    }
    if (entries.length === 0) error.textContent = '此目录为空';
  } catch (err) {
    error.textContent = err.message;
  }
}

function renderFileBreadcrumb() {
  const root = document.querySelector('#file-breadcrumb');
  root.replaceChildren();
  const home = document.createElement('button');
  home.textContent = '共享存储';
  home.addEventListener('click', () => loadPhoneFiles(''));
  root.appendChild(home);
  let current = '';
  for (const part of fileDialogPath.split('/').filter(Boolean)) {
    current = [current, part].filter(Boolean).join('/');
    const separator = document.createElement('span'); separator.textContent = ' / ';
    const button = document.createElement('button'); button.textContent = part;
    const target = current;
    button.addEventListener('click', () => loadPhoneFiles(target));
    root.append(separator, button);
  }
}

function formatBytes(value) {
  if (!Number.isFinite(value)) return '—';
  const units = ['B','KB','MB','GB','TB'];
  let size = value, index = 0;
  while (size >= 1024 && index < units.length - 1) { size /= 1024; index += 1; }
  return `${size.toFixed(index ? 1 : 0)} ${units[index]}`;
}

function formatFileDate(value) {
  if (!value) return '';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '';
  return new Intl.DateTimeFormat(getLanguage() === 'en' ? 'en-US' : 'zh-CN', {
    month:'short', day:'numeric', year:date.getFullYear() === new Date().getFullYear() ? undefined : 'numeric'
  }).format(date);
}

function renderSelection(id, files) {
  const node = document.getElementById(id);
  node.textContent = files.length ? files.map(file => `${file.name} (${formatBytes(file.size)})`).join('、') : '尚未选择文件';
}

async function submitTransfer(event) {
  event.preventDefault();
  const serial = selectedSerial();
  const error = document.querySelector('#transfer-error');
  if (!selectedTransferFiles.length) { error.textContent = '请先选择文件'; return; }
  const form = new FormData();
  selectedTransferFiles.forEach(file => form.append('files', file, file.name));
  error.textContent = '正在传输…';
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/files/upload?path=Download%2FMirrHubShare`, {method:'POST',body:form});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '文件传输失败');
    error.textContent = `已传输 ${payload.transferred.length} 个文件`;
  } catch (err) { error.textContent = err.message; }
}

async function submitInstall(event) {
  event.preventDefault();
  const serial = selectedSerial();
  const error = document.querySelector('#install-error');
  const submit = document.querySelector('#install-submit');
  if (installInProgress) return;
  if (!selectedAPK) { error.textContent = '请选择 APK 文件'; return; }
  if (!selectedAPK.name.toLowerCase().endsWith('.apk')) { error.textContent = '只支持 APK 文件'; return; }
  const form = new FormData(); form.append('file', selectedAPK, selectedAPK.name);
  installInProgress = true;
  submit.disabled = true;
  submit.textContent = '等待手机确认…';
  error.className = 'dialog-error install-status guidance';
  error.textContent = '正在传输 APK 并发起安装。请关闭此弹窗并查看手机画面；如出现安装确认，请点击“允许”或“继续安装”，无需停留在此处等待。';
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/install`, {method:'POST',body:form});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '安装失败');
    error.className = 'dialog-error install-status success';
    error.textContent = `${payload.filename} 安装成功`;
  } catch (err) {
    error.className = 'dialog-error install-status error';
    error.textContent = err.message;
    showInstallPermissionHelp(serial, err.message);
  } finally {
    installInProgress = false;
    submit.disabled = false;
    submit.textContent = '安装到选中手机';
  }
}

function emailFormData() {
  const form = new FormData(emailForm);
  return Object.fromEntries(['host','port','tlsMode','username','password','from'].map(key => [key, key === 'port' ? Number(form.get(key)) : (form.get(key) || '')]));
}

async function saveEmailSettings() {
  const response = await fetch('/api/notifications/email', {method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify(emailFormData())});
  const payload = await response.json();
  if (!response.ok) throw new Error(payload.error || '保存邮件设置失败');
  emailForm.elements.password.value = '';
  emailForm.elements.password.placeholder = payload.passwordSet ? '已保存；留空则保留现有密码' : 'SMTP 密码';
}

async function loadEmailSettings() {
  const response = await fetch('/api/notifications/email', {cache:'no-store'});
  const payload = await response.json();
  if (!response.ok) throw new Error(payload.error || '读取邮件配置失败');
  for (const key of ['host','port','tlsMode','username','from']) {
    const input = emailForm.elements[key];
    input.value = payload[key] ?? '';
  }
  emailForm.elements.password.value = '';
  emailForm.elements.password.placeholder = payload.passwordSet ? '已保存；留空则保留现有密码' : 'SMTP 密码';
}

async function loadEmailRecipient(serial) {
  const input = document.querySelector('#setting-email-recipient');
  const status = document.querySelector('#email-recipient-status');
  const name = document.querySelector('#email-recipient-device-name');
  const save = document.querySelector('#save-email-recipient-button');
  if (!serial) {
    input.value = '';
    input.disabled = true;
    save.disabled = true;
    for (const key of ['Call','SMS','Offline','Online']) document.querySelector(`[name="deviceNotify${key}"]`).disabled = true;
    name.textContent = '未选择设备';
    status.textContent = '请先选择设备';
    return;
  }
  input.disabled = false;
  save.disabled = false;
  for (const key of ['Call','SMS','Offline','Online']) document.querySelector(`[name="deviceNotify${key}"]`).disabled = false;
  const device = knownDevices.find(item => item.serial === serial);
  name.textContent = device?.model || device?.name || serial;
  status.textContent = '读取中';
  const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/email-recipient`, {cache:'no-store'});
  const payload = await response.json();
  if (!response.ok) throw new Error(payload.error || '读取设备收件邮箱失败');
  input.value = payload.to || '';
  for (const [key, field] of Object.entries({Call:'notifyCall',SMS:'notifySMS',Offline:'notifyOffline',Online:'notifyOnline'})) {
    document.querySelector(`[name="deviceNotify${key}"]`).checked = payload[field] !== false;
  }
  status.textContent = input.value ? '已读取该设备的收件邮箱' : '尚未设置收件邮箱';
}

async function saveEmailRecipient() {
  const serial = centerDeviceIdentifier();
  const status = document.querySelector('#email-recipient-status');
  if (!serial) {
    status.textContent = '请先选择设备';
    return;
  }
  status.textContent = '正在保存…';
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/email-recipient`, {
      method:'PUT', headers:{'Content-Type':'application/json'},
      body:JSON.stringify({
        to:document.querySelector('#setting-email-recipient').value,
        notifyCall:document.querySelector('[name="deviceNotifyCall"]').checked,
        notifySMS:document.querySelector('[name="deviceNotifySMS"]').checked,
        notifyOffline:document.querySelector('[name="deviceNotifyOffline"]').checked,
        notifyOnline:document.querySelector('[name="deviceNotifyOnline"]').checked
      })
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '保存设备收件邮箱失败');
    document.querySelector('#setting-email-recipient').value = payload.to || '';
    for (const [key, field] of Object.entries({Call:'notifyCall',SMS:'notifySMS',Offline:'notifyOffline',Online:'notifyOnline'})) {
      document.querySelector(`[name="deviceNotify${key}"]`).checked = payload[field] !== false;
    }
    status.textContent = payload.to ? '已保存到当前设备' : '已清除当前设备收件邮箱';
  } catch (error) {
    status.textContent = error.message;
  }
}

async function scanDevices() {
  if (isScanning) return;
  isScanning = true;
  scanButton.disabled = true;
  scanAgainButton.disabled = true;
  scanResults.hidden = true;
  serviceNode.textContent = '正在扫描 Android 无线调试设备…';
  let progress = 4;
  const setProgress = (value, message) => {
    progress = Math.max(progress, Math.min(100, value));
    scanProgress.style.width = `${progress}%`;
    scanPercent.textContent = `${Math.round(progress)}%`;
    if (message) scanStage.textContent = message;
  };
  setProgress(4, '正在初始化局域网发现…');
  if (!scanDialog.open) scanDialog.showModal();
  const progressTimer = setInterval(() => {
    if (progress < 24) setProgress(progress + 4, '正在查询 Android 配对服务…');
    else if (progress < 52) setProgress(progress + 3, '正在查询无线调试连接服务…');
    else if (progress < 78) setProgress(progress + 2, '正在等待局域网设备响应…');
    else if (progress < 92) setProgress(progress + 1, '正在合并已配对与新设备…');
  }, 180);
  try {
    const response = await fetch('/api/scan', {method:'POST', cache:'no-store'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '局域网扫描失败');
    scanCandidates = payload.devices || [];
    knownDevices = scanCandidates.filter(item => item.paired);
    const selectedIndex = centerKey ? knownDevices.findIndex(item => item.serial === centerKey || item.endpoint === centerKey || item.pairingEndpoint === centerKey) : -1;
    const activeIndex = active ? knownDevices.findIndex(item => item.serial === active.serial) : -1;
    centerIndex = selectedIndex >= 0 ? selectedIndex : activeIndex >= 0 ? activeIndex : Math.max(0, knownDevices.findIndex(item => item.paired));
    centerKey = knownDevices[centerIndex]?.serial || knownDevices[centerIndex]?.endpoint || knownDevices[centerIndex]?.pairingEndpoint || '';
    renderDevices();
    setProgress(100, (payload.pairingServices || 0) > 0 ? `扫描完成，发现 ${payload.pairingServices} 台可配对设备` : '未发现可配对服务，请在手机上打开配对码页面后重试');
    serviceNode.textContent = `扫描完成 · 发现 ${scanCandidates.length} 台设备`;
    renderScanResults();
  } catch (error) {
    setProgress(100, error.message || '局域网扫描失败');
    serviceNode.textContent = error.message;
    scanResultsCount.textContent = '扫描失败';
    scanDeviceList.innerHTML = `<p class="scan-empty">${esc(error.message || '局域网扫描失败')}</p>`;
    scanResults.hidden = false;
  } finally {
    clearInterval(progressTimer);
    scanButton.disabled = false;
    scanAgainButton.disabled = false;
    isScanning = false;
  }
}

function renderScanResults() {
  const discovered = scanCandidates;
  scanResultsCount.textContent = `扫描结果 · ${discovered.length} 台设备`;
  if (!discovered.length) {
    scanDeviceList.innerHTML = '<p class="scan-empty">未发现设备。请在手机无线调试页面打开配对码页面后重新扫描。</p>';
  } else {
    scanDeviceList.innerHTML = discovered.map((device, index) => {
      const title = device.model || device.name || device.product || endpointLabel(device.pairingEndpoint || device.endpoint);
      const endpoint = device.pairingEndpoint || device.endpoint || '';
      const action = device.paired ? '已配对' : device.pairingEndpoint ? '输入配对码' : '等待配对服务';
      const canPair = !device.paired && Boolean(device.pairingEndpoint);
      return `<button type="button" class="scan-device-row" data-scan-device="${index}" ${canPair ? '' : 'disabled'}><span class="scan-device-copy"><strong>${esc(title)}</strong><small>${esc(endpoint || '未发现配对端口')}</small></span><span class="scan-device-action">${action}</span></button>`;
    }).join('');
  }
  scanResults.hidden = false;
}

scanDeviceList.addEventListener('click', event => {
  const button = event.target.closest('[data-scan-device]');
  if (!button) return;
  const device = scanCandidates[Number(button.dataset.scanDevice)];
  if (device?.pairingEndpoint && !device.paired) openPairDialog(device);
});
scanAgainButton.addEventListener('click', scanDevices);

function openPairDialog(device) {
  pairingEndpoint = device.pairingEndpoint || '';
  pairingAddress = endpointLabel(device.pairingEndpoint || device.endpoint);
  manualConnectEndpoint = '';
  pairCode.value = '';
  pairError.textContent = '';
  pairDeviceHint.textContent = pairingEndpoint
    ? `正在配对 ${device.name || pairingAddress}。请输入手机显示的配对码。`
    : `已发现 ${device.name || pairingAddress}。请先在手机无线调试页面打开“使用配对码配对设备”，保持弹窗开启，再输入配对码。`;
  pairDialog.showModal();
  pairCode.focus();
}

function validIPAddress(value) {
  if (value.includes(':')) {
    try { return new URL(`http://[${value}]/`).hostname.length > 2; }
    catch { return false; }
  }
  const octets = value.split('.');
  return octets.length === 4 && octets.every(octet => /^\d{1,3}$/.test(octet) && Number(octet) <= 255);
}

function endpointForIP(ip, port) {
  return `${ip.includes(':') ? `[${ip}]` : ip}:${port}`;
}

async function connectPairedDevice(device, button) {
  if (!device?.paired || !device.endpoint || !button || button.disabled) return;
  button.disabled = true;
  button.innerHTML = iconMarkup('loading', 'button-icon spinning-icon');
  button.title = '正在连接';
  try {
    const response = await fetch('/api/connect', {
      method: 'POST',
      headers: {'Content-Type':'application/json'},
      body: JSON.stringify({endpoint:device.endpoint})
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '连接设备失败');
    scanCandidates = payload.devices || scanCandidates;
    knownDevices = (payload.devices || []).filter(item => item.paired);
    centerIndex = Math.max(0, knownDevices.findIndex(item => item.endpoint === payload.endpoint || item.serial === payload.endpoint));
    centerKey = knownDevices[centerIndex]?.serial || knownDevices[centerIndex]?.endpoint || '';
    renderDevices();
    serviceNode.textContent = `已连接 ${device.name || device.address || payload.endpoint}`;
    setControlStatus('设备已连接', 'ready');
  } catch (error) {
    button.disabled = false;
    button.innerHTML = iconMarkup('rotate');
    button.title = error.message;
    setControlStatus(error.message, 'error');
  }
}

function endpointLabel(endpoint='') { return endpoint.split(':')[0] || 'Android 设备'; }

galleryViewport.addEventListener('pointerdown', event => {
  if (event.target.closest('button,input,select,.streaming-card')) {
    carouselMoved = false;
    return;
  }
  carouselDragging = true;
  if (carouselAnimationFrame) {
    cancelAnimationFrame(carouselAnimationFrame);
    carouselAnimationFrame = 0;
  }
  carouselMoved = false;
  carouselStartX = event.clientX;
  carouselStartIndex = centerIndex;
  carouselStartOffset = carouselDragOffset;
  galleryViewport.classList.add('dragging');
  galleryViewport.setPointerCapture(event.pointerId);
});

galleryViewport.addEventListener('pointermove', event => {
  if (!carouselDragging) return;
  const delta = event.clientX - carouselStartX;
  if (Math.abs(delta) > 7) carouselMoved = true;
  carouselDragOffset = carouselStartOffset + delta / carouselSpread();
  layoutCarousel();
});

function finishCarouselDrag(event) {
  if (!carouselDragging) return;
  carouselDragging = false;
  galleryViewport.classList.remove('dragging');
  if (carouselMoved && knownDevices.length) {
    const nextIndex = Math.max(0, Math.min(knownDevices.length - 1, Math.round(centerIndex - carouselDragOffset)));
    animateCenter(nextIndex, false);
  } else {
    animateCenter(carouselStartIndex, false);
  }
  if (galleryViewport.hasPointerCapture(event.pointerId)) galleryViewport.releasePointerCapture(event.pointerId);
}

galleryViewport.addEventListener('pointerup', finishCarouselDrag);
galleryViewport.addEventListener('pointercancel', finishCarouselDrag);
galleryViewport.addEventListener('wheel', event => {
  if (event.altKey) return;
  const delta = event.shiftKey || Math.abs(event.deltaY) >= Math.abs(event.deltaX)
    ? event.deltaY
    : event.deltaX;
  if (Math.abs(delta) <= 12 || !knownDevices.length) return;
  event.preventDefault();
  event.stopPropagation();
  if (carouselAnimationFrame) return;
  const nextIndex = Math.max(0, Math.min(knownDevices.length - 1, centerIndex + Math.sign(delta)));
  if (nextIndex !== centerIndex) selectCenter(nextIndex, false);
}, {capture:true, passive:false});

galleryViewport.addEventListener('keydown', event => {
  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
  event.preventDefault();
  selectCenter(centerIndex + (event.key === 'ArrowRight' ? 1 : -1), false);
});

galleryViewport.tabIndex = 0;
scanButton.addEventListener('click', scanDevices);
addDeviceButton.addEventListener('click', () => {
  addDeviceForm.reset();
  addDeviceError.textContent = '';
  addDeviceDialog.showModal();
  addDeviceForm.elements.ip.focus();
});
deviceSettingsButton.addEventListener('click', async () => {
  const serial = selectedSerial();
  const identifier = centerDeviceIdentifier();
  const device = knownDevices[centerIndex];
  document.querySelector('#delete-device-button').disabled = !identifier;
  saveSettingsButton.disabled = !serial;
  deviceAudioInput.disabled = !serial;
  document.querySelector('#setting-device-ip').disabled = !identifier;
  document.querySelector('#setting-connect-port').disabled = !identifier;
  document.querySelector('#setting-pairing-port').disabled = !identifier;
  document.querySelector('#re-pair-device-button').disabled = !identifier;
  const endpoint = endpointParts(device?.endpoint || device?.serial || '');
  const pairing = endpointParts(device?.pairingEndpoint || '');
  document.querySelector('#setting-device-ip').value = endpoint.ip || pairing.ip || endpointParts(device?.serial || '').ip;
  document.querySelector('#setting-connect-port').value = endpoint.port;
  document.querySelector('#setting-pairing-port').value = pairing.port;
  document.querySelector('#device-config-status').textContent = identifier ? (device?.paired ? '已保存的设备配置' : '尚未配对的设备') : '请先选择设备';
  if (serial) {
    try { await loadDeviceSettings(serial); }
    catch (error) { setSettingsStatus(error.message, true); }
  } else {
    setSettingsStatus('请先选择设备', true);
  }
  await loadConcurrencyLimit();
  try {
    await loadEmailSettings();
    document.querySelector('#email-error').textContent = '';
  } catch (error) {
    document.querySelector('#email-error').textContent = error.message;
  }
  try { await loadEmailRecipient(identifier); }
  catch (error) { document.querySelector('#email-recipient-status').textContent = error.message; }
  deviceSettingsDialog.showModal();
});
document.querySelector('#re-pair-device-button').addEventListener('click', () => {
  const ip = document.querySelector('#setting-device-ip').value.trim().replace(/^\[|\]$/g, '');
  const connectPort = Number(document.querySelector('#setting-connect-port').value);
  const pairingPort = Number(document.querySelector('#setting-pairing-port').value);
  const validPort = port => Number.isInteger(port) && port >= 1 && port <= 65535;
  const status = document.querySelector('#device-config-status');
  if (!validIPAddress(ip)) { status.textContent = '请输入有效的设备 IP 地址'; return; }
  if (!validPort(connectPort) || !validPort(pairingPort)) { status.textContent = '连接端口和配对端口需为 1 到 65535'; return; }
  pairingAddress = ip;
  pairingEndpoint = endpointForIP(ip, pairingPort);
  manualConnectEndpoint = endpointForIP(ip, connectPort);
  pairCode.value = '';
  pairError.textContent = '';
  pairDeviceHint.textContent = `设备 ${ip}：将使用配对端口 ${pairingPort} 配对，成功后连接端口 ${connectPort}。请输入手机无线调试页面当前显示的配对码。`;
  pairDialog.showModal();
  pairCode.focus();
});
document.querySelector('#delete-device-button').addEventListener('click', () => {
  const serial = centerDeviceIdentifier();
  if (!serial) return;
  const device = knownDevices.find(item => item.serial === serial);
  document.querySelector('#delete-device-name').textContent = device?.model || device?.name || serial;
  document.querySelector('#delete-device-error').textContent = '';
  document.querySelector('#confirm-delete-device-button').dataset.serial = serial;
  document.querySelector('#confirm-delete-device-button').disabled = false;
  document.querySelector('#confirm-delete-device-button').textContent = '确认删除';
  document.querySelector('#device-delete-confirm-dialog').showModal();
});
document.querySelector('#confirm-delete-device-button').addEventListener('click', async event => {
  const button = event.currentTarget;
  const serial = button.dataset.serial;
  if (!serial) return;
  button.disabled = true;
  button.textContent = '正在删除…';
  document.querySelector('#delete-device-error').textContent = '';
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}`, {method:'DELETE'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '删除设备失败');
    document.querySelector('#device-delete-confirm-dialog').close();
    deviceSettingsDialog.close();
    const session = sessions.get(serial);
    if (session) {
      sessions.delete(serial);
      if (session.monitor) clearInterval(session.monitor);
      if (session.connectTimeout) clearTimeout(session.connectTimeout);
      session.pc.close();
      session.audioContext?.close().catch(() => {});
      session.video.srcObject = null;
      session.viewer.remove();
    }
    knownDevices = knownDevices.filter(device => device.serial !== serial && device.endpoint !== serial && device.pairingEndpoint !== serial);
    centerIndex = Math.max(0, Math.min(centerIndex, knownDevices.length - 1));
    centerKey = knownDevices[centerIndex]?.serial || knownDevices[centerIndex]?.endpoint || knownDevices[centerIndex]?.pairingEndpoint || '';
    active = sessions.get(centerKey) || null;
    renderDevices();
    serviceNode.textContent = '设备已删除';
    await refreshDevices();
  } catch (error) {
    document.querySelector('#delete-device-error').textContent = error.message;
    button.disabled = false;
    button.textContent = '确认删除';
  }
});
addDeviceForm.addEventListener('submit', event => {
  event.preventDefault();
  const ip = addDeviceForm.elements.ip.value.trim().replace(/^\[|\]$/g, '');
  const connectPort = Number(addDeviceForm.elements.connectPort.value);
  const pairingPort = Number(addDeviceForm.elements.pairingPort.value);
  if (!validIPAddress(ip)) {
    addDeviceError.textContent = '请输入有效的设备 IP 地址';
    return;
  }
  if (![connectPort, pairingPort].every(port => Number.isInteger(port) && port >= 1 && port <= 65535)) {
    addDeviceError.textContent = '连接端口和配对端口必须是 1 到 65535 之间的整数';
    return;
  }
  manualConnectEndpoint = endpointForIP(ip, connectPort);
  pairingEndpoint = endpointForIP(ip, pairingPort);
  pairingAddress = ip;
  pairCode.value = '';
  pairError.textContent = '';
  pairDeviceHint.textContent = `设备 ${ip}：将使用配对端口 ${pairingPort} 配对，成功后连接端口 ${connectPort}。请输入手机显示的配对码。`;
  addDeviceDialog.close();
  pairDialog.showModal();
  pairCode.focus();
});
addDeviceConnectButton.addEventListener('click', async () => {
  const ip = addDeviceForm.elements.ip.value.trim().replace(/^\[|\]$/g, '');
  const connectPort = Number(addDeviceForm.elements.connectPort.value);
  if (!validIPAddress(ip)) {
    addDeviceError.textContent = '请输入有效的设备 IP 地址';
    return;
  }
  if (!Number.isInteger(connectPort) || connectPort < 1 || connectPort > 65535) {
    addDeviceError.textContent = '请输入 1 到 65535 之间的连接端口';
    return;
  }
  addDeviceConnectButton.disabled = true;
  addDeviceConnectButton.textContent = '正在连接…';
  addDeviceError.textContent = '';
  const endpoint = endpointForIP(ip, connectPort);
  try {
    const response = await fetch('/api/connect', {
      method: 'POST',
      headers: {'Content-Type':'application/json'},
      body: JSON.stringify({endpoint,address:ip})
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '连接设备失败');
    knownDevices = payload.devices || [];
    centerIndex = Math.max(0, knownDevices.findIndex(item => item.endpoint === payload.endpoint || item.serial === payload.endpoint));
    centerKey = knownDevices[centerIndex]?.serial || knownDevices[centerIndex]?.endpoint || '';
    addDeviceDialog.close();
    renderDevices();
    serviceNode.textContent = '已连接并保存已配对设备';
    setControlStatus('设备已连接并保存', 'ready');
  } catch (error) {
    addDeviceError.textContent = error.message;
  } finally {
    addDeviceConnectButton.disabled = false;
    addDeviceConnectButton.textContent = '已配对，连接并保存';
  }
});
window.addEventListener('resize', layoutCarousel);

document.querySelectorAll('[data-intent]').forEach(button => button.addEventListener('click', () => openSystemIntent(button.dataset.intent)));
document.querySelector('#files-open').addEventListener('click', () => { openFeatureDialog(fileDialog); loadPhoneFiles(''); });
document.querySelector('#transfer-open').addEventListener('click', () => {
  selectedTransferFiles = []; renderSelection('transfer-selection', selectedTransferFiles);
  document.querySelector('#transfer-error').textContent = '';
  openFeatureDialog(transferDialog);
});
const deviceStatusRow = document.querySelector('.device-status-row');
const mobileLayout = window.matchMedia('(max-width: 640px)');
function placeDeviceStatus() {
  if (mobileMoreDialog.open && mobileLayout.matches) {
    mobileStatusHost.append(deviceStatusRow);
  } else {
    document.querySelector('.control-toolbar').before(deviceStatusRow);
  }
  updateDockOverflow();
}
mobileMoreButton.addEventListener('click', () => {
  mobileMoreDialog.showModal();
  placeDeviceStatus();
});
mobileMoreDialog.addEventListener('close', placeDeviceStatus);
mobileLayout.addEventListener('change', placeDeviceStatus);
const mobileActionTargets = {
  fullscreen: fullscreenButton,
  settings: deviceSettingsButton,
  scan: scanButton,
  add: addDeviceButton,
  files: document.querySelector('#files-open'),
  transfer: document.querySelector('#transfer-open')
};
document.querySelectorAll('[data-mobile-action]').forEach(button => button.addEventListener('click', () => {
  mobileMoreDialog.close();
  mobileActionTargets[button.dataset.mobileAction]?.click();
}));
mobileSystemCommand.addEventListener('change', () => {
  const command = mobileSystemCommand.value;
  mobileSystemCommand.value = '';
  if (!command) return;
  mobileMoreDialog.close();
  systemCommand.value = command;
  systemCommand.dispatchEvent(new Event('change', {bubbles: true}));
});
document.querySelector('#install-open').addEventListener('click', () => {
  if (!installInProgress) {
    selectedAPK = null; renderSelection('install-selection', []);
    const status = document.querySelector('#install-error');
    status.className = 'dialog-error install-status';
    status.textContent = '';
  }
  openFeatureDialog(installDialog);
});
document.querySelectorAll('[data-close-dialog]').forEach(button => button.addEventListener('click', () => document.getElementById(button.dataset.closeDialog).close()));
document.querySelectorAll('[data-pick]').forEach(button => button.addEventListener('click', () => document.getElementById(button.dataset.pick).click()));
document.querySelector('#transfer-input').addEventListener('change', event => {
  selectedTransferFiles = Array.from(event.target.files || []);
  renderSelection('transfer-selection', selectedTransferFiles);
});
document.querySelector('#install-input').addEventListener('change', event => {
  selectedAPK = event.target.files?.[0] || null;
  renderSelection('install-selection', selectedAPK ? [selectedAPK] : []);
});
function configureDropZone(id, accept) {
  const zone = document.getElementById(id);
  zone.addEventListener('dragover', event => { event.preventDefault(); zone.classList.add('drag-over'); });
  zone.addEventListener('dragleave', () => zone.classList.remove('drag-over'));
  zone.addEventListener('drop', event => {
    event.preventDefault(); zone.classList.remove('drag-over');
    const files = Array.from(event.dataTransfer?.files || []).filter(accept);
    if (id === 'transfer-drop') { selectedTransferFiles = files; renderSelection('transfer-selection', files); }
    else { selectedAPK = files[0] || null; renderSelection('install-selection', selectedAPK ? [selectedAPK] : []); }
  });
}
configureDropZone('transfer-drop', () => true);
configureDropZone('install-drop', file => file.name.toLowerCase().endsWith('.apk'));
document.querySelector('#transfer-form').addEventListener('submit', submitTransfer);
document.querySelector('#install-form').addEventListener('submit', submitInstall);
emailForm.addEventListener('submit', async event => {
  event.preventDefault();
  document.querySelector('#email-error').textContent = '正在保存…';
  try { await saveEmailSettings(); document.querySelector('#email-error').textContent = '邮件配置已保存'; }
  catch (error) { document.querySelector('#email-error').textContent = error.message; }
});
document.querySelector('#email-test').addEventListener('click', async () => {
  const status = document.querySelector('#email-error');
  status.textContent = '正在测试 SMTP…';
  try {
    await saveEmailSettings();
    const serial = centerDeviceIdentifier();
    if (!serial) throw new Error('请先选择主设备并设置收件邮箱');
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/email-recipient/test`, {method:'POST'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '测试邮件发送失败');
    status.textContent = '测试邮件已发送';
  } catch (error) { status.textContent = error.message; }
});
document.querySelector('#save-email-recipient-button').addEventListener('click', saveEmailRecipient);
setInterval(() => refreshTelemetry(), 5000);
setInterval(() => refreshDevices(), 4000);

pairForm.addEventListener('submit', async event => {
  if (event.submitter?.value === 'cancel') return;
  event.preventDefault();
  if (!pairingEndpoint && !pairingAddress) { pairError.textContent = '请先输入设备 IP 和配对端口'; return; }
  const code = pairCode.value.trim();
  if (!/^\d{4,12}$/.test(code)) { pairError.textContent = '请输入手机上显示的数字配对码'; return; }
  const submit = document.querySelector('#pair-submit');
  submit.disabled = true;
  submit.textContent = '正在配对…';
  pairError.textContent = '';
  try {
    const request = {endpoint:pairingEndpoint,address:pairingAddress,code};
    if (manualConnectEndpoint) request.connectEndpoint = manualConnectEndpoint;
    const response = await fetch('/api/pair', {method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(request)});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '配对失败');
    knownDevices = payload.devices || [];
    pairDialog.close();
    centerIndex = Math.max(0, knownDevices.findIndex(item=>item.serial===payload.endpoint));
    centerKey = knownDevices[centerIndex]?.serial || '';
    renderDevices();
    if (scanDialog.open) renderScanResults();
    serviceNode.textContent = '配对成功 · 已保存到容器并自动连接';
  } catch (error) {
    pairError.textContent = /配对失败|连接失败|配对已成功/.test(error.message) ? error.message : `配对失败，请检查后重试：${error.message}`;
  } finally {
    submit.disabled = false;
    submit.textContent = '开始配对';
  }
});

async function waitForIceGathering(pc) {
  logInfo('ICE 候选收集状态', {state: pc.iceGatheringState});
  if (pc.iceGatheringState === 'complete') return;
  await new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      const error = new Error('WebRTC ICE 候选收集超时');
      logError('ICE 候选收集超时', {state: pc.iceGatheringState}, error);
      reject(error);
    }, 10000);
    pc.addEventListener('icegatheringstatechange', () => {
      logInfo('ICE 候选收集状态变化', {state: pc.iceGatheringState});
      if (pc.iceGatheringState === 'complete') { clearTimeout(timer); resolve(); }
    });
  });
}

async function startViewer(serial, {select = true} = {}) {
  const device = knownDevices.find(item => item.serial === serial);
  if (!device) return;
  const PeerConnection = requireWebRTC();
  if (!PeerConnection) return;
  let deviceAudioEnabled = false;
  if (sessions.has(serial) || startingSessions.has(serial)) {
    const index = knownDevices.indexOf(device);
    if (select && index !== centerIndex) selectCenter(index, false);
    return;
  }
  if (select) {
    centerIndex = knownDevices.indexOf(device);
    centerKey = device.serial;
    active = sessions.get(device.serial) || null;
    carouselDragOffset = 0;
  }
  startingSessions.add(serial);
  deviceDock.classList.remove('hidden');
  deviceDock.classList.remove('empty-dock');
  try {
    const settings = await loadDeviceSettings(serial);
    logInfo('已读取容器中的设备画质设置', {serial, ...settings});
    deviceAudioEnabled = Boolean(settings.audioEnabled);
  } catch (error) {
    logError('读取设备画质设置失败', {serial}, error);
    if (selectedSerial() === serial) setControlStatus(error.message, 'error');
    startingSessions.delete(serial);
    return;
  }
  logInfo('开始建立投屏会话', {serial, ...browserDiagnostics()});
  let pc;
  try {
    pc = new PeerConnection({bundlePolicy: 'max-bundle'});
  } catch (error) {
    logError('创建 RTCPeerConnection 失败', browserDiagnostics(), error);
    showWebRTCUnsupported(`RTCPeerConnection: ${error.message || 'initialization failed'}`);
    if (selectedSerial() === serial) setControlStatus(`浏览器无法创建 WebRTC 连接：${error.message}`, 'error');
    startingSessions.delete(serial);
    return;
  }
  const control = pc.createDataChannel('control', {ordered: true});
  const session = {serial, pc, control, controlReady: false, id: null, monitor: null, connectTimeout: null, videoReady: false, audioEnabled: deviceAudioEnabled};
  createSessionViewer(session);
  sessions.set(serial, session);
  startingSessions.delete(serial);
  renderDevices();
  if (active === session) setControlStatus('控制通道连接中');
  setupControlChannel(session);
  if (session.audioEnabled) activateAudioOutput(session);
  logInfo('RTCPeerConnection 已创建', {serial, connectionState: pc.connectionState, iceConnectionState: pc.iceConnectionState});
  pc.addTransceiver('video', {direction: 'recvonly'});
  pc.ondatachannel = event => {
    const channel = event.channel;
    if (channel.label !== 'audio') { channel.close(); return; }
    session.audioChannel = channel;
    channel.binaryType = 'arraybuffer';
    channel.onopen = () => activateAudioOutput(session);
    channel.onmessage = message => receiveAudioPacket(session, message.data);
    channel.onclose = () => setAudioEnableButton(session, false);
  };
  pc.ontrack = event => {
    logInfo('收到远端视频轨道', {serial, kind: event.track.kind, trackId: event.track.id, streamCount: event.streams.length});
    session.video.srcObject = event.streams[0] || new MediaStream([event.track]);
    session.video.play().catch(() => {});
    session.video.onloadedmetadata = () => updateVideoLayout(session);
    session.video.onloadeddata = () => {
      session.videoReady = true;
      session.overlay.classList.add('ready');
      if (session.connectTimeout) clearTimeout(session.connectTimeout);
      if (session.cardState) session.cardState.textContent = '实时投屏';
      if (active === session) {
        streamBadge.innerHTML = '<span class="green-dot"></span>实时投屏';
        resolutionNode.textContent = `${session.video.videoWidth} × ${session.video.videoHeight}`;
      }
      updateVideoLayout(session);
      logInfo('视频首帧已显示', {serial, width: session.video.videoWidth, height: session.video.videoHeight});
    };
  };
  pc.onconnectionstatechange = () => {
    logInfo('Peer 连接状态变化', {serial, state: pc.connectionState, iceState: pc.iceConnectionState});
    if (pc.connectionState === 'connected' && session.connectTimeout) {
      clearTimeout(session.connectTimeout);
      session.connectTimeout = null;
    }
    if (pc.connectionState === 'failed' || pc.connectionState === 'disconnected') showVideoError(session, 'WebRTC 连接中断，请检查局域网 UDP 端口');
  };
  pc.oniceconnectionstatechange = () => {
    logInfo('ICE 连接状态变化', {serial, state: pc.iceConnectionState, connectionState: pc.connectionState});
    if (pc.iceConnectionState === 'failed') {
      showVideoError(session, `ICE 媒体连接失败（${pc.iceConnectionState}）。请确认 ICE 地址对浏览器可达，并检查 UDP 40000–40127 端口。`);
    }
  };

  try {
    const offer = await pc.createOffer();
    logInfo('WebRTC offer 已创建', {serial, sdpLength: offer.sdp?.length || 0});
    await pc.setLocalDescription(offer);
    await waitForIceGathering(pc);
    const response = await fetch('/api/sessions', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({serial, offer: JSON.stringify(pc.localDescription)})
    });
    const payload = await response.json();
    if (!response.ok) {
      logError('服务端拒绝创建投屏会话', {serial, httpStatus: response.status, response: payload});
      throw new Error(payload.error || '无法启动投屏');
    }
    session.id = payload.id;
    logInfo('服务端已创建投屏会话', {serial, sessionId: session.id, answerLength: payload.answer?.length || 0});
    await pc.setRemoteDescription(JSON.parse(payload.answer));
    logInfo('WebRTC answer 已应用', {serial, sessionId: session.id});
    session.connectTimeout = setTimeout(() => {
      if (sessions.get(serial) === session && !session.video.videoWidth) {
        showVideoError(session, `等待 WebRTC 媒体连接超时（ICE：${pc.iceConnectionState}，Peer：${pc.connectionState}）。`);
      }
    }, 20000);
    session.monitor = setInterval(() => checkSession(session), 1000);
  } catch (error) {
    logError('投屏启动流程失败', {serial, sessionId: session.id, connectionState: pc.connectionState, iceConnectionState: pc.iceConnectionState}, error);
    showVideoError(session, error.message);
    if (session.id) fetch(`/api/sessions/${encodeURIComponent(session.id)}`, {method: 'DELETE'}).catch(() => {});
    pc.close();
    session.audioContext?.close().catch(() => {});
  }
}

async function checkSession(session) {
  if (sessions.get(session.serial) !== session || !session.id) return;
  try {
    const response = await fetch(`/api/sessions/${encodeURIComponent(session.id)}`, {cache: 'no-store'});
    if (!response.ok) throw new Error('投屏会话已结束');
    const state = await response.json();
    const stateKey = `${state.status}|${state.peerState}|${state.iceState}|${state.message}`;
    if (session.lastServerState !== stateKey) {
      logInfo('服务端投屏状态', {serial: session.serial, sessionId: session.id, ...state});
      session.lastServerState = stateKey;
    }
    session.lastPollError = '';
    if (state.status === 'error') showVideoError(session, state.message || '手机无法输出视频流');
    else if (state.iceState === 'failed' || state.peerState === 'failed') showVideoError(session, `服务端媒体连接失败（ICE：${state.iceState}，Peer：${state.peerState}）。`);
    else if (state.status === 'streaming' && !session.lastError && !session.videoReady && session.cardState) session.cardState.textContent = '等待首帧';
  } catch (error) {
    if (session.lastPollError !== error.message) {
      logError('查询投屏会话状态失败', {serial: session.serial, sessionId: session.id}, error);
      session.lastPollError = error.message;
    }
    showVideoError(session, error.message);
  }
}

function showVideoError(session, message) {
  const isNewError = session.lastError !== message;
  if (isNewError) {
    logError('投屏错误', {
      serial: session.serial,
      sessionId: session.id,
      message,
      connectionState: session.pc.connectionState,
      iceConnectionState: session.pc.iceConnectionState,
      ...browserDiagnostics()
    });
    session.lastError = message;
  }
  if (session.connectTimeout) {
    clearTimeout(session.connectTimeout);
    session.connectTimeout = null;
  }
  session.overlay.className = 'session-overlay failed';
  session.overlay.querySelector('.session-message').textContent = message;
  if (session.cardState) session.cardState.textContent = '投屏异常';
  if (active === session) {
    streamBadge.className = 'stream-badge error';
    streamBadge.innerHTML = '<span class="green-dot"></span>投屏异常';
    if (isNewError) setControlStatus('投屏异常', 'error');
  }
}

async function stopViewer(serial = active?.serial) {
  const session = sessions.get(serial);
  if (!session) return;
  sessions.delete(serial);
  if (active === session) active = null;
  if (session.monitor) clearInterval(session.monitor);
  if (session.connectTimeout) clearTimeout(session.connectTimeout);
  session.pc.close();
  session.audioContext?.close().catch(() => {});
  if (session.id) {
    try { await fetch(`/api/sessions/${encodeURIComponent(session.id)}`, {method: 'DELETE'}); } catch (_) {}
  }
  session.video.srcObject = null;
  session.viewer.remove();
  activePointers.clear();
  if (!active) {
    setControlStatus('控制通道已关闭');
    streamBadge.className = 'stream-badge';
    streamBadge.innerHTML = '<i class="green-dot"></i>未投屏';
    resolutionNode.textContent = '等待视频流';
  }
  renderDevices();
}

const activePointers = new Set();

function setupSessionInput(session) {
  const stage = session.viewer;
  stage.addEventListener('pointerdown', event => {
    event.stopPropagation();
    if (active !== session) {
      const index = knownDevices.findIndex(device => device.serial === session.serial);
      if (index >= 0) selectCenter(index, false);
      return;
    }
    if (!session.controlReady || !session.video.videoWidth) return;
    stage.focus({preventScroll: true});
    if (event.pointerType === 'mouse' && event.button === 2) {
      event.preventDefault();
      pressAndroidKey(4, 0, session);
      return;
    }
    if (event.pointerType === 'mouse' && event.button === 1) {
      event.preventDefault();
      pressAndroidKey(3, 0, session);
      return;
    }
    if (event.pointerType === 'mouse' && event.button !== 0) return;
    event.preventDefault();
    activePointers.add(event.pointerId);
    stage.setPointerCapture(event.pointerId);
    sendPointer(event, 0, session);
  });

  stage.addEventListener('pointermove', event => {
    event.stopPropagation();
    if (!activePointers.has(event.pointerId) || active !== session) return;
    event.preventDefault();
    sendPointer(event, 2, session);
  });

  const finishPointer = (event, action) => {
    event.stopPropagation();
    if (!activePointers.delete(event.pointerId)) return;
    event.preventDefault();
    sendPointer(event, action, session);
    if (stage.hasPointerCapture(event.pointerId)) stage.releasePointerCapture(event.pointerId);
  };
  stage.addEventListener('pointerup', event => finishPointer(event, 1));
  stage.addEventListener('pointercancel', event => finishPointer(event, 3));
  stage.addEventListener('click', event => event.stopPropagation());
  stage.addEventListener('dblclick', event => event.stopPropagation());
  stage.addEventListener('contextmenu', event => {
    event.preventDefault();
    event.stopPropagation();
  });
  stage.addEventListener('wheel', event => {
    event.stopPropagation();
    if (active !== session || !session.controlReady || !session.video.videoWidth) return;
    event.preventDefault();
    const position = pointerPosition(event, session);
    const rotated = Boolean(session.video.closest('.device-card.phone-rotate-video'));
    sendControl({
      type: 'scroll', x: position.x, y: position.y,
      hScroll: Math.max(-3, Math.min(3, -(rotated ? event.deltaY : event.deltaX) / 100)),
      vScroll: Math.max(-3, Math.min(3, (rotated ? event.deltaX : -event.deltaY) / 100))
    }, true, session);
  }, {passive: false});
  stage.addEventListener('keydown', event => {
    if (active !== session || !session.controlReady) return;
    if ((event.ctrlKey || event.metaKey) && event.code === 'KeyV') {
      event.preventDefault();
      pasteBrowserClipboard();
      return;
    }
    if ((event.ctrlKey || event.metaKey) && (event.code === 'KeyC' || event.code === 'KeyX')) {
      event.preventDefault();
      sendControl({type: 'get-clipboard', copyKey: event.code === 'KeyC' ? 1 : 2}, false, session);
      return;
    }
    const keycode = androidKeycodes[event.code];
    if (keycode === undefined) return;
    event.preventDefault();
    sendControl({type: 'key', action: 0, keycode, repeat: event.repeat ? 1 : 0, metaState: androidMetaState(event)}, false, session);
  });
  stage.addEventListener('keyup', event => {
    const keycode = androidKeycodes[event.code];
    if (active !== session || !session.controlReady || keycode === undefined) return;
    event.preventDefault();
    sendControl({type: 'key', action: 1, keycode, repeat: 0, metaState: androidMetaState(event)}, false, session);
  });
  session.video.addEventListener('resize', () => updateVideoLayout(session));
}

document.querySelectorAll('[data-keycode]').forEach(button => button.addEventListener('click', () => {
  pressAndroidKey(Number(button.dataset.keycode));
}));

document.querySelector('#rotate-button').addEventListener('click', () => {
  const session = active;
  if (!session || !sendControl({type: 'command', command: 'rotate'})) return;
  setControlStatus('正在旋转', 'ready');
  setTimeout(() => {
    if (active === session && session.controlReady) setControlStatus('可操作', 'ready');
  }, 3000);
});

async function restartSharedCapture(serial) {
  setControlStatus('正在重建视频', 'ready');
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/stream/restart`, {method: 'POST'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '重建视频失败');
  } catch (error) {
    logError('重建视频失败', {serial}, error);
    setControlStatus(error.message, 'error');
  }
}

systemCommand.addEventListener('change', async () => {
  const command = systemCommand.value;
  systemCommand.value = '';
  if (!command) return;
  if (command.startsWith('key:')) {
    pressAndroidKey(Number(command.slice(4)));
  } else if (command === 'reset-video') {
    const serial = active?.serial;
    if (!serial) return;
    await restartSharedCapture(serial);
  } else {
    sendControl({type: 'command', command});
  }
});
document.querySelector('#screen-on-button').addEventListener('click', () => {
  sendControl({type: 'command', command: 'screen-on'});
});

document.querySelector('#stop-button').addEventListener('click', () => stopViewer(active?.serial));
fullscreenButton.addEventListener('click', openDeviceFullscreen);
document.querySelector('#fullscreen-close-button').addEventListener('click', closeDeviceFullscreen);
fullscreenDialog.addEventListener('cancel', event => {
  event.preventDefault();
  closeDeviceFullscreen();
});
fullscreenDialog.addEventListener('close', restoreDeviceFullscreenPreview);
document.addEventListener('fullscreenchange', () => {
  if (fullscreenCardState && fullscreenDialog.open && document.fullscreenElement !== fullscreenDialog) {
    closeDeviceFullscreen();
  }
});
fullscreenPreviewHost.addEventListener('click', event => {
  const action = event.target.closest('[data-action]')?.dataset.action;
  const state = fullscreenCardState;
  if (!action || !state) return;
  closeDeviceFullscreen();
  if (action === 'pair') openPairDialog(state.device);
  else if (action === 'view') startViewerAfterWake(state.device.serial);
  else if (action === 'connect') connectPairedDevice(state.device, event.target.closest('[data-action="connect"]'));
});
saveSettingsButton.addEventListener('click', saveDeviceSettings);
deviceAudioInput.addEventListener('change', () => {
  if (selectedSerial()) saveDeviceSettings();
});
saveConcurrencyButton.addEventListener('click', saveConcurrencyLimit);
window.addEventListener('resize', () => {
  for (const session of sessions.values()) updateVideoLayout(session);
  updateFullscreenPreviewLayout();
});
const dockResizeObserver = new ResizeObserver(() => {
  if (carouselObjects.length) requestAnimationFrame(layoutCarousel);
});
dockResizeObserver.observe(deviceDock);
window.addEventListener('beforeunload', () => {
  for (const session of sessions.values()) {
    if (session.id) navigator.sendBeacon(`/api/sessions/${encodeURIComponent(session.id)}/close`, new Blob());
  }
});

logInfo('页面启动，浏览器能力诊断', browserDiagnostics());
layoutCarousel();
refreshDevices();
loadConcurrencyLimit();
setInterval(refreshDevices, 2500);
