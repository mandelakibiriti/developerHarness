package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Accounts for the personal planner. The server stores no passphrase and no
// planner content it can read: each user's browser derives a sign-in key
// (hashed again here) and an encryption key (never sent) from the
// passphrase, and the planner arrives as AES-GCM ciphertext. The data key is
// kept twice, wrapped by the passphrase and by a one-time recovery code.

const appSchema = `
CREATE TABLE IF NOT EXISTS app_users (
  id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL,
  kdf_salt TEXT NOT NULL, kdf_iter INTEGER NOT NULL, auth_salt TEXT NOT NULL, auth_hash TEXT NOT NULL, wrapped_key TEXT NOT NULL,
  rec_salt TEXT NOT NULL, rec_auth_salt TEXT NOT NULL, rec_auth_hash TEXT NOT NULL, rec_wrapped_key TEXT NOT NULL,
  disabled {BOOL} NOT NULL, failed INTEGER NOT NULL, locked_until TEXT NOT NULL, last_login TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS app_invites (
  token_hash TEXT PRIMARY KEY, username TEXT NOT NULL, created_at TEXT NOT NULL, expires_at TEXT NOT NULL, used_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS app_sessions (
  token_hash TEXT PRIMARY KEY, user_id TEXT NOT NULL, created_at TEXT NOT NULL, seen_at TEXT NOT NULL, expires_at TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS app_sessions_by_user ON app_sessions(user_id);
CREATE TABLE IF NOT EXISTS app_vaults (
  user_id TEXT PRIMARY KEY, version INTEGER NOT NULL, iv TEXT NOT NULL, data TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS app_audit (
  seq {SEQ}, at TEXT NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL, target TEXT NOT NULL)`

var errConflict = errors.New("the planner changed elsewhere")

type appUser struct {
	ID, Username, CreatedAt                          string
	KDFSalt                                          string
	KDFIter                                          int
	AuthSalt, AuthHash, WrappedKey                   string
	RecSalt, RecAuthSalt, RecAuthHash, RecWrappedKey string
	Disabled                                         bool
	Failed                                           int
	LockedUntil, LastLogin                           string
}

const userCols = `id,username,created_at,kdf_salt,kdf_iter,auth_salt,auth_hash,wrapped_key,rec_salt,rec_auth_salt,rec_auth_hash,rec_wrapped_key,disabled,failed,locked_until,last_login`

