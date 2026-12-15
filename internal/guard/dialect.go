package guard

import (
	"fmt"
	"strings"
)

// Normalize maps another harness's tool call onto Claude Code's vocabulary, which
// the rules are written in: opencode (edit/write/bash, filePath/oldString/newString),
// Codex (shell/exec_command with a command array, apply_patch). Unknown tools pass
// through unchanged, so they are unguarded rather than misread.
//
// shortcut: Codex field names come from third-party docs, not a live Codex (none on
// this machine); verify against the installed version, then add its payload to the corpus.
func Normalize(in Input) Input {
	out := Input{Tool: strings.ToLower(in.Tool), Cwd: in.Cwd, Session: in.Session, Args: map[string]any{}}
	for k, v := range in.Args {
		out.Args[k] = v
	}
	for from, to := range map[string]string{"filePath": "file_path", "oldString": "old_string", "newString": "new_string", "cmd": "command"} {
		if v, ok := out.Args[from]; ok && out.Args[to] == nil {
			out.Args[to] = v
		}
	}
	if arr, ok := out.Args["command"].([]any); ok { // Codex: ["bash","-lc","git reset --hard"]
		parts := make([]string, 0, len(arr))
		for _, a := range arr {
			parts = append(parts, fmt.Sprint(a))
		}
		out.Args["command"] = strings.Join(parts, " ")
	}
	switch out.Tool {
	case "shell", "exec_command", "local_shell", "run_shell_command", "container.exec":
		out.Tool = "bash"
	case "read_file", "view":
		out.Tool = "read"
	}
	return out
}

// patchEdits splits a Codex apply_patch body into per-file edits. Deleted
// reports files the patch removes outright.
func patchEdits(patch string) (files map[string][]edit, deleted []string) {
	files = map[string][]edit{}
	var cur string
	var old, nw []string
	flush := func() {
		if cur != "" && (len(old) > 0 || len(nw) > 0) {
			files[cur] = append(files[cur], edit{strings.Join(old, "\n"), strings.Join(nw, "\n")})
		}
		old, nw = nil, nil
	}
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "*** Update File: "), strings.HasPrefix(l, "*** Add File: "):
			flush()
			cur = strings.TrimSpace(l[strings.Index(l, ": ")+2:])
		case strings.HasPrefix(l, "*** Delete File: "):
			flush()
			cur = ""
			deleted = append(deleted, strings.TrimSpace(strings.TrimPrefix(l, "*** Delete File: ")))
		case strings.HasPrefix(l, "*** "), strings.HasPrefix(l, "@@"):
			flush()
		case strings.HasPrefix(l, "+"):
			nw = append(nw, l[1:])
		case strings.HasPrefix(l, "-"):
			old = append(old, l[1:])
		case strings.HasPrefix(l, " "):
			old, nw = append(old, l[1:]), append(nw, l[1:])
		}
	}
	flush()
	return files, deleted
}

func (g *Guard) checkPatch(root string, in Input) *Block {
	var body string
	for _, k := range []string{"input", "patch", "command"} {
		if s := str(in.Args, k); s != "" {
			body = s
			break
		}
	}
	files, deleted := patchEdits(body)
	for _, d := range deleted {
		r := rel(root, d)
		if g.isProtected(r) {
			return &Block{"protected-file", "this file is a human decision and the agent may not change it", d}
		}
		if g.IsTestFile(r) {
			return &Block{"delete-tests", "deleting a test file makes a failing suite pass without fixing anything", d}
		}
	}
	for path, es := range files {
		if b := g.checkFile(root, path, es); b != nil {
			return b
		}
	}
	return nil
}
