-- Only run in the ephemeral PostgreSQL verification cluster.
BEGIN;
DO $$ BEGIN
 IF current_database()<>'scheduler_test' THEN RAISE EXCEPTION 'expected scheduler_test'; END IF;
END $$;
INSERT INTO users SELECT 'bench-'||n, 'fixture', 'fixture' FROM generate_series(1,100) n;
INSERT INTO calendars SELECT name,0,'{"Version":0}' FROM users WHERE name LIKE 'bench-%';
INSERT INTO credentials SELECT name,'{}' FROM users WHERE name LIKE 'bench-%';
INSERT INTO calendar_items(owner,item_id,ordinal,payload)
SELECT name, n::text,n,jsonb_build_object('Kind','event','ID',n::text,'Title','Review','Color',1,'Priority',3,
 'Start',1956528000000+n*3600000::bigint,'End',1956529800000+n*3600000::bigint)
FROM users CROSS JOIN generate_series(1,500) n WHERE name LIKE 'bench-%';
ANALYZE calendar_items;
ANALYZE calendars;
ANALYZE credentials;
EXPLAIN (ANALYZE,BUFFERS)
SELECT c.body,k.encrypted,COALESCE((SELECT jsonb_agg(i.payload ORDER BY i.ordinal)
FROM calendar_items i WHERE i.owner=c.owner),'[]'::jsonb)
FROM calendars c JOIN credentials k USING(owner) WHERE c.owner='bench-42';
EXPLAIN (ANALYZE,BUFFERS)
UPDATE calendars SET version=1,body='{"Version":1}' WHERE owner='bench-42' AND version=0;
ROLLBACK;
