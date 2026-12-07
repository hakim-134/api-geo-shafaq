-- +goose Up
-- Faces travel with ordinary user reads. Keep the image bytes out of those rows.
ALTER TABLE users ADD COLUMN photo_id uuid UNIQUE DEFERRABLE INITIALLY DEFERRED,
                  ADD COLUMN photo_blocked_at timestamptz;
CREATE TABLE photos (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    data bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE reports DROP CONSTRAINT reports_reason_check,
    ADD CONSTRAINT reports_reason_check CHECK (reason IN ('name', 'photo', 'cheating', 'other'));

-- +goose Down
UPDATE reports SET reason = 'other' WHERE reason = 'photo'
  AND NOT EXISTS (SELECT 1 FROM reports o WHERE o.reason = 'other'
                  AND o.user_id = reports.user_id AND o.reporter_id = reports.reporter_id);
DELETE FROM reports WHERE reason = 'photo';
ALTER TABLE reports DROP CONSTRAINT reports_reason_check,
    ADD CONSTRAINT reports_reason_check CHECK (reason IN ('name', 'cheating', 'other'));
DROP TABLE photos;
ALTER TABLE users DROP COLUMN photo_id, DROP COLUMN photo_blocked_at;