func scanUser(row interface{ Scan(...any) error }) (*appUser, error) {
	u := &appUser{}
	err := row.Scan(&u.ID, &u.Username, &u.CreatedAt, &u.KDFSalt, &u.KDFIter, &u.AuthSalt, &u.AuthHash, &u.WrappedKey,
		&u.RecSalt, &u.RecAuthSalt, &u.RecAuthHash, &u.RecWrappedKey, &u.Disabled, &u.Failed, &u.LockedUntil, &u.LastLogin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	return u, err
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func (d *db) userByName(ctx context.Context, name string) (*appUser, error) {
	return scanUser(d.QueryRowContext(ctx, d.q(`SELECT `+userCols+` FROM app_users WHERE username=?`), name))
}

func (d *db) userByID(ctx context.Context, id string) (*appUser, error) {
	return scanUser(d.QueryRowContext(ctx, d.q(`SELECT `+userCols+` FROM app_users WHERE id=?`), id))
}

func (d *db) users(ctx context.Context) ([]*appUser, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+userCols+` FROM app_users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*appUser
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (d *db) audit(ctx context.Context, actor, action, target string) error {
	_, err := d.ExecContext(ctx, d.q(`INSERT INTO app_audit(at,actor,action,target) VALUES(?,?,?,?)`), now(), actor, action, target)
	return err
}

type auditRow struct{ At, Actor, Action, Target string }

func (d *db) auditLog(ctx context.Context, limit int) ([]auditRow, error) {
	rows, err := d.QueryContext(ctx, d.q(`SELECT at,actor,action,target FROM app_audit ORDER BY seq DESC LIMIT ?`), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var a auditRow
		if err := rows.Scan(&a.At, &a.Actor, &a.Action, &a.Target); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// --- invites ---

type inviteRow struct{ Username, CreatedAt, ExpiresAt string }

func (d *db) addInvite(ctx context.Context, tokenHash, username string, ttl time.Duration) error {
	t := time.Now().UTC()
	_, err := d.ExecContext(ctx, d.q(`INSERT INTO app_invites(token_hash,username,created_at,expires_at,used_at) VALUES(?,?,?,?,'')`),
		tokenHash, username, t.Format(time.RFC3339), t.Add(ttl).Format(time.RFC3339))
	return err
}

// pendingInvite reports whether an unused, unexpired invite holds the name.
func (d *db) pendingInvite(ctx context.Context, username string) (bool, error) {
	var n int
	err := d.QueryRowContext(ctx, d.q(`SELECT COUNT(*) FROM app_invites WHERE username=? AND used_at='' AND expires_at>?`), username, now()).Scan(&n)
	return n > 0, err
}

func (d *db) invites(ctx context.Context) ([]inviteRow, error) {
	rows, err := d.QueryContext(ctx, d.q(`SELECT username,created_at,expires_at FROM app_invites WHERE used_at='' AND expires_at>? ORDER BY created_at DESC`), now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []inviteRow
	for rows.Next() {
		var i inviteRow
		if err := rows.Scan(&i.Username, &i.CreatedAt, &i.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (d *db) cancelInvites(ctx context.Context, username string) error {
	_, err := d.ExecContext(ctx, d.q(`DELETE FROM app_invites WHERE username=? AND used_at=''`), username)
	return err
}

// inviteFor returns the name an unused, unexpired invite token is for.
func (d *db) inviteFor(ctx context.Context, tokenHash string) (string, error) {
	var name string
	err := d.QueryRowContext(ctx, d.q(`SELECT username FROM app_invites WHERE token_hash=? AND used_at='' AND expires_at>?`), tokenHash, now()).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errNotFound
	}
	return name, err
}

// register uses the invite and creates the user, atomically: an invite works once.
func (d *db) register(ctx context.Context, tokenHash string, u *appUser) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, d.q(`UPDATE app_invites SET used_at=? WHERE token_hash=? AND used_at='' AND expires_at>? AND username=?`),
		now(), tokenHash, now(), u.Username)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errNotFound
	}
	if _, err := tx.ExecContext(ctx, d.q(`INSERT INTO app_users(`+userCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`),
		u.ID, u.Username, now(), u.KDFSalt, u.KDFIter, u.AuthSalt, u.AuthHash, u.WrappedKey,
		u.RecSalt, u.RecAuthSalt, u.RecAuthHash, u.RecWrappedKey, false, 0, "", ""); err != nil {
		return err
	}
	return tx.Commit()
}

// --- sign-in state ---

func (d *db) loginFailed(ctx context.Context, id string, lockAfter int, lockFor time.Duration) error {
	_, err := d.ExecContext(ctx, d.q(`UPDATE app_users SET failed=failed+1,
		locked_until=CASE WHEN failed+1>=? THEN ? ELSE locked_until END WHERE id=?`),
		lockAfter, time.Now().UTC().Add(lockFor).Format(time.RFC3339), id)
	return err
}

func (d *db) loginOK(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, d.q(`UPDATE app_users SET failed=0, locked_until='', last_login=? WHERE id=?`), now(), id)
	return err
}

func (d *db) setDisabled(ctx context.Context, id string, disabled bool) error {
	_, err := d.ExecContext(ctx, d.q(`UPDATE app_users SET disabled=? WHERE id=?`), disabled, id)
	return err
}

