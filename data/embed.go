// Package data holds seed data that ships inside the binaries.
//
//	v0/locations.json  680 exact Yandex panorama positions all over Uzbekistan (v0's pool)
//	v0/tashkent.json   177 main Tashkent streets with 2 350 points
//	                   (© OpenStreetMap contributors, ODbL)
//	buses/buses.json   Tashkent's popular bus routes: line, from, to and main stops
//	                   (© OpenStreetMap contributors, ODbL; see buses/README.md)
//	metro/metro.json   Tashkent’s metro tracks, stations and transfers
//	                   (© OpenStreetMap contributors, ODbL; see metro/README.md)
//	mavzes/mavzes.tsv  KADASTR: the mavze of each Tashkent and Qibray mahalla, researched by
//	                   hand (decision 0031); names only, no borders
package data

import "embed"

//go:embed v0/*.json
var V0 embed.FS

// Mavzes is mavzes/mavzes.tsv. KADASTR: decision 0031.
//
//go:embed mavzes/mavzes.tsv
var Mavzes string

//go:embed world/*.topojson world/countries.json
var World embed.FS

// Buses is buses/buses.json.
//
//go:embed buses/buses.json
var Buses []byte

// Metro is metro/metro.json.
//
//go:embed metro/metro.json
var Metro []byte
