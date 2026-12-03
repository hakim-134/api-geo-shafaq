-- KADASTR: decision 0031. Mavzes now come from data/mavzes/mavzes.tsv, each with its kind:
-- kvartal, mavze, massiv, daha, area, shaharcha or qishloq. Salar is one of Qibray's mavzes,
-- so its own mahalla quiz is gone, and so are its best scores.
-- +goose Up
ALTER TABLE mavzes ADD COLUMN kind text NOT NULL DEFAULT 'mavze';
DELETE FROM learn_bests WHERE quiz = 'mahallas-salar';

-- +goose Down
ALTER TABLE mavzes DROP COLUMN kind;
