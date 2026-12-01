import * as THREE from 'three';
import {CSS3DObject, CSS3DRenderer} from 'three/addons/renderers/CSS3DRenderer.js';

const galleryViewport = document.querySelector('#gallery-viewport');
const galleryRoot = document.querySelector('#gallery-root');
const galleryEmpty = document.querySelector('#gallery-empty');
const scanButton = document.querySelector('#scan-button');
const serviceNode = document.querySelector('#service-status');
const deviceDock = document.querySelector('#device-dock');
const pairDialog = document.querySelector('#pair-dialog');
const pairForm = document.querySelector('#pair-form');
const pairCode = document.querySelector('#pair-code');
const pairError = document.querySelector('#pair-error');
const pairDeviceHint = document.querySelector('#pair-device-hint');
const video = document.querySelector('#screen-video');
const screenStage = document.querySelector('.screen-stage');
const overlay = document.querySelector('#video-overlay');
const overlayMessage = document.querySelector('#video-message');
const streamBadge = document.querySelector('#stream-badge');
const currentName = document.querySelector('#viewer-device-name');
const resolutionNode = document.querySelector('#stream-resolution');
const maxSizeInput = document.querySelector('#setting-max-size');
const bitrateInput = document.querySelector('#setting-bitrate');
const maxFpsInput = document.querySelector('#setting-max-fps');
const saveSettingsButton = document.querySelector('#save-settings-button');
const settingsStatus = document.querySelector('#settings-status');
const controlStatus = document.querySelector('#control-status');
const controlText = document.querySelector('#control-text');
const appPackage = document.querySelector('#app-package');
const systemCommand = document.querySelector('#system-command');
const emailDialog = document.querySelector('#email-dialog');
const emailForm = document.querySelector('#email-form');
const fileDialog = document.querySelector('#file-dialog');
const transferDialog = document.querySelector('#transfer-dialog');
const installDialog = document.querySelector('#install-dialog');
let fileDialogPath = '';
let selectedTransferFiles = [];
let selectedAPK = null;
let telemetryBusy = false;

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

let active = null;
let knownDevices = [];
let centerIndex = 0;
let centerKey = '';
let pairingEndpoint = '';
let isRefreshing = false;
let lastDeviceError = '';
let lastDeviceState = '';
let isScanning = false;
let carouselScene = new THREE.Scene();
let carouselCamera = new THREE.PerspectiveCamera(35, 1, 1, 5000);
let carouselRenderer = new CSS3DRenderer();
let carouselObjects = [];
let carouselDragging = false;
let carouselStartX = 0;
let carouselStartIndex = 0;
let carouselDragOffset = 0;
let carouselMoved = false;

carouselRenderer.domElement.className = 'css3d-renderer';
galleryRoot.appendChild(carouselRenderer.domElement);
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
  console.info(`[EasyPhone] ${event}`, details);
}

function logError(event, details = {}, error = undefined) {
  console.error(`[EasyPhone] ${event}`, details, error || '');
}

function resetVideoLayout() {
  screenStage.style.removeProperty('width');
  screenStage.style.removeProperty('aspect-ratio');
  screenStage.style.removeProperty('max-height');
}

function updateVideoLayout() {
  const width = video.videoWidth;
  const height = video.videoHeight;
  if (width && height) {
    resolutionNode.textContent = `${width} × ${height}`;
    updateStreamingCardAspect();
  }
}

function updateStreamingCardAspect() {
  if (!active || !video.videoWidth || !video.videoHeight) return;
  const object = carouselObjects.find(item => item.userData.card.serial === active.serial);
  if (!object) return;
  const cardHeight = object.element.offsetHeight || 540;
  const maximum = galleryViewport.clientWidth * (galleryViewport.clientWidth < 640 ? 0.88 : 0.72);
  const width = Math.max(120, Math.min(maximum, cardHeight * video.videoWidth / video.videoHeight));
  object.element.style.width = `${Math.round(width)}px`;
  layoutCarousel();
}

function setSettingsStatus(message, failed = false) {
  settingsStatus.textContent = message;
  settingsStatus.classList.toggle('error', failed);
}

function setControlStatus(message, state = '') {
  controlStatus.textContent = message;
  controlStatus.className = `control-status ${state}`.trim();
  screenStage.classList.toggle('control-ready', state === 'ready');
}

function sendControl(message, transient = false) {
  const channel = active?.control;
  if (!active?.controlReady || !channel || channel.readyState !== 'open') {
    if (!transient) setControlStatus('控制通道未就绪', 'error');
    return false;
  }
  if (transient && channel.bufferedAmount > 256 * 1024) return false;
  channel.send(JSON.stringify(message));
  return true;
}

function pressAndroidKey(keycode, metaState = 0) {
  sendControl({type: 'key', action: 0, keycode, repeat: 0, metaState});
  sendControl({type: 'key', action: 1, keycode, repeat: 0, metaState});
}

function pointerPosition(event) {
  const rect = video.getBoundingClientRect();
  return {
    x: Math.max(0, Math.min(1, (event.clientX - rect.left) / rect.width)),
    y: Math.max(0, Math.min(1, (event.clientY - rect.top) / rect.height))
  };
}

