package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	pb "github.com/devex/harness/store/storev1"
)

// Each account's own command center: sync tokens tie a machine's
// `harness store sync` to one account, so its agent sessions are filed under
// that account and shown to nobody else. And a second factor: a time-based
// code from an authenticator app (RFC 6238), asked for after the passphrase
// and with the recovery code.

const accountSchema = `
CREATE TABLE IF NOT EXISTS app_sync_tokens (
  id TEXT PRIMARY KEY, token_hash TEXT NOT NULL UNIQUE, user_id TEXT NOT NULL, label TEXT NOT NULL,
  created_at TEXT NOT NULL, last_used TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS app_sync_tokens_by_user ON app_sync_tokens(user_id);
CREATE TABLE IF NOT EXISTS app_totp (
  user_id TEXT PRIMARY KEY, secret TEXT NOT NULL, enabled {BOOL} NOT NULL, last_step BIGINT NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS app_challenges (
  token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, expires_at TEXT NOT NULL)`

const (
	// SyncTokenPrefix marks an account's sync token; the store token never starts with it.
	SyncTokenPrefix = "hsu_"
	maxSyncTokens   = 20
	challengeLife   = 5 * time.Minute
	totpPeriod      = 30
	totpIssuer      = "Developer harness"
)

var labelRe = regexp.MustCompile(`^[\pL\pN ._()'-]{1,40}$`)

type ctxOwner struct{}

func withOwner(ctx context.Context, o owner) context.Context {
	return context.WithValue(ctx, ctxOwner{}, o)
}

func ownerFrom(ctx context.Context) owner {
	o, _ := ctx.Value(ctxOwner{}).(owner)
	return o
}

// --- sync tokens ---

type syncToken struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	CreatedAt string `json:"created_at"`
	LastUsed  string `json:"last_used"`
}

// syncUser returns the account a sync token belongs to, or "" when it is not
// a live token of an enabled account.
func (d *db) syncUser(ctx context.Context, token string) (owner, error) {
	var id, user string
	var disabled bool
	err := d.QueryRowContext(ctx, d.q(`SELECT t.id, t.user_id, u.disabled FROM app_sync_tokens t JOIN app_users u ON u.id = t.user_id WHERE t.token_hash=?`),
		hashToken(token)).Scan(&id, &user, &disabled)
	if errors.Is(err, sql.ErrNoRows) || disabled {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	_, _ = d.ExecContext(ctx, d.q(`UPDATE app_sync_tokens SET last_used=? WHERE id=?`), now(), id)
	return owner(user), nil
}

func (d *db) syncTokens(ctx context.Context, user string) ([]syncToken, error) {
	rows, err := d.QueryContext(ctx, d.q(`SELECT id,label,created_at,last_used FROM app_sync_tokens WHERE user_id=? ORDER BY created_at`), user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []syncToken{}
	for rows.Next() {
		var t syncToken
		if err := rows.Scan(&t.ID, &t.Label, &t.CreatedAt, &t.LastUsed); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// syncAllowed lists what a sync token may call: its own sessions, nothing else.
var syncAllowed = map[string]bool{
	"/store.v1.StandardsService/RecordSessions": true,
	"/store.v1.StandardsService/ListSessions":   true,
}

func (a *appAPI) tokens(ctx context.Context, w http.ResponseWriter, r *http.Request, _ struct{}) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	ts, err := a.db.syncTokens(ctx, u.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"tokens": ts})
	return nil
}

type labelIn struct {
	Label string `json:"label"`
}

// newToken makes a sync token for this account. It is shown once; only its hash is kept.
func (a *appAPI) newToken(ctx context.Context, w http.ResponseWriter, r *http.Request, in labelIn) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	label := strings.TrimSpace(in.Label)
	if !labelRe.MatchString(label) {
		return apiErr{http.StatusBadRequest, "name the machine in 1 to 40 letters, digits, spaces, dots, dashes or brackets"}
	}
	ts, err := a.db.syncTokens(ctx, u.ID)
	if err != nil {
		return err
	}
	if len(ts) >= maxSyncTokens {
		return apiErr{http.StatusConflict, fmt.Sprintf("at most %d sync tokens: revoke one first", maxSyncTokens)}
	}
	token := SyncTokenPrefix + randToken()
	id := randToken()[:12]
	if _, err := a.db.ExecContext(ctx, a.db.q(`INSERT INTO app_sync_tokens(id,token_hash,user_id,label,created_at,last_used) VALUES(?,?,?,?,?,'')`),
		id, hashToken(token), u.ID, label, now()); err != nil {
		return err
	}
	_ = a.db.audit(ctx, u.Username, "sync token created", label)
	writeJSON(w, 200, map[string]string{"id": id, "token": token, "label": label})
	return nil
}

type idIn struct {
	ID string `json:"id"`
}

func (a *appAPI) revokeToken(ctx context.Context, w http.ResponseWriter, r *http.Request, in idIn) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	res, err := a.db.ExecContext(ctx, a.db.q(`DELETE FROM app_sync_tokens WHERE id=? AND user_id=?`), in.ID, u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errNotFound
	}
	_ = a.db.audit(ctx, u.Username, "sync token revoked", in.ID)
	writeJSON(w, 200, map[string]string{"status": "revoked"})
	return nil
}

