import test from "node:test";
import assert from "node:assert/strict";

import { ScrollMomentum, TrackpadGestures } from "./trackpad.mjs";

function harness(options = {}) {
  const calls = [];
  const gestures = new TrackpadGestures({
    tapMaxMs: 400,
    moveSlop: 10,
    onMove: (dx, dy) => calls.push(["move", dx, dy]),
    onScroll: (dx, dy) => calls.push(["scroll", dx, dy]),
    onLeftClick: () => calls.push(["left"]),
    onRightClick: () => calls.push(["right"]),
    ...options,
  });
  return { gestures, calls };
}

function trackedHarness(options = {}) {
  const calls = [];
  const gestures = new TrackpadGestures({
    tapMaxMs: 400,
    moveSlop: 10,
    doubleTapMs: 300,
    onMove: (dx, dy) => calls.push(["move", dx, dy]),
    onScroll: (dx, dy) => calls.push(["scroll", dx, dy]),
    onLeftClick: () => calls.push(["left"]),
    onRightClick: () => calls.push(["right"]),
    onDragStart: () => calls.push(["drag-start"]),
    onDragEnd: () => calls.push(["drag-end"]),
    onFling: (vx, vy) => calls.push(["fling", vx, vy]),
    ...options,
  });
  return { gestures, calls };
}

test("a quick single-finger tap is a left click without cursor movement", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 1_000);
  gestures.move(1, 102, 100, 1_020);
  gestures.move(1, 102, 103, 1_040);
  gestures.up(1, 1_100);

  assert.deepEqual(calls, [["left"]]);
});

test("a single-finger drag starts after the slop and carries the early movement", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 1_000);
  gestures.move(1, 104, 100, 1_010);
  gestures.move(1, 109, 100, 1_020);
  assert.deepEqual(calls, [], "movement below the tap slop must not move the cursor");

  gestures.move(1, 112, 100, 1_030);
  gestures.move(1, 112, 104, 1_040);
  gestures.up(1, 1_100);

  assert.deepEqual(calls, [
    ["move", 12, 0],
    ["move", 0, 4],
  ]);
});

test("a long stationary press is not a tap", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 401);

  assert.deepEqual(calls, []);
});

test("two-finger movement scrolls by centroid movement and never moves the cursor", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.down(2, 140, 100, 20);
  gestures.move(1, 100, 88, 40);
  gestures.move(2, 140, 88, 50);
  gestures.move(1, 100, 84, 70);
  gestures.move(2, 140, 84, 80);
  gestures.up(1, 90);
  gestures.up(2, 100);

  assert.deepEqual(calls, [
    ["scroll", 0, -6],
    ["scroll", 0, -6],
    ["scroll", 0, -2],
    ["scroll", 0, -2],
  ]);
});

test("two-finger diagonal movement scrolls on both axes", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.down(2, 140, 100, 0);
  gestures.move(1, 112, 90, 10);
  gestures.move(2, 152, 90, 20);
  gestures.up(1, 100);
  gestures.up(2, 110);

  assert.deepEqual(calls, [
    ["scroll", 6, -5],
    ["scroll", 6, -5],
  ]);
});

test("a two-finger tap is a right click and does not scroll", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.down(2, 150, 100, 30);
  gestures.up(2, 100);
  gestures.up(1, 110);

  assert.deepEqual(calls, [["right"]]);
});

test("lifting one finger after scrolling does not turn the remaining finger into cursor movement", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.down(2, 140, 100, 10);
  gestures.move(1, 100, 80, 30);
  gestures.up(1, 50);
  gestures.move(2, 140, 60, 60);
  gestures.up(2, 80);

  assert.deepEqual(calls, [["scroll", 0, -10]]);
});

test("a third finger suppresses scrolling and taps until every finger is lifted", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.down(2, 140, 100, 10);
  gestures.move(1, 100, 80, 30);
  gestures.down(3, 180, 100, 40);
  gestures.move(2, 140, 60, 50);
  gestures.up(3, 60);
  gestures.move(1, 100, 70, 70);
  gestures.up(1, 80);
  gestures.up(2, 90);

  assert.deepEqual(calls, [["scroll", 0, -10]]);
});

test("a cancelled touch never produces a click", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.cancel(1, 20);
  gestures.up(1, 30);

  assert.deepEqual(calls, []);
});

test("minor jitter during a two-finger tap does not scroll and still produces a right click", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.down(2, 140, 100, 20);
  gestures.move(1, 102, 100, 30);
  gestures.move(2, 140, 101, 40);
  gestures.up(1, 100);
  gestures.up(2, 120);

  assert.deepEqual(calls, [["right"]]);
});

test("a new touch sequence has fresh state", () => {
  const { gestures, calls } = harness();
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 50);
  gestures.down(2, 200, 200, 200);
  gestures.move(2, 210, 200, 220);
  gestures.up(2, 250);

  assert.deepEqual(calls, [["left"], ["move", 10, 0]]);
});

