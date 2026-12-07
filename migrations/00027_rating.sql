-- +goose Up
ALTER TABLE users ADD COLUMN rating int NOT NULL DEFAULT 1000,
                  ADD COLUMN rated_duels int NOT NULL DEFAULT 0;
CREATE INDEX ratings_top ON users (rating DESC, id) WHERE rated_duels > 0 AND banned_at IS NULL;

-- Room codes can be reused after expiry. The room game's UUID identifies a result forever.
-- Keep the historical participant IDs even if an account is later merged.
CREATE TABLE rated_duels (
    game_id uuid PRIMARY KEY,
    room_code text NOT NULL,
    player_a uuid NOT NULL,
    player_b uuid NOT NULL CHECK (player_b <> player_a),
    winner uuid CHECK (winner IN (player_a, player_b)),
    before_a int NOT NULL,
    after_a int NOT NULL,
    before_b int NOT NULL,
    after_b int NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE fair_flags (
    game_id uuid NOT NULL,
    room_code text NOT NULL,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    round_n int NOT NULL,
    km double precision NOT NULL,
    ms int NOT NULL,
    at timestamptz NOT NULL,
    PRIMARY KEY (game_id, round_n, user_id)
);
CREATE INDEX fair_flags_at ON fair_flags (at);

-- +goose Down
DROP TABLE fair_flags, rated_duels;
ALTER TABLE users DROP COLUMN rating, DROP COLUMN rated_duels;
