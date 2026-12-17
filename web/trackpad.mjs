/**
 * DOM-free touch gesture recognition for the MacPad surface.
 *
 * One finger moves the pointer. Two fingers scroll using their centroid.
 * A quick one-finger tap is a left click; a quick two-finger tap is a right
 * click. A second quick tap can be held and moved to drag. A fast two-finger
 * release reports its velocity so the page can keep scrolling with inertia.
 */
export class TrackpadGestures {
  constructor({
    onMove = () => {},
    onScroll = () => {},
    onLeftClick = () => {},
    onRightClick = () => {},
    onDragStart = () => {},
    onDragEnd = () => {},
    onFling = () => {},
    tapMaxMs = 400,
    moveSlop = 10,
    longPressMs = 500,
    doubleTapMs = 350,
    doubleTapSlop = 28,
    flingMinSpeed = 250,
    flingWindowMs = 100,
    flingMaxAgeMs = 80,
  } = {}) {
    this.onMove = onMove;
    this.onScroll = onScroll;
    this.onLeftClick = onLeftClick;
    this.onRightClick = onRightClick;
    this.onDragStart = onDragStart;
    this.onDragEnd = onDragEnd;
    this.onFling = onFling;
    this.tapMaxMs = tapMaxMs;
    this.moveSlop = moveSlop;
    this.longPressMs = longPressMs;
    this.doubleTapMs = doubleTapMs;
    this.doubleTapSlop = doubleTapSlop;
    this.flingMinSpeed = flingMinSpeed;
    this.flingWindowMs = flingWindowMs;
    this.flingMaxAgeMs = flingMaxAgeMs;
    this.lastSingleTapAt = 0;
    this.lastSingleTapX = 0;
    this.lastSingleTapY = 0;
    this.pointers = new Map();
    this.resetSequence();
  }

  resetSequence() {
    this.pointers.clear();
    this.maxPointers = 0;
    this.downCount = 0;
    this.sequenceStart = 0;
    this.motion = 0;
    this.motionRevealed = false;
    this.cancelled = false;
    this.pendingMoveX = 0;
    this.pendingMoveY = 0;
    this.pendingScrollX = 0;
    this.pendingScrollY = 0;
    this.lastCentroid = null;
    this.centroidTrail = [];
    this.tapStartX = 0;
    this.tapStartY = 0;
    this.secondTap = false;
    this.dragActive = false;
  }

  // Called when the page loses focus or disconnects: unlike finish(), this also
  // forgets any pending double-tap chain.
  resetInteraction() {
    this.resetSequence();
    this.lastSingleTapAt = 0;
  }

  down(id, x, y, now = nowMs()) {
    if (this.pointers.has(id)) {
      return;
    }
    if (this.pointers.size === 0) {
      const startsDoubleTap = this.isDoubleTapStart(x, y, now);
      this.resetSequence();
      this.sequenceStart = now;
      this.tapStartX = x;
      this.tapStartY = y;
      this.secondTap = startsDoubleTap;
      // Consume the previous tap; finish() records this tap again only if it
      // ends as an ordinary single-finger tap.
      this.lastSingleTapAt = 0;
    }

    this.pointers.set(id, { x, y });
    this.downCount += 1;
    this.maxPointers = Math.max(this.maxPointers, this.pointers.size);

    if (this.pointers.size === 2) {
      if (this.dragActive) {
        // An extra finger during a held drag must not turn into scrolling with
        // the mouse button still down. End the drag and ignore the rest.
        this.endDrag();
        this.cancelled = true;
      }
      this.secondTap = false;

      // Start scrolling from the centroid at the moment the second finger
      // lands, so it never inherits the first finger's cursor delta.
      this.lastCentroid = this.centroid();
      this.pendingMoveX = 0;
      this.pendingMoveY = 0;
      this.pendingScrollX = 0;
      this.pendingScrollY = 0;
      this.centroidTrail = [
        { t: now, x: this.lastCentroid.x, y: this.lastCentroid.y },
      ];
    }
  }

