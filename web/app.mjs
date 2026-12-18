import { ScrollMomentum, TrackpadGestures } from "./trackpad.mjs";

const $ = (id) => document.getElementById(id);
const ui = {
  pad: $("pad"),
  status: $("status"),
  statusText: $("statusText"),
  overlay: $("padOverlay"),
  overlaySpinner: document.querySelector(".overlay-spinner"),
  overlayTitle: $("overlayTitle"),
  overlayDetail: $("overlayDetail"),
  retryButton: $("retryButton"),
  padStatus: $("padStatus"),
  sensitivity: $("sensitivity"),
  sensitivityValue: $("sensitivityValue"),
  invertScroll: $("invertScroll"),
  inertiaEnabled: $("inertiaEnabled"),
  gestureSheet: $("gestureSheet"),
  openGestureSheet: $("openGestureSheet"),
  closeGestureSheet: $("closeGestureSheet"),
  openKeyboard: $("openKeyboard"),
  keyboardSheet: $("keyboardSheet"),
  closeKeyboardSheet: $("closeKeyboardSheet"),
  keyboardText: $("keyboardText"),
  keyboardCount: $("keyboardCount"),
  keyboardNotice: $("keyboardNotice"),
  sendKeyboardText: $("sendKeyboardText"),
  sendReturnKey: $("sendReturnKey"),
};

const token = new URLSearchParams(window.location.search).get("token") || "";
const SENSITIVITY_KEY = "macpad.sensitivity";
const INVERT_SCROLL_KEY = "macpad.invertScroll";
const INERTIA_KEY = "macpad.inertiaEnabled";
const DEFAULT_SENSITIVITY = 1.5;
const MAX_RECONNECT_DELAY = 5000;
const TEXT_LIMIT = 2000;
const DRAG_STATUS = "拖动中 · 松手结束";
const INERTIA_STATUS = "惯性滚动中 · 轻触停止";

let pointerSpeed = readSensitivity();
let invertScroll = readStorage(INVERT_SCROLL_KEY) === "1";
let inertiaEnabled = readStorage(INERTIA_KEY) !== "0";
let socket = null;
let connectionState = "idle";
let reconnectTimer = 0;
let reconnectDelay = 1000;
let blocked = false;
let pageHiding = false;
let lastServerError = "";
let textSending = false;
let keySending = false;
let sentText = "";

const pending = {
  moveX: 0,
  moveY: 0,
  scrollX: 0,
  scrollY: 0,
};
let flushFrame = 0;
let inertiaFrame = 0;
let inertiaLastTime = 0;
let gestureDragHeld = false;
let suppressPadSequence = false;
const padPointers = new Set();
const momentum = new ScrollMomentum();

ui.sensitivity.value = String(pointerSpeed);
ui.sensitivityValue.textContent = `${pointerSpeed.toFixed(1)}×`;
ui.invertScroll.checked = invertScroll;
ui.inertiaEnabled.checked = inertiaEnabled;

const gestures = new TrackpadGestures({
  onMove: queueMove,
  onScroll: queueScroll,
  onLeftClick: () => sendClick("left"),
  onRightClick: () => sendClick("right"),
  onDragStart: startGestureDrag,
  onDragEnd: endGestureDrag,
  onFling: startInertia,
});

