package main

import (
	"context"
	"database/sql"
	"encoding/json"
)

// A mutation receipt is written in the same transaction as the winning revision.
// Only safe, local writes use it. Never fingerprint passwords or credentials.
type receipt struct{ Key, Fingerprint string }
type revision struct {
	Version  int
	Action   string
	Receipt  receipt
	Snapshot json.RawMessage
}

func (s *store) replay(ctx context.Context, u string, r receipt) bool {
	if r.Key == "" {
		return false
	}
	var found string
	if s.db != nil {
		err := s.db.QueryRowContext(ctx, "SELECT fingerprint FROM revisions WHERE owner=$1 AND request_key=$2", u, r.Key).Scan(&found)
		if err == sql.ErrNoRows {
			return false
		}
		check(err)
	} else {
		s.Lock()
		defer s.Unlock()
		for _, v := range s.Users[u].Records {
			if v.Receipt.Key == r.Key {
				found = v.Receipt.Fingerprint
				break
			}
		}
		if found == "" {
			return false
		}
	}
	if found != r.Fingerprint {
		fail(409, "idempotency_conflict", "This request key was already used with different data.")
	}
	return true
}
func changesData(op string) bool {
	switch op {
	case "put", "delete", "occurrence", "prefs", "undo", "redo", "chat", "accept":
		return true
	}
	return false
}
func recordRevision(ctx context.Context, tx *sql.Tx, u string, v revision) {
	_, err := tx.ExecContext(ctx, `INSERT INTO revisions(owner,version,action,snapshot,request_key,fingerprint)
 VALUES($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''))`, u, v.Version, v.Action, string(v.Snapshot), v.Receipt.Key, v.Receipt.Fingerprint)
	check(err)
}
