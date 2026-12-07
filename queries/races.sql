-- Quiz races with friends (P1111 3.6): each written once when it ends (internal/room/race.go).

-- name: PreviousRaces :many
-- Each of these players' latest race at this quiz and size that started before @before.
SELECT DISTINCT ON (rp.user_id) rp.user_id, rp.rights, rp.ms
FROM race_players rp
JOIN races r ON r.id = rp.race_id
WHERE rp.user_id = ANY(@users::uuid[]) AND r.quiz = @quiz AND r.size = @size AND r.started_at < @before
ORDER BY rp.user_id, r.started_at DESC;

-- name: CreateRace :exec
-- Again (a retry after a commit that looked failed): nothing.
INSERT INTO races (id, room_code, quiz, topic, area, size, kind, questions, started_at, ended_at)
VALUES (@id, @room_code, @quiz, @topic, @area, @size, @kind, @questions, @started_at, @ended_at)
ON CONFLICT (id) DO NOTHING;

-- name: CreateRacePlayer :exec
-- A racer whose user is gone meanwhile (a guest merged into another account) is left out.
INSERT INTO race_players (race_id, user_id, seat, place, rights, ms, done, picks, times)
SELECT @race_id::uuid, @user_id::uuid, @seat::int, @place::int, @rights::int, @ms::int, @done::boolean,
       @picks::text[], @times::int[]
WHERE EXISTS (SELECT 1 FROM users WHERE id = @user_id::uuid)
ON CONFLICT (race_id, user_id) DO NOTHING;

-- name: GetRace :one
SELECT id, room_code, quiz, topic, area, size, kind, questions, started_at
FROM races WHERE id = @id;

-- name: RaceRacers :many
-- Best first, each with their previous race at the same quiz and size (prev_ms -1: none).
SELECT sqlc.embed(u), rp.seat, rp.place, rp.rights, rp.ms, rp.done, rp.picks, rp.times,
       coalesce(prev.rights, -1)::int AS prev_rights, coalesce(prev.ms, -1)::int AS prev_ms
FROM race_players rp
JOIN races r ON r.id = rp.race_id
JOIN users u ON u.id = rp.user_id
LEFT JOIN LATERAL (
    SELECT p.rights, p.ms
    FROM race_players p JOIN races pr ON pr.id = p.race_id
    WHERE p.user_id = rp.user_id AND pr.quiz = r.quiz AND pr.size = r.size AND pr.started_at < r.started_at
    ORDER BY pr.started_at DESC
    LIMIT 1
) prev ON true
WHERE rp.race_id = @race_id
ORDER BY rp.place, cardinality(rp.picks) DESC, u.name;

-- name: MyRaces :many
-- The player's races, newest first, with how many raced in each.
SELECT r.id, r.quiz, r.topic, r.area, r.size, r.kind, r.started_at, rp.place, rp.rights, rp.ms,
       (SELECT count(*) FROM race_players o WHERE o.race_id = r.id)::int AS players
FROM race_players rp
JOIN races r ON r.id = rp.race_id
WHERE rp.user_id = @user_id
ORDER BY r.started_at DESC, r.id
LIMIT @lim OFFSET @off;

-- name: CountMyRaces :one
SELECT count(*)::int FROM race_players WHERE user_id = @user_id;

-- name: MergeRaces :exec
-- The other's races move to the kept account; a race both raced in keeps the kept one's row (the
-- other's goes with its user).
UPDATE race_players rp SET user_id = @keep_id
WHERE rp.user_id = @other_id
  AND NOT EXISTS (SELECT 1 FROM race_players k WHERE k.race_id = rp.race_id AND k.user_id = @keep_id);

-- name: RaceOthers :many
-- The other racers of these races (not @user_id), best first, at most 4 each.
SELECT t.race_id, sqlc.embed(u)
FROM (
    SELECT rp.race_id, rp.user_id,
           row_number() OVER (PARTITION BY rp.race_id ORDER BY rp.place, cardinality(rp.picks) DESC, rp.user_id) AS n
    FROM race_players rp
    WHERE rp.race_id = ANY(@race_ids::uuid[]) AND rp.user_id <> @user_id
) t
JOIN users u ON u.id = t.user_id
WHERE t.n <= 4
ORDER BY t.race_id, t.n;
