-- name: GetPhoto :one
SELECT p.data FROM photos p JOIN users u ON u.id = p.user_id WHERE u.photo_id = @photo_id;

-- name: LockPhotoUser :one
-- Serialize changes to the photo, its moderation status and its reports with merges.
SELECT * FROM users WHERE id = @id FOR NO KEY UPDATE;

-- name: SetPhotoID :one
UPDATE users SET photo_id = sqlc.narg('photo_id') WHERE id = @id RETURNING *;

-- name: StorePhoto :exec
INSERT INTO photos (user_id, data) VALUES (@user_id, @data)
ON CONFLICT (user_id) DO UPDATE SET data = excluded.data, created_at = now();

-- name: DeletePhoto :exec
DELETE FROM photos WHERE user_id = @user_id;

-- name: BlockPhoto :execrows
UPDATE users SET photo_blocked_at = now(), photo_id = NULL WHERE id = @id;

-- name: UnblockPhoto :execrows
UPDATE users SET photo_blocked_at = NULL WHERE id = @id;

-- name: ResolvePhotoReports :execrows
UPDATE reports SET resolved_at = now() WHERE user_id = @user_id AND reason = 'photo' AND resolved_at IS NULL;

-- name: MergePhoto :exec
UPDATE photos AS moving SET user_id = @keep_id WHERE moving.user_id = @other_id
AND NOT EXISTS (SELECT 1 FROM photos p WHERE p.user_id = @keep_id);

-- name: MergePhotoProfile :exec
-- Both users are locked. The redundant owner is deleted before the unique check at commit.
UPDATE users k SET photo_id = coalesce(k.photo_id, o.photo_id),
                   photo_blocked_at = coalesce(k.photo_blocked_at, o.photo_blocked_at)
FROM users o WHERE k.id = @keep_id AND o.id = @other_id;
