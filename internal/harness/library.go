package harness

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// --- Library: every document of every topic, and what waits for review ---
//
//	GET /api/craft/library   {docs, queue, root}
//
// A document's state comes from its topic's gates in status.json: plan.md
// from the plan gate, notes.md and sources.json from the notes gate, an
// explainer from the explainer gate (approved only for the version it names)
// and the publish gate. The queue is every gate waiting for a person.

type libDoc struct {
	ID        string `json:"id"` // domain/topic/file
	Domain    string `json:"domain"`
	Topic     string `json:"topic"`
	TopicName string `json:"topic_title"`
	File      string `json:"file"`
	Kind      string `json:"kind"`  // plan | notes | sources | explainer | figure | build
	State     string `json:"state"` // draft | review | approved | changes | published
	Updated   string `json:"updated"`
	Size      int64  `json:"size"`
	Published string `json:"published_url,omitempty"`
}

type libGate struct {
	Domain    string `json:"domain"`
	Topic     string `json:"topic"`
	TopicName string `json:"topic_title"`
	Gate      string `json:"gate"`
	State     string `json:"state"`
	At        string `json:"at"`
	Comment   string `json:"comment,omitempty"`
}

// docState is a file's state from the gate that covers it.
func docState(st topicState, gateName, file string) string {
	g, ok := st.Gates[gateName]
	if !ok || g.State == "" {
		return "draft"
	}
	if gateName == "explainer" && g.State == "approved" {
		for _, f := range g.Files {
			if f == file {
				if p := st.Gates["publish"]; p.State == "approved" && st.PublishedURL != "" {
					return "published"
				}
				return "approved"
			}
		}
		return "draft" // another version was approved
	}
	return g.State
}

func (rt *Runtime) handleLibrary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	root, err := knowledgeRoot()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	docs, queue := []libDoc{}, []libGate{}
	for _, d := range listDomains(root) {
		for _, t := range d.Topics {
			td := filepath.Join(root, d.Domain, "topics", t.ID)
			add := func(file, kind, gate string) {
				fi, err := os.Stat(filepath.Join(td, filepath.FromSlash(file)))
				if err != nil || fi.IsDir() {
					return
				}
				doc := libDoc{ID: d.Domain + "/" + t.ID + "/" + file, Domain: d.Domain, Topic: t.ID, TopicName: t.Title,
					File: file, Kind: kind, State: "draft", Updated: fi.ModTime().UTC().Format(time.RFC3339), Size: fi.Size()}
				if gate != "" {
					doc.State = docState(t, gate, file)
				}
				if doc.State == "published" {
					doc.Published = t.PublishedURL
				}
				docs = append(docs, doc)
			}
			add("plan.md", "plan", "plan")
			if t.Notes {
				add("notes.md", "notes", "notes")
			}
			if t.Sources > 0 { // not the empty starter list
				add("sources.json", "sources", "notes")
			}
			for _, e := range t.Explainers {
				add(e, "explainer", "explainer")
			}
			for _, f := range t.Figures {
				add(f, "figure", "")
			}
			add("build/README.md", "build", "")
			for name, g := range t.Gates {
				if g.State == "review" {
					queue = append(queue, libGate{Domain: d.Domain, Topic: t.ID, TopicName: t.Title, Gate: name, State: g.State, At: g.At, Comment: g.Comment})
				}
			}
		}
	}
	sort.SliceStable(queue, func(i, j int) bool { return queue[i].At < queue[j].At }) // oldest first
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"root": homeRel(root), "docs": docs, "queue": queue})
}
