package harness

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/devex/harness/internal/localdb"
	"github.com/devex/harness/internal/storesync"
)

// handleSecret is Settings › Secret: one string that signs this install in to the store and
// encrypts its backups (localdb/secret.go). Whether one exists is a GET; anything that reveals a
// value is a POST, which only this hub's own page may make (proxy.SameOrigin).
//
//	GET  /api/secret   {has, file, oldKey, store, storeFromSecret}
//	POST /api/secret   {action: "new"}                       -> {value: the secret}, once it is made
//	                   {action: "import", secret, replace?}
//	                   {action: "show", what: secret|store-token|store-hash|backup-key} -> {value}
func (rt *Runtime) handleSecret(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	if r.Method == http.MethodPost {
		var in struct {
			Action, Secret, What string
			Replace              bool
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		v, err := secretAction(in.Action, in.Secret, in.What, in.Replace)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if v != "" {
			out["value"] = v
		}
	} else if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sec, err := localdb.ReadSecret()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_, oldErr := os.Stat(localdb.KeyPath())
	out["has"], out["file"], out["oldKey"] = sec != nil, homeRel(localdb.SecretPath()), oldErr == nil
	out["fileFromEnv"] = os.Getenv("HARNESS_SECRET_FILE") != "" // exported in the terminal that started the hub
	out["store"] = rt.cfg.Store != nil
	out["storeFromSecret"] = sec != nil && rt.cfg.Store != nil && os.Getenv(storesync.TokenEnv) == "" && rt.cfg.Store.Token == ""
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

func secretAction(action, secret, what string, replace bool) (string, error) {
	switch action {
	case "new":
		return localdb.NewSecret()
	case "import":
		return "", localdb.ImportSecret(secret, replace)
	case "show":
		return SecretValue(what)
	}
	return "", errors.New("action must be new, import or show")
}

// SecretValue is the secret, or one value made from it: what the store keeps, what it is sent, or
// the backup key the store's Backups page opens a backup with.
func SecretValue(what string) (string, error) {
	sec, err := localdb.ReadSecret()
	if err != nil {
		return "", err
	}
	if sec == nil {
		return "", errors.New("no secret yet: make one, or import the one from your other machine")
	}
	switch what {
	case "secret":
		return localdb.ShowSecret()
	case "store-token":
		return localdb.StoreToken(sec), nil
	case "store-hash":
		return localdb.StoreTokenHash(sec), nil
	case "backup-key":
		return hex.EncodeToString(localdb.BackupKey(sec)), nil
	case "sessions-key":
		// for a planner's vault: it opens the sealed summaries, and nothing else
		return "hsk1_" + hex.EncodeToString(localdb.SessionsKey(sec)), nil
	}
	return "", errors.New("what must be secret, store-token, store-hash, backup-key or sessions-key")
}
