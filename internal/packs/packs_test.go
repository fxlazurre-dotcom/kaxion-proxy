package packs

import "testing"

func TestCheckDataInfo(t *testing.T) {
	cases := []struct {
		name                             string
		advertised, maxChunk, compressed int64
		want                             DataInfo
	}{
		{"consistent", 4, 1000, 3500, DataInfo{Valid: true, AdvertisedCount: 4, CalculatedCount: 4}},
		{"exact multiple", 2, 1000, 2000, DataInfo{Valid: true, AdvertisedCount: 2, CalculatedCount: 2}},
		{"mismatch", 5, 1000, 3500, DataInfo{Valid: true, AdvertisedCount: 5, CalculatedCount: 4, Mismatch: true}},
		{"empty pack", 0, 1000, 0, DataInfo{}},
		{"negative advertised", -1, 1000, 1500, DataInfo{CalculatedCount: 2}},
		{"advertised too large", 1 << 40, 1000, 1500, DataInfo{CalculatedCount: 2}},
		{"zero max chunk", 3, 0, 1500, DataInfo{Valid: true, AdvertisedCount: 3}},
		{"negative compressed", 3, 1000, -5, DataInfo{AdvertisedCount: 3}},
	}
	for _, c := range cases {
		if got := CheckDataInfo(c.advertised, c.maxChunk, c.compressed); got != c.want {
			t.Errorf("%s: CheckDataInfo(%d,%d,%d) = %+v, want %+v", c.name, c.advertised, c.maxChunk, c.compressed, got, c.want)
		}
	}
}

func TestChunkBounds(t *testing.T) {
	cases := []struct {
		name         string
		index, total int32
		offset       int64
		length       int32
		size         int64
		want         int32
	}{
		{"first chunk", 0, 4, 0, 1000, 3500, ChunkOK},
		{"last chunk partial", 3, 4, 3000, 500, 3500, ChunkOK},
		{"negative index", -1, 4, 0, 100, 3500, ChunkBadIndex},
		{"index == total", 4, 4, 0, 100, 3500, ChunkBadIndex},
		{"negative offset", 0, 4, -1, 100, 3500, ChunkBadRange},
		{"negative length", 0, 4, 0, -1, 3500, ChunkBadRange},
		{"negative total", 0, 4, 0, 100, -1, ChunkBadRange},
		{"past end", 3, 4, 3000, 600, 3500, ChunkBadRange},
		{"ends exactly at size", 3, 4, 3000, 500, 3500, ChunkOK},
	}
	for _, c := range cases {
		if got := ChunkBounds(c.index, c.total, c.offset, c.length, c.size); got != c.want {
			t.Errorf("%s: ChunkBounds = %d, want %d", c.name, got, c.want)
		}
	}
}