// agents is the account's own command center: its sessions over 7 to 90 days.
func (a *appAPI) agents(ctx context.Context, w http.ResponseWriter, r *http.Request, _ struct{}) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days != 7 && days != 90 {
		days = 30
	}
	out, err := a.db.sessions(ctx, owner(u.ID), "", int32(days))
	if err != nil {
		return err
	}
	type session struct {
		Project string `json:"project"`
		*pb.AgentSession
		Tokens int64 `json:"tokens"`
	}
	list := []session{}
	for _, s := range out.Sessions {
		x := s.Session
		list = append(list, session{s.Project, x, x.TokensIn + x.TokensOut + x.CacheRead + x.CacheWrite})
	}
	byDay := out.Days
	if byDay == nil {
		byDay = []*pb.SessionDay{}
	}
	writeJSON(w, 200, map[string]any{"days": days, "by_day": byDay, "sessions": list})
	return nil
}

// --- time-based codes (RFC 6238: SHA-1, 6 digits, 30 seconds) ---

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func totpCode(secret []byte, step int64) string {
	m := hmac.New(sha1.New, secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	n := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

// totpStep finds the step a code matches, one step either side of now, or -1.
func totpStep(secret []byte, code string, at time.Time) int64 {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return -1
	}
	cur := at.Unix() / totpPeriod
	for _, s := range []int64{cur, cur - 1, cur + 1} {
		if hmac.Equal([]byte(totpCode(secret, s)), []byte(code)) {
			return s
		}
	}
	return -1
}

// The authenticator secret is kept encrypted with a key derived from the
// store token, so a copy of the database alone does not hold it. Changing the
// store token means people set up their authenticator again (the admin can
// reset it from People).
func (a *appAPI) totpKey() cipher.AEAD {
	k, err := hkdf.Key(sha256.New, a.secret, nil, "harness totp v1", 32)
	if err != nil {
		panic(err)
	}
	blk, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(blk)
	return g
}

func (a *appAPI) sealSecret(user string, secret []byte) string {
	g := a.totpKey()
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, secret, []byte(user)))
}

func (a *appAPI) openSecret(user, sealed string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(sealed)
	g := a.totpKey()
	if err != nil || len(raw) < g.NonceSize() {
		return nil, errors.New("bad secret")
	}
	return g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], []byte(user))
}

type totpRow struct {
	secret   []byte
	enabled  bool
	lastStep int64
}

func (a *appAPI) totp(ctx context.Context, user string) (*totpRow, error) {
	var sealed string
	t := &totpRow{}
	err := a.db.QueryRowContext(ctx, a.db.q(`SELECT secret,enabled,last_step FROM app_totp WHERE user_id=?`), user).Scan(&sealed, &t.enabled, &t.lastStep)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if t.secret, err = a.openSecret(user, sealed); err != nil {
		return nil, apiErr{http.StatusConflict, "your authenticator must be set up again: ask the admin to reset it"}
	}
	return t, nil
}

