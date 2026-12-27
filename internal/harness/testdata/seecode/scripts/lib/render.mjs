// A stand-in for the seecode skill's renderer, for tests: loop and flowchart
// render, any other type fails the way seecode reports a bad type.
export function renderSpec(spec) {
  if (["loop", "flowchart", "isometric", "exploded"].includes(spec.type)) {
    return { ok: true, html: `<!DOCTYPE html><html><body><svg data-type="${spec.type}" data-fonts="${spec.fonts}" data-watermark="${spec.watermark}"></svg></body></html>` };
  }
  return { ok: false, problems: [{ code: "E_TYPE", at: "type", msg: `unknown type "${spec.type}"`, fix: "use one of: loop, flowchart, isometric, exploded" }] };
}
