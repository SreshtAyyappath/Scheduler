package main

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"time"
)

func password(p, s string) string {
	b, e := pbkdf2.Key(sha256.New, p, []byte(s), 600000, 32)
	check(e)
	return hex.EncodeToString(b)
}
func (s *store) login(parent context.Context, u, p, invite, zone string) string {
	require(len(p) >= 12 && len(p) <= 128 && len(u) > 0 && len(u) <= 100, "Use a name and password of 12–128 bytes")
	ctx, cancel := dbDeadline(parent)
	defer cancel()
	if s.db == nil {
		s.Lock()
		defer s.Unlock()
	}
	var tx *sql.Tx
	if s.db != nil {
		var e error
		tx, e = s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		check(e)
		defer tx.Rollback()
	}
	if invite != "" {
		salt := token()
		cal := initial(zone)
		if tx != nil {
			r, e := tx.ExecContext(ctx, "DELETE FROM invitations WHERE hash=$1 AND expires>now()", hash(invite))
			check(e)
			n, _ := r.RowsAffected()
			require(n == 1, "Invalid or expired invitation")
			_, e = tx.ExecContext(ctx, "INSERT INTO users VALUES($1,$2,$3)", u, password(p, salt), salt)
			require(e == nil, "Name unavailable")
			_, e = tx.ExecContext(ctx, "INSERT INTO calendars VALUES($1,0,$2)", u, metadata(cal))
			check(e)
			_, e = tx.ExecContext(ctx, "INSERT INTO credentials VALUES($1,'{}')", u)
			check(e)
		} else {
			require(s.Invites[hash(invite)].After(time.Now()) && s.Users[u] == nil, "Invalid invitation or name")
			expiry := s.Invites[hash(invite)]
			defer func() {
				if e := recover(); e != nil {
					delete(s.Users, u)
					s.Invites[hash(invite)] = expiry
					panic(e)
				}
			}()
			delete(s.Invites, hash(invite))
			s.Users[u] = &account{password(p, salt), salt, cal, map[string]string{}, nil, nil}
		}
	} else {
		var h, salt string
		if tx != nil {
			if err := tx.QueryRowContext(ctx, "SELECT password_hash,salt FROM users WHERE name=$1", u).Scan(&h, &salt); err != sql.ErrNoRows {
				check(err)
			}
		} else if a := s.Users[u]; a != nil {
			h, salt = a.Hash, a.Salt
		}
		if subtle.ConstantTimeCompare([]byte(h), []byte(password(p, salt))) != 1 {
			fail(401, "invalid_credentials", "Invalid credentials")
		}
	}
	t := token()
	end := time.Now().Add(30 * 24 * time.Hour)
	if tx != nil {
		_, e := tx.ExecContext(ctx, "INSERT INTO sessions VALUES($1,$2,$3)", hash(t), u, end)
		check(e)
		check(tx.Commit())
	} else {
		defer func() {
			if e := recover(); e != nil {
				delete(s.Sessions, hash(t))
				panic(e)
			}
		}()
		s.Sessions[hash(t)] = session{u, end}
		s.flush()
	}
	return t
}
func (s *store) owner(parent context.Context, t string, logout bool) string {
	ctx, cancel := dbDeadline(parent)
	defer cancel()
	if s.db == nil {
		s.Lock()
		defer s.Unlock()
	}
	k := hash(t)
	if s.db != nil {
		var u string
		q := "SELECT owner FROM sessions WHERE hash=$1 AND expires>now()"
		if logout {
			q = "DELETE FROM sessions WHERE hash=$1 RETURNING owner"
		}
		e := s.db.QueryRowContext(ctx, q, k).Scan(&u)
		if e != sql.ErrNoRows {
			check(e)
		}
		return u
	}
	v := s.Sessions[k]
	if logout {
		defer func() {
			if e := recover(); e != nil {
				s.Sessions[k] = v
				panic(e)
			}
		}()
		delete(s.Sessions, k)
		s.flush()
	}
	if v.Expires.After(time.Now()) {
		return v.Owner
	}
	return ""
}