  move(id, x, y, now = nowMs()) {
    const pointer = this.pointers.get(id);
    if (!pointer) {
      return;
    }

    const dx = x - pointer.x;
    const dy = y - pointer.y;
    if (dx === 0 && dy === 0) {
      return;
    }
    pointer.x = x;
    pointer.y = y;

    this.motion += Math.hypot(dx, dy);
    if (this.cancelled) {
      return;
    }
    const justRevealed = !this.motionRevealed && this.motion >= this.moveSlop;
    if (justRevealed) {
      this.motionRevealed = true;
    }

    if (this.maxPointers === 1 && this.pointers.size === 1) {
      this.pendingMoveX += dx;
      this.pendingMoveY += dy;
      if (justRevealed && this.secondTap && !this.dragActive) {
        this.dragActive = true;
        this.onDragStart();
      }
      if (this.motionRevealed) {
        this.emitMove();
      }
      return;
    }

    if (this.maxPointers === 2 && this.pointers.size === 2) {
      const nextCentroid = this.centroid();
      this.pendingScrollX += nextCentroid.x - this.lastCentroid.x;
      this.pendingScrollY += nextCentroid.y - this.lastCentroid.y;
      this.lastCentroid = nextCentroid;
      this.centroidTrail.push({ t: now, x: nextCentroid.x, y: nextCentroid.y });
      if (this.centroidTrail.length > 64) {
        this.centroidTrail.shift();
      }
      if (this.motionRevealed) {
        this.emitScroll();
      }
    }
  }

  up(id, now = nowMs()) {
    if (!this.pointers.has(id)) {
      return;
    }
    this.pointers.delete(id);
    if (this.pointers.size === 0) {
      this.finish(now);
    }
  }

  cancel(id, now = nowMs()) {
    if (!this.pointers.has(id)) {
      return;
    }
    this.cancelled = true;
    this.pointers.delete(id);
    if (this.pointers.size === 0) {
      this.finish(now);
    }
  }

  finish(now) {
    const duration = now - this.sequenceStart;
    const isTap =
      !this.cancelled &&
      this.maxPointers <= 2 &&
      duration <= this.tapMaxMs &&
      this.motion < this.moveSlop;
    const fling =
      !this.cancelled && this.motionRevealed ? this.flingVelocity(now) : null;
    const secondTap = this.secondTap;
    const tapStartX = this.tapStartX;
    const tapStartY = this.tapStartY;
    const firstSingleTap =
      isTap &&
      !secondTap &&
      this.maxPointers === 1 &&
      this.downCount === 1;

    if (isTap && this.maxPointers === 1 && this.downCount === 1) {
      this.onLeftClick();
    } else if (isTap && this.maxPointers === 2 && this.downCount === 2) {
      this.onRightClick();
    }
    if (this.dragActive) {
      this.endDrag();
    }
    this.resetSequence();

    if (firstSingleTap) {
      // The single-tap branch above has already reset the sequence. Record it
      // after reset so another quick tap at the same place can start a drag.
      this.lastSingleTapAt = now;
      this.lastSingleTapX = tapStartX;
      this.lastSingleTapY = tapStartY;
    }
    if (fling) {
      this.onFling(fling.vx, fling.vy);
    }
  }

  isDoubleTapStart(x, y, now) {
    if (this.lastSingleTapAt === 0) {
      return false;
    }
    const elapsed = now - this.lastSingleTapAt;
    return (
      elapsed >= 0 &&
      elapsed <= this.doubleTapMs &&
      Math.hypot(x - this.lastSingleTapX, y - this.lastSingleTapY) <= this.doubleTapSlop
    );
  }

  // The page calls this from a timer. The gesture stays a right click only if
  // exactly one ordinary (not second-tap) finger has stayed still long enough.
  checkLongPress(now = nowMs()) {
    if (
      this.cancelled ||
      this.secondTap ||
      this.dragActive ||
      this.maxPointers !== 1 ||
      this.downCount !== 1 ||
      this.pointers.size !== 1 ||
      this.motion >= this.moveSlop
    ) {
      return false;
    }
    if (now - this.sequenceStart < this.longPressMs) {
      return false;
    }
    // Cancel the sequence so lifting the finger cannot also produce a left
    // click and moving afterwards cannot move the cursor.
    this.cancelled = true;
    this.onRightClick();
    return true;
  }