function sendPointer(event, action) {
  const position = pointerPosition(event);
  const pressure = action === 1 || action === 3 ? 0 : (event.pressure || 1);
  return sendControl({
    type: 'touch', action, pointerId: event.pointerId,
    x: position.x, y: position.y, pressure
  }, action === 2);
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
    controlText.value = text;
    sendControl({type: 'set-clipboard', text, paste: true});
    setControlStatus('已粘贴到手机', 'ready');
  } catch (error) {
    setControlStatus('浏览器剪贴板不可用', 'error');
    logError('读取浏览器剪贴板失败', {}, error);
  }
}

function setupControlChannel(session) {
  const channel = session.control;
  channel.onopen = () => setControlStatus('等待手机控制器');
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
    } else if (message.type === 'clipboard') {
      controlText.value = message.text || '';
      try { await navigator.clipboard.writeText(controlText.value); } catch (_) {}
      setControlStatus('已读取手机剪贴板', 'ready');
    } else if (message.type === 'error') {
      setControlStatus(message.message || '操作失败', 'error');
      logError('手机控制操作失败', {serial: session.serial, message: message.message});
    }
  };
}

async function loadDeviceSettings(serial) {
  setSettingsStatus('读取中');
  saveSettingsButton.disabled = true;
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/settings`, {cache: 'no-store'});
    const settings = await response.json();
    if (!response.ok) throw new Error(settings.error || '无法读取画质设置');
    maxSizeInput.value = String(settings.maxSize);
    bitrateInput.value = String(settings.bitrate / 1_000_000);
    maxFpsInput.value = String(settings.maxFps);
    setSettingsStatus('容器已同步');
    return settings;
  } finally {
    saveSettingsButton.disabled = false;
  }
}

async function saveDeviceSettings() {
  const serial = knownDevices[centerIndex]?.serial;
  if (!serial) return;
  const bitrateMbps = Number(bitrateInput.value);
  const settings = {
    maxSize: Number(maxSizeInput.value),
    bitrate: Math.round(bitrateMbps * 1_000_000),
    maxFps: Number(maxFpsInput.value)
  };
  if (!Number.isFinite(bitrateMbps) || bitrateMbps < 0.5 || bitrateMbps > 50) {
    setSettingsStatus('码率范围 0.5–50', true);
    bitrateInput.focus();
    return;
  }

  saveSettingsButton.disabled = true;
  setSettingsStatus('保存中');
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/settings`, {
      method: 'PUT',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(settings)
    });
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '无法保存画质设置');
    logInfo('设备画质设置已保存到容器', {serial, ...payload});
    setSettingsStatus('已保存');
    if (active?.serial === serial) {
      await stopViewer();
      await startViewer(serial);
    } else {
      setSettingsStatus('已保存到容器');
      renderDevices();
    }
  } catch (error) {
    logError('保存设备画质设置失败', {serial, settings}, error);
    setSettingsStatus(error.message, true);
  } finally {
    saveSettingsButton.disabled = false;
  }
}

function phoneIcon() {
  return '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="6.5" y="2.5" width="11" height="19" rx="2.2" stroke="currentColor" stroke-width="1.5"/><path d="M10 5h4M10.5 18.5h3" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></svg>';
}

