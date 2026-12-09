package places

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/hakim-134/api-geo-shafaq/internal/geo"
	"github.com/hakim-134/api-geo-shafaq/internal/store"
)

// Text is a name in the game's three languages.
type Text struct {
	Uz string `json:"uz"`
	Ru string `json:"ru"`
	En string `json:"en"`
}

// NewText fills empty Russian and English names with the Uzbek one, as street signs do.
func NewText(uz, ru, en string) Text {
	if ru == "" {
		ru = uz
	}
	if en == "" {
		en = uz
	}
	return Text{Uz: uz, Ru: ru, En: en}
}

// Info is "you were here": what a round teaches about its place.
type Info struct {
	Street   *Text
	District *Text
	City     *Text
	Region   *Text
	Metro    *NearbyMetro
	// The smallest place holding the point, by slug: the game shows its face. Empty in results
	// saved before 2026-11-12.
	Slug string `json:",omitempty"`
}

type NearbyMetro struct {
	Name Text
	Km   float64
}

// The street a place is on must be really close; the nearest metro only within walking-ish
// distance, or it teaches nothing.
const (
	streetMaxM = 150
	metroMaxKm = 3
)

// Lookup answers where a point is.
func Lookup(ctx context.Context, q *store.Queries, p geo.Point) (Info, error) {
	var info Info
	at, err := q.PlacesAt(ctx, store.PlacesAtParams{Lat: p.Lat, Lon: p.Lon})
	if err != nil {
		return info, err
	}
	for i, pl := range at { // smallest first
		if i == 0 {
			info.Slug = pl.Slug
		}
		t := NewText(pl.NameUz, pl.NameRu, pl.NameEn)
		switch pl.Kind {
		case "district":
			if info.District == nil {
				info.District = &t
			}
		case "city":
			if info.City == nil {
				info.City = &t
			}
		case "region":
			if info.Region == nil {
				info.Region = &t
			}
		}
	}

	st, err := q.NearestStreet(ctx, store.NearestStreetParams{Lat: p.Lat, Lon: p.Lon, MaxM: streetMaxM})
	switch {
	case err == nil:
		t := NewText(st.NameUz, st.NameRu, "")
		info.Street = &t
	case !errors.Is(err, pgx.ErrNoRows):
		return info, err
	}

	info.Metro = nearestMetro(p)
	return info, nil
}

func nearestMetro(p geo.Point) *NearbyMetro {
	var nearest *NearbyMetro
	for _, line := range Metro().Lines {
		for _, station := range line.Stations {
			km := geo.DistanceKm(p, geo.Point{Lat: station.At[1], Lon: station.At[0]})
			if km <= metroMaxKm && (nearest == nil || km < nearest.Km) {
				nearest = &NearbyMetro{Name: station.Name, Km: km}
			}
		}
	}
	return nearest
}
