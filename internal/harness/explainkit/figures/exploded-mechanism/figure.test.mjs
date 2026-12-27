import test from "node:test";
import assert from "node:assert/strict";
import { model, render } from "./figure.mjs";
import { kit } from "../kit.mjs";

const parts = [{ label: "Base", w: 100, d: 80, h: 10 }, { label: "Middle", w: 80, d: 60, h: 20 }, { label: "Top", w: 40, d: 40, h: 5 }];

test("parts stack bottom-up and rise by their index times the gap", () => {
  const m = model({ parts, gap: 30 });
  assert.deepEqual(m.map((p) => [p.z0, p.z1, p.lift]), [[0, 10, 0], [10, 30, 30], [30, 35, 60]]);
});

test("each part's top face sits at its top in screen space", () => {
  const [base] = model({ parts });
  // the back corner (−w/2, −d/2) = (−50, −40) at z = 10: x = (−50 + 40)·cos 30°, y = (−50 − 40)·0.5 − 10
  const [x, y] = base.top[0];
  assert.ok(Math.abs(x - -10 * Math.cos(Math.PI / 6)) < 1e-9);
  assert.equal(y, -(50 + 40) * 0.5 - 10);
});

test("the page labels every part", () => {
  const html = render({ parts, label: "Stack" }, kit);
  for (const p of parts) assert.match(html, new RegExp(p.label));
  assert.match(html, /type="range"/);
});
