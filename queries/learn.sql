-- name: LearnPlaces :many
-- Each sibling group arrives in ladder order.
SELECT p.slug, p.name_uz, p.name_ru, p.name_en, parent.slug AS parent
FROM places p
JOIN places parent ON parent.id = p.parent_id
LEFT JOIN places country ON country.id = parent.parent_id
WHERE parent.slug = 'uzbekistan'
   OR (country.slug = 'uzbekistan' AND p.kind IN ('district', 'city'))
ORDER BY p.size_km DESC, p.slug;

-- name: KnownItems :many
SELECT item FROM learned
WHERE user_id = @user_id AND item = ANY(@items::text[]) AND streak >= 1;

-- name: LearnBests :many
SELECT quiz, size, rights, ms FROM learn_bests
WHERE user_id = @user_id AND quiz = ANY(@quizzes::text[])
ORDER BY quiz, size;

-- name: RecordAnswer :exec
INSERT INTO learned (user_id, item, streak, rights, misses, updated_at)
VALUES (@user_id, @item, (@correct::boolean)::int, (@correct::boolean)::int, (NOT @correct::boolean)::int, statement_timestamp())
ON CONFLICT (user_id, item) DO UPDATE SET
    streak = CASE WHEN excluded.rights = 1 THEN learned.streak + 1 ELSE 0 END,
    rights = learned.rights + excluded.rights,
    misses = learned.misses + excluded.misses,
    updated_at = excluded.updated_at;

-- name: RecordTest :exec
INSERT INTO learn_bests (user_id, quiz, size, rights, ms)
VALUES (@user_id, @quiz, @size, @rights, @ms)
ON CONFLICT (user_id, quiz, size) DO UPDATE SET
    rights = excluded.rights, ms = excluded.ms, at = excluded.at
WHERE excluded.rights > learn_bests.rights
   OR (excluded.rights = learn_bests.rights AND excluded.ms < learn_bests.ms);

-- name: LearnMahallas :many
-- KADASTR: decision 0023. Districts in catalogue order, items in ladder order.
SELECT p.slug AS district, m.ref, m.name_uz, m.name_ru, m.area_km2,
       coalesce(v.name_uz, '')::text AS mavze_uz, coalesce(v.name_ru, '')::text AS mavze_ru,
       coalesce(v.name_en, '')::text AS mavze_en
FROM mahallas m JOIN places p ON p.id = m.district_id
LEFT JOIN mavze_mahallas l USING (source, ref)
LEFT JOIN mavzes v ON v.key = l.mavze_key
ORDER BY p.name_uz COLLATE "C", p.slug, m.area_km2 DESC, m.ref;

-- name: LearnMavzes :many
-- KADASTR: decision 0031. All quiz members, with the biggest first.
SELECT p.slug AS district, v.key, v.name_uz, v.name_ru, v.name_en,
       v.members_uz::text[] AS members_uz, v.members_ru::text[] AS members_ru
FROM mavze_groups v JOIN places p ON p.id = v.district_id
ORDER BY p.slug, v.area_km2 DESC, v.key;
