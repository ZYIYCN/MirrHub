const devicesNode = document.querySelector('#device-list');
const countNode = document.querySelector('#device-count');
const serviceNode = document.querySelector('#service-status');
const emptyState = document.querySelector('#empty-state');
const viewerState = document.querySelector('#viewer-state');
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
let isRefreshing = false;
let lastDeviceError = '';
let lastDeviceState = '';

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
  if (!width || !height || viewerState.classList.contains('hidden')) return;

  const availableWidth = viewerState.clientWidth;
  const stageTop = screenStage.getBoundingClientRect().top;
  const availableHeight = Math.max(180, window.innerHeight - stageTop - 54);
  const displayWidth = Math.min(availableWidth, availableHeight * width / height);

  screenStage.style.width = `${Math.max(1, Math.floor(displayWidth))}px`;
  screenStage.style.aspectRatio = `${width} / ${height}`;
  screenStage.style.maxHeight = `${Math.floor(availableHeight)}px`;
  resolutionNode.textContent = `${width} × ${height}`;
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
  if (!active) return;
  const serial = active.serial;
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
    await stopViewer();
    await startViewer(serial);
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
    knownDevices = payload.devices || [];
    lastDeviceError = '';
    const deviceState = knownDevices.map(device => `${device.serial}:${device.state}`).join(',');
    if (deviceState !== lastDeviceState) {
      logInfo('ADB 设备列表变化', {count: knownDevices.length, devices: knownDevices.map(({serial, model, product, state}) => ({serial, model, product, state}))});
      lastDeviceState = deviceState;
    }
    serviceNode.textContent = 'ADB 服务正常';
    renderDevices();
    if (active && !knownDevices.some(item => item.serial === active.serial && ['streaming','device'].includes(item.state))) {
      showVideoError('手机连接已断开');
    }
  } catch (error) {
    serviceNode.textContent = 'ADB 连接异常';
    if (lastDeviceError !== error.message) {
      logError('读取设备列表失败', {url: location.href}, error);
      lastDeviceError = error.message;
    }
    devicesNode.innerHTML = `<div class="device-empty">${esc(error.message)}<br>请检查 Docker USB 透传与 ADB 授权。</div>`;
    countNode.textContent = '—';
  } finally {
    isRefreshing = false;
  }
}

function renderDevices() {
  countNode.textContent = String(knownDevices.length);
  if (!knownDevices.length) {
    devicesNode.innerHTML = '<div class="device-empty">暂未发现手机<br>连接 USB 后会自动显示</div>';
    return;
  }
  devicesNode.innerHTML = knownDevices.map(device => {
    const authorized = device.state === 'device' || device.state === 'streaming';
    const selected = active?.serial === device.serial;
    const title = device.model || device.product || device.serial;
    const statusText = device.state === 'unauthorized' ? '需要手机授权' : device.state === 'no' ? 'USB 权限不足' : device.state === 'offline' ? '设备离线' : selected ? '正在投屏' : '已连接';
    return `<button class="device-card ${selected ? 'selected' : ''} ${authorized ? '' : 'disabled'}" data-serial="${esc(device.serial)}" ${authorized ? '' : 'disabled'}>
      <span class="device-icon">${phoneIcon()}</span><span class="device-meta"><span class="device-name">${esc(title)}</span><span class="device-subtitle">${esc(statusText)}</span></span><span class="device-state ${esc(device.state)}"></span>
    </button>`;
  }).join('');
  devicesNode.querySelectorAll('.device-card:not(:disabled)').forEach(button => button.addEventListener('click', () => startViewer(button.dataset.serial)));
}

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
  currentName.textContent = device.model || device.product || serial;
  emptyState.classList.add('hidden');
  viewerState.classList.remove('hidden');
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
  viewerState.classList.add('hidden');
  emptyState.classList.remove('hidden');
  renderDevices();
}

const activePointers = new Set();

screenStage.addEventListener('pointerdown', event => {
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
  if (!activePointers.has(event.pointerId)) return;
  event.preventDefault();
  sendPointer(event, 2);
});

function finishPointer(event, action) {
  if (!activePointers.delete(event.pointerId)) return;
  event.preventDefault();
  sendPointer(event, action);
  if (screenStage.hasPointerCapture(event.pointerId)) screenStage.releasePointerCapture(event.pointerId);
}

screenStage.addEventListener('pointerup', event => finishPointer(event, 1));
screenStage.addEventListener('pointercancel', event => finishPointer(event, 3));
screenStage.addEventListener('contextmenu', event => event.preventDefault());
screenStage.addEventListener('wheel', event => {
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

document.querySelector('#refresh-button').addEventListener('click', refreshDevices);
document.querySelector('#stop-button').addEventListener('click', stopViewer);
saveSettingsButton.addEventListener('click', saveDeviceSettings);
video.addEventListener('resize', updateVideoLayout);
window.addEventListener('resize', updateVideoLayout);
window.addEventListener('beforeunload', () => {
  if (active?.id) navigator.sendBeacon(`/api/sessions/${encodeURIComponent(active.id)}/close`, new Blob());
});

logInfo('页面启动，浏览器能力诊断', browserDiagnostics());
refreshDevices();
setInterval(refreshDevices, 2500);
