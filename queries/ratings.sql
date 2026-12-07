-- name: LockRatings :many
SELECT id, rating FROM users WHERE id = ANY(@ids::uuid[]) AND NOT guest
ORDER BY id FOR NO KEY UPDATE;

-- name: GetRatedDuel :one
SELECT * FROM rated_duels WHERE game_id = @game_id;

-- name: SaveRatedDuel :exec
INSERT INTO rated_duels (game_id, room_code, player_a, player_b, winner, before_a, after_a, before_b, after_b)
VALUES (@game_id, @room_code, @player_a, @player_b, @winner, @before_a, @after_a, @before_b, @after_b);

-- name: SetRating :exec
UPDATE users SET rating = @rating, rated_duels = rated_duels + 1 WHERE id = @id;

-- name: RatingTable :many
WITH ranked AS (
    SELECT id, rank() OVER (ORDER BY rating DESC)::int AS place,
           row_number() OVER (ORDER BY rating DESC, id) AS seat
    FROM users WHERE rated_duels > 0 AND banned_at IS NULL AND NOT guest
)
SELECT sqlc.embed(u), place, (seat <= 50)::boolean AS in_top FROM ranked r
JOIN users u ON u.id = r.id WHERE seat <= 50 OR u.id = @caller::uuid
ORDER BY seat;

-- name: FlagGuess :exec
INSERT INTO fair_flags (game_id, room_code, user_id, round_n, km, ms, at)
VALUES (@game_id, @room_code, @user_id, @round_n, @km, @ms, @at)
ON CONFLICT DO NOTHING;

-- name: Suspects :many
SELECT u.id, u.name, count(*)::int AS flags FROM fair_flags f JOIN users u ON u.id = f.user_id
WHERE f.at >= now() - interval '30 days'
GROUP BY u.id ORDER BY flags DESC, u.id;
