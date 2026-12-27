// props.mjs: checks a figure's props against its figure.json schema (the small
// part of JSON Schema figures use) and fills in defaults. A model's mistakes
// come back as problems it can fix, never as a broken figure.

const kind = (v) => (Array.isArray(v) ? "array" : v === null ? "null" : typeof v);

export function checkProps(schema, value, at = "props") {
  const errors = [];
  const walk = (s, v, path) => {
    if (v === undefined) return "default" in s ? structuredClone(s.default) : undefined;
    const t = s.type;
    if (t === "integer" ? !Number.isInteger(v) : t === "number" ? !Number.isFinite(v) : t && kind(v) !== t) {
      errors.push(`${path} should be ${t === "integer" ? "a whole number" : t === "array" ? "a list" : "a " + t}, not ${JSON.stringify(v)}`);
      return v;
    }
    if (s.enum && !s.enum.includes(v)) errors.push(`${path} should be one of ${s.enum.join(", ")}`);
    if (typeof v === "number") {
      if (s.minimum !== undefined && v < s.minimum) errors.push(`${path} should be at least ${s.minimum}`);
      if (s.maximum !== undefined && v > s.maximum) errors.push(`${path} should be at most ${s.maximum}`);
    }
    if (typeof v === "string" && s.maxLength !== undefined && v.length > s.maxLength) errors.push(`${path} should be at most ${s.maxLength} characters`);
    if (Array.isArray(v)) {
      if (s.minItems !== undefined && v.length < s.minItems) errors.push(`${path} needs at least ${s.minItems} items`);
      if (s.maxItems !== undefined && v.length > s.maxItems) errors.push(`${path} takes at most ${s.maxItems} items`);
      return s.items ? v.map((x, i) => walk(s.items, x, `${path}[${i}]`)) : v;
    }
    if (kind(v) === "object" && s.properties) {
      const out = {};
      for (const r of s.required || []) if (v[r] === undefined) errors.push(`${path}.${r} is required`);
      for (const k of Object.keys(v)) if (!(k in s.properties)) errors.push(`${path}.${k} is not a prop of this figure (it takes ${Object.keys(s.properties).join(", ")})`);
      for (const [k, ps] of Object.entries(s.properties)) { const x = walk(ps, v[k], `${path}.${k}`); if (x !== undefined) out[k] = x; }
      return out;
    }
    return v;
  };
  const props = walk(schema, value ?? {}, at);
  return { props, errors };
}
