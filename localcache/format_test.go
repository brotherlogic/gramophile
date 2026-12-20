package localcache

import (
	"bytes"
	"errors"
	"testing"

	pbd "github.com/brotherlogic/discogs/proto"
	pb "github.com/brotherlogic/gramophile/proto"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

func buildLegacyCollectionCacheBytes() []byte {
	var cachedRecord []byte
	cachedRecord = protowire.AppendTag(cachedRecord, 1, protowire.VarintType)
	cachedRecord = protowire.AppendVarint(cachedRecord, 1001)
	cachedRecord = protowire.AppendTag(cachedRecord, 2, protowire.BytesType)
	cachedRecord = protowire.AppendString(cachedRecord, "Miles Davis")
	cachedRecord = protowire.AppendTag(cachedRecord, 3, protowire.BytesType)
	cachedRecord = protowire.AppendString(cachedRecord, "Kind of Blue")
	cachedRecord = protowire.AppendTag(cachedRecord, 4, protowire.VarintType)
	cachedRecord = protowire.AppendVarint(cachedRecord, 2001)
	cachedRecord = protowire.AppendTag(cachedRecord, 5, protowire.VarintType)
	cachedRecord = protowire.AppendVarint(cachedRecord, 1700000000)

	var out []byte
	out = protowire.AppendTag(out, 1, protowire.VarintType)
	out = protowire.AppendVarint(out, 42)
	out = protowire.AppendTag(out, 2, protowire.VarintType)
	out = protowire.AppendVarint(out, 1700000100)
	out = protowire.AppendTag(out, 3, protowire.BytesType)
	out = protowire.AppendBytes(out, cachedRecord)
	return out
}

func buildLegacyRecordCacheBytes() []byte {
	var entry []byte
	entry = protowire.AppendTag(entry, 1, protowire.BytesType)
	entry = protowire.AppendString(entry, "Miles Davis - Kind of Blue")
	entry = protowire.AppendTag(entry, 2, protowire.VarintType)
	entry = protowire.AppendVarint(entry, 1700000200)

	var mapEntry []byte
	mapEntry = protowire.AppendTag(mapEntry, 1, protowire.VarintType)
	mapEntry = protowire.AppendVarint(mapEntry, 1001)
	mapEntry = protowire.AppendTag(mapEntry, 2, protowire.BytesType)
	mapEntry = protowire.AppendBytes(mapEntry, entry)

	var out []byte
	out = protowire.AppendTag(out, 1, protowire.BytesType)
	out = protowire.AppendBytes(out, mapEntry)
	return out
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	input := &pb.LocalCache{
		SchemaVersion:    0, // Encode must stamp SchemaVersion without mutating input
		LastFullSyncTime: 1700000123,
		Instances: map[int64]*pb.CachedInstance{
			101: {
				InstanceId:        101,
				ReleaseId:         201,
				Artist:            "Artist - Part 1",
				Title:             "Björk — Homogenic - Deluxe",
				LastUpdatedTime:   1700000100,
				ResolvedTimestamp: 1700000123,
				InCollection:      true,
				DisplayFallback:   "Fallback One",
			},
		},
		Releases: map[int64]*pb.CachedRelease{
			301: {
				ReleaseId:         301,
				Artist:            "坂本龍一 - YMO",
				Title:             "BGM - Remastered",
				ResolvedTimestamp: 1700000200,
				DisplayFallback:   "Fallback Release",
			},
		},
	}

	raw, err := Encode(input)
	if err != nil {
		t.Fatalf("Encode() unexpected error: %v", err)
	}

	// Verify caller input was not mutated.
	if input.GetSchemaVersion() != 0 {
		t.Fatalf("Encode() mutated caller SchemaVersion: got %d, want 0", input.GetSchemaVersion())
	}

	// Verify 5-byte magic/version header.
	wantHeader := []byte{'G', 'R', 'M', 'C', FormatVersion}
	if len(raw) < len(wantHeader) || !bytes.Equal(raw[:5], wantHeader) {
		t.Fatalf("Encode() header = %x, want %x", raw[:min(len(raw), 5)], wantHeader)
	}

	got, err := Decode(raw)
	if err != nil {
		t.Fatalf("Decode() unexpected error: %v", err)
	}

	if got.GetSchemaVersion() != SchemaVersion {
		t.Errorf("Decode() SchemaVersion = %d, want %d", got.GetSchemaVersion(), SchemaVersion)
	}

	want := proto.Clone(input).(*pb.LocalCache)
	want.SchemaVersion = SchemaVersion
	if !proto.Equal(got, want) {
		t.Errorf("round-trip mismatch:\ngot:  %v\nwant: %v", got, want)
	}
}

func TestEncodeNilAndEmptyMapsNormalized(t *testing.T) {
	cases := []struct {
		name  string
		input *pb.LocalCache
	}{
		{name: "nil cache", input: nil},
		{name: "empty cache with nil maps", input: &pb.LocalCache{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := Encode(tc.input)
			if err != nil {
				t.Fatalf("Encode() unexpected error: %v", err)
			}

			got, err := Decode(raw)
			if err != nil {
				t.Fatalf("Decode() unexpected error: %v", err)
			}

			if got.GetSchemaVersion() != SchemaVersion {
				t.Errorf("SchemaVersion = %d, want %d", got.GetSchemaVersion(), SchemaVersion)
			}
			if got.Instances == nil {
				t.Errorf("Instances map is nil, want initialized empty map")
			}
			if got.Releases == nil {
				t.Errorf("Releases map is nil, want initialized empty map")
			}
		})
	}
}

func TestDecodeRejectsCorruptOrLegacy(t *testing.T) {
	withValidHeader := func(payload []byte) []byte {
		out := make([]byte, 0, 5+len(payload))
		out = append(out, 'G', 'R', 'M', 'C', FormatVersion)
		out = append(out, payload...)
		return out
	}

	wrongSchema0, err := proto.Marshal(&pb.LocalCache{SchemaVersion: 0})
	if err != nil {
		t.Fatalf("marshal wrongSchema0: %v", err)
	}
	wrongSchema2, err := proto.Marshal(&pb.LocalCache{SchemaVersion: 2})
	if err != nil {
		t.Fatalf("marshal wrongSchema2: %v", err)
	}
	validPayload, err := proto.Marshal(&pb.LocalCache{SchemaVersion: SchemaVersion})
	if err != nil {
		t.Fatalf("marshal validPayload: %v", err)
	}
	withUnknownField := append([]byte(nil), validPayload...)
	withUnknownField = protowire.AppendTag(withUnknownField, 99, protowire.VarintType)
	withUnknownField = protowire.AppendVarint(withUnknownField, 1)

	tests := []struct {
		name string
		raw  []byte
	}{
		{name: "nil slice", raw: nil},
		{name: "empty 0-byte slice", raw: []byte{}},
		{name: "short header 2 bytes", raw: []byte("GR")},
		{name: "short header 4 bytes", raw: []byte("GRMC")},
		{name: "wrong magic bytes", raw: []byte("XXXX\x01")},
		{name: "unsupported format version 0", raw: []byte("GRMC\x00")},
		{name: "unsupported format version 2", raw: []byte("GRMC\x02")},
		{name: "truncated protobuf payload", raw: append([]byte("GRMC\x01"), 0x1a, 0x10, 0x01)},
		{name: "wrong schema_version 0", raw: withValidHeader(wrongSchema0)},
		{name: "wrong schema_version 2", raw: withValidHeader(wrongSchema2)},
		{name: "unknown protobuf field", raw: withValidHeader(withUnknownField)},
		{name: "raw legacy CollectionCache bytes", raw: buildLegacyCollectionCacheBytes()},
		{name: "raw legacy RecordCache bytes", raw: buildLegacyRecordCacheBytes()},
		{name: "arbitrary plain text", raw: []byte("not a valid cache file")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Decode(tc.raw)
			if err == nil {
				t.Fatalf("Decode() succeeded with %v, want ErrCorruptOrLegacy", got)
			}
			if !errors.Is(err, ErrCorruptOrLegacy) {
				t.Fatalf("Decode() error = %v, want errors.Is(_, ErrCorruptOrLegacy)", err)
			}
		})
	}
}