function esc(value) {
  return String(value || '').replace(/[&<>"']/g, char => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[char]));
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
    const currentKey = JSON.stringify(knownDevices.map(({serial,state,endpoint,pairingEndpoint,paired,name})=>[serial,state,endpoint,pairingEndpoint,paired,name]));
    knownDevices = nextDevices;
    lastDeviceError = '';
    if (nextKey !== currentKey) {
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
  const previous = carouselObjects;
  carouselObjects = [];
  for (const object of previous) {
    carouselScene.remove(object);
    object.element.remove();
  }
  galleryEmpty.classList.toggle('visible', knownDevices.length === 0);
  if (knownDevices.length === 0) {
    deviceDock.classList.remove('hidden');
    deviceDock.classList.add('empty-dock');
    currentName.textContent = '未选择设备';
    return;
  }
  deviceDock.classList.remove('empty-dock');
  centerIndex = Math.max(0, Math.min(centerIndex, knownDevices.length - 1));
  if (centerKey) {
    const index = knownDevices.findIndex(device => device.serial === centerKey || device.endpoint === centerKey || device.pairingEndpoint === centerKey);
    if (index >= 0) centerIndex = index;
  }
  const selected = knownDevices[centerIndex];
  if (!selected?.serial || !['device', 'streaming'].includes(selected.state)) {
    for (const id of ['status-cpu','status-memory','status-battery','status-wifi','status-mobile','status-sim','status-latency']) setStatusValue(id, selected ? '离线' : '不可用');
  }
  knownDevices.forEach((device, index) => {
    const element = document.createElement('article');
    const connected = ['device', 'streaming'].includes(device.state) && !!device.serial;
    const isViewing = active?.serial === device.serial;
    const title = device.model || device.name || device.product || device.serial || device.endpoint || device.pairingEndpoint || 'Android 设备';
    const connectedText = device.state === 'streaming' ? '实时投屏' : connected ? '已连接' : device.paired ? '已配对 · 等待连接' : '发现新设备';
    element.className = `device-card${index === centerIndex ? ' center-card' : ''}${isViewing ? ' streaming-card' : ''}`;
    let previewContent;
    if (!device.paired) {
      previewContent = '<button type="button" class="pair-card-action" data-action="pair"><span>＋</span><small>配对</small></button>';
    } else if (isViewing) {
      previewContent = '';
    } else if (connected) {
      previewContent = '<button type="button" class="view-card-action" data-action="view"><span>▶</span><strong>查看</strong></button>';
    } else {
      previewContent = '<div class="card-waiting"><span class="card-phone-glyph">▯</span><strong>等待设备连接</strong></div>';
    }
    element.innerHTML = `<div class="card-topline"><div class="card-title-wrap"><div class="card-name">${esc(title)}</div><div class="card-address">${esc(device.endpoint || device.pairingEndpoint || device.serial || '')}</div></div><span class="card-state">${device.paired ? '<i class="green-dot"></i>' : ''}${connectedText}</span></div><div class="card-preview" data-preview="${index}">${previewContent}<span class="card-preview-note">${device.paired ? 'ANDROID DEVICE' : 'WIRELESS DEBUGGING'}</span></div>`;
    const object = new CSS3DObject(element);
    object.userData = {index, card: device};
    carouselScene.add(object);
    carouselObjects.push(object);
    element.addEventListener('click', event => {
      if (carouselMoved) return;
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
      selectCenter(index, false);
    });
  });
  if (active) {
    const previewIndex = knownDevices.findIndex(device => device.serial === active.serial);
    const preview = carouselObjects[previewIndex]?.element.querySelector(`[data-preview="${previewIndex}"]`);
    if (preview) {
      screenStage.classList.remove('hidden');
      preview.replaceChildren(screenStage);
      updateStreamingCardAspect();
    }
  }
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

function layoutCarousel() {
  if (!carouselObjects.length) { carouselRenderer.render(carouselScene, carouselCamera); return; }
  const width = galleryViewport.clientWidth;
  const height = galleryViewport.clientHeight;
  const viewportRect = galleryViewport.getBoundingClientRect();
  const dockRect = deviceDock.getBoundingClientRect();
  const availableBottom = dockRect.height ? Math.min(viewportRect.bottom, dockRect.top) : viewportRect.bottom;
  const availableHeight = Math.max(1, availableBottom - viewportRect.top);
  const cardHeight = Math.round(availableHeight * 0.7);
  carouselRenderer.setSize(width, height);
  carouselCamera.aspect = width / Math.max(1, height);
  const verticalFOV = THREE.MathUtils.degToRad(carouselCamera.fov);
  carouselCamera.position.z = height / (2 * Math.tan(verticalFOV / 2));
  carouselCamera.updateProjectionMatrix();
  const spread = Math.min(width < 640 ? 290 : 400, Math.max(230, width * 0.3));
  carouselObjects.forEach((object, index) => {
    const offset = index - centerIndex + carouselDragOffset;
    const magnitude = Math.abs(offset);
    object.element.style.height = `${cardHeight}px`;
    if (object.element.classList.contains('streaming-card') && video.videoWidth && video.videoHeight) {
      const maximum = width * (width < 640 ? 0.88 : 0.72);
      object.element.style.width = `${Math.max(120, Math.min(maximum, cardHeight * video.videoWidth / video.videoHeight))}px`;
    } else {
      object.element.style.width = `${Math.round(cardHeight * 420 / 620)}px`;
    }
    // At the center rotation is exactly zero; every card turns continuously
    // with the drag and side cards face inward toward the center.
    object.rotation.set(0, -Math.atan(offset * 1.2), 0);
    const scale = magnitude === 0 ? 1 : magnitude === 1 ? 0.9 : Math.max(0.66, 0.82 - (magnitude - 2) * 0.07);
    object.scale.setScalar(scale);
    object.position.set(offset * spread, 0, -magnitude * 36);
    object.element.classList.toggle('center-card', index === centerIndex);
    object.element.style.pointerEvents = magnitude <= 2 ? 'auto' : 'none';
  });
  carouselRenderer.render(carouselScene, carouselCamera);
  const centerObject = carouselObjects[centerIndex];
  const centerHeight = centerObject?.element.getBoundingClientRect().height || 0;
  const targetBottom = viewportRect.top + (availableBottom - viewportRect.top + centerHeight) / 2;
  let corrected = false;
  carouselObjects.forEach(object => {
    const rect = object.element.getBoundingClientRect();
    if (!rect.height) return;
    const perspectiveScale = carouselCamera.position.z / (carouselCamera.position.z - object.position.z);
    const correction = (rect.bottom - targetBottom) / perspectiveScale;
    if (Math.abs(correction) > 0.1) {
      object.position.y += correction;
      corrected = true;
    }
  });
  if (corrected) carouselRenderer.render(carouselScene, carouselCamera);
}

function selectCenter(index, view) {
  if (index < 0 || index >= knownDevices.length) return;
  const next = knownDevices[index];
  const changed = centerKey !== (next.serial || next.endpoint || next.pairingEndpoint);
  centerIndex = index;
  carouselDragOffset = 0;
  centerKey = next.serial || next.endpoint || next.pairingEndpoint;
  if (changed && active && active.serial !== next.serial) stopViewer();
  renderDevices();
  if (next.paired) {
    deviceDock.classList.remove('hidden');
    setDockDevice(next);
  }
  if (view && next.serial && ['device','streaming'].includes(next.state)) startViewer(next.serial);
}

async function setDockDevice(device) {
  currentName.textContent = device.model || device.name || device.serial || device.endpoint || 'Android 手机';
  setSettingsStatus(device.serial ? '正在读取设备参数' : '等待设备连接');
  saveSettingsButton.disabled = !device.serial;
  if (!device.serial || !['device','streaming'].includes(device.state)) {
    for (const id of ['status-cpu','status-memory','status-battery','status-wifi','status-mobile','status-sim','status-latency']) setStatusValue(id, '不可用');
    return;
  }
  try {
    await loadDeviceSettings(device.serial);
    await refreshTelemetry(device.serial);
  } catch (error) {
    setSettingsStatus(error.message, true);
  } finally {
    requestAnimationFrame(layoutCarousel);
  }
}

function selectedSerial() {
  const device = knownDevices[centerIndex];
  return device && ['device', 'streaming'].includes(device.state) ? device.serial : '';
}

async function refreshTelemetry(serial = selectedSerial()) {
  if (!serial || telemetryBusy || knownDevices[centerIndex]?.serial !== serial) return;
  telemetryBusy = true;
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/status`, {cache:'no-store'});
    const status = await response.json();
    if (!response.ok) throw new Error(status.error || '读取手机状态失败');
    setStatusValue('status-cpu', status.cpuPercent == null ? '不可用' : `${status.cpuPercent}%`);
    setStatusValue('status-memory', status.memoryPercent == null ? '不可用' : `${status.memoryPercent}%`);
    setStatusValue('status-battery', status.batteryPercent == null ? '不可用' : `${status.batteryPercent}%${status.charging ? ' · 充电' : ''}`);
    setStatusValue('status-wifi', status.wifi || '不可用');
    setStatusValue('status-mobile', status.mobileData || '不可用');
    setStatusValue('status-sim', status.sim || '不可用');
    const latency = await readWebRTCLatency(serial);
    setStatusValue('status-latency', latency == null ? '未投屏' : `${latency} ms RTT`);
  } catch (error) {
    for (const id of ['status-cpu','status-memory','status-battery','status-wifi','status-mobile','status-sim']) setStatusValue(id, '不可用');
    setStatusValue('status-latency', active?.serial === serial ? '读取失败' : '未投屏');
  } finally {
    telemetryBusy = false;
  }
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
      up.className = 'file-entry directory-entry';
      up.textContent = '📁 ..';
      up.addEventListener('click', () => loadPhoneFiles(nextPath.split('/').slice(0, -1).join('/')));
      list.appendChild(up);
    }
    entries.sort((a,b) => Number(b.isDir)-Number(a.isDir) || a.name.localeCompare(b.name));
    for (const entry of entries) {
      const row = document.createElement('div');
      row.className = 'file-entry';
      const name = document.createElement(entry.isDir ? 'button' : 'span');
      name.className = entry.isDir ? 'file-name directory-entry' : 'file-name';
      name.textContent = `${entry.isDir ? '📁' : '📄'} ${entry.name}`;
      if (entry.isDir) name.addEventListener('click', () => loadPhoneFiles([nextPath, entry.name].filter(Boolean).join('/')));
      const meta = document.createElement('small');
      meta.textContent = entry.isDir ? '文件夹' : formatBytes(entry.size);
      row.append(name, meta);
      if (!entry.isDir) {
        const download = document.createElement('a');
        const downloadPath = [nextPath, entry.name].filter(Boolean).join('/');
        download.href = `/api/devices/${encodeURIComponent(serial)}/files/download?${new URLSearchParams({path:downloadPath})}`;
        download.className = 'download-file';
        download.textContent = '下载';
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
    const response = await fetch(`/api/devices/${encodeURIComponent(serial)}/files/upload?path=Downloads%2FEasyPhoneShare`, {method:'POST',body:form});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '文件传输失败');
    error.textContent = `已传输 ${payload.transferred.length} 个文件`;
  } catch (err) { error.textContent = err.message; }
}

async function submitInstall(event) {
  event.preventDefault();
  const error = document.querySelector('#install-error');
  if (!selectedAPK) { error.textContent = '请选择 APK 文件'; return; }
  if (!selectedAPK.name.toLowerCase().endsWith('.apk')) { error.textContent = '只支持 APK 文件'; return; }
  const form = new FormData(); form.append('file', selectedAPK, selectedAPK.name);
  error.textContent = '正在校验并安装…';
  try {
    const response = await fetch(`/api/devices/${encodeURIComponent(selectedSerial())}/install`, {method:'POST',body:form});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '安装失败');
    error.textContent = `${payload.filename} 安装成功`;
  } catch (err) { error.textContent = err.message; }
}

function emailFormData() {
  const form = new FormData(emailForm);
  return Object.fromEntries(['host','port','tlsMode','username','password','from','to','notifyCall','notifySMS','notifyOffline'].map(key => [key, key.startsWith('notify') ? form.has(key) : key === 'port' ? Number(form.get(key)) : (form.get(key) || '')]));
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
  for (const key of ['host','port','tlsMode','username','from','to','notifyCall','notifySMS','notifyOffline']) {
    const input = emailForm.elements[key];
    if (input.type === 'checkbox') input.checked = !!payload[key]; else input.value = payload[key] ?? '';
  }
  emailForm.elements.password.value = '';
  emailForm.elements.password.placeholder = payload.passwordSet ? '已保存；留空则保留现有密码' : 'SMTP 密码';
}

async function scanDevices() {
  if (isScanning) return;
  isScanning = true;
  scanButton.disabled = true;
  serviceNode.textContent = '正在扫描 Android 无线调试设备…';
  try {
    const response = await fetch('/api/scan', {method:'POST', cache:'no-store'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '局域网扫描失败');
    knownDevices = payload.devices || [];
    const activeIndex = active ? knownDevices.findIndex(item => item.serial === active.serial) : -1;
    centerIndex = activeIndex >= 0 ? activeIndex : Math.max(0, knownDevices.findIndex(item => item.paired));
    centerKey = knownDevices[centerIndex]?.serial || knownDevices[centerIndex]?.endpoint || knownDevices[centerIndex]?.pairingEndpoint || '';
    renderDevices();
    serviceNode.textContent = `扫描完成 · 发现 ${knownDevices.length} 台设备`;
  } catch (error) {
    serviceNode.textContent = error.message;
  } finally {
    scanButton.disabled = false;
    isScanning = false;
  }
}

function openPairDialog(device) {
  pairingEndpoint = device.pairingEndpoint;
  pairCode.value = '';
  pairError.textContent = '';
  pairDeviceHint.textContent = `正在配对 ${device.name || endpointLabel(device.pairingEndpoint)}。请在手机无线调试页面开启配对码并输入。`;
  pairDialog.showModal();
  pairCode.focus();
}

function endpointLabel(endpoint='') { return endpoint.split(':')[0] || 'Android 设备'; }

galleryViewport.addEventListener('pointerdown', event => {
  if (event.target.closest('button,input,select,.streaming-card')) return;
  carouselDragging = true;
  carouselMoved = false;
  carouselStartX = event.clientX;
  carouselStartIndex = centerIndex;
  galleryViewport.classList.add('dragging');
  galleryViewport.setPointerCapture(event.pointerId);
});

galleryViewport.addEventListener('pointermove', event => {
  if (!carouselDragging) return;
  const delta = event.clientX - carouselStartX;
  if (Math.abs(delta) > 7) carouselMoved = true;
  carouselDragOffset = delta / Math.min(galleryViewport.clientWidth < 640 ? 290 : 400, Math.max(230, galleryViewport.clientWidth * 0.3));
  layoutCarousel();
});

function finishCarouselDrag(event) {
  if (!carouselDragging) return;
  carouselDragging = false;
  galleryViewport.classList.remove('dragging');
  const delta = event.clientX - carouselStartX;
  if (carouselMoved && knownDevices.length) {
    const spread = Math.min(galleryViewport.clientWidth < 640 ? 290 : 400, Math.max(230, galleryViewport.clientWidth * 0.3));
    centerIndex = Math.max(0, Math.min(knownDevices.length - 1, carouselStartIndex - Math.round(delta / spread)));
    const device = knownDevices[centerIndex];
    centerKey = device?.serial || device?.endpoint || device?.pairingEndpoint || '';
    carouselDragOffset = 0;
    renderDevices();
    if (device?.paired) {
      deviceDock.classList.remove('hidden');
      setDockDevice(device);
    } else deviceDock.classList.add('hidden');
  } else {
    carouselDragOffset = 0;
    layoutCarousel();
  }
  if (galleryViewport.hasPointerCapture(event.pointerId)) galleryViewport.releasePointerCapture(event.pointerId);
}

galleryViewport.addEventListener('pointerup', finishCarouselDrag);
galleryViewport.addEventListener('pointercancel', finishCarouselDrag);
galleryViewport.addEventListener('wheel', event => {
  if (Math.abs(event.deltaX) > Math.abs(event.deltaY) || event.shiftKey) {
    event.preventDefault();
    const delta = event.shiftKey ? event.deltaY : event.deltaX;
    if (Math.abs(delta) > 12) {
      const nextIndex = Math.max(0, Math.min(knownDevices.length - 1, centerIndex + Math.sign(delta)));
      if (nextIndex !== centerIndex) selectCenter(nextIndex, false);
    }
  }
}, {passive:false});

galleryViewport.addEventListener('keydown', event => {
  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
  event.preventDefault();
  selectCenter(centerIndex + (event.key === 'ArrowRight' ? 1 : -1), false);
});

galleryViewport.tabIndex = 0;
scanButton.addEventListener('click', scanDevices);
window.addEventListener('resize', layoutCarousel);

document.querySelectorAll('[data-intent]').forEach(button => button.addEventListener('click', () => openSystemIntent(button.dataset.intent)));
document.querySelector('#email-open').addEventListener('click', async () => {
  try { await loadEmailSettings(); emailDialog.showModal(); }
  catch (error) { setControlStatus(error.message, 'error'); }
});
document.querySelector('#files-open').addEventListener('click', () => { openFeatureDialog(fileDialog); loadPhoneFiles(''); });
document.querySelector('#transfer-open').addEventListener('click', () => {
  selectedTransferFiles = []; renderSelection('transfer-selection', selectedTransferFiles);
  document.querySelector('#transfer-error').textContent = '';
  openFeatureDialog(transferDialog);
});
document.querySelector('#install-open').addEventListener('click', () => {
  selectedAPK = null; renderSelection('install-selection', []);
  document.querySelector('#install-error').textContent = '';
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
    const response = await fetch('/api/notifications/email/test', {method:'POST'});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '测试邮件发送失败');
    status.textContent = '测试邮件已发送';
  } catch (error) { status.textContent = error.message; }
});
setInterval(() => refreshTelemetry(), 5000);

pairForm.addEventListener('submit', async event => {
  if (event.submitter?.value === 'cancel') return;
  event.preventDefault();
  if (!pairingEndpoint) { pairError.textContent = '扫描不到配对服务，请重新扫描'; return; }
  const code = pairCode.value.trim();
  if (!/^\d{4,12}$/.test(code)) { pairError.textContent = '请输入手机上显示的数字配对码'; return; }
  const submit = document.querySelector('#pair-submit');
  submit.disabled = true;
  submit.textContent = '正在配对…';
  pairError.textContent = '';
  try {
    const response = await fetch('/api/pair', {method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({endpoint:pairingEndpoint,code})});
    const payload = await response.json();
    if (!response.ok) throw new Error(payload.error || '配对失败');
    knownDevices = payload.devices || [];
    pairDialog.close();
    centerIndex = Math.max(0, knownDevices.findIndex(item=>item.serial===payload.endpoint));
    centerKey = knownDevices[centerIndex]?.serial || '';
    renderDevices();
    serviceNode.textContent = '配对成功 · 已保存到容器并自动连接';
  } catch (error) {
    pairError.textContent = error.message;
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

async function startViewer(serial) {
  if (active) await stopViewer();
  const device = knownDevices.find(item => item.serial === serial);
  if (!device) return;
  centerIndex = knownDevices.indexOf(device);
  centerKey = device.serial;
  carouselDragOffset = 0;
  layoutCarousel();
  currentName.textContent = device.model || device.product || serial;
  deviceDock.classList.remove('hidden');
  document.querySelector('#stop-button').classList.remove('hidden');
  const deviceIndex = knownDevices.findIndex(item => item.serial === serial);
  const preview = carouselObjects[deviceIndex]?.element.querySelector(`[data-preview="${deviceIndex}"]`);
  if (preview) {
    preview.closest('.device-card')?.classList.add('streaming-card');
    screenStage.classList.remove('hidden');
    preview.replaceChildren(screenStage);
  }
  overlay.className = 'video-overlay';
  overlayMessage.textContent = '正在连接手机并启动实时画面…';
  streamBadge.className = 'stream-badge';
  streamBadge.innerHTML = '<span class="green-dot"></span>连接中';
  resolutionNode.textContent = '等待视频流';
  video.srcObject = null;
  resetVideoLayout();
  try {
    const settings = await loadDeviceSettings(serial);
    logInfo('已读取容器中的设备画质设置', {serial, ...settings});
  } catch (error) {
    logError('读取设备画质设置失败', {serial}, error);
    showVideoError(error.message);
    return;
  }
  logInfo('开始建立投屏会话', {serial, ...browserDiagnostics()});
  const PeerConnection = window.RTCPeerConnection || window.webkitRTCPeerConnection;
  if (typeof PeerConnection !== 'function') {
    const reason = `当前浏览器环境没有提供可用的 WebRTC 接口（RTCPeerConnection 类型：${typeof window.RTCPeerConnection}）。请确认 Edge 处于普通模式而非 IE 模式，并检查扩展或企业策略。`;
    logError('浏览器未提供可构造的 RTCPeerConnection', browserDiagnostics());
    showVideoError(reason);
    return;
  }
  let pc;
  try {
    pc = new PeerConnection({bundlePolicy: 'max-bundle'});
  } catch (error) {
    logError('创建 RTCPeerConnection 失败', browserDiagnostics(), error);
    showVideoError(`浏览器无法创建 WebRTC 连接：${error.message}`);
    return;
  }
  const control = pc.createDataChannel('control', {ordered: true});
  const session = {serial, pc, control, controlReady: false, id: null, monitor: null, connectTimeout: null};
  active = session;
  renderDevices();
  setControlStatus('控制通道连接中');
  setupControlChannel(session);
  logInfo('RTCPeerConnection 已创建', {serial, connectionState: pc.connectionState, iceConnectionState: pc.iceConnectionState});
  pc.addTransceiver('video', {direction: 'recvonly'});
  pc.ontrack = event => {
    logInfo('收到远端视频轨道', {serial, kind: event.track.kind, trackId: event.track.id, streamCount: event.streams.length});
    video.srcObject = event.streams[0] || new MediaStream([event.track]);
    video.play().catch(() => {});
    video.onloadedmetadata = updateVideoLayout;
    video.onloadeddata = () => {
      overlay.classList.add('ready');
      if (session.connectTimeout) clearTimeout(session.connectTimeout);
      streamBadge.innerHTML = '<span class="green-dot"></span>实时投屏';
      updateVideoLayout();
      logInfo('视频首帧已显示', {serial, width: video.videoWidth, height: video.videoHeight});
    };
  };
  pc.onconnectionstatechange = () => {
    if (active !== session) return;
    logInfo('Peer 连接状态变化', {serial, state: pc.connectionState, iceState: pc.iceConnectionState});
    if (pc.connectionState === 'connected' && session.connectTimeout) {
      clearTimeout(session.connectTimeout);
      session.connectTimeout = null;
    }
    if (pc.connectionState === 'failed' || pc.connectionState === 'disconnected') showVideoError('WebRTC 连接中断，请检查局域网 UDP 端口');
  };
  pc.oniceconnectionstatechange = () => {
    if (active !== session) return;
    logInfo('ICE 连接状态变化', {serial, state: pc.iceConnectionState, connectionState: pc.connectionState});
    if (pc.iceConnectionState === 'failed') {
      showVideoError(`ICE 媒体连接失败（${pc.iceConnectionState}）。请确认 ICE 地址对浏览器可达，并检查 UDP 40000–40100 端口。`);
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
      if (active === session && !video.videoWidth) {
        showVideoError(`等待 WebRTC 媒体连接超时（ICE：${pc.iceConnectionState}，Peer：${pc.connectionState}）。`);
      }
    }, 20000);
    session.monitor = setInterval(() => checkSession(session), 1000);
  } catch (error) {
    logError('投屏启动流程失败', {serial, sessionId: session.id, connectionState: pc.connectionState, iceConnectionState: pc.iceConnectionState}, error);
    if (active === session) showVideoError(error.message);
    if (session.id) fetch(`/api/sessions/${encodeURIComponent(session.id)}`, {method: 'DELETE'}).catch(() => {});
    pc.close();
  }
}

async function checkSession(session) {
  if (active !== session || !session.id) return;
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
    if (state.status === 'error') showVideoError(state.message || '手机无法输出视频流');
    else if (state.iceState === 'failed' || state.peerState === 'failed') showVideoError(`服务端媒体连接失败（ICE：${state.iceState}，Peer：${state.peerState}）。`);
    else if (state.status === 'streaming' && overlay.classList.contains('failed') === false) {
      streamBadge.innerHTML = '<span class="green-dot"></span>实时投屏';
    }
  } catch (error) {
    if (session.lastPollError !== error.message) {
      logError('查询投屏会话状态失败', {serial: session.serial, sessionId: session.id}, error);
      session.lastPollError = error.message;
    }
    showVideoError(error.message);
  }
}

function showVideoError(message) {
  if (active && active.lastError !== message) {
    logError('投屏错误', {
      serial: active.serial,
      sessionId: active.id,
      message,
      connectionState: active.pc.connectionState,
      iceConnectionState: active.pc.iceConnectionState,
      ...browserDiagnostics()
    });
    active.lastError = message;
  }
  if (active?.connectTimeout) {
    clearTimeout(active.connectTimeout);
    active.connectTimeout = null;
  }
  overlay.className = 'video-overlay failed';
  overlayMessage.textContent = message;
  streamBadge.className = 'stream-badge error';
  streamBadge.innerHTML = '<span class="green-dot"></span>投屏异常';
}

async function stopViewer() {
  const session = active;
  active = null;
  if (!session) return;
  if (session.monitor) clearInterval(session.monitor);
  if (session.connectTimeout) clearTimeout(session.connectTimeout);
  session.pc.close();
  if (session.id) {
    try { await fetch(`/api/sessions/${encodeURIComponent(session.id)}`, {method: 'DELETE'}); } catch (_) {}
  }
  video.srcObject = null;
  activePointers.clear();
  setControlStatus('控制通道已关闭');
  resetVideoLayout();
  screenStage.classList.add('hidden');
  document.querySelector('#stop-button').classList.add('hidden');
  streamBadge.className = 'stream-badge';
  streamBadge.innerHTML = '<i class="green-dot"></i>未投屏';
  overlay.className = 'video-overlay';
  overlayMessage.textContent = '正在连接手机并启动实时画面…';
  resolutionNode.textContent = '等待视频流';
  renderDevices();
}

const activePointers = new Set();

screenStage.addEventListener('pointerdown', event => {
  event.stopPropagation();
  if (!active?.controlReady || !video.videoWidth) return;
  screenStage.focus({preventScroll: true});
  if (event.pointerType === 'mouse' && event.button === 2) {
    event.preventDefault();
    pressAndroidKey(4);
    return;
  }
  if (event.pointerType === 'mouse' && event.button === 1) {
    event.preventDefault();
    pressAndroidKey(3);
    return;
  }
  if (event.pointerType === 'mouse' && event.button !== 0) return;
  event.preventDefault();
  activePointers.add(event.pointerId);
  screenStage.setPointerCapture(event.pointerId);
  sendPointer(event, 0);
});

screenStage.addEventListener('pointermove', event => {
  event.stopPropagation();
  if (!activePointers.has(event.pointerId)) return;
  event.preventDefault();
  sendPointer(event, 2);
});

function finishPointer(event, action) {
  event.stopPropagation();
  if (!activePointers.delete(event.pointerId)) return;
  event.preventDefault();
  sendPointer(event, action);
  if (screenStage.hasPointerCapture(event.pointerId)) screenStage.releasePointerCapture(event.pointerId);
}

screenStage.addEventListener('pointerup', event => finishPointer(event, 1));
screenStage.addEventListener('pointercancel', event => finishPointer(event, 3));
screenStage.addEventListener('click', event => event.stopPropagation());
screenStage.addEventListener('dblclick', event => event.stopPropagation());
screenStage.addEventListener('contextmenu', event => {
  event.preventDefault();
  event.stopPropagation();
});
screenStage.addEventListener('wheel', event => {
  event.stopPropagation();
  if (!active?.controlReady || !video.videoWidth) return;
  event.preventDefault();
  const position = pointerPosition(event);
  sendControl({
    type: 'scroll', x: position.x, y: position.y,
    hScroll: Math.max(-3, Math.min(3, -event.deltaX / 100)),
    vScroll: Math.max(-3, Math.min(3, -event.deltaY / 100))
  }, true);
}, {passive: false});

screenStage.addEventListener('keydown', event => {
  if (!active?.controlReady) return;
  if ((event.ctrlKey || event.metaKey) && event.code === 'KeyV') {
    event.preventDefault();
    pasteBrowserClipboard();
    return;
  }
  if ((event.ctrlKey || event.metaKey) && (event.code === 'KeyC' || event.code === 'KeyX')) {
    event.preventDefault();
    sendControl({type: 'get-clipboard', copyKey: event.code === 'KeyC' ? 1 : 2});
    return;
  }
  const keycode = androidKeycodes[event.code];
  if (keycode === undefined) return;
  event.preventDefault();
  sendControl({type: 'key', action: 0, keycode, repeat: event.repeat ? 1 : 0, metaState: androidMetaState(event)});
});

screenStage.addEventListener('keyup', event => {
  const keycode = androidKeycodes[event.code];
  if (!active?.controlReady || keycode === undefined) return;
  event.preventDefault();
  sendControl({type: 'key', action: 1, keycode, repeat: 0, metaState: androidMetaState(event)});
});

document.querySelectorAll('[data-keycode]').forEach(button => button.addEventListener('click', () => {
  pressAndroidKey(Number(button.dataset.keycode));
}));

function delay(milliseconds) {
  return new Promise(resolve => setTimeout(resolve, milliseconds));
}

async function waitForControlReady(session, timeout = 12000) {
  const deadline = Date.now() + timeout;
  while (active === session && Date.now() < deadline) {
    if (session.controlReady && video.videoWidth) return true;
    await delay(150);
  }
  return false;
}

document.querySelector('#rotate-button').addEventListener('click', async () => {
  const session = active;
  if (!session || !sendControl({type: 'command', command: 'rotate'})) return;
  setControlStatus('正在旋转', 'ready');
  await delay(1200);
  if (active !== session) return;
  const serial = session.serial;
  await stopViewer();
  for (let attempt = 0; attempt < 2; attempt += 1) {
    await delay(attempt === 0 ? 500 : 1000);
    await refreshDevices();
    await startViewer(serial);
    const restarted = active;
    if (restarted && await waitForControlReady(restarted)) {
      setControlStatus('可操作', 'ready');
      return;
    }
    await stopViewer();
  }
  setControlStatus('旋转后重连失败', 'error');
});

systemCommand.addEventListener('change', () => {
  const command = systemCommand.value;
  systemCommand.value = '';
  if (!command) return;
  if (command.startsWith('key:')) {
    pressAndroidKey(Number(command.slice(4)));
  } else if (command === 'reset-video') {
    const serial = active?.serial;
    if (!serial) return;
    stopViewer().then(() => delay(500)).then(refreshDevices).then(() => startViewer(serial));
  } else {
    sendControl({type: 'command', command});
  }
});

document.querySelector('#type-text-button').addEventListener('click', () => {
  if (controlText.value) sendControl({type: 'text', text: controlText.value});
});
document.querySelector('#paste-text-button').addEventListener('click', () => {
  sendControl({type: 'set-clipboard', text: controlText.value, paste: true});
});
document.querySelector('#copy-device-button').addEventListener('click', () => sendControl({type: 'get-clipboard', copyKey: 1}));
document.querySelector('#cut-device-button').addEventListener('click', () => sendControl({type: 'get-clipboard', copyKey: 2}));
document.querySelector('#read-clipboard-button').addEventListener('click', () => sendControl({type: 'get-clipboard', copyKey: 0}));
document.querySelector('#start-app-button').addEventListener('click', () => {
  const packageName = appPackage.value.trim();
  if (packageName) sendControl({type: 'start-app', text: packageName});
});
controlText.addEventListener('keydown', event => {
  if (event.key === 'Enter') {
    event.preventDefault();
    sendControl({type: 'set-clipboard', text: controlText.value, paste: true});
  }
});
appPackage.addEventListener('keydown', event => {
  if (event.key === 'Enter') {
    event.preventDefault();
    document.querySelector('#start-app-button').click();
  }
});

document.querySelector('#stop-button').addEventListener('click', stopViewer);
saveSettingsButton.addEventListener('click', saveDeviceSettings);
video.addEventListener('resize', updateVideoLayout);
window.addEventListener('resize', updateVideoLayout);
const dockResizeObserver = new ResizeObserver(() => {
  if (carouselObjects.length) requestAnimationFrame(layoutCarousel);
});
dockResizeObserver.observe(deviceDock);
window.addEventListener('beforeunload', () => {
  if (active?.id) navigator.sendBeacon(`/api/sessions/${encodeURIComponent(active.id)}/close`, new Blob());
});

logInfo('页面启动，浏览器能力诊断', browserDiagnostics());
layoutCarousel();
scanDevices();
setInterval(refreshDevices, 2500);
