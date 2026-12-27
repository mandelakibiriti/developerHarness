import test from "node:test";
import assert from "node:assert/strict";
import { model, render } from "./figure.mjs";
import { kit } from "../kit.mjs";

test("descent-bench steps match the worked example x ← x − α·f′(x)", () => {
  const m = model({ f: "(x-2)^2", from: -1, to: 5, x0: 0, rate: 0.1, steps: 3 }, kit);
  // f′(x) = 2(x−2): 0 → 0.4 → 0.72 → 0.976
  assert.deepEqual(m.iterates.map((p) => +p.x.toFixed(4)), [0, 0.4, 0.72, 0.976]);
  assert.equal(+m.iterates[0].slope.toFixed(4), -4);
  assert.equal(m.diverged, false);
});

test("a rate that is too large is reported as diverging", () => {
  const m = model({ f: "x^2", from: -2, to: 2, x0: 1, rate: 1.5, steps: 40 }, kit);
  assert.equal(m.diverged, true);
});

test("the page is standalone and offline", () => {
  const html = render({ f: "(x-2)^2", from: -1, to: 5, x0: 0, rate: 0.1 }, kit);
  assert.match(html, /^<!DOCTYPE html>/);
  assert.doesNotMatch(html, /\bsrc=|https?:\/\/(?!www\.w3\.org\/2000\/svg)/);
  assert.match(html, /Step ▸/);
});
