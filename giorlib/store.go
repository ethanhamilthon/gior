package giorlib

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/ethanhamilthon/gior/internal/jsonvalue"
	_ "github.com/mattn/go-sqlite3"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Info struct {
	CreatedAt, UpdatedAt                    int64
	Active                                  bool
	ID, Title, CWD, Provider, Model, Effort string
	Usage                                   Usage
}
type Usage struct {
	Input, Output, Cached, CacheBase, Context, LastCached, LastCacheBase int
	CacheWrite                                                           int     `json:",omitempty"`
	CostUSD                                                              float64 `json:",omitempty"`
	HasCost                                                              bool    `json:",omitempty"`
	PartialCost                                                          bool    `json:",omitempty"`
}
type provider struct {
	Headers             map[string]string `json:",omitempty"`
	Models              map[string]object `json:",omitempty"`
	Discover            *bool             `json:",omitempty"`
	Name, Protocol, URL string
	Key                 string `json:",omitempty"`
}

type Image struct {
	MIME, Data string
	ID         string `json:",omitempty"`
	Dropped    bool   `json:",omitempty"`
}
type Call struct{ ID, Arguments string }
type Record struct {
	seq                int64
	ID                 string `json:",omitempty"`
	Dropped            bool   `json:",omitempty"`
	Role, Text, CallID string
	Calls              []Call            `json:",omitempty"`
	Images             []Image           `json:",omitempty"`
	Source             string            `json:",omitempty"`
	ReasoningText      string            `json:",omitempty"`
	Reasoning          []json.RawMessage `json:",omitempty"`
}
type Snapshot struct {
	Info    Info
	Records []Record
}

func open(path string) (*sql.DB, error) {
	if path == "" {
		return nil, errors.New("database required")
	}
	dsn := path
	if path != ":memory:" {
		abs, e := filepath.Abs(path)
		if e != nil {
			return nil, e
		}
		f, e := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return nil, e
		}
		f.Close()
		u := url.URL{Scheme: "file", Path: abs}
		dsn = u.String() + "?_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate"
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sessions(id TEXT PRIMARY KEY, updated INTEGER,data TEXT);
 CREATE TABLE IF NOT EXISTS data(key TEXT PRIMARY KEY,value TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS locks(session TEXT PRIMARY KEY,pid INTEGER,owner TEXT);
 CREATE TABLE IF NOT EXISTS history(seq INTEGER PRIMARY KEY,session TEXT,data TEXT);
 CREATE INDEX IF NOT EXISTS ordered ON history(session,seq);
 CREATE TABLE IF NOT EXISTS providers(name TEXT PRIMARY KEY,data TEXT)`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func query[T any](ctx context.Context, db querier, q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var raw []byte
		var v T
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (r *Runtime) Sessions(ctx context.Context) ([]Info, error) {
	return query[Info](ctx, r.db, "SELECT json_set(data,'$.Active',json(CASE WHEN EXISTS(SELECT 1 FROM locks WHERE session=id) THEN 'true' ELSE 'false' END)) FROM sessions ORDER BY updated DESC")
}
func lookupProvider(ctx context.Context, db *sql.DB, name string) (provider, error) {
	var raw []byte
	if err := db.QueryRowContext(ctx, "SELECT data FROM providers WHERE name=?", name).Scan(&raw); err != nil {
		return provider{}, fmt.Errorf("provider %q: %w", name, err)
	}
	var p provider
	err := json.Unmarshal(raw, &p)
	return p, err
}
func (r *Runtime) providers(ctx context.Context) ([]provider, error) {
	return query[provider](ctx, r.db, "SELECT data FROM providers ORDER BY name")
}
func (r *Runtime) Session(ctx context.Context, id string) (Snapshot, error) {
	r.mu.Lock()
	i, ok := r.drafts[id]
	r.mu.Unlock()
	if ok {
		return Snapshot{Info: i}, nil
	}
	return load(ctx, r.db, id)
}
func load(ctx context.Context, db *sql.DB, id string) (s Snapshot, err error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return
	}
	defer tx.Rollback()
	var active bool
	var data []byte
	err = tx.QueryRowContext(ctx, "SELECT data, EXISTS(SELECT 1 FROM locks WHERE session=id) FROM sessions WHERE id=?", id).Scan(&data, &active)
	if err != nil {
		return
	}
	if err = json.Unmarshal(data, &s.Info); err != nil {
		return
	}
	s.Info.Active = active
	s.Records, err = query[Record](ctx, tx, "SELECT data FROM history WHERE session=? ORDER BY seq", id)
	return
}
func (r *Runtime) saveProvider(ctx context.Context, p provider) error {
	if p.Name == "" || p.URL == "" || (p.Protocol != "chat" && p.Protocol != "responses" && p.Protocol != "messages") {
		return errors.New("need name, URL and protocol chat/responses/messages")
	}
	u, err := url.Parse(p.URL)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("expected HTTP(S) base URL without credentials, query or fragment")
	}
	p.URL = strings.TrimRight(p.URL, "/")
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, "INSERT OR REPLACE INTO providers VALUES(?,?)", p.Name, string(data))
	return err
}
func (r *Runtime) deleteProvider(ctx context.Context, name string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM providers WHERE name=?", name)
	return err
}
func (r *Runtime) data(ctx context.Context, key string) (any, error) {
	var raw string
	e := r.db.QueryRowContext(ctx, "SELECT value FROM data WHERE key=?", key).Scan(&raw)
	if e == sql.ErrNoRows {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	return jsonvalue.Decode(raw)
}
func (r *Runtime) keys(ctx context.Context) ([]string, error) {
	return query[string](ctx, r.db, "SELECT json_quote(key) FROM data ORDER BY key")
}
func (r *Runtime) setData(ctx context.Context, key string, v any) error {
	if v == nil {
		_, e := r.db.ExecContext(ctx, "DELETE FROM data WHERE key=?", key)
		return e
	}
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	_, e = r.db.ExecContext(ctx, "INSERT OR REPLACE INTO data VALUES(?,?)", key, string(raw))
	return e
}

// Charge each step at its own model's configured USD per million tokens.
// Input includes both cache reads and writes. Missing cache rates use input.
func (total *Usage) addCost(step Usage, price object) {
	if step.Input == 0 && step.Output == 0 {
		return
	}
	if !total.HasCost && (total.Input != 0 || total.Output != 0) {
		total.PartialCost = true
	}
	input, inOK := price["input"].(float64)
	output, outOK := price["output"].(float64)
	if !inOK || !outOK {
		total.PartialCost = true
		return
	}
	read, ok := price["cache_read"].(float64)
	if !ok {
		read = input
	}
	write, ok := price["cache_write"].(float64)
	if !ok {
		write = input
	}
	plain := max(0, step.Input-step.Cached-step.CacheWrite)
	total.CostUSD += (float64(plain)*input + float64(step.Cached)*read + float64(step.CacheWrite)*write + float64(step.Output)*output) / 1_000_000
	total.HasCost = true
}