// checkCode accepts a code once: a step already used is refused, so a code
// seen over a shoulder cannot be replayed.
func (a *appAPI) checkCode(ctx context.Context, user string, t *totpRow, code string) (bool, error) {
	step := totpStep(t.secret, code, a.now())
	if step < 0 || step <= t.lastStep {
		return false, nil
	}
	res, err := a.db.ExecContext(ctx, a.db.q(`UPDATE app_totp SET last_step=? WHERE user_id=? AND last_step<?`), step, user, step)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// twoFactorOn reports whether a user must give a code.
func (a *appAPI) twoFactorOn(ctx context.Context, user string) (*totpRow, error) {
	t, err := a.totp(ctx, user)
	if err != nil || t == nil || !t.enabled {
		return nil, err
	}
	return t, nil
}

// totpSetup makes a new secret, not yet in force, and returns the otpauth
// address the page draws as a QR code.
func (a *appAPI) totpSetup(ctx context.Context, w http.ResponseWriter, r *http.Request, _ struct{}) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	if t, err := a.twoFactorOn(ctx, u.ID); err != nil {
		return err
	} else if t != nil {
		return apiErr{http.StatusConflict, "an authenticator is already set up: turn it off first to replace it"}
	}
	secret := make([]byte, 20)
	rand.Read(secret)
	if _, err := a.db.ExecContext(ctx, a.db.q(`INSERT INTO app_totp(user_id,secret,enabled,last_step,created_at) VALUES(?,?,?,0,?)
		ON CONFLICT(user_id) DO UPDATE SET secret=excluded.secret, enabled=excluded.enabled, last_step=0, created_at=excluded.created_at`),
		u.ID, a.sealSecret(u.ID, secret), false, now()); err != nil {
		return err
	}
	key := b32.EncodeToString(secret)
	uri := (&url.URL{Scheme: "otpauth", Host: "totp", Path: "/" + totpIssuer + ":" + u.Username,
		RawQuery: url.Values{"secret": {key}, "issuer": {totpIssuer}, "period": {"30"}, "digits": {"6"}, "algorithm": {"SHA1"}}.Encode()}).String()
	writeJSON(w, 200, map[string]string{"uri": uri, "secret": key})
	return nil
}

type codeIn struct {
	Code    string `json:"code"`
	AuthKey string `json:"auth_key,omitempty"`
}

// totpEnable turns the new secret on once the app shows a matching code.
func (a *appAPI) totpEnable(ctx context.Context, w http.ResponseWriter, r *http.Request, in codeIn) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	t, err := a.totp(ctx, u.ID)
	if err != nil {
		return err
	}
	if t == nil || t.enabled {
		return apiErr{http.StatusConflict, "start the set-up again"}
	}
	ok, err := a.checkCode(ctx, u.ID, t, in.Code)
	if err != nil {
		return err
	}
	if !ok {
		return apiErr{http.StatusBadRequest, "that code does not match: check the time on your phone and try the next code"}
	}
	if _, err := a.db.ExecContext(ctx, a.db.q(`UPDATE app_totp SET enabled=? WHERE user_id=?`), true, u.ID); err != nil {
		return err
	}
	_ = a.db.audit(ctx, u.Username, "authenticator turned on", "")
	writeJSON(w, 200, map[string]string{"status": "on"})
	return nil
}

// totpDisable needs the passphrase's sign-in key and a current code.
func (a *appAPI) totpDisable(ctx context.Context, w http.ResponseWriter, r *http.Request, in codeIn) error {
	u, _, err := a.user(ctx, r)
	if err != nil {
		return err
	}
	if !keyMatches(in.AuthKey, u.AuthSalt, u.AuthHash) {
		return errSignIn
	}
	t, err := a.twoFactorOn(ctx, u.ID)
	if err != nil {
		return err
	}
	if t != nil {
		ok, err := a.checkCode(ctx, u.ID, t, in.Code)
		if err != nil {
			return err
		}
		if !ok {
			return apiErr{http.StatusBadRequest, "that code does not match"}
		}
	}
	if _, err := a.db.ExecContext(ctx, a.db.q(`DELETE FROM app_totp WHERE user_id=?`), u.ID); err != nil {
		return err
	}
	_ = a.db.audit(ctx, u.Username, "authenticator turned off", "")
	writeJSON(w, 200, map[string]string{"status": "off"})
	return nil
}

