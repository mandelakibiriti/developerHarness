package harness

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// A blueprint is floorplan/plan.json. A component can own a sub-blueprint,
// stored at floorplan/plans/<a>__<b>.json for the path a/b. Generating again
// merges into what is there; nothing is replaced.

const maxPlanDepth = 4

var planSeg = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// planFile maps a slash-separated component path ("" = top level) to its file.
func (rt *Runtime) planFile(parent string) (string, error) {
	if parent == "" {
		return filepath.Join(rt.floorplanDir(), "plan.json"), nil
	}
	segs := strings.Split(parent, "/")
	if len(segs) > maxPlanDepth {
		return "", errors.New("blueprint nested too deep")
	}
	for _, s := range segs {
		if !planSeg.MatchString(s) {
			return "", errors.New("bad component id: " + s)
		}
	}
	return filepath.Join(rt.floorplanDir(), "plans", strings.Join(segs, "__")+".json"), nil
}

func readPlan(path string) (map[string]any, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var v map[string]any
	if json.Unmarshal(b, &v) != nil {
		return nil, false
	}
	return v, true
}

func list(v map[string]any, key string) []any {
	l, _ := v[key].([]any)
	return l
}

func fieldStr(v any, key string) string {
	m, _ := v.(map[string]any)
	s, _ := m[key].(string)
	return s
}

// appendNew returns old plus the items of add whose key is not yet present.
func appendNew(old, add []any, key func(any) string) []any {
	out := append([]any(nil), old...)
	seen := map[string]bool{}
	for _, o := range old {
		seen[key(o)] = true
	}
	for _, a := range add {
		if k := key(a); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	return out
}

// mergePlan adds the components, endpoints, screens and build steps of add that
// old does not have. Existing entries are kept as they are.
func mergePlan(old, add map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range old {
		out[k] = v
	}
	if _, ok := out["goal"]; !ok {
		out["goal"] = add["goal"]
	}
	id := func(v any) string { return fieldStr(v, "id") }
	out["components"] = appendNew(list(old, "components"), list(add, "components"), id)
	out["screens"] = appendNew(list(old, "screens"), list(add, "screens"), id)
	out["endpoints"] = appendNew(list(old, "endpoints"), list(add, "endpoints"),
		func(v any) string { return fieldStr(v, "method") + " " + fieldStr(v, "path") })
	known := map[string]bool{}
	for _, c := range list(out, "components") {
		known[id(c)] = true
	}
	var steps []any
	for _, s := range append(list(old, "build_order"), list(add, "build_order")...) {
		if name, _ := s.(string); known[name] {
			steps = append(steps, s)
		}
	}
	out["build_order"] = appendNew(nil, steps, func(v any) string { s, _ := v.(string); return s })
	return out
}

// subPlans lists which components of the plan at parent already have a sub-blueprint.
func (rt *Runtime) subPlans(parent string, plan map[string]any) []string {
	subs := []string{}
	for _, c := range list(plan, "components") {
		cid := fieldStr(c, "id")
		child := cid
		if parent != "" {
			child = parent + "/" + cid
		}
		if p, err := rt.planFile(child); err == nil {
			if _, err := os.Stat(p); err == nil {
				subs = append(subs, cid)
			}
		}
	}
	return subs
}
