// KADASTR: SQL for the transaction-local address staging table (decision 0031).
package imports

import _ "embed"

const StageMavzes = `CREATE TEMP TABLE mavze_points (
    key text, name_uz text, name_ru text, name_en text, lon float8, lat float8,
    geom geometry(Point,4326) GENERATED ALWAYS AS (ST_SetSRID(ST_MakePoint(lon,lat),4326)) STORED
) ON COMMIT DROP`

const PrepareMavzeAssignment = `CREATE INDEX ON pg_temp.mavze_points USING gist(geom);
ANALYZE pg_temp.mavze_points;
LOCK TABLE mahallas IN SHARE MODE;
LOCK TABLE mavzes IN SHARE ROW EXCLUSIVE MODE;
DELETE FROM mavzes`

//go:embed assign_mavzes.sql
var AssignMavzes string
