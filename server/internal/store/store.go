// Package store keeps the only state lite-cloud has: users, tokens and share
// links, in a SQLite file (pure-Go driver, so the binary stays static).
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrExists       = errors.New("already exists")
	ErrBadPassword  = errors.New("invalid username or password")
	ErrWeakPassword = errors.New("password must be at least 8 characters")
)

// BcryptCost is the bcrypt cost for new password hashes. Tests lower it.
var BcryptCost = 11

// Token kinds.
const (
	KindApp     = "app"     // long-lived Bearer token for apps and scripts
	KindSession = "session" // web UI cookie session
)

// SessionTTL is how long a web session lasts.
const SessionTTL = 30 * 24 * time.Hour

type Store struct{ db *sql.DB }

type User struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	CreatedAt time.Time `json:"created_at"`
}

type Token struct {
	ID         int64      `json:"id"`
	UserID     int64      `json:"-"`
	Kind       string     `json:"kind"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
}

type Share struct {
	Token        string     `json:"token"`
	UserID       int64      `json:"-"`
	Path         string     `json:"path"`
	IsDir        bool       `json:"is_dir"`
	PasswordHash string     `json:"-"`
	ExpiresAt    *time.Time `json:"expires_at"`
	CreatedAt    time.Time  `json:"created_at"`
	Downloads    int64      `json:"downloads"`
}

func (s *Share) HasPassword() bool { return s.PasswordHash != "" }

// Expired reports whether the share link has expired at time now.
func (s *Share) Expired(now time.Time) bool {
	return s.ExpiresAt != nil && !now.Before(*s.ExpiresAt)
}

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY,
	username TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tokens (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	kind TEXT NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	token_hash TEXT NOT NULL UNIQUE,
	created_at INTEGER NOT NULL,
	last_used_at INTEGER,
	expires_at INTEGER
);
CREATE TABLE IF NOT EXISTS shares (
	token TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	path TEXT NOT NULL,
	is_dir INTEGER NOT NULL,
	password_hash TEXT NOT NULL DEFAULT '',
	expires_at INTEGER,
	created_at INTEGER NOT NULL,
	downloads INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value BLOB NOT NULL
);
`

// Open opens (and creates) lite-cloud.db in dir.
func Open(dir string) (*Store, error) {
	dsn := "file:" + filepath.Join(dir, "lite-cloud.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// RandomToken returns a URL-safe random string with n bytes of entropy.
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func ts(t time.Time) int64 { return t.Unix() }

func fromTS(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.Unix(v.Int64, 0).UTC()
	return &t
}

func nullTS(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

// Setting returns a stored setting ("" and false when it isn't set).
func (s *Store) Setting(key string) (string, bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, "setting:"+key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

// SetSetting stores a setting; an empty value removes it.
func (s *Store) SetSetting(key, value string) error {
	if value == "" {
		_, err := s.db.Exec(`DELETE FROM settings WHERE key=?`, "setting:"+key)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, "setting:"+key, value)
	return err
}

// Secret returns a persistent random secret for name (created on first use).
func (s *Store) Secret(name string) ([]byte, error) {
	var v []byte
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, "secret:"+name).Scan(&v)
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	v = make([]byte, 32)
	rand.Read(v)
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)`, "secret:"+name, v); err != nil {
		return nil, err
	}
	err = s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, "secret:"+name).Scan(&v)
	return v, err
}

// ---- users ----

func validUsername(u string) error {
	if len(u) < 1 || len(u) > 64 {
		return errors.New("username must be 1-64 characters")
	}
	for _, r := range u {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-@", r)) {
			return errors.New("username may only contain letters, digits and . _ - @")
		}
	}
	return nil
}

func hashPassword(pw string) (string, error) {
	if len(pw) < 8 {
		return "", ErrWeakPassword
	}
	if len(pw) > 72 {
		return "", errors.New("password must be at most 72 bytes")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), BcryptCost)
	return string(h), err
}

func (s *Store) CreateUser(username, password string) (*User, error) {
	if err := validUsername(username); err != nil {
		return nil, err
	}
	h, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	res, err := s.db.Exec(`INSERT INTO users(username,password_hash,created_at) VALUES(?,?,?)`, username, h, ts(now))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrExists
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &User{ID: id, Username: username, CreatedAt: now.Truncate(time.Second)}, nil
}

// SetPassword changes a user's password and revokes all their sessions
// (app tokens are kept; revoke them separately).
func (s *Store) SetPassword(username, password string) error {
	h, err := hashPassword(password)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE users SET password_hash=? WHERE username=?`, h, username)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.db.Exec(`DELETE FROM tokens WHERE kind=? AND user_id=(SELECT id FROM users WHERE username=?)`, KindSession, username)
	return err
}

func (s *Store) DeleteUser(username string) error {
	res, err := s.db.Exec(`DELETE FROM users WHERE username=?`, username)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListUsers() ([]User, error) {
	rows, err := s.db.Query(`SELECT id,username,created_at FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var c int64
		if err := rows.Scan(&u.ID, &u.Username, &c); err != nil {
			return nil, err
		}
		u.CreatedAt = time.Unix(c, 0).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

// dummyHash makes failed logins for unknown users cost as much as real ones,
// so response times don't reveal which usernames exist. It is made on first
// use, at the same cost as real hashes (BcryptCost can change in tests).
var (
	dummyOnce sync.Once
	dummyHash []byte
)

func decoyHash() []byte {
	dummyOnce.Do(func() {
		dummyHash, _ = bcrypt.GenerateFromPassword([]byte("lite-cloud-dummy"), BcryptCost)
	})
	return dummyHash
}

// CheckPassword verifies credentials and returns the user.
func (s *Store) CheckPassword(username, password string) (*User, error) {
	var u User
	var h string
	var c int64
	err := s.db.QueryRow(`SELECT id,username,password_hash,created_at FROM users WHERE username=?`, username).Scan(&u.ID, &u.Username, &h, &c)
	if errors.Is(err, sql.ErrNoRows) {
		bcrypt.CompareHashAndPassword(decoyHash(), []byte(password))
		return nil, ErrBadPassword
	}
	if err != nil {
		return nil, err
	}
	if bcrypt.CompareHashAndPassword([]byte(h), []byte(password)) != nil {
		return nil, ErrBadPassword
	}
	u.CreatedAt = time.Unix(c, 0).UTC()
	return &u, nil
}

func (s *Store) UserByID(id int64) (*User, error) {
	var u User
	var c int64
	err := s.db.QueryRow(`SELECT id,username,created_at FROM users WHERE id=?`, id).Scan(&u.ID, &u.Username, &c)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.CreatedAt = time.Unix(c, 0).UTC()
	return &u, nil
}

// ---- tokens ----

// CreateToken issues a new token and returns its secret value (shown once).
func (s *Store) CreateToken(userID int64, kind, name string, ttl time.Duration) (string, *Token, error) {
	secret := "lc_" + RandomToken(32)
	now := time.Now().UTC().Truncate(time.Second)
	t := &Token{UserID: userID, Kind: kind, Name: name, CreatedAt: now}
	if ttl > 0 {
		e := now.Add(ttl)
		t.ExpiresAt = &e
	}
	res, err := s.db.Exec(`INSERT INTO tokens(user_id,kind,name,token_hash,created_at,expires_at) VALUES(?,?,?,?,?,?)`,
		userID, kind, name, hashToken(secret), ts(now), nullTS(t.ExpiresAt))
	if err != nil {
		return "", nil, err
	}
	t.ID, _ = res.LastInsertId()
	return secret, t, nil
}

// LookupToken resolves a token secret of the given kind.
func (s *Store) LookupToken(secret, kind string) (*Token, *User, error) {
	var t Token
	var u User
	var created, ucreated int64
	var last, exp sql.NullInt64
	err := s.db.QueryRow(`SELECT t.id,t.user_id,t.kind,t.name,t.created_at,t.last_used_at,t.expires_at,u.username,u.created_at
		FROM tokens t JOIN users u ON u.id=t.user_id WHERE t.token_hash=? AND t.kind=?`, hashToken(secret), kind).
		Scan(&t.ID, &t.UserID, &t.Kind, &t.Name, &created, &last, &exp, &u.Username, &ucreated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	t.CreatedAt = time.Unix(created, 0).UTC()
	t.LastUsedAt, t.ExpiresAt = fromTS(last), fromTS(exp)
	if t.ExpiresAt != nil && time.Now().After(*t.ExpiresAt) {
		s.db.Exec(`DELETE FROM tokens WHERE id=?`, t.ID)
		return nil, nil, ErrNotFound
	}
	u.ID = t.UserID
	u.CreatedAt = time.Unix(ucreated, 0).UTC()
	return &t, &u, nil
}

func (s *Store) TouchToken(id int64) {
	s.db.Exec(`UPDATE tokens SET last_used_at=? WHERE id=?`, time.Now().Unix(), id)
}

func (s *Store) ListTokens(userID int64) ([]Token, error) {
	rows, err := s.db.Query(`SELECT id,kind,name,created_at,last_used_at,expires_at FROM tokens WHERE user_id=? AND kind=? ORDER BY id`, userID, KindApp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Token{}
	for rows.Next() {
		var t Token
		var c int64
		var l, e sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &c, &l, &e); err != nil {
			return nil, err
		}
		t.UserID = userID
		t.CreatedAt = time.Unix(c, 0).UTC()
		t.LastUsedAt, t.ExpiresAt = fromTS(l), fromTS(e)
		out = append(out, t)
	}
	return out, rows.Err()
}

// DeleteToken revokes a token by id (owned by userID).
func (s *Store) DeleteToken(userID, id int64) error {
	res, err := s.db.Exec(`DELETE FROM tokens WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteTokenSecret revokes a token by its secret (used for logout).
func (s *Store) DeleteTokenSecret(secret string) error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE token_hash=?`, hashToken(secret))
	return err
}

// PurgeExpired removes expired sessions/tokens.
func (s *Store) PurgeExpired() error {
	_, err := s.db.Exec(`DELETE FROM tokens WHERE expires_at IS NOT NULL AND expires_at<?`, time.Now().Unix())
	return err
}

// ---- shares ----

// CreateShare stores a new share link with a 128-bit random token.
func (s *Store) CreateShare(userID int64, path string, isDir bool, password string, expires *time.Time) (*Share, error) {
	sh := &Share{Token: RandomToken(16), UserID: userID, Path: path, IsDir: isDir, ExpiresAt: expires,
		CreatedAt: time.Now().UTC().Truncate(time.Second)}
	if password != "" {
		if len(password) > 72 {
			return nil, errors.New("password must be at most 72 bytes")
		}
		h, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
		if err != nil {
			return nil, err
		}
		sh.PasswordHash = string(h)
	}
	_, err := s.db.Exec(`INSERT INTO shares(token,user_id,path,is_dir,password_hash,expires_at,created_at) VALUES(?,?,?,?,?,?,?)`,
		sh.Token, userID, path, isDir, sh.PasswordHash, nullTS(expires), ts(sh.CreatedAt))
	if err != nil {
		return nil, err
	}
	return sh, nil
}

const shareCols = `token,user_id,path,is_dir,password_hash,expires_at,created_at,downloads`

func scanShare(sc interface{ Scan(...any) error }) (*Share, error) {
	var sh Share
	var exp sql.NullInt64
	var c int64
	if err := sc.Scan(&sh.Token, &sh.UserID, &sh.Path, &sh.IsDir, &sh.PasswordHash, &exp, &c, &sh.Downloads); err != nil {
		return nil, err
	}
	sh.ExpiresAt = fromTS(exp)
	sh.CreatedAt = time.Unix(c, 0).UTC()
	return &sh, nil
}

func (s *Store) GetShare(token string) (*Share, error) {
	sh, err := scanShare(s.db.QueryRow(`SELECT `+shareCols+` FROM shares WHERE token=?`, token))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return sh, err
}

func (s *Store) ListShares(userID int64) ([]*Share, error) {
	rows, err := s.db.Query(`SELECT `+shareCols+` FROM shares WHERE user_id=? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Share{}
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func (s *Store) DeleteShare(userID int64, token string) error {
	res, err := s.db.Exec(`DELETE FROM shares WHERE token=? AND user_id=?`, token, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CountShareDownload(token string) {
	s.db.Exec(`UPDATE shares SET downloads=downloads+1 WHERE token=?`, token)
}

// CheckSharePassword verifies a share link password.
func CheckSharePassword(sh *Share, password string) bool {
	if sh.PasswordHash == "" {
		return true
	}
	return bcrypt.CompareHashAndPassword([]byte(sh.PasswordHash), []byte(password)) == nil
}