test("unknown and duplicate pointer events are ignored", () => {
  const { gestures, calls } = harness();
  gestures.move(9, 10, 10, 0);
  gestures.up(9, 1);
  gestures.down(1, 100, 100, 0);
  gestures.down(1, 120, 120, 10);
  gestures.up(1, 50);

  assert.deepEqual(calls, [["left"]]);
});

test("double-tap then dragging starts a held left-button drag without an extra click", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 100, 1_000);
  gestures.up(1, 1_050);

  gestures.down(2, 100, 100, 1_200);
  gestures.move(2, 102, 100, 1_210);
  gestures.move(2, 107, 100, 1_220);
  assert.deepEqual(calls, [["left"]], "drag must not begin before crossing the movement slop");

  gestures.move(2, 112, 100, 1_230);
  gestures.move(2, 122, 100, 1_240);
  gestures.up(2, 1_250);

  assert.deepEqual(calls, [
    ["left"],
    ["drag-start"],
    ["move", 12, 0],
    ["move", 10, 0],
    ["drag-end"],
  ]);
});

test("two taps without movement are just two left clicks", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 60);
  gestures.down(2, 100, 100, 150);
  gestures.up(2, 200);

  assert.deepEqual(calls, [["left"], ["left"]]);
});

test("a second tap that arrives too late is not treated as double-tap drag", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 50);
  gestures.down(2, 100, 100, 500);
  gestures.move(2, 120, 100, 520);
  gestures.up(2, 550);

  assert.deepEqual(calls, [["left"], ["move", 20, 0]]);
});

test("a second tap far away is not treated as double-tap drag", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 50);
  gestures.down(2, 180, 100, 150);
  gestures.move(2, 200, 100, 170);
  gestures.up(2, 200);

  assert.deepEqual(calls, [["left"], ["move", 20, 0]]);
});

test("a third finger arriving during drag ends it and does not start scrolling", () => {
  const { gestures, calls } = trackedHarness({ flingMinSpeed: 10_000 });
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 50);
  gestures.down(2, 100, 100, 150);
  gestures.move(2, 112, 100, 170);
  gestures.down(3, 140, 100, 180);
  gestures.move(2, 132, 100, 190);
  gestures.move(3, 160, 100, 200);
  gestures.up(2, 210);
  gestures.up(3, 220);

  assert.deepEqual(calls, [
    ["left"],
    ["drag-start"],
    ["move", 12, 0],
    ["drag-end"],
  ]);
});

test("a second finger during a pending double-tap turns into a two-finger scroll", () => {
  const { gestures, calls } = trackedHarness({ flingMinSpeed: 10_000 });
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 50);
  gestures.down(2, 100, 100, 150);
  gestures.down(3, 140, 100, 160);
  gestures.move(2, 100, 90, 170);
  gestures.move(3, 140, 90, 180);
  gestures.up(2, 190);
  gestures.up(3, 200);

  assert.deepEqual(calls, [
    ["left"],
    ["scroll", 0, -5],
    ["scroll", 0, -5],
  ]);
});

test("after a double-tap click the next touch starts a new click sequence", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 50);
  gestures.down(2, 100, 100, 150);
  gestures.up(2, 200);

  gestures.down(3, 100, 100, 300);
  gestures.move(3, 112, 100, 320);
  gestures.up(3, 350);

  assert.deepEqual(calls, [["left"], ["left"], ["move", 12, 0]]);
});

test("a fast two-finger release reports the centroid velocity for inertia", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 200, 0);
  gestures.down(2, 200, 200, 0);
  gestures.move(1, 100, 190, 10);
  gestures.move(2, 200, 190, 20);
  gestures.move(1, 100, 180, 30);
  gestures.move(2, 200, 180, 40);
  gestures.up(1, 45);
  gestures.up(2, 45);

  const flings = calls.filter(([kind]) => kind === "fling");
  assert.equal(flings.length, 1);
  assert.ok(Math.abs(flings[0][1]) < 1e-9);
  assert.ok(Math.abs(flings[0][2] - -500) < 1e-9);
});

test("pausing before lifting the fingers does not start inertia", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 200, 0);
  gestures.down(2, 200, 200, 0);
  gestures.move(1, 100, 190, 10);
  gestures.move(2, 200, 190, 20);
  gestures.move(1, 100, 180, 30);
  gestures.move(2, 200, 180, 40);
  gestures.up(1, 150);
  gestures.up(2, 150);

  assert.equal(calls.filter(([kind]) => kind === "fling").length, 0);
});

test("slow scrolling release stays below the inertia threshold", () => {
  const { gestures, calls } = trackedHarness({ flingMinSpeed: 10_000 });
  gestures.down(1, 100, 200, 0);
  gestures.down(2, 200, 200, 0);
  gestures.move(1, 100, 190, 10);
  gestures.move(2, 200, 190, 20);
  gestures.move(1, 100, 180, 30);
  gestures.move(2, 200, 180, 40);
  gestures.up(1, 45);
  gestures.up(2, 45);

  assert.equal(calls.filter(([kind]) => kind === "fling").length, 0);
});

