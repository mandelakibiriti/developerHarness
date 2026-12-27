import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { checkProps } from "./props.mjs";

const bench = JSON.parse(readFileSync(new URL("./descent-bench/figure.json", import.meta.url)));

test("defaults fill in and good props pass", () => {
  const { props, errors } = checkProps(bench.props, { f: "x^2", from: -2, to: 2, x0: 1, rate: 0.1 });
  assert.deepEqual(errors, []);
  assert.equal(props.steps, 12);
});

test("wrong, missing and unknown props are named so the model can fix them", () => {
  const { errors } = checkProps(bench.props, { f: "x^2", from: "-2", to: 2, rate: 20, colour: "red", steps: 2.5 });
  assert.deepEqual(errors.sort(), [
    "props.colour is not a prop of this figure (it takes f, from, to, x0, rate, steps, label)",
    "props.from should be a number, not \"-2\"",
    "props.rate should be at most 10",
    "props.steps should be a whole number, not 2.5",
    "props.x0 is required",
  ]);
});

test("every figure's example is valid against its own schema", async () => {
  const { kit } = await import("./kit.mjs");
  for (const name of ["descent-bench", "profile-gauge", "exploded-mechanism"]) {
    const f = JSON.parse(readFileSync(new URL(`./${name}/figure.json`, import.meta.url)));
    const { props, errors } = checkProps(f.props, f.example);
    assert.deepEqual(errors, [], name);
    const { render } = await import(`./${name}/figure.mjs`);
    assert.match(render(props, kit), /^<!DOCTYPE html>/, name);
  }
});