func TestExtractArtist(t *testing.T) {
	tests := []struct {
		name string
		rel  *pbd.Release
		want string
	}{
		{name: "nil release", rel: nil, want: ""},
		{name: "no artists", rel: &pbd.Release{}, want: ""},
		{
			name: "only empty artist names",
			rel:  &pbd.Release{Artists: []*pbd.Artist{{Name: ""}, {Name: ""}}},
			want: "",
		},
		{
			name: "single artist",
			rel:  &pbd.Release{Artists: []*pbd.Artist{{Name: "Miles Davis"}}},
			want: "Miles Davis",
		},
		{
			name: "multiple artists with empties filtered",
			rel: &pbd.Release{Artists: []*pbd.Artist{
				{Name: ""},
				{Name: "Miles Davis"},
				{Name: ""},
				{Name: "John Coltrane"},
			}},
			want: "Miles Davis, John Coltrane",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractArtist(tc.rel); got != tc.want {
				t.Errorf("ExtractArtist() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExtractTitle(t *testing.T) {
	tests := []struct {
		name string
		rel  *pbd.Release
		want string
	}{
		{name: "nil release", rel: nil, want: ""},
		{name: "normal title", rel: &pbd.Release{Title: "Kind of Blue"}, want: "Kind of Blue"},
		{
			name: "unicode and special chars",
			rel:  &pbd.Release{Title: "Björk — Homogenic - Deluxe"},
			want: "Björk — Homogenic - Deluxe",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExtractTitle(tc.rel); got != tc.want {
				t.Errorf("ExtractTitle() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFormatCLIArtistTitle(t *testing.T) {
	tests := []struct {
		name            string
		artist          string
		title           string
		displayFallback string
		want            string
	}{
		{
			name:   "normal artist and title",
			artist: "Miles Davis",
			title:  "Kind of Blue",
			want:   "Miles Davis - Kind of Blue",
		},
		{
			name:   "empty artist uses NO_ARTIST",
			artist: "",
			title:  "Kind of Blue",
			want:   "NO_ARTIST - Kind of Blue",
		},
		{
			name:   "artist and title containing separator",
			artist: "A - B",
			title:  "C - D",
			want:   "A - B - C - D",
		},
		{
			name:            "empty artist and title uses displayFallback",
			artist:          "",
			title:           "",
			displayFallback: "Cached Fallback - Entry",
			want:            "Cached Fallback - Entry",
		},
		{
			name:            "empty artist title and displayFallback",
			artist:          "",
			title:           "",
			displayFallback: "",
			want:            "NO_ARTIST - ",
		},
		{
			name:            "structured fields preferred over displayFallback",
			artist:          "Miles Davis",
			title:           "Kind of Blue",
			displayFallback: "Old Fallback",
			want:            "Miles Davis - Kind of Blue",
		},
		{
			name:            "title-only structured field preferred over displayFallback",
			artist:          "",
			title:           "Untitled",
			displayFallback: "Old Fallback",
			want:            "NO_ARTIST - Untitled",
		},
		{
			name:            "artist-only structured field preferred over displayFallback",
			artist:          "Miles Davis",
			title:           "",
			displayFallback: "Old Fallback",
			want:            "Miles Davis - ",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FormatCLIArtistTitle(tc.artist, tc.title, tc.displayFallback); got != tc.want {
				t.Errorf("FormatCLIArtistTitle(%q, %q, %q) = %q, want %q", tc.artist, tc.title, tc.displayFallback, got, tc.want)
			}
		})
	}
}
