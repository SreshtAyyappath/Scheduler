package main

import (
	"context"

	"crypto/rand"
	"crypto/sha256"

	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	_ "github.com/lib/pq"
	"os"
	"sync"
	"time"
)

//go:embed scripts/grants.sql
var runtimeGrants string

//go:embed migrations/*.sql
var migrations embed.FS

func migrate(db *sql.DB) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tx, e := db.BeginTx(ctx, nil)
	check(e)
	defer tx.Rollback()
	_, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(783413); CREATE TABLE IF NOT EXISTS migrations(name text PRIMARY KEY,applied timestamptz DEFAULT now())")
	check(e)
	files, e := migrations.ReadDir("migrations")
	check(e)
	for _, f := range files {
		r, e := tx.ExecContext(ctx, "INSERT INTO migrations(name) VALUES($1) ON CONFLICT DO NOTHING", f.Name())
		check(e)
		if n, _ := r.RowsAffected(); n == 0 {
			continue
		}
		sqlText, e := migrations.ReadFile("migrations/" + f.Name())
		check(e)
		_, e = tx.ExecContext(ctx, string(sqlText))
		check(e)
	}
	if os.Getenv("GRANT_RUNTIME") == "1" {
		_, err := tx.ExecContext(ctx, runtimeGrants)
		check(err)
	}
	check(tx.Commit())
}

type session struct {
	Owner   string
	Expires time.Time
}
type account struct {
	Hash, Salt string
	Cal        Calendar
	Keys       map[string]string
	History    []json.RawMessage // legacy file snapshots
	Records    []revision
}
type store struct {
	sync.Mutex
	db       *sql.DB
	File     string
	Users    map[string]*account
	Sessions map[string]session
	Invites  map[string]time.Time
}

func token() string        { var b [32]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func hash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func bytesOf(x any) []byte { b, e := json.Marshal(x); check(e); return b }
func check(e error) {
	if e != nil {
		panic(e)
	}
}
func openStore(file string) *store {
	s := &store{File: file, Users: map[string]*account{}, Sessions: map[string]session{}, Invites: map[string]time.Time{}}
	if file != "" {
		b, e := os.ReadFile(file)
		if e == nil {
			check(json.Unmarshal(b, s))
		} else if !os.IsNotExist(e) {
			check(e)
		}
		s.File = file
		return s
	}
	require(os.Getenv("DATABASE_URL") != "", "DATABASE_URL required")
	db, e := sql.Open("postgres", os.Getenv("DATABASE_URL"))
	check(e)
	db.SetMaxOpenConns(12)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	db.SetConnMaxLifetime(45 * time.Minute)
	s.db = db
	if os.Getenv("SKIP_MIGRATE") != "1" {
		migrate(db)
	}
	return s
}
func (s *store) flush() {
	check(os.WriteFile(s.File+".tmp", bytesOf(s), 0600))
	check(os.Rename(s.File+".tmp", s.File))
}
func (s *store) invite() string {
	parent := context.Background()
	ctx, cancel := dbDeadline(parent)
	defer cancel()
	if s.db == nil {
		s.Lock()
		defer s.Unlock()
	}
	v := token()
	end := time.Now().Add(24 * time.Hour)
	if s.db != nil {
		_, e := s.db.ExecContext(ctx, "INSERT INTO invitations VALUES($1,$2)", hash(v), end)
		check(e)
	} else {
		defer func() {
			if e := recover(); e != nil {
				delete(s.Invites, hash(v))
				panic(e)
			}
		}()
		s.Invites[hash(v)] = end
		s.flush()
	}
	return v
}
func (s *store) load(parent context.Context, u string) (Calendar, map[string]string) {
	ctx, cancel := dbDeadline(parent)
	defer cancel()
	if s.db != nil {
		return readPostgres(ctx, s.db, u)
	}
	// Release the file lock before decoding. Published accounts are immutable.
	s.Lock()
	a := s.Users[u]
	cal, keys := a.Cal, a.Keys
	s.Unlock()
	var c Calendar
	k := map[string]string{}
	check(json.Unmarshal(bytesOf(cal), &c))
	check(json.Unmarshal(bytesOf(keys), &k))
	return c, k
}

func (s *store) save(parent context.Context, u, op string, c *Calendar, k map[string]string, r receipt) bool {
	ctx, cancel := dbDeadline(parent)
	defer cancel()
	next := *c
	next.Version++
	v := revision{Version: next.Version, Action: op, Receipt: r, Snapshot: json.RawMessage("null")}
	if changesData(op) {
		v.Snapshot = bytesOf(next.Data)
	}
	var won bool
	if s.db != nil {
		won = savePostgres(ctx, s.db, u, next, k, v)
	} else {
		s.Lock()
		defer s.Unlock()
		check(ctx.Err())
		current := s.Users[u]
		if current.Cal.Version != c.Version {
			return false
		}
		updated := *current
		next.Tokens = current.Cal.Tokens
		updated.Cal = next
		updated.Keys = k
		updated.Records = append(updated.Records, v)
		s.Users[u] = &updated
		defer func() {
			if !won {
				s.Users[u] = current
			}
		}()
		s.flush()
		won = true
	}
	if won {
		*c = next
	}
	return won
}

// Provider usage is independent of the calendar revision. The remote request
// already completed even if validation or a concurrent edit rejects its plan.
func (s *store) addUsage(parent context.Context, u string, n int) int {
	ctx, cancel := dbDeadline(context.WithoutCancel(parent))
	defer cancel()
	if s.db != nil {
		var total int
		check(s.db.QueryRowContext(ctx, `UPDATE calendars SET body=jsonb_set(body,'{Tokens}',to_jsonb(COALESCE((body->>'Tokens')::bigint,0)+$2::bigint)) WHERE owner=$1 RETURNING (body->>'Tokens')::bigint`, u, n).Scan(&total))
		return total
	}
	s.Lock()
	defer s.Unlock()
	a := s.Users[u]
	old := a.Cal.Tokens
	a.Cal.Tokens += n
	defer func() {
		if e := recover(); e != nil {
			a.Cal.Tokens = old
			panic(e)
		}
	}()
	s.flush()
	return a.Cal.Tokens
}
