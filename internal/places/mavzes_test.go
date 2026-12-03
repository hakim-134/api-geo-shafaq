// KADASTR: the mavze list, its linking to mahallas and the hints (decision 0031).
package places

import (
	"slices"
	"strings"
	"testing"

	"github.com/hakim-134/api-geo-shafaq/data"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
	"github.com/hakim-134/api-geo-shafaq/internal/testdb"
)

// tsv builds a file from rows written with | between the columns.
func tsv(rows ...string) string {
	return "# comment\n\n" + mavzeHeader + "\r\n" + strings.ReplaceAll(strings.Join(rows, "\n"), "|", "\t") + "\n"
}

func TestParseMavzes(t *testing.T) {
	got, err := parseMavzes(tsv(
		"chilonzor-tumani|Katta Chilonzor-1|Chilonzor-1||kvartal|osm-addr",
		"# a comment between rows",
		"qibray-tumani|Bobur|Salar||shaharcha|",
		"chilonzor-tumani|Ko‘tarma|Chilonzor-1|Чиланзар-1|kvartal|map",
		"qibray-tumani|Oybek|Salar||shaharcha|",
	))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("%d mavzes", len(got))
	}
	chilonzor, salar := got[0], got[1]
	if chilonzor.key != "chilonzor-1" || chilonzor.uz != "Chilonzor-1" || chilonzor.ru != "Чиланзар-1" || chilonzor.kind != "kvartal" || len(chilonzor.rows) != 2 {
		t.Fatalf("%+v", chilonzor)
	}
	if salar.key != "salar" || salar.ru != "Salar" || salar.kind != "shaharcha" {
		t.Fatalf("%+v", salar)
	}
	if !slices.Equal(salar.rows, []mavzeRow{{6, "Bobur"}, {8, "Oybek"}}) {
		t.Fatalf("%+v", salar.rows)
	}

	for name, file := range map[string]string{
		"no header":          "# only a comment\n",
		"wrong header":       "district\tmahalla\tmavze\n",
		"five columns":       tsv("a|b|c|d|kvartal"),
		"unknown kind":       tsv("a|b|c||village|"),
		"no mavze":           tsv("a|b|‘||kvartal|"),
		"mahalla twice":      tsv("a|Ko‘tarma|C-1||kvartal|", "a|Ko'tarma|C-2||kvartal|"),
		"other spelling":     tsv("a|b|C-1||kvartal|", "a|c|C 1||kvartal|"),
		"other kind":         tsv("a|b|C-1||kvartal|", "a|c|C-1||mavze|"),
		"other russian name": tsv("a|b|C-1|Ц-1|kvartal|", "a|c|C-1||kvartal|", "a|d|C-1|С-1|kvartal|"),
	} {
		if _, err := parseMavzes(file); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestMavzeNameInTwoDistricts(t *testing.T) {
	for _, spelling := range []string{"Chorsu", "CHORSU"} {
		got, err := parseMavzes(tsv(
			"olmazor-tumani|A|Chorsu||daha|",
			"shayhontohur-tumani|A|"+spelling+"|Чорсу|area|",
			"olmazor-tumani|B|Chorsu||daha|",
		))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 {
			t.Fatalf("got %d mavzes, want 2", len(got))
		}
		if m := got[0]; m.key != "chorsu-olmazor" || m.uz != "Chorsu" || m.ru != "Chorsu" || m.kind != "daha" || len(m.rows) != 2 {
			t.Errorf("%+v", m)
		}
		if m := got[1]; m.key != "chorsu-shayhontohur" || m.uz != spelling || m.ru != "Чорсу" || m.kind != "area" || len(m.rows) != 1 {
			t.Errorf("%+v", m)
		}
	}
}

func TestShippedMavzes(t *testing.T) {
	got, err := parseMavzes(data.Mavzes)
	if err != nil || len(got) == 0 {
		t.Fatalf("%d mavzes: %v", len(got), err)
	}
}

func TestLinkMavzes(t *testing.T) {
	mavzes, err := parseMavzes(tsv(
		"a|Ko'tarma|Chilonzor-1||kvartal|",
		"b|Hamdo‘st|Chilonzor-1||kvartal|",
		"b|Two|Chilonzor-1||kvartal|",
		"a|Missing|Chilonzor-1||kvartal|",
		"b|Three|Chilonzor-1||kvartal|",
		"a|Gone|Nowhere||massiv|",
	))
	if err != nil {
		t.Fatal(err)
	}
	mahallas := []store.MahallaNamesRow{
		{District: "a", NameUz: "Ko‘tarma", Source: "soato", Ref: "1", DistrictID: 1},
		{District: "b", NameUz: "Two", Source: "soato", Ref: "3", DistrictID: 2},
		{District: "b", NameUz: "Three", Source: "soato", Ref: "4", DistrictID: 2},
		{District: "b", NameUz: "Missing", Source: "soato", Ref: "7", DistrictID: 2},
		{District: "b", NameUz: "‘”. Hamdo‘st", Source: "soato", Ref: "8", DistrictID: 2},
	}
	linked, skipped := linkMavzes(mavzes, mahallas)
	if skipped != 2 || len(linked) != 2 {
		t.Fatalf("%d linked, %d skipped", len(linked), skipped)
	}
	refs := func(l linkedMavze) (out []string) {
		for _, m := range l.mahallas {
			out = append(out, m.Ref)
		}
		return out
	}
	// Ko'tarma matches Ko‘tarma. The row for Missing in district a is skipped.
	if c := linked[0]; c.key != "chilonzor-1-a" || !slices.Equal(refs(c), []string{"1"}) || c.districtID != 1 {
		t.Fatalf("%+v %v", c.mavze, refs(c))
	}
	if c := linked[1]; c.key != "chilonzor-1-b" || !slices.Equal(refs(c), []string{"8", "3", "4"}) || c.districtID != 2 {
		t.Fatalf("%+v %v", c.mavze, refs(c))
	}
}

func TestIntegrationImportMavzes(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
        INSERT INTO places(slug,kind,name_uz,size_km,geom,geom_simple)
        SELECT slug,'district',slug,1,g,g FROM (VALUES ('first'),('second')) d(slug)
        CROSS JOIN (SELECT ST_Multi(ST_MakeEnvelope(0,0,5,1,4326)) g) s;
        INSERT INTO mahallas(source,ref,district_id,name_uz,area_km2,geom)
        SELECT 'soato',n::text,p.id,'M'||n,1,ST_Multi(ST_MakeEnvelope(n,0,n+1,1,4326))
        FROM generate_series(1,5) n JOIN places p ON p.slug=CASE WHEN n=3 THEN 'second' ELSE 'first' END`)
	if err != nil {
		t.Fatal(err)
	}
	file := tsv(
		"first|M1|Chilonzor-9|Чиланзар-9|kvartal|",
		"first|M2|Chilonzor-9||kvartal|",
		"second|M3|Chilonzor-9||kvartal|",
		"second|M4|Chilonzor-9||kvartal|", // M4 is in first
		"first|M5|Salar||shaharcha|",
	)
	if err := importMavzes(ctx, pool, file); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT v.key||' '||p.slug||' '||v.name_uz||' '||v.name_ru||' '||v.name_en||' '||v.kind||' '||
                string_agg(m.ref,',' ORDER BY m.ref)
            FROM mavzes v JOIN places p ON p.id=v.district_id
            JOIN mavze_mahallas l ON l.mavze_key=v.key JOIN mahallas m USING (source,ref)
            GROUP BY v.key, p.slug ORDER BY v.key`)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			got = append(got, s)
		}
		var n int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM mavzes").Scan(&n); err != nil || n != len(got) {
			t.Fatalf("%d mavzes, %d with links: %v", n, len(got), err)
		}
		if strings.Join(got, "; ") != want {
			t.Fatalf("got %q, want %q", strings.Join(got, "; "), want)
		}
	}
	want := "chilonzor-9-first first Chilonzor-9 Чиланзар-9 Chilonzor-9 kvartal 1,2; " +
		"chilonzor-9-second second Chilonzor-9 Chilonzor-9 Chilonzor-9 kvartal 3; salar first Salar Salar Salar shaharcha 5"
	check(want)
	// The links outlive a reimport of the mahallas, which gives them new row ids.
	_, err = pool.Exec(ctx, `WITH removed AS (DELETE FROM mahallas RETURNING *)
        INSERT INTO mahallas(source,ref,district_id,name_uz,name_ru,area_km2,geom)
        SELECT source,ref,district_id,name_uz,name_ru,area_km2,geom FROM removed`)
	if err != nil {
		t.Fatal(err)
	}
	check(want)
	// A new list replaces the old one whole.
	if err := importMavzes(ctx, pool, tsv("second|M3|Salar||qishloq|")); err != nil {
		t.Fatal(err)
	}
	check("salar second Salar Salar Salar qishloq 3")
	if err := importMavzes(ctx, pool, tsv()); err != nil {
		t.Fatal(err)
	}
	check("")
	var links int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM mavze_mahallas").Scan(&links); err != nil || links != 0 {
		t.Fatalf("%d stale links: %v", links, err)
	}
	// A broken file changes nothing.
	if err := importMavzes(ctx, pool, "no header"); err == nil {
		t.Fatal("broken file imported")
	}
}

func TestMavzeMemberHint(t *testing.T) {
	uz := []string{"Qatortol", "Cho‘ponota", "Shuhrat"}
	ru := []string{"Катортол", "Чупонота", "Шухрат"}
	for i, want := range []Text{
		{"Qatortol mahallasi", "махалля Катортол", "Qatortol mahalla"},
		{"Qatortol va Cho‘ponota mahallalari", "махалли Катортол и Чупонота", "Qatortol and Cho‘ponota mahallas"},
		{"Qatortol, Cho‘ponota va Shuhrat mahallalari", "махалли Катортол, Чупонота и Шухрат", "Qatortol, Cho‘ponota and Shuhrat mahallas"},
	} {
		if got := MavzeMemberHint(uz[:i+1], ru[:i+1]); *got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}
