-- +goose Up
-- Quiz races with friends (P1111 3.6): every finished race, question by question, so friends can
-- go over it afterwards. Written once when it ends (internal/room/race.go), never changed.
-- KADASTR: races at the mahalla and mavze quizzes (quiz LIKE 'mahallas-%' / 'mavzes-%') exist
-- because of decision 0023's data; removing it deletes them too (README, Learn).
CREATE TABLE races (
    id         uuid PRIMARY KEY,
    room_code  text NOT NULL,
    quiz       text NOT NULL,
    topic      text NOT NULL,
    area       text NOT NULL,
    size       int  NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('find', 'name')),
    questions  text[] NOT NULL,
    started_at timestamptz NOT NULL,
    ended_at   timestamptz NOT NULL
);
-- A racer's previous race at the same quiz and size.
CREATE INDEX races_quiz_idx ON races (quiz, size, started_at DESC);

-- One row per racer, those who left too. picks and times have one entry per answered question.
CREATE TABLE race_players (
    race_id uuid    NOT NULL REFERENCES races (id) ON DELETE CASCADE,
    user_id uuid    NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    place   int     NOT NULL,
    rights  int     NOT NULL,
    ms      int     NOT NULL,
    done    boolean NOT NULL,
    picks   text[]  NOT NULL,
    times   int[]   NOT NULL,
    PRIMARY KEY (race_id, user_id)
);
-- A player's races (newest first through races.started_at).
CREATE INDEX race_players_user_idx ON race_players (user_id, race_id);

-- +goose Down
DROP TABLE race_players;
DROP TABLE races;