test("a third finger suppresses the fling as well as scrolling", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 200, 0);
  gestures.down(2, 200, 200, 0);
  gestures.move(1, 100, 190, 10);
  gestures.move(2, 200, 190, 20);
  gestures.down(3, 300, 200, 25);
  gestures.move(1, 100, 180, 30);
  gestures.move(2, 200, 180, 40);
  gestures.up(1, 45);
  gestures.up(2, 45);
  gestures.up(3, 45);

  assert.equal(calls.filter(([kind]) => kind === "fling").length, 0);
});

test("fresh interaction reset forgets a pending double-tap chain", () => {
  const { gestures, calls } = trackedHarness();
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 50);
  gestures.resetInteraction();
  gestures.down(2, 100, 100, 150);
  gestures.move(2, 120, 100, 170);
  gestures.up(2, 200);

  assert.deepEqual(calls, [["left"], ["move", 20, 0]]);
});

test("holding one finger still triggers one right click and suppresses later movement", () => {
  const { gestures, calls } = trackedHarness({ longPressMs: 500 });
  gestures.down(1, 100, 100, 1_000);
  assert.equal(gestures.checkLongPress(1_400), false);
  assert.deepEqual(calls, []);

  assert.equal(gestures.checkLongPress(1_500), true);
  assert.deepEqual(calls, [["right"]]);

  gestures.move(1, 116, 100, 1_520);
  gestures.up(1, 1_600);
  assert.deepEqual(calls, [["right"]]);
});

test("moving before the long-press threshold cancels the right click", () => {
  const { gestures, calls } = trackedHarness({ longPressMs: 500 });
  gestures.down(1, 100, 100, 1_000);
  gestures.move(1, 116, 100, 1_100);
  assert.equal(gestures.checkLongPress(1_600), false);
  gestures.up(1, 1_700);

  assert.deepEqual(calls, [["move", 16, 0]]);
});

test("a second tap waiting for drag is never turned into a long-press right click", () => {
  const { gestures, calls } = trackedHarness({ longPressMs: 500 });
  gestures.down(1, 100, 100, 0);
  gestures.up(1, 50);
  gestures.down(2, 100, 100, 150);
  assert.equal(gestures.checkLongPress(650), false);
  gestures.move(2, 112, 100, 700);
  gestures.up(2, 750);

  assert.deepEqual(calls, [
    ["left"],
    ["drag-start"],
    ["move", 12, 0],
    ["drag-end"],
  ]);
});

test("a second finger cancels long-press right click", () => {
  const { gestures, calls } = trackedHarness({ longPressMs: 500 });
  gestures.down(1, 100, 100, 0);
  gestures.down(2, 140, 100, 100);
  assert.equal(gestures.checkLongPress(600), false);
  gestures.cancel(1, 610);
  gestures.cancel(2, 610);

  assert.deepEqual(calls, []);
});

test("small jitter below the tap slop still counts as holding still", () => {
  const { gestures, calls } = trackedHarness({ longPressMs: 500 });
  gestures.down(1, 100, 100, 0);
  gestures.move(1, 104, 100, 80);
  assert.equal(gestures.checkLongPress(500), true);
  gestures.up(1, 540);

  assert.deepEqual(calls, [["right"]]);
});

test("scroll momentum decays, emits movement, and eventually stops", () => {
  const momentum = new ScrollMomentum({
    decaySeconds: 0.3,
    minSpeed: 30,
    maxSpeed: 2000,
  });
  assert.equal(momentum.start(1000, 0), true);

  let totalX = 0;
  let frames = 0;
  let step;
  do {
    step = momentum.step(0.016);
    totalX += step.dx;
    frames += 1;
    assert.ok(frames < 200, "momentum should come to rest");
  } while (step.active);

  assert.ok(totalX > 80, "momentum should travel a visible distance");
  assert.equal(momentum.active, false);
  assert.equal(momentum.step(0.016).dx, 0);
});

test("scroll momentum clamps an excessive initial speed", () => {
  const momentum = new ScrollMomentum({ maxSpeed: 2000 });
  assert.equal(momentum.start(100_000, -100_000), true);
  assert.ok(Math.hypot(momentum.vx, momentum.vy) <= 2000 + 1e-9);
});

test("scroll momentum ignores speeds below its threshold and stop clears active motion", () => {
  const momentum = new ScrollMomentum();
  assert.equal(momentum.start(10, 0), false);
  assert.equal(momentum.active, false);

  assert.equal(momentum.start(1000, 0), true);
  momentum.stop();
  assert.equal(momentum.active, false);
  assert.deepEqual(momentum.step(0.016), { dx: 0, dy: 0, active: false });
});

test("scroll momentum limits the distance from a very long frame gap", () => {
  const momentum = new ScrollMomentum({ maxSpeed: 2000, maxStepSeconds: 0.05 });
  momentum.start(2000, 0);
  const step = momentum.step(10);
  assert.ok(Math.abs(step.dx) <= 2000 * 0.05 + 1e-9);
});