// setPassphrase replaces the passphrase-derived values (recovery or change)
// and signs the user out everywhere.
func (d *db) setPassphrase(ctx context.Context, id, kdfSalt string, kdfIter int, authSalt, authHash, wrapped string) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, d.q(`UPDATE app_users SET kdf_salt=?,kdf_iter=?,auth_salt=?,auth_hash=?,wrapped_key=?,failed=0,locked_until='' WHERE id=?`),
		kdfSalt, kdfIter, authSalt, authHash, wrapped, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, d.q(`DELETE FROM app_sessions WHERE user_id=?`), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *db) deleteUser(ctx context.Context, id string) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`DELETE FROM app_sessions WHERE user_id=?`, `DELETE FROM app_vaults WHERE user_id=?`, `DELETE FROM app_users WHERE id=?`} {
		if _, err := tx.ExecContext(ctx, d.q(q), id); err != nil {
			return err
		}
	}
	if err := deleteAccountRows(ctx, tx, d, id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- sessions ---

func (d *db) addSession(ctx context.Context, tokenHash, userID string, life time.Duration) error {
	t := time.Now().UTC()
	_, err := d.ExecContext(ctx, d.q(`INSERT INTO app_sessions(token_hash,user_id,created_at,seen_at,expires_at) VALUES(?,?,?,?,?)`),
		tokenHash, userID, t.Format(time.RFC3339), t.Format(time.RFC3339), t.Add(life).Format(time.RFC3339))
	return err
}

// session returns the user of a live session and notes the visit. A session
// ends at its absolute expiry or after idle time without a visit.
func (d *db) session(ctx context.Context, tokenHash string, idle time.Duration) (*appUser, error) {
	var userID, seen, expires string
	err := d.QueryRowContext(ctx, d.q(`SELECT user_id,seen_at,expires_at FROM app_sessions WHERE token_hash=?`), tokenHash).Scan(&userID, &seen, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	t := time.Now().UTC()
	seenAt, _ := time.Parse(time.RFC3339, seen)
	if expires <= t.Format(time.RFC3339) || t.Sub(seenAt) > idle {
		_, _ = d.ExecContext(ctx, d.q(`DELETE FROM app_sessions WHERE token_hash=?`), tokenHash)
		return nil, errNotFound
	}
	u, err := d.userByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, errNotFound
	}
	if t.Sub(seenAt) > 5*time.Minute {
		_, _ = d.ExecContext(ctx, d.q(`UPDATE app_sessions SET seen_at=? WHERE token_hash=?`), t.Format(time.RFC3339), tokenHash)
	}
	return u, nil
}

func (d *db) endSession(ctx context.Context, tokenHash string) error {
	_, err := d.ExecContext(ctx, d.q(`DELETE FROM app_sessions WHERE token_hash=?`), tokenHash)
	return err
}

func (d *db) endSessions(ctx context.Context, userID string) (int64, error) {
	res, err := d.ExecContext(ctx, d.q(`DELETE FROM app_sessions WHERE user_id=?`), userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (d *db) sessionCount(ctx context.Context, userID string) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, d.q(`SELECT COUNT(*) FROM app_sessions WHERE user_id=? AND expires_at>?`), userID, now()).Scan(&n)
	return n, err
}

// --- vaults ---

type vault struct {
	Version int64  `json:"version"`
	IV      string `json:"iv"`
	Data    string `json:"data"`
}

func (d *db) vault(ctx context.Context, userID string) (vault, error) {
	var v vault
	err := d.QueryRowContext(ctx, d.q(`SELECT version,iv,data FROM app_vaults WHERE user_id=?`), userID).Scan(&v.Version, &v.IV, &v.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return vault{}, nil
	}
	return v, err
}

// putVault stores a new version only if the stored one is `expect`: two
// devices editing at once cannot silently overwrite each other.
func (d *db) putVault(ctx context.Context, userID string, expect int64, iv, data string) (int64, error) {
	next := expect + 1
	var res sql.Result
	var err error
	if expect == 0 {
		res, err = d.ExecContext(ctx, d.q(`INSERT INTO app_vaults(user_id,version,iv,data,updated_at) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`),
			userID, next, iv, data, now())
	} else {
		res, err = d.ExecContext(ctx, d.q(`UPDATE app_vaults SET version=?,iv=?,data=?,updated_at=? WHERE user_id=? AND version=?`),
			next, iv, data, now(), userID, expect)
	}
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return 0, errConflict
	}
	return next, nil
}