// --- the second step of signing in ---

func (d *db) addChallenge(ctx context.Context, user string) (string, error) {
	token := randToken()
	_, err := d.ExecContext(ctx, d.q(`INSERT INTO app_challenges(token_hash,user_id,expires_at) VALUES(?,?,?)`),
		hashToken(token), user, time.Now().UTC().Add(challengeLife).Format(time.RFC3339))
	return token, err
}

// takeChallenge returns a challenge's user and removes it: each works once.
func (d *db) takeChallenge(ctx context.Context, token string) (string, error) {
	var user, exp string
	h := hashToken(token)
	err := d.QueryRowContext(ctx, d.q(`SELECT user_id,expires_at FROM app_challenges WHERE token_hash=?`), h).Scan(&user, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errNotFound
	}
	if err != nil {
		return "", err
	}
	res, err := d.ExecContext(ctx, d.q(`DELETE FROM app_challenges WHERE token_hash=?`), h)
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 || exp <= now() {
		return "", errNotFound
	}
	_, _ = d.ExecContext(ctx, d.q(`DELETE FROM app_challenges WHERE expires_at<=?`), now())
	return user, nil
}

type challengeIn struct {
	Challenge string `json:"challenge"`
	Code      string `json:"code"`
}

// loginCode finishes a sign-in that needs a code. A wrong code counts as a
// failed sign-in and gets a new challenge, so the passphrase need not be
// typed again within the lockout's allowance.
func (a *appAPI) loginCode(ctx context.Context, w http.ResponseWriter, r *http.Request, in challengeIn) error {
	uid, err := a.db.takeChallenge(ctx, in.Challenge)
	if errors.Is(err, errNotFound) {
		return apiErr{http.StatusUnauthorized, "that step expired: sign in again"}
	}
	if err != nil {
		return err
	}
	u, err := a.db.userByID(ctx, uid)
	if err != nil {
		return err
	}
	if err := a.checkLocked(u); err != nil {
		return err
	}
	t, err := a.twoFactorOn(ctx, u.ID)
	if err != nil {
		return err
	}
	if t != nil {
		ok, err := a.checkCode(ctx, u.ID, t, in.Code)
		if err != nil {
			return err
		}
		if !ok {
			if err := a.db.loginFailed(ctx, u.ID, lockAfter, lockFor); err != nil {
				return err
			}
			_ = a.db.audit(ctx, u.Username, "wrong authenticator code", "")
			next, err := a.db.addChallenge(ctx, u.ID)
			if err != nil {
				return err
			}
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "that code does not match", "challenge": next})
			return nil
		}
	}
	return a.finishLogin(ctx, w, r, u)
}

func (a *appAPI) finishLogin(ctx context.Context, w http.ResponseWriter, r *http.Request, u *appUser) error {
	if err := a.db.loginOK(ctx, u.ID); err != nil {
		return err
	}
	token := randToken()
	if err := a.db.addSession(ctx, hashToken(token), u.ID, sessionLife); err != nil {
		return err
	}
	a.setCookie(w, r, token, int(sessionLife.Seconds()))
	_ = a.db.audit(ctx, u.Username, "signed in", "")
	writeJSON(w, 200, map[string]any{"username": u.Username, "kdf_salt": u.KDFSalt, "kdf_iter": u.KDFIter, "wrapped_key": u.WrappedKey})
	return nil
}

// --- clean-up when an account goes ---

func deleteAccountRows(ctx context.Context, tx *sql.Tx, d *db, id string) error {
	for _, q := range []string{`DELETE FROM app_sync_tokens WHERE user_id=?`, `DELETE FROM app_agent_sessions WHERE user_id=?`,
		`DELETE FROM app_totp WHERE user_id=?`, `DELETE FROM app_challenges WHERE user_id=?`} {
		if _, err := tx.ExecContext(ctx, d.q(q), id); err != nil {
			return err
		}
	}
	return nil
}
