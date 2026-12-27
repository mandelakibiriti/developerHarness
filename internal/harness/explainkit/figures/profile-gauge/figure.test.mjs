import test from "node:test";
import assert from "node:assert/strict";
import { model, render } from "./figure.mjs";
import { kit } from "../kit.mjs";

const props = { min: 0, max: 4, value: 0.7, zones: [{ to: 1, label: "learning", tone: "ok" }, { to: 2.5, label: "stuck" }, { to: 4, label: "diverging", tone: "err" }] };

test("profile-gauge reads the value's zone and maps the range onto the dial", () => {
  const m = model(props);
  assert.equal(m.zone, "learning");
  assert.equal(m.angle(0), -210);
  assert.equal(m.angle(4), 30);
  assert.equal(m.angle(2), -90); // the middle points straight up
  assert.equal(m.zoneOf(3).label, "diverging");
  assert.equal(m.zoneOf(99).label, "diverging"); // clamped
});

test("zones that stop short of max get a filler band", () => {
  assert.equal(model({ ...props, zones: [{ to: 1, label: "a" }] }).bands.length, 2);
});

test("the page is standalone", () => {
  const html = render({ ...props, label: "Loss", unit: "" }, kit);
  assert.match(html, /^<!DOCTYPE html>/);
  assert.match(html, /type="range"/);
});
