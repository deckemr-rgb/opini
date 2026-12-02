-- +goose Up
ALTER TABLE briefs ADD COLUMN method jsonb NOT NULL DEFAULT '{}';
CREATE TABLE brief_lines (
 brief_id bigint NOT NULL REFERENCES briefs(id) ON DELETE CASCADE,
 seq integer NOT NULL, section text NOT NULL, tag text NOT NULL CHECK (tag IN ('p','s','d','r')),
 ref text NOT NULL, claim text NOT NULL, quote text NOT NULL DEFAULT '', detail text NOT NULL DEFAULT '',
 checked boolean, reason text NOT NULL DEFAULT '', attempts integer NOT NULL DEFAULT 0,
 PRIMARY KEY (brief_id,seq)
);
-- +goose Down
DROP TABLE brief_lines;
ALTER TABLE briefs DROP COLUMN method;
