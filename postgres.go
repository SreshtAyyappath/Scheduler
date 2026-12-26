package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Load one consistent snapshot, including the empty-calendar case. The owner
// correlation uses the leading column of the calendar_items primary key.
const readCalendar = `
 SELECT c.body, k.encrypted,
 COALESCE((SELECT jsonb_agg(i.payload ORDER BY i.ordinal) FROM calendar_items AS i
           WHERE i.owner=c.owner),'[]'::jsonb)
 FROM calendars c JOIN credentials k USING(owner) WHERE c.owner=$1`

func readPostgres(ctx context.Context, db *sql.DB, u string) (Calendar, map[string]string) {
	var meta, keys, items []byte
	var c Calendar
	var k map[string]string
	check(db.QueryRowContext(ctx, readCalendar, u).Scan(&meta, &keys, &items))
	check(json.Unmarshal(meta, &c))
	check(json.Unmarshal(keys, &k))
	check(json.Unmarshal(items, &c.Data.Items))
	return c, k
}

const syncItems = `
 WITH incoming AS MATERIALIZED (
  SELECT value->>'ID' AS id, ordinality AS pos, value AS payload
  FROM jsonb_array_elements($2::jsonb) WITH ORDINALITY
 ), removed AS (
  DELETE FROM calendar_items i WHERE owner=$1 AND NOT EXISTS
  (SELECT 1 FROM incoming n WHERE n.id=i.item_id)
 )
 INSERT INTO calendar_items(owner,item_id,ordinal,payload)
 SELECT $1,id,pos,payload FROM incoming
 ON CONFLICT(owner,item_id) DO UPDATE SET ordinal=excluded.ordinal,payload=excluded.payload
 WHERE (calendar_items.ordinal,calendar_items.payload) IS DISTINCT FROM (excluded.ordinal,excluded.payload)`

func metadata(c Calendar) string { c.Data.Items = nil; return string(bytesOf(c)) }
func savePostgres(ctx context.Context, db *sql.DB, u string, c Calendar, k map[string]string, v revision) bool {
	tx, e := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	check(e)
	defer tx.Rollback()
	// CAS acquires the owner's row lock before any dependent record is touched.
	result, e := tx.ExecContext(ctx, `UPDATE calendars SET body=jsonb_set($1::jsonb #- '{Data,Items}', '{Tokens}',COALESCE(body->'Tokens','0'::jsonb)),version=version+1
 WHERE owner=$2 AND version=$3`, metadata(c), u, c.Version-1)
	check(e)
	n, e := result.RowsAffected()
	check(e)
	if n == 0 {
		return false
	}
	if changesData(v.Action) && v.Action != "prefs" {
		_, e = tx.ExecContext(ctx, syncItems, u, string(bytesOf(c.Data.Items)))
		check(e)
	}
	if v.Action == "credentials" || v.Action == "rotate" {
		res, e := tx.ExecContext(ctx, "UPDATE credentials SET encrypted=$1 WHERE owner=$2", string(bytesOf(k)), u)
		check(e)
		count, e := res.RowsAffected()
		check(e)
		if count != 1 {
			panic(sql.ErrNoRows)
		}
	}
	recordRevision(ctx, tx, u, v)
	check(tx.Commit())
	return true
}

func dbDeadline(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, 5*time.Second)
}
