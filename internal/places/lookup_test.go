package places

import (
	"testing"

	"github.com/hakim-134/api-geo-shafaq/internal/geo"
)

func TestNearestMetro(t *testing.T) {
	// About 50 m south of Paxtakor, near its transfer to Alisher Navoiy.
	got := nearestMetro(geo.Point{Lat: 41.31749, Lon: 69.25444})
	want := Text{Uz: "Paxtakor", Ru: "Пахтакор", En: "Paxtakor"}
	if got == nil || got.Name != want || got.Km < 0.049 || got.Km > 0.051 {
		t.Errorf("near Paxtakor got %+v, want %+v about 0.050 km away", got, want)
	}
	// Sergeli was missing from the old street-round data.
	if got := nearestMetro(geo.Point{Lat: 41.22023, Lon: 69.20909}); got == nil || got.Name.Uz != "Sergeli" {
		t.Errorf("at Sergeli got %+v, want Sergeli", got)
	}
	if got := nearestMetro(geo.Point{Lat: 39.65, Lon: 66.96}); got != nil {
		t.Errorf("in Samarqand got %+v, want no nearby station", got)
	}
}