function readStorage(key) {
  try {
    return window.localStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeStorage(key, value) {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // Private browsing can deny storage; settings still work for this visit.
  }
}

function readSensitivity() {
  const raw = Number(readStorage(SENSITIVITY_KEY));
  if (!Number.isFinite(raw) || raw <= 0) {
    return DEFAULT_SENSITIVITY;
  }
  return Math.round(Math.min(3, Math.max(0.5, raw)) * 10) / 10;
}

function online() {
  return (
    connectionState === "online" &&
    socket !== null &&
    socket.readyState === WebSocket.OPEN
  );
}

function setConnectionState(state, label) {
  connectionState = state;
  ui.status.dataset.state = state;
  ui.statusText.textContent = label;
  document.body.dataset.connection = state;
  updateKeyboardControls();
}

function showOverlay(title, detail, { retry = false, spinner = true } = {}) {
  ui.overlayTitle.textContent = title;
  ui.overlayDetail.textContent = detail;
  ui.retryButton.hidden = !retry;
  ui.overlaySpinner.hidden = !spinner;
  ui.overlay.hidden = false;
}

function hideOverlay() {
  ui.overlay.hidden = true;
}

function markEngaged() {
  ui.pad.classList.add("is-engaged");
}

function setPadStatus(text) {
  if (!text) {
    ui.padStatus.hidden = true;
    ui.padStatus.textContent = "";
    return;
  }
  ui.padStatus.textContent = text;
  ui.padStatus.hidden = false;
}

function sendMessage(msg) {
  if (!online()) {
    return false;
  }
  try {
    socket.send(JSON.stringify(msg));
    return true;
  } catch {
    try {
      socket.close();
    } catch {
      // The close event below will schedule the reconnect.
    }
    return false;
  }
}

function sendClick(button) {
  if (!online()) {
    return;
  }
  // Pointer movement is batched by animation frame. Emit it before a click
  // so a click can never overtake the move that placed the cursor.
  flushInputNow();
  markEngaged();
  sendMessage({ type: "click", button });
}

function setKeyboardNotice(text) {
  ui.keyboardNotice.textContent = text;
}

function updateKeyboardControls() {
  const length = ui.keyboardText.value.length;
  ui.keyboardCount.textContent = `${length} / ${TEXT_LIMIT}`;
  const busy = textSending || keySending;
  const canSend = online() && !busy && length > 0;
  ui.sendKeyboardText.disabled = !canSend;
  ui.sendKeyboardText.textContent = textSending ? "正在输入…" : "发送到 Mac";
  ui.sendReturnKey.disabled = !online() || busy;
  ui.openKeyboard.disabled = !online();
}

function resetSendState(message) {
  const wasSending = textSending || keySending;
  textSending = false;
  keySending = false;
  sentText = "";
  if (wasSending && message) {
    setKeyboardNotice(message);
  }
  updateKeyboardControls();
}

function sendCurrentKeyboardText() {
  if (!online() || textSending || keySending) {
    return;
  }
  const text = ui.keyboardText.value;
  if (!text) {
    return;
  }
  if (!sendMessage({ type: "text", text })) {
    return;
  }
  textSending = true;
  sentText = text;
  setKeyboardNotice("正在输入…");
  updateKeyboardControls();
}

function sendReturnKey() {
  if (!online() || textSending || keySending) {
    return;
  }
  if (!sendMessage({ type: "key", key: "enter" })) {
    return;
  }
  keySending = true;
  setKeyboardNotice("正在回车…");
  updateKeyboardControls();
}

function handleTyped(msg) {
  if (!textSending) {
    return;
  }
  const chars = Number.isFinite(msg.chars) ? msg.chars : 0;
  textSending = false;
  if (ui.keyboardText.value === sentText) {
    ui.keyboardText.value = "";
  }
  sentText = "";
  setKeyboardNotice(`已输入 ${chars} 字`);
  updateKeyboardControls();
}

function handleKeyed(msg) {
  if (!keySending) {
    return;
  }
  keySending = false;
  setKeyboardNotice(msg.key === "enter" ? "已回车" : "按键已发送");
  updateKeyboardControls();
}

function handleAwake() {
  const pending = textSending ? "发送" : keySending ? "回车" : "";
  resetSendState("已唤醒屏幕，请再操作一次");
  resetInputState(true);
  if (ui.keyboardSheet.open) {
    setKeyboardNotice(
      pending ? `已唤醒屏幕，请再点一次${pending}` : "已唤醒屏幕，请重新操作",
    );
  }
}

function openKeyboardComposer() {
  if (!online()) {
    return;
  }
  resetInputState(true);
  ui.keyboardSheet.showModal();
  ui.keyboardText.focus({ preventScroll: true });
  updateKeyboardControls();
}

function closeKeyboardComposer() {
  if (ui.keyboardSheet.open) {
    ui.keyboardSheet.close();
  }
}

function scheduleFlush() {
  if (flushFrame || !online()) {
    return;
  }
  flushFrame = window.requestAnimationFrame(flushInput);
}

function clearPending() {
  pending.moveX = 0;
  pending.moveY = 0;
  pending.scrollX = 0;
  pending.scrollY = 0;
  if (flushFrame) {
    window.cancelAnimationFrame(flushFrame);
    flushFrame = 0;
  }
}

function queueMove(dx, dy) {
  if (!online()) {
    return;
  }
  pending.moveX += dx * pointerSpeed;
  pending.moveY += dy * pointerSpeed;
  markEngaged();
  scheduleFlush();
}

function addScrollDelta(dx, dy) {
  const direction = invertScroll ? -1 : 1;
  pending.scrollX += dx * pointerSpeed * direction;
  pending.scrollY += dy * pointerSpeed * direction;
}

function queueScroll(dx, dy) {
  if (!online()) {
    return;
  }
  addScrollDelta(dx, dy);
  markEngaged();
  scheduleFlush();
}

function roundDelta(value) {
  return Math.round(value * 1000) / 1000;
}

function flushInput() {
  flushFrame = 0;
  if (!online()) {
    pending.moveX = 0;
    pending.moveY = 0;
    pending.scrollX = 0;
    pending.scrollY = 0;
    return;
  }

  const move = {
    type: "move",
    dx: roundDelta(pending.moveX),
    dy: roundDelta(pending.moveY),
  };
  const scroll = {
    type: "scroll",
    dx: roundDelta(pending.scrollX),
    dy: roundDelta(pending.scrollY),
  };
  pending.moveX = 0;
  pending.moveY = 0;
  pending.scrollX = 0;
  pending.scrollY = 0;

  if (move.dx !== 0 || move.dy !== 0) {
    sendMessage(move);
  }
  if (scroll.dx !== 0 || scroll.dy !== 0) {
    sendMessage(scroll);
  }
}

function flushInputNow() {
  if (flushFrame) {
    window.cancelAnimationFrame(flushFrame);
    flushFrame = 0;
  }
  flushInput();
}

function startGestureDrag() {
  if (!online() || gestureDragHeld) {
    return;
  }
  flushInputNow();
  if (!sendMessage({ type: "down", button: "left" })) {
    return;
  }
  gestureDragHeld = true;
  ui.pad.classList.add("is-dragging");
  setPadStatus(DRAG_STATUS);
  markEngaged();
}

function endGestureDrag() {
  if (!gestureDragHeld) {
    return;
  }
  flushInputNow();
  sendMessage({ type: "up", button: "left" });
  gestureDragHeld = false;
  ui.pad.classList.remove("is-dragging");
  if (ui.padStatus.textContent === DRAG_STATUS) {
    setPadStatus("");
  }
}

function stopInertia() {
  if (inertiaFrame) {
    window.cancelAnimationFrame(inertiaFrame);
    inertiaFrame = 0;
  }
  momentum.stop();
  if (ui.padStatus.textContent === INERTIA_STATUS) {
    setPadStatus("");
  }
}

function startInertia(vx, vy) {
  if (!inertiaEnabled || !online()) {
    return;
  }
  stopInertia();
  if (!momentum.start(vx, vy)) {
    return;
  }
  flushInputNow();
  inertiaLastTime = performance.now();
  setPadStatus(INERTIA_STATUS);
  inertiaFrame = window.requestAnimationFrame(stepInertia);
}

function stepInertia(now) {
  inertiaFrame = 0;
  if (!momentum.active) {
    if (ui.padStatus.textContent === INERTIA_STATUS) {
      setPadStatus("");
    }
    return;
  }
  if (!online()) {
    stopInertia();
    return;
  }

  const elapsed = (now - inertiaLastTime) / 1000;
  if (!Number.isFinite(elapsed) || elapsed > 0.2) {
    stopInertia();
    return;
  }
  if (elapsed <= 0) {
    inertiaFrame = window.requestAnimationFrame(stepInertia);
    return;
  }
  inertiaLastTime = now;

  const delta = momentum.step(elapsed);
  if (delta.dx !== 0 || delta.dy !== 0) {
    addScrollDelta(delta.dx, delta.dy);
    flushInputNow();
  }
  if (delta.active) {
    inertiaFrame = window.requestAnimationFrame(stepInertia);
  } else if (ui.padStatus.textContent === INERTIA_STATUS) {
    setPadStatus("");
  }
}

function updateGlow(event) {
  const rect = ui.pad.getBoundingClientRect();
  ui.pad.style.setProperty("--glow-x", `${event.clientX - rect.left}px`);
  ui.pad.style.setProperty("--glow-y", `${event.clientY - rect.top}px`);
}

function finishPadPointer(event, cancelled) {
  if (!padPointers.has(event.pointerId)) {
    return;
  }
  padPointers.delete(event.pointerId);

  if (!suppressPadSequence && gestures.pointers.has(event.pointerId)) {
    if (cancelled) {
      gestures.cancel(event.pointerId, performance.now());
    } else {
      gestures.up(event.pointerId, performance.now());
    }
  }
  if (padPointers.size === 0) {
    suppressPadSequence = false;
    ui.pad.classList.remove("is-touching");
  }
}

ui.pad.addEventListener("pointerdown", (event) => {
  if (!online()) {
    return;
  }
  if (event.pointerType === "mouse" && event.button !== 0) {
    return;
  }
  event.preventDefault();
  try {
    ui.pad.setPointerCapture(event.pointerId);
  } catch {
    // Pointer capture is an enhancement; the gesture still works without it.
  }
  updateGlow(event);
  ui.pad.classList.add("is-touching");
  padPointers.add(event.pointerId);

  // The first touch after inertia only stops the scrolling. It must not also
  // move the cursor or register as a click.
  if (momentum.active) {
    stopInertia();
    suppressPadSequence = true;
  }
  if (suppressPadSequence) {
    return;
  }

  gestures.down(event.pointerId, event.clientX, event.clientY, performance.now());
});

ui.pad.addEventListener("pointermove", (event) => {
  if (!online() || !padPointers.has(event.pointerId)) {
    return;
  }
  updateGlow(event);
  if (suppressPadSequence) {
    return;
  }
  gestures.move(event.pointerId, event.clientX, event.clientY, performance.now());
});

ui.pad.addEventListener("pointerup", (event) => finishPadPointer(event, false));

function cancelPadPointer(event) {
  finishPadPointer(event, true);
}

ui.pad.addEventListener("pointercancel", cancelPadPointer);
ui.pad.addEventListener("lostpointercapture", cancelPadPointer);
ui.pad.addEventListener("contextmenu", (event) => event.preventDefault());

function resetInputState(sendUps) {
  stopInertia();

  if (gestureDragHeld) {
    if (sendUps) {
      flushInputNow();
      sendMessage({ type: "up", button: "left" });
    }
    gestureDragHeld = false;
    ui.pad.classList.remove("is-dragging");
  }

  gestures.resetInteraction();
  padPointers.clear();
  suppressPadSequence = false;
  ui.pad.classList.remove("is-touching");
  setPadStatus("");
  clearPending();
}

function scheduleReconnect() {
  if (blocked || pageHiding || reconnectTimer) {
    return;
  }
  const delay = reconnectDelay;
  reconnectDelay = Math.min(MAX_RECONNECT_DELAY, Math.round(reconnectDelay * 1.7));
  reconnectTimer = window.setTimeout(() => {
    reconnectTimer = 0;
    connect();
  }, delay);
}

function websocketURL() {
  const url = new URL("/ws", window.location.href);
  url.protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
  url.search = "";
  url.searchParams.set("token", token);
  return url;
}

function connect() {
  if (blocked || pageHiding) {
    return;
  }
  if (
    socket &&
    (socket.readyState === WebSocket.CONNECTING || socket.readyState === WebSocket.OPEN)
  ) {
    return;
  }

  window.clearTimeout(reconnectTimer);
  reconnectTimer = 0;
  setConnectionState("connecting", "正在连接");
  showOverlay("正在连接 Mac…", "请保持手机和 Mac 在同一个局域网");

  let nextSocket;
  try {
    nextSocket = new WebSocket(websocketURL());
  } catch {
    setConnectionState("offline", "已断开");
    showOverlay(
      "连接已断开",
      "正在尝试重新连接…如果 Mac 客户端已重启，请重新扫描终端中的二维码。",
    );
    scheduleReconnect();
    return;
  }
  socket = nextSocket;

  nextSocket.addEventListener("open", () => {
    if (nextSocket !== socket) {
      return;
    }
    reconnectDelay = 1000;
    resetInputState(false);
    setConnectionState("online", "已连接");
    hideOverlay();
  });

  nextSocket.addEventListener("message", (event) => {
    if (nextSocket !== socket) {
      return;
    }
    handleServerMessage(event.data);
  });

  nextSocket.addEventListener("error", () => {
    // A close event follows and owns reconnect/error UI.
  });

  nextSocket.addEventListener("close", (event) => {
    if (nextSocket !== socket) {
      return;
    }
    socket = null;
    handleSocketClose(event);
  });
}

function handleServerMessage(data) {
  let msg;
  try {
    msg = JSON.parse(data);
  } catch {
    return;
  }
  if (msg?.type === "typed") {
    handleTyped(msg);
    return;
  }
  if (msg?.type === "keyed") {
    handleKeyed(msg);
    return;
  }
  if (msg?.type === "awake") {
    handleAwake();
    return;
  }
  if (msg?.type !== "error") {
    return;
  }

  blocked = true;
  lastServerError = String(msg.message || "Mac 拒绝了这次连接。");
  resetSendState("发送失败");
  closeKeyboardComposer();
  resetInputState(false);
  setConnectionState("blocked", "无法控制");
  showOverlay("无法控制这台 Mac", lastServerError, { retry: true, spinner: false });
}

function handleSocketClose(event) {
  resetSendState("连接已断开，上一步操作未完成");
  closeKeyboardComposer();
  resetInputState(false);
  if (pageHiding) {
    return;
  }
  if (blocked) {
    return;
  }

  if (event.code === 1008 && event.reason.includes("replaced by another controller")) {
    blocked = true;
    setConnectionState("blocked", "已被接管");
    showOverlay(
      "另一台设备接管了控制",
      "这个页面已停止控制。需要时，你可以从下面重新接管。",
      { retry: true, spinner: false },
    );
    return;
  }

  if (event.code === 1008) {
    blocked = true;
    setConnectionState("blocked", "需要辅助控制权限");
    showOverlay(
      "无法控制这台 Mac",
      "请在 Mac 的 系统设置 → 隐私与安全性 → 设备控制和数据访问（旧版 macOS 叫“辅助功能”）中允许本程序或终端，然后点“重新连接”。",
      { retry: true, spinner: false },
    );
    return;
  }

  if (event.code === 1011) {
    blocked = true;
    setConnectionState("blocked", "输入注入失败");
    showOverlay(
      "无法控制这台 Mac",
      lastServerError || "输入注入失败，请检查 macOS 的辅助控制权限。",
      { retry: true, spinner: false },
    );
    return;
  }

  setConnectionState("offline", "已断开");
  showOverlay(
    "连接已断开",
    "正在尝试重新连接…如果 Mac 客户端已重启，请重新扫描终端中的二维码。",
  );
  scheduleReconnect();
}

ui.retryButton.addEventListener("click", () => {
  blocked = false;
  lastServerError = "";
  reconnectDelay = 1000;
  window.clearTimeout(reconnectTimer);
  reconnectTimer = 0;

  if (socket) {
    const previous = socket;
    socket = null;
    try {
      previous.close();
    } catch {
      // Ignore: a new connection below replaces it on the server too.
    }
  }
  resetInputState(false);
  connect();
});

ui.sensitivity.addEventListener("input", () => {
  stopInertia();
  pointerSpeed = Math.round(Number(ui.sensitivity.value) * 10) / 10;
  ui.sensitivityValue.textContent = `${pointerSpeed.toFixed(1)}×`;
  writeStorage(SENSITIVITY_KEY, String(pointerSpeed));
});

ui.invertScroll.addEventListener("change", () => {
  stopInertia();
  invertScroll = ui.invertScroll.checked;
  writeStorage(INVERT_SCROLL_KEY, invertScroll ? "1" : "0");
});

ui.inertiaEnabled.addEventListener("change", () => {
  inertiaEnabled = ui.inertiaEnabled.checked;
  writeStorage(INERTIA_KEY, inertiaEnabled ? "1" : "0");
  if (!inertiaEnabled) {
    stopInertia();
  }
});

ui.openGestureSheet.addEventListener("click", () => {
  resetInputState(true);
  ui.gestureSheet.showModal();
});

ui.closeGestureSheet.addEventListener("click", () => {
  ui.gestureSheet.close();
});

ui.gestureSheet.addEventListener("click", (event) => {
  if (event.target === ui.gestureSheet) {
    ui.gestureSheet.close();
  }
});

ui.openKeyboard.addEventListener("click", openKeyboardComposer);
ui.closeKeyboardSheet.addEventListener("click", closeKeyboardComposer);

ui.keyboardSheet.addEventListener("click", (event) => {
  if (event.target === ui.keyboardSheet) {
    closeKeyboardComposer();
  }
});

ui.keyboardSheet.addEventListener("close", () => {
  ui.keyboardText.blur();
});

ui.keyboardText.addEventListener("input", () => {
  if (!textSending && !keySending) {
    setKeyboardNotice("中文输入法可正常组词");
  }
  updateKeyboardControls();
});

ui.sendKeyboardText.addEventListener("click", sendCurrentKeyboardText);
ui.sendReturnKey.addEventListener("click", sendReturnKey);

function syncVisualViewport() {
  const viewport = window.visualViewport;
  if (!viewport) {
    return;
  }
  const bottomGap = Math.max(
    0,
    window.innerHeight - viewport.height - viewport.offsetTop,
  );
  document.documentElement.style.setProperty("--vv-height", `${viewport.height}px`);
  document.documentElement.style.setProperty("--vv-bottom-gap", `${bottomGap}px`);
}

if (window.visualViewport) {
  window.visualViewport.addEventListener("resize", syncVisualViewport);
  window.visualViewport.addEventListener("scroll", syncVisualViewport);
}
window.addEventListener("resize", syncVisualViewport);
syncVisualViewport();

window.addEventListener("online", () => {
  if (blocked || pageHiding || online()) {
    return;
  }
  window.clearTimeout(reconnectTimer);
  reconnectTimer = 0;
  reconnectDelay = 1000;
  if (socket && socket.readyState === WebSocket.CONNECTING) {
    return;
  }
  connect();
});

document.addEventListener("visibilitychange", () => {
  if (document.hidden) {
    resetInputState(true);
  }
});

window.addEventListener("blur", () => {
  resetInputState(true);
});

window.addEventListener("pagehide", () => {
  pageHiding = true;
  window.clearTimeout(reconnectTimer);
  reconnectTimer = 0;
  resetInputState(true);
  if (socket) {
    const previous = socket;
    socket = null;
    try {
      previous.close(1000, "page hidden");
    } catch {
      // The browser is leaving the page.
    }
  }
});

window.addEventListener("pageshow", (event) => {
  if (!event.persisted) {
    return;
  }
  pageHiding = false;
  blocked = false;
  reconnectDelay = 1000;
  connect();
});

if (!token) {
  blocked = true;
  setConnectionState("blocked", "缺少令牌");
  showOverlay(
    "缺少访问令牌",
    "请扫描 Mac 终端中的二维码，或打开终端显示的完整网址。",
    { retry: false, spinner: false },
  );
} else {
  connect();
}
