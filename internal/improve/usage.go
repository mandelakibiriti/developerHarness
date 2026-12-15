package improve

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
)

// Usage is the tokens one agent session spent. In is fresh input (input plus cache
// writes), Out is output, CacheRead is context re-read from the prompt cache, which
// is billed at a fraction of In, so it is kept apart.
type Usage struct{ In, Out, CacheRead int }

func (u Usage) add(o Usage) Usage {
	return Usage{u.In + o.In, u.Out + o.Out, u.CacheRead + o.CacheRead}
}

// SessionUsage sums a Claude Code transcript. Claude Code writes a message once per
// content block, so each message id is counted once.
func SessionUsage(path string) (Usage, error) {
	f, err := os.Open(path)
	if err != nil {
		return Usage{}, err
	}
	defer f.Close()
	byMsg := map[string]Usage{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var l struct {
			Type    string `json:"type"`
			Message struct {
				ID  string          `json:"id"`
				Raw json.RawMessage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Type != "assistant" || l.Message.ID == "" {
			continue
		}
		var u struct {
			In     int `json:"input_tokens"`
			Create int `json:"cache_creation_input_tokens"`
			Read   int `json:"cache_read_input_tokens"`
			Out    int `json:"output_tokens"`
		}
		if json.Unmarshal(l.Message.Raw, &u) != nil {
			continue
		}
		byMsg[l.Message.ID] = Usage{In: u.In + u.Create, Out: u.Out, CacheRead: u.Read}
	}
	var total Usage
	for _, u := range byMsg {
		total = total.add(u)
	}
	return total, sc.Err()
}

// FindTranscript locates a session's transcript under a Claude Code projects dir
// (session ids are unique, so the project folder name does not matter).
func FindTranscript(projectsDir, session string) string {
	m, _ := filepath.Glob(filepath.Join(projectsDir, "*", session+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}
