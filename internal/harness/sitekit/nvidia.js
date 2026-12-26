// A same-origin relay to NVIDIA's API, which sends no CORS headers, so the
// reader's tutor can call it from the browser. It forwards the reader's own
// key on two paths only and keeps nothing. Written by the harness.
const BASE = "https://integrate.api.nvidia.com/v1/";
const METHOD = { models: "GET", "chat/completions": "POST" };

module.exports = async (req, res) => {
  const path = String((req.query && req.query.path) || "");
  if (!METHOD[path]) {
    res.statusCode = 400;
    return res.end("path must be models or chat/completions");
  }
  if (req.method !== METHOD[path]) {
    res.statusCode = 405;
    return res.end("method not allowed");
  }
  const auth = String(req.headers.authorization || "");
  if (!auth.startsWith("Bearer ")) {
    res.statusCode = 401;
    return res.end("missing key");
  }
  let r;
  try {
    r = await fetch(BASE + path, {
      method: req.method,
      headers: { authorization: auth, "content-type": "application/json", accept: req.headers.accept || "*/*" },
      body: req.method === "POST" ? JSON.stringify(req.body || {}) : undefined,
    });
  } catch (e) {
    res.statusCode = 502;
    return res.end("could not reach NVIDIA");
  }
  res.statusCode = r.status;
  res.setHeader("content-type", r.headers.get("content-type") || "application/json");
  res.setHeader("cache-control", "no-store");
  if (!r.body) return res.end();
  const reader = r.body.getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    res.write(Buffer.from(value));
  }
  res.end();
};
