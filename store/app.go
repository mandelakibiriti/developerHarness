package store

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The planner's accounts. Every user, the owner included, is created from an
// admin invite; the admin pages sit behind the store token like the rest of
// the command center, and never see planner content.

const (
	sessionCookie = "hs_session"
	sessionLife   = 7 * 24 * time.Hour // absolute
	sessionIdle   = 12 * time.Hour
	inviteLife    = 24 * time.Hour
	lockAfter     = 5 // failed sign-ins in a row
	lockFor       = 15 * time.Minute
	serverIter    = 100_000 // on top of the browser's own key derivation
	minClientIter = 100_000
	maxClientIter = 5_000_000
	maxVault      = 3 << 20 // base64 ciphertext
	appBody       = maxVault + 64<<10
)

var (
	usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,31}$`)
	b64Re      = b64Pattern{regexp.MustCompile(`^[A-Za-z0-9+/_=.-]+$`)} // salts, keys and wrapped keys
)

// clock is the time authenticator codes are checked against; tests move it.
var clock = time.Now

type b64Pattern struct{ re *regexp.Regexp }

func (p b64Pattern) MatchString(s string) bool {
	return len(s) >= 16 && len(s) <= 8192 && p.re.MatchString(s)
}

type appAPI struct {
	db     *db
	secret []byte // derives stand-in salts for unknown names, so sign-in does not reveal who has an account
	now    func() time.Time
}

func newAppAPI(d *db, token string) *appAPI {
	sum := sha256.Sum256([]byte("harness-app:" + token))
	return &appAPI{db: d, secret: sum[:], now: func() time.Time { return clock() }}
}

func randToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

// hashKey hashes a browser-derived key again, with this server's own salt.
func hashKey(key, salt string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) < 16 {
		return "", errors.New("bad key")
	}
	out, err := pbkdf2.Key(sha256.New, string(raw), []byte(salt), serverIter, 32)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

func keyMatches(key, salt, want string) bool {
	got, err := hashKey(key, salt)
	return err == nil && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// fakeSalt stands in for an unknown name's salt: stable per name, so asking
// twice gives the same answer as for a real account.
func (a *appAPI) fakeSalt(kind, name string) string {
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(kind + ":" + name))
	return base64.StdEncoding.EncodeToString(m.Sum(nil)[:16])
}

// --- request plumbing ---

type apiErr struct {
	code int
	msg  string
}

func (e apiErr) Error() string { return e.msg }

var (
	errSignIn  = apiErr{http.StatusUnauthorized, "that name and passphrase do not match"}
	errLocked  = apiErr{http.StatusTooManyRequests, "too many tries: wait 15 minutes, or use your recovery code"}
	errSession = apiErr{http.StatusUnauthorized, "sign in again"}
)

// sameOrigin refuses writes from other sites. The session cookie is
// SameSite=Strict and requests must be JSON (which a cross-site form cannot
// send without a preflight); a present Origin must also be this host.
func sameOrigin(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		u, err := url.Parse(o)
		if err != nil || u.Host != r.Host {
			return false
		}
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func handleErr(w http.ResponseWriter, err error) {
	var e apiErr
	switch {
	case errors.As(err, &e):
		writeJSON(w, e.code, map[string]string{"error": e.msg})
	case errors.Is(err, errConflict):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	case errors.Is(err, errNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		log.Print("store app: ", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "storage error"})
	}
}

// jsonAPI wraps a JSON handler: same-origin writes, a body cap, decoding, errors.
func jsonAPI[T any](fn func(ctx context.Context, w http.ResponseWriter, r *http.Request, in T) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-site request refused"})
			return
		}
		var in T
		if r.Method != http.MethodGet {
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, appBody)).Decode(&in); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad request"})
				return
			}
		}
		if err := fn(r.Context(), w, r, in); err != nil {
			handleErr(w, err)
		}
	}
}

func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func (a *appAPI) setCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: secure(r), SameSite: http.SameSiteStrictMode})
}

// user is the signed-in user, or errSession.
func (a *appAPI) user(ctx context.Context, r *http.Request) (*appUser, string, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, "", errSession
	}
	h := hashToken(c.Value)
	u, err := a.db.session(ctx, h, sessionIdle)
	if errors.Is(err, errNotFound) {
		return nil, "", errSession
	}
	return u, h, err
}

// --- user endpoints ---

type keyMaterial struct {
	KDFSalt    string `json:"kdf_salt"`
	KDFIter    int    `json:"kdf_iter"`
	AuthKey    string `json:"auth_key,omitempty"`
	WrappedKey string `json:"wrapped_key"`
}

func (k keyMaterial) valid() bool {
	return b64Re.MatchString(k.KDFSalt) && b64Re.MatchString(k.AuthKey) && b64Re.MatchString(k.WrappedKey) &&
		k.KDFIter >= minClientIter && k.KDFIter <= maxClientIter
}

type nameIn struct {
	Username string `json:"username"`
}

// prelogin returns the salt a name derives its keys with; an unknown name gets
// a stable stand-in, so the answer never says whether the account exists.
func (a *appAPI) prelogin(ctx context.Context, w http.ResponseWriter, _ *http.Request, in nameIn) error {
	name := strings.ToLower(strings.TrimSpace(in.Username))
	u, err := a.db.userByName(ctx, name)
	if errors.Is(err, errNotFound) {
		writeJSON(w, 200, map[string]any{"kdf_salt": a.fakeSalt("kdf", name), "kdf_iter": 600_000})
		return nil
	}
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"kdf_salt": u.KDFSalt, "kdf_iter": u.KDFIter})
	return nil
}

type loginIn struct {
	Username string `json:"username"`
	AuthKey  string `json:"auth_key"`
}

func (a *appAPI) checkLocked(u *appUser) error {
	if u.Disabled {
		return errSignIn
	}
	if u.LockedUntil != "" && u.LockedUntil > a.now().UTC().Format(time.RFC3339) {
		return errLocked
	}
	return nil
}

func (a *appAPI) login(ctx context.Context, w http.ResponseWriter, r *http.Request, in loginIn) error {
	name := strings.ToLower(strings.TrimSpace(in.Username))
	u, err := a.db.userByName(ctx, name)
	if errors.Is(err, errNotFound) {
		_, _ = hashKey(in.AuthKey, "x") // the same work as a real check
		return errSignIn
	}
	if err != nil {
		return err
	}
	if err := a.checkLocked(u); err != nil {
		return err
	}
	if !keyMatches(in.AuthKey, u.AuthSalt, u.AuthHash) {
		if err := a.db.loginFailed(ctx, u.ID, lockAfter, lockFor); err != nil {
			return err
		}
		_ = a.db.audit(ctx, u.Username, "sign-in failed", "")
		return errSignIn
	}
	t, err := a.twoFactorOn(ctx, u.ID)
	if err != nil {
		return err
	}
	if t != nil { // the passphrase was right; the key waits for the code
		ch, err := a.db.addChallenge(ctx, u.ID)
		if err != nil {
			return err
		}
		writeJSON(w, 200, map[string]any{"needs_code": true, "challenge": ch})
		return nil
	}
	return a.finishLogin(ctx, w, r, u)
}

func (a *appAPI) logout(ctx context.Context, w http.ResponseWriter, r *http.Request, _ struct{}) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = a.db.endSession(ctx, hashToken(c.Value))
	}
	a.setCookie(w, r, "", -1)
	writeJSON(w, 200, map[string]string{"status": "signed out"})
	return nil
}

// me lets a reload unlock without signing in again: the wrapped key is
// useless without the passphrase.
func (a *appAPI) me(ctx context.Context, w http.ResponseWriter, r *http.Request, _ struct{}) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	t, err := a.twoFactorOn(ctx, u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"username": u.Username, "kdf_salt": u.KDFSalt, "kdf_iter": u.KDFIter, "wrapped_key": u.WrappedKey, "totp": t != nil})
	return nil
}

type tokenIn struct {
	Token string `json:"token"`
}

func (a *appAPI) inviteCheck(ctx context.Context, w http.ResponseWriter, _ *http.Request, in tokenIn) error {
	name, err := a.db.inviteFor(ctx, hashToken(in.Token))
	if errors.Is(err, errNotFound) {
		return apiErr{http.StatusNotFound, "this invite has expired or was already used: ask for a new one"}
	}
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]string{"username": name})
	return nil
}

type registerIn struct {
	Token string `json:"token"`
	keyMaterial
	RecSalt       string `json:"rec_salt"`
	RecAuthKey    string `json:"rec_auth_key"`
	RecWrappedKey string `json:"rec_wrapped_key"`
}

func (a *appAPI) register(ctx context.Context, w http.ResponseWriter, r *http.Request, in registerIn) error {
	if !in.keyMaterial.valid() || !b64Re.MatchString(in.RecSalt) || !b64Re.MatchString(in.RecAuthKey) || !b64Re.MatchString(in.RecWrappedKey) {
		return apiErr{http.StatusBadRequest, "bad key material"}
	}
	th := hashToken(in.Token)
	name, err := a.db.inviteFor(ctx, th)
	if errors.Is(err, errNotFound) {
		return apiErr{http.StatusNotFound, "this invite has expired or was already used: ask for a new one"}
	}
	if err != nil {
		return err
	}
	u := &appUser{ID: randToken()[:22], Username: name, KDFSalt: in.KDFSalt, KDFIter: in.KDFIter, WrappedKey: in.WrappedKey,
		RecSalt: in.RecSalt, RecWrappedKey: in.RecWrappedKey, AuthSalt: randToken(), RecAuthSalt: randToken()}
	if u.AuthHash, err = hashKey(in.AuthKey, u.AuthSalt); err != nil {
		return apiErr{http.StatusBadRequest, "bad key material"}
	}
	if u.RecAuthHash, err = hashKey(in.RecAuthKey, u.RecAuthSalt); err != nil {
		return apiErr{http.StatusBadRequest, "bad key material"}
	}
	if err := a.db.register(ctx, th, u); err != nil {
		if errors.Is(err, errNotFound) {
			return apiErr{http.StatusNotFound, "this invite has expired or was already used: ask for a new one"}
		}
		return err
	}
	_ = a.db.audit(ctx, name, "account created", "")
	token := randToken()
	if err := a.db.addSession(ctx, hashToken(token), u.ID, sessionLife); err != nil {
		return err
	}
	a.setCookie(w, r, token, int(sessionLife.Seconds()))
	writeJSON(w, 200, map[string]string{"username": name})
	return nil
}

func (a *appAPI) recoverStart(ctx context.Context, w http.ResponseWriter, _ *http.Request, in nameIn) error {
	name := strings.ToLower(strings.TrimSpace(in.Username))
	u, err := a.db.userByName(ctx, name)
	if errors.Is(err, errNotFound) {
		writeJSON(w, 200, map[string]any{"rec_salt": a.fakeSalt("rec", name), "kdf_iter": 600_000})
		return nil
	}
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"rec_salt": u.RecSalt, "kdf_iter": u.KDFIter})
	return nil
}

type recoverIn struct {
	Username   string `json:"username"`
	RecAuthKey string `json:"rec_auth_key"`
	Code       string `json:"code,omitempty"`      // with an authenticator: the code, for the key
	Challenge  string `json:"challenge,omitempty"` // with an authenticator: from the key step, for finishing
	keyMaterial
}

// recoverUser checks a recovery key, counting failures like sign-in does.
func (a *appAPI) recoverUser(ctx context.Context, name, recKey string) (*appUser, error) {
	u, err := a.db.userByName(ctx, strings.ToLower(strings.TrimSpace(name)))
	if errors.Is(err, errNotFound) {
		_, _ = hashKey(recKey, "x")
		return nil, errSignIn
	}
	if err != nil {
		return nil, err
	}
	if err := a.checkLocked(u); err != nil {
		return nil, err
	}
	if !keyMatches(recKey, u.RecAuthSalt, u.RecAuthHash) {
		if err := a.db.loginFailed(ctx, u.ID, lockAfter, lockFor); err != nil {
			return nil, err
		}
		_ = a.db.audit(ctx, u.Username, "recovery failed", "")
		return nil, errSignIn
	}
	return u, nil
}

// recoverKey returns the data key wrapped by the recovery code.
func (a *appAPI) recoverKey(ctx context.Context, w http.ResponseWriter, _ *http.Request, in recoverIn) error {
	u, err := a.recoverUser(ctx, in.Username, in.RecAuthKey)
	if err != nil {
		return err
	}
	out := map[string]string{"rec_wrapped_key": u.RecWrappedKey}
	t, err := a.twoFactorOn(ctx, u.ID)
	if err != nil {
		return err
	}
	if t != nil { // the recovery code and the authenticator, both
		ok, err := a.checkCode(ctx, u.ID, t, in.Code)
		if err != nil {
			return err
		}
		if !ok {
			if err := a.db.loginFailed(ctx, u.ID, lockAfter, lockFor); err != nil {
				return err
			}
			return apiErr{http.StatusUnauthorized, "enter the current code from your authenticator app"}
		}
		if out["challenge"], err = a.db.addChallenge(ctx, u.ID); err != nil {
			return err
		}
	}
	writeJSON(w, 200, out)
	return nil
}

// recoverFinish sets a new passphrase after the recovery code unwrapped the
// data key, and signs out every other device.
func (a *appAPI) recoverFinish(ctx context.Context, w http.ResponseWriter, r *http.Request, in recoverIn) error {
	if !in.keyMaterial.valid() {
		return apiErr{http.StatusBadRequest, "bad key material"}
	}
	u, err := a.recoverUser(ctx, in.Username, in.RecAuthKey)
	if err != nil {
		return err
	}
	if t, err := a.twoFactorOn(ctx, u.ID); err != nil {
		return err
	} else if t != nil {
		if uid, err := a.db.takeChallenge(ctx, in.Challenge); err != nil || uid != u.ID {
			return apiErr{http.StatusUnauthorized, "that step expired: start the recovery again"}
		}
	}
	salt := randToken()
	h, err := hashKey(in.AuthKey, salt)
	if err != nil {
		return apiErr{http.StatusBadRequest, "bad key material"}
	}
	if err := a.db.setPassphrase(ctx, u.ID, in.KDFSalt, in.KDFIter, salt, h, in.WrappedKey); err != nil {
		return err
	}
	_ = a.db.audit(ctx, u.Username, "passphrase reset with recovery code", "")
	token := randToken()
	if err := a.db.addSession(ctx, hashToken(token), u.ID, sessionLife); err != nil {
		return err
	}
	a.setCookie(w, r, token, int(sessionLife.Seconds()))
	writeJSON(w, 200, map[string]string{"username": u.Username})
	return nil
}

type changeIn struct {
	CurrentAuthKey string `json:"current_auth_key"`
	keyMaterial
}

func (a *appAPI) changePassphrase(ctx context.Context, w http.ResponseWriter, r *http.Request, in changeIn) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	if !in.keyMaterial.valid() {
		return apiErr{http.StatusBadRequest, "bad key material"}
	}
	if !keyMatches(in.CurrentAuthKey, u.AuthSalt, u.AuthHash) {
		return errSignIn
	}
	salt := randToken()
	h, err := hashKey(in.AuthKey, salt)
	if err != nil {
		return apiErr{http.StatusBadRequest, "bad key material"}
	}
	if err := a.db.setPassphrase(ctx, u.ID, in.KDFSalt, in.KDFIter, salt, h, in.WrappedKey); err != nil {
		return err
	}
	_ = a.db.audit(ctx, u.Username, "passphrase changed", "")
	token := randToken()
	if err := a.db.addSession(ctx, hashToken(token), u.ID, sessionLife); err != nil {
		return err
	}
	a.setCookie(w, r, token, int(sessionLife.Seconds()))
	writeJSON(w, 200, map[string]string{"status": "changed"})
	return nil
}

type vaultIn struct {
	Version int64  `json:"version"`
	IV      string `json:"iv"`
	Data    string `json:"data"`
}

// vault reads and writes only the signed-in user's own ciphertext.
func (a *appAPI) vault(ctx context.Context, w http.ResponseWriter, r *http.Request, in vaultIn) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	if r.Method == http.MethodGet {
		v, err := a.db.vault(ctx, u.ID)
		if err != nil {
			return err
		}
		writeJSON(w, 200, v)
		return nil
	}
	if r.Method != http.MethodPut {
		return apiErr{http.StatusMethodNotAllowed, "method not allowed"}
	}
	if in.Version < 0 || len(in.IV) < 16 || len(in.IV) > 32 || len(in.Data) > maxVault || !b64Re.MatchString(in.IV) {
		return apiErr{http.StatusBadRequest, "bad vault"}
	}
	next, err := a.db.putVault(ctx, u.ID, in.Version, in.IV, in.Data)
	if errors.Is(err, errConflict) {
		cur, _ := a.db.vault(ctx, u.ID)
		writeJSON(w, http.StatusConflict, map[string]any{"error": errConflict.Error(), "current": cur})
		return nil
	}
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]int64{"version": next})
	return nil
}

// --- admin endpoints (behind the store token) ---

type adminUser struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	CreatedAt string `json:"created_at"`
	LastLogin string `json:"last_login"`
	Disabled  bool   `json:"disabled"`
	Locked    bool   `json:"locked"`
	Sessions  int    `json:"sessions"`
	TwoFactor bool   `json:"two_factor"`
	Tokens    int    `json:"sync_tokens"`
}

func (a *appAPI) adminUsers(ctx context.Context, w http.ResponseWriter, _ *http.Request, _ struct{}) error {
	us, err := a.db.users(ctx)
	if err != nil {
		return err
	}
	out := []adminUser{}
	t := a.now().UTC().Format(time.RFC3339)
	for _, u := range us {
		n, err := a.db.sessionCount(ctx, u.ID)
		if err != nil {
			return err
		}
		tf, _ := a.twoFactorOn(ctx, u.ID)
		ts, err := a.db.syncTokens(ctx, u.ID)
		if err != nil {
			return err
		}
		out = append(out, adminUser{u.ID, u.Username, u.CreatedAt, u.LastLogin, u.Disabled, u.LockedUntil > t, n, tf != nil, len(ts)})
	}
	inv, err := a.db.invites(ctx)
	if err != nil {
		return err
	}
	pending := []map[string]string{}
	for _, i := range inv {
		pending = append(pending, map[string]string{"username": i.Username, "created_at": i.CreatedAt, "expires_at": i.ExpiresAt})
	}
	log, err := a.db.auditLog(ctx, 100)
	if err != nil {
		return err
	}
	audit := []map[string]string{}
	for _, l := range log {
		audit = append(audit, map[string]string{"at": l.At, "actor": l.Actor, "action": l.Action, "target": l.Target})
	}
	writeJSON(w, 200, map[string]any{"users": out, "invites": pending, "audit": audit})
	return nil
}

// adminInvite creates a one-time invite. The token is returned once and only
// its hash is stored.
func (a *appAPI) adminInvite(ctx context.Context, w http.ResponseWriter, _ *http.Request, in nameIn) error {
	name := strings.ToLower(strings.TrimSpace(in.Username))
	if !usernameRe.MatchString(name) {
		return apiErr{http.StatusBadRequest, "a name is 2 to 32 lowercase letters, digits, dots, dashes or underscores, starting with a letter or digit"}
	}
	if _, err := a.db.userByName(ctx, name); err == nil {
		return apiErr{http.StatusConflict, "that name already has an account"}
	} else if !errors.Is(err, errNotFound) {
		return err
	}
	if pending, err := a.db.pendingInvite(ctx, name); err != nil {
		return err
	} else if pending {
		if err := a.db.cancelInvites(ctx, name); err != nil { // a new link replaces the old one
			return err
		}
	}
	token := randToken()
	if err := a.db.addInvite(ctx, hashToken(token), name, inviteLife); err != nil {
		return err
	}
	_ = a.db.audit(ctx, "admin", "invite created", name)
	writeJSON(w, 200, map[string]string{"username": name, "token": token, "expires_in": "24 hours"})
	return nil
}

type userAction struct {
	ID     string `json:"id"`
	Action string `json:"action"` // disable, enable, revoke, reset-2fa, delete, cancel-invite
	Name   string `json:"username"`
}

func (a *appAPI) adminAction(ctx context.Context, w http.ResponseWriter, _ *http.Request, in userAction) error {
	if in.Action == "cancel-invite" {
		if err := a.db.cancelInvites(ctx, in.Name); err != nil {
			return err
		}
		_ = a.db.audit(ctx, "admin", "invite cancelled", in.Name)
		writeJSON(w, 200, map[string]string{"status": "ok"})
		return nil
	}
	u, err := a.db.userByID(ctx, in.ID)
	if err != nil {
		return err
	}
	switch in.Action {
	case "disable", "enable":
		if err := a.db.setDisabled(ctx, u.ID, in.Action == "disable"); err != nil {
			return err
		}
		if in.Action == "disable" {
			if _, err := a.db.endSessions(ctx, u.ID); err != nil {
				return err
			}
		}
	case "revoke":
		if _, err := a.db.endSessions(ctx, u.ID); err != nil {
			return err
		}
	case "reset-2fa": // a lost phone: the passphrase is still needed to sign in
		if _, err := a.db.ExecContext(ctx, a.db.q(`DELETE FROM app_totp WHERE user_id=?`), u.ID); err != nil {
			return err
		}
	case "delete":
		if in.Name != u.Username { // the page asks for the name to be typed
			return apiErr{http.StatusBadRequest, "type the user's name to delete the account"}
		}
		if err := a.db.deleteUser(ctx, u.ID); err != nil {
			return err
		}
	default:
		return apiErr{http.StatusBadRequest, "unknown action"}
	}
	_ = a.db.audit(ctx, "admin", in.Action, u.Username)
	writeJSON(w, 200, map[string]string{"status": "ok"})
	return nil
}
