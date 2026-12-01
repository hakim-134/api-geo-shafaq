-- +goose Up
CREATE TABLE learned (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    item text NOT NULL,
    streak int NOT NULL,
    rights int NOT NULL,
    misses int NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, item)
);

CREATE TABLE learn_bests (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    quiz text NOT NULL,
    size int NOT NULL,
    rights int NOT NULL,
    ms int NOT NULL,
    at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, quiz, size)
);

-- +goose Down
DROP TABLE learn_bests;
DROP TABLE learned;
