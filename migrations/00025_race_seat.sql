-- +goose Up
-- P1111 3.6: a racer's place in the room's order when the race started (their colour in the room).
ALTER TABLE race_players ADD COLUMN seat int NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE race_players DROP COLUMN seat;