  endDrag() {
    if (!this.dragActive) {
      return;
    }
    this.dragActive = false;
    this.onDragEnd();
  }

  flingVelocity(now) {
    if (
      this.cancelled ||
      this.maxPointers !== 2 ||
      this.downCount !== 2 ||
      !this.motionRevealed ||
      this.centroidTrail.length < 2
    ) {
      return null;
    }
    const trail = this.centroidTrail;
    const last = trail[trail.length - 1];
    if (now - last.t > this.flingMaxAgeMs) {
      return null;
    }

    let startIndex = 0;
    for (let i = trail.length - 2; i >= 0; i -= 1) {
      if (trail[i].t <= last.t - this.flingWindowMs) {
        startIndex = i;
        break;
      }
    }
    const first = trail[startIndex];
    const dt = (last.t - first.t) / 1000;
    if (dt <= 0) {
      return null;
    }
    const vx = (last.x - first.x) / dt;
    const vy = (last.y - first.y) / dt;
    if (Math.hypot(vx, vy) < this.flingMinSpeed) {
      return null;
    }
    return { vx, vy };
  }

  emitMove() {
    if (this.pendingMoveX === 0 && this.pendingMoveY === 0) {
      return;
    }
    const dx = this.pendingMoveX;
    const dy = this.pendingMoveY;
    this.pendingMoveX = 0;
    this.pendingMoveY = 0;
    this.onMove(dx, dy);
  }

  emitScroll() {
    if (this.pendingScrollX === 0 && this.pendingScrollY === 0) {
      return;
    }
    const dx = this.pendingScrollX;
    const dy = this.pendingScrollY;
    this.pendingScrollX = 0;
    this.pendingScrollY = 0;
    this.onScroll(dx, dy);
  }

  centroid() {
    let x = 0;
    let y = 0;
    for (const pointer of this.pointers.values()) {
      x += pointer.x;
      y += pointer.y;
    }
    const count = this.pointers.size || 1;
    return { x: x / count, y: y / count };
  }
}

/**
 * Exponential scroll inertia in the same raw pointer units as onScroll.
 * The app applies sensitivity and scroll inversion when the returned deltas
 * are queued for the Mac.
 */
export class ScrollMomentum {
  constructor({
    decaySeconds = 0.32,
    minSpeed = 35,
    maxSpeed = 5000,
    maxStepSeconds = 0.05,
  } = {}) {
    this.decaySeconds = decaySeconds;
    this.minSpeed = minSpeed;
    this.maxSpeed = maxSpeed;
    this.maxStepSeconds = maxStepSeconds;
    this.stop();
  }

  start(vx, vy) {
    if (!Number.isFinite(vx) || !Number.isFinite(vy)) {
      this.stop();
      return false;
    }
    const speed = Math.hypot(vx, vy);
    if (speed < this.minSpeed) {
      this.stop();
      return false;
    }
    const scale = speed > this.maxSpeed ? this.maxSpeed / speed : 1;
    this.vx = vx * scale;
    this.vy = vy * scale;
    this.active = true;
    return true;
  }

  step(dtSeconds) {
    if (!this.active) {
      return { dx: 0, dy: 0, active: false };
    }
    const finite = Number.isFinite(dtSeconds) ? dtSeconds : 0;
    const dt = Math.min(Math.max(finite, 0), this.maxStepSeconds);
    if (dt === 0) {
      return { dx: 0, dy: 0, active: this.active };
    }

    const dx = this.vx * dt;
    const dy = this.vy * dt;
    const decay = Math.exp(-dt / this.decaySeconds);
    this.vx *= decay;
    this.vy *= decay;
    if (Math.hypot(this.vx, this.vy) < this.minSpeed) {
      this.stop();
    }
    return { dx, dy, active: this.active };
  }

  stop() {
    this.vx = 0;
    this.vy = 0;
    this.active = false;
  }
}

function nowMs() {
  return globalThis.performance?.now?.() ?? Date.now();
}
