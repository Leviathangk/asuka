// panButtons and Gesture.button in src/interaction.js: nested views route
// each pointer button to the innermost view that accepts it, middle-button
// drags suppress browser autoscroll (preventDefault on pointerdown and
// mousedown), secondary-button drags suppress contextmenu, and each Pan
// event encodes Gesture.button.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Event, PointerButton, Reader } from "../src/ops.js";

globalThis.window ??= { addEventListener() {} };
const { Interaction } = await import("../src/interaction.js");

function makeEl(parent, node) {
  const el = {
    parentElement: parent,
    asukaNode: node,
    style: {},
    classList: { add() {}, remove() {}, contains() { return false; } },
    matches() { return false; },
    getBoundingClientRect() { return { left: 0, top: 0, right: 200, bottom: 200 }; },
    setPointerCapture() {},
    addEventListener() {},
    removeEventListener() {},
  };
  if (node) node.el = el;
  return el;
}

function makeHarness() {
  const handlers = new Map();
  const container = {
    addEventListener(type, fn) { handlers.set(type, fn); },
  };
  const events = [];
  const host = {
    container,
    dispatch(bytes) {
      const r = new Reader(bytes);
      const id = r.u32();
      const kind = r.u16();
      if (kind === Event.Pan) {
        const state = r.u8();
        const x = r.f32(), y = r.f32();
        const tx = r.f32(), ty = r.f32();
        r.f32(); r.f32(); r.f32(); r.f32();
        const button = r.u8();
        events.push({ id, kind, state, x, y, tx, ty, button });
      } else {
        events.push({ id, kind });
      }
    },
    emit(n, kind, encode) {
      if (n.listening(kind)) this.dispatch(encode(n.id));
    },
    menus: { open() { events.push({ menu: true }); } },
  };
  const ix = new Interaction(host);
  const fire = (type, ev) => {
    const e = {
      isPrimary: true, pointerId: 1, pointerType: "mouse", timeStamp: 100,
      clientX: 10, clientY: 10, button: 0, prevented: false,
      preventDefault() { this.prevented = true; },
      ...ev,
    };
    handlers.get(type)?.(e);
    return e;
  };
  return { host, ix, container, events, fire };
}

function makeNode(id, { listen = [Event.Pan], panButtons } = {}) {
  const set = new Set(listen);
  return { id, panButtons, listening: (k) => set.has(k) };
}

test("nested views route primary to inner board and middle to outer viewport", () => {
  const { container, events, fire } = makeHarness();
  const vp = makeNode(1, { panButtons: 4 }); // [.middle]
  const vpEl = makeEl(container, vp);
  const board = makeNode(2); // default [.primary]
  const boardEl = makeEl(vpEl, board);

  // Left drag on inner board -> board with button Primary (0).
  fire("pointerdown", { target: boardEl, button: 0, clientX: 10, clientY: 10, timeStamp: 100 });
  fire("pointermove", { target: boardEl, button: 0, clientX: 40, clientY: 10, timeStamp: 116 });
  fire("pointerup", { target: boardEl, button: 0, clientX: 40, clientY: 10, timeStamp: 132 });
  assert.equal(events.length, 2);
  assert.deepEqual(events.map((e) => [e.id, e.state, e.button]), [[2, 0, PointerButton.Primary], [2, 2, PointerButton.Primary]]);

  // Middle drag on inner board -> bypasses board, hits outer viewport with button Middle (2), prevents autoscroll.
  events.length = 0;
  const md = fire("mousedown", { target: boardEl, button: 1 });
  const pd = fire("pointerdown", { target: boardEl, button: 1, clientX: 10, clientY: 10, timeStamp: 200 });
  fire("pointermove", { target: boardEl, button: 1, clientX: 50, clientY: 30, timeStamp: 216 });
  fire("pointerup", { target: boardEl, button: 1, clientX: 50, clientY: 30, timeStamp: 232 });
  assert.equal(md.prevented, true);
  assert.equal(pd.prevented, true);
  assert.deepEqual(events.map((e) => [e.id, e.state, e.button]), [[1, 0, PointerButton.Middle], [1, 2, PointerButton.Middle]]);

  // Right drag hits neither.
  events.length = 0;
  fire("pointerdown", { target: boardEl, button: 2, clientX: 10, clientY: 10, timeStamp: 300 });
  fire("pointermove", { target: boardEl, button: 2, clientX: 50, clientY: 10, timeStamp: 316 });
  fire("pointerup", { target: boardEl, button: 2, clientX: 50, clientY: 10, timeStamp: 332 });
  assert.equal(events.length, 0);
});

test("secondary pan reports Secondary button and suppresses contextmenu after drag", () => {
  const { container, events, fire } = makeHarness();
  const n = makeNode(5, { listen: [Event.Pan, Event.LongPress], panButtons: 2 }); // [.secondary]
  const el = makeEl(container, n);

  // Right drag -> pans with Secondary (1) and suppresses following contextmenu.
  fire("pointerdown", { target: el, button: 2, clientX: 10, clientY: 10, timeStamp: 100 });
  fire("pointermove", { target: el, button: 2, clientX: 50, clientY: 10, timeStamp: 116 });
  fire("pointerup", { target: el, button: 2, clientX: 50, clientY: 10, timeStamp: 132 });
  const ctx = fire("contextmenu", { target: el, button: 2 });
  assert.equal(ctx.prevented, true);
  assert.deepEqual(events.map((e) => [e.id, e.kind, e.button]), [[5, Event.Pan, PointerButton.Secondary], [5, Event.Pan, PointerButton.Secondary]]);

  // Right click without dragging -> still fires LongPress via contextmenu.
  events.length = 0;
  fire("pointerdown", { target: el, button: 2, clientX: 10, clientY: 10, timeStamp: 200 });
  fire("pointerup", { target: el, button: 2, clientX: 10, clientY: 10, timeStamp: 210 });
  const ctx2 = fire("contextmenu", { target: el, button: 2 });
  assert.equal(ctx2.prevented, true);
  assert.deepEqual(events, [{ id: 5, kind: Event.LongPress }]);
});
