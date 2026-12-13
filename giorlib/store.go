package giorlib

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

type Info struct {
	ID, Title, CWD, Provider, Model, Effort string
	Usage                                   Usage
}
type Usage struct{ Input, Output, Cached, CacheBase, Context, LastCached, LastCacheBase int }
type Provider struct {
	Name, Protocol, URL string
	Key                 string `json:",omitempty"`
}

// Old databases stored the literal entered by the user under KeyEnv.
func (p *Provider) UnmarshalJSON(data []byte) error {
	type fields Provider
	var row struct {
		fields
		KeyEnv string
	}
	if err := json.Unmarshal(data, &row); err != nil {
		return err
	}
	*p = Provider(row.fields)
	if p.Key == "" {
		p.Key = row.KeyEnv
	}
	return nil
}

type Image struct{ MIME, Data string }
type Call struct{ ID, Arguments string }
type Record struct {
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

func open(home string) (*sql.DB, error) {
	if home == "" {
		return nil, errors.New("home required")
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(filepath.Join(home, "gior.db"))
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite3", uri.String()+"?_busy_timeout=5000&_journal_mode=WAL")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS sessions(id TEXT PRIMARY KEY, updated INTEGER,data TEXT);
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
func list[T any](ctx context.Context, home, q string) ([]T, error) {
	db, err := open(home)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return query[T](ctx, db, q)
}
func ListSessions(ctx context.Context, home string) ([]Info, error) {
	return list[Info](ctx, home, "SELECT data FROM sessions ORDER BY updated DESC")
}
func lookupProvider(ctx context.Context, db *sql.DB, name string) (Provider, error) {
	var raw []byte
	if err := db.QueryRowContext(ctx, "SELECT data FROM providers WHERE name=?", name).Scan(&raw); err != nil {
		return Provider{}, fmt.Errorf("provider %q: %w", name, err)
	}
	var p Provider
	err := json.Unmarshal(raw, &p)
	return p, err
}
func ListProviders(ctx context.Context, home string) ([]Provider, error) {
	return list[Provider](ctx, home, "SELECT data FROM providers ORDER BY name")
}
func GetSession(ctx context.Context, home, id string) (Snapshot, error) {
	db, err := open(home)
	if err != nil {
		return Snapshot{}, err
	}
	defer db.Close()
	return load(ctx, db, id)
}
func load(ctx context.Context, db *sql.DB, id string) (s Snapshot, err error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return
	}
	defer tx.Rollback()
	var data []byte
	err = tx.QueryRowContext(ctx, "SELECT data FROM sessions WHERE id=?", id).Scan(&data)
	if err != nil {
		return
	}
	if err = json.Unmarshal(data, &s.Info); err != nil {
		return
	}
	s.Records, err = query[Record](ctx, tx, "SELECT data FROM history WHERE session=? ORDER BY seq", id)
	return
}
func SaveProvider(ctx context.Context, home string, p Provider) error {
	if p.Name == "" || p.URL == "" || (p.Protocol != "chat" && p.Protocol != "responses" && p.Protocol != "messages") {
		return errors.New("need name, URL and protocol chat/responses/messages")
	}
	u, err := url.Parse(p.URL)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("expected HTTP(S) base URL without credentials, query or fragment")
	}
	p.URL = strings.TrimRight(p.URL, "/")
	db, err := open(home)
	if err != nil {
		return err
	}
	defer db.Close()
	data, _ := json.Marshal(p)
	_, err = db.ExecContext(ctx, "INSERT OR REPLACE INTO providers VALUES(?,?)", p.Name, string(data))
	return err
}
func DeleteProvider(ctx context.Context, home, name string) error {
	db, err := open(home)
	if err != nil {
		return err
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, "DELETE FROM providers WHERE name=?", name)
	return err
}
func ListPlugins(home string) ([]string, error) {
	dir := filepath.Join(home, "plugins")
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	names := []string{}
	for _, f := range entries {
		if st, e := os.Stat(filepath.Join(dir, f.Name(), "init.lua")); e == nil && st.Mode().IsRegular() {
			names = append(names, f.Name())
		}
	}
	return names, nil
}
