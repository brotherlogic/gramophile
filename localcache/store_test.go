package localcache

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	pbd "github.com/brotherlogic/discogs/proto"
	pb "github.com/brotherlogic/gramophile/proto"
)

func makeTestRecord(iid, releaseID int64, artist, title string, lastUpdate int64) *pb.Record {
	var artists []*pbd.Artist
	if artist != "" {
		artists = []*pbd.Artist{{Name: artist}}
	}
	return &pb.Record{
		Release: &pbd.Release{
			InstanceId: iid,
			Id:         releaseID,
			Title:      title,
			Artists:    artists,
		},
		LastUpdateTime: lastUpdate,
	}
}

func makeTestRelease(releaseID int64, artist, title string) *pbd.Release {
	var artists []*pbd.Artist
	if artist != "" {
		artists = []*pbd.Artist{{Name: artist}}
	}
	return &pbd.Release{
		Id:      releaseID,
		Title:   title,
		Artists: artists,
	}
}

func TestPathResolutionAndHomeExpansion(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("os.UserHomeDir(): %v", err)
	}

	gotDefault, err := DefaultCachePath()
	if err != nil {
		t.Fatalf("DefaultCachePath() unexpected error: %v", err)
	}
	wantDefault := filepath.Join(home, ".gramophile_cache")
	if gotDefault != wantDefault {
		t.Errorf("DefaultCachePath() = %q, want %q", gotDefault, wantDefault)
	}

	sDefault := NewStore("")
	if sDefault.FilePath() != wantDefault {
		t.Errorf("NewStore(\"\").FilePath() = %q, want %q", sDefault.FilePath(), wantDefault)
	}

	sTilde := NewStore("~/custom_cache")
	wantTilde := filepath.Join(home, "custom_cache")
	if sTilde.FilePath() != wantTilde {
		t.Errorf("NewStore(\"~/custom_cache\").FilePath() = %q, want %q", sTilde.FilePath(), wantTilde)
	}

	sExactTilde := NewStore("~")
	if sExactTilde.FilePath() != home {
		t.Errorf("NewStore(\"~\").FilePath() = %q, want %q", sExactTilde.FilePath(), home)
	}

	customAbs := filepath.Join(t.TempDir(), "abs_cache")
	sAbs := NewStore(customAbs)
	if sAbs.FilePath() != customAbs {
		t.Errorf("NewStore(%q).FilePath() = %q, want %q", customAbs, sAbs.FilePath(), customAbs)
	}
}

func TestTUIToCLIReuse(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), ".gramophile_cache")
	syncTime := time.Unix(1700000000, 0)

	tui := NewStore(cachePath)
	tui.nowFunc = func() time.Time { return syncTime }
	tui.PopulateCollection([]*pb.Record{
		makeTestRecord(101, 201, "Miles Davis", "Kind of Blue", 1699999000),
		makeTestRecord(102, 202, "John Coltrane", "A Love Supreme", 1699999500),
	}, syncTime)
	if err := tui.Save(); err != nil {
		t.Fatalf("tui.Save(): %v", err)
	}

	cli := NewStore(cachePath)
	cli.nowFunc = func() time.Time { return syncTime.Add(24 * time.Hour) }
	status, err := cli.Load()
	if err != nil || status != LoadOK {
		t.Fatalf("cli.Load() = (%v, %v), want (%v, nil)", status, err, LoadOK)
	}

	if !cli.HasCompletedFullSync() {
		t.Errorf("HasCompletedFullSync() = false, want true")
	}
	if cli.IsFullSyncExpired(DefaultTTL) {
		t.Errorf("IsFullSyncExpired(DefaultTTL) = true, want false")
	}

	// Verify resolved_timestamp was set to syncTime.Unix().
	inst, ok := cli.GetCollectionByInstanceID(101)
	if !ok {
		t.Fatalf("GetCollectionByInstanceID(101) not found")
	}
	if inst.GetResolvedTimestamp() != syncTime.Unix() {
		t.Errorf("ResolvedTimestamp = %d, want %d", inst.GetResolvedTimestamp(), syncTime.Unix())
	}

	formatted, fresh, found := cli.LookupInstance(101, DefaultTTL)
	if !found || !fresh || formatted != "Miles Davis - Kind of Blue" {
		t.Errorf("LookupInstance(101) = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "Miles Davis - Kind of Blue")
	}

	formatted, fresh, found = cli.LookupRelease(202, DefaultTTL)
	if !found || !fresh || formatted != "John Coltrane - A Love Supreme" {
		t.Errorf("LookupRelease(202) = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "John Coltrane - A Love Supreme")
	}
}

func TestCLIToTUIInteroperability(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), ".gramophile_cache")
	t0 := time.Unix(1700000000, 0)

	// CLI creates cache before any TUI full sync.
	cli := NewStore(cachePath)
	cli.nowFunc = func() time.Time { return t0 }
	cli.UpsertCLIInstance(501, makeTestRelease(601, "Herbie Hancock", "Head Hunters"))
	cli.UpsertCLIRelease(701, makeTestRelease(701, "Bill Evans", "Sunday at the Village Vanguard"))
	if err := cli.Save(); err != nil {
		t.Fatalf("cli.Save(): %v", err)
	}

	// TUI loads CLI-created cache: must NOT consider full sync complete, and must have empty collection index.
	tui := NewStore(cachePath)
	tui.nowFunc = func() time.Time { return t0.Add(time.Hour) }
	status, err := tui.Load()
	if err != nil || status != LoadOK {
		t.Fatalf("tui.Load() = (%v, %v), want (%v, nil)", status, err, LoadOK)
	}
	if tui.HasCompletedFullSync() {
		t.Errorf("HasCompletedFullSync() = true for CLI-only cache, want false")
	}
	if !tui.IsFullSyncExpired(DefaultTTL) {
		t.Errorf("IsFullSyncExpired(DefaultTTL) = false for CLI-only cache, want true")
	}
	if got := tui.GetCollectionRecords(); len(got) != 0 {
		t.Errorf("GetCollectionRecords() len = %d, want 0", len(got))
	}
	if got := tui.SearchCollection("Herbie"); len(got) != 0 {
		t.Errorf("SearchCollection() len = %d, want 0 for non-collection CLI instance", len(got))
	}

	// Now TUI runs full collection sync and saves.
	syncTime := t0.Add(2 * time.Hour)
	tui.PopulateCollection([]*pb.Record{
		makeTestRecord(101, 201, "Miles Davis", "Kind of Blue", 1699900000),
		makeTestRecord(102, 202, "John Coltrane", "Giant Steps", 1699900500),
	}, syncTime)
	// Also test UpsertCollectionRecord does not alter LastFullSyncTime.
	tui.nowFunc = func() time.Time { return syncTime.Add(30 * time.Minute) }
	tui.UpsertCollectionRecord(makeTestRecord(103, 203, "Charles Mingus", "Ah Um", 1699901000))
	if err := tui.Save(); err != nil {
		t.Fatalf("tui.Save(): %v", err)
	}

	// CLI refreshes a single existing collection instance (101) and adds a fallback entry.
	cli2 := NewStore(cachePath)
	refreshTime := syncTime.Add(48 * time.Hour)
	cli2.nowFunc = func() time.Time { return refreshTime }
	if status, err := cli2.Load(); err != nil || status != LoadOK {
		t.Fatalf("cli2.Load() = (%v, %v), want (%v, nil)", status, err, LoadOK)
	}
	cli2.UpsertCLIInstance(101, makeTestRelease(201, "Miles Davis", "Kind of Blue (Remastered)"))
	cli2.UpsertCLIInstanceFallback(102, "Old - Fallback - Ignored When Structured")
	cli2.UpsertCLIInstanceFallback(801, "Alpha - Beta - Gamma")
	cli2.UpsertCLIReleaseFallback(901, "Delta - Epsilon - Zeta")
	if err := cli2.Save(); err != nil {
		t.Fatalf("cli2.Save(): %v", err)
	}

	// Reload into TUI: LastFullSyncTime, InCollection, LastUpdatedTime, and other records stay intact.
	tui2 := NewStore(cachePath)
	tui2.nowFunc = func() time.Time { return refreshTime.Add(time.Minute) }
	if status, err := tui2.Load(); err != nil || status != LoadOK {
		t.Fatalf("tui2.Load() = (%v, %v), want (%v, nil)", status, err, LoadOK)
	}
	if !tui2.HasCompletedFullSync() {
		t.Errorf("HasCompletedFullSync() = false after CLI refresh, want true")
	}
	if tui2.cache.GetLastFullSyncTime() != syncTime.Unix() {
		t.Errorf("LastFullSyncTime = %d, want %d", tui2.cache.GetLastFullSyncTime(), syncTime.Unix())
	}

	rec101, ok := tui2.GetCollectionByInstanceID(101)
	if !ok {
		t.Fatalf("GetCollectionByInstanceID(101) missing after CLI refresh")
	}
	if !rec101.GetInCollection() || rec101.GetLastUpdatedTime() != 1699900000 {
		t.Errorf("rec101 lost collection metadata: in_collection=%v last_updated=%d",
			rec101.GetInCollection(), rec101.GetLastUpdatedTime())
	}
	if rec101.GetTitle() != "Kind of Blue (Remastered)" || rec101.GetResolvedTimestamp() != refreshTime.Unix() {
		t.Errorf("rec101 = (%q, %d), want (%q, %d)",
			rec101.GetTitle(), rec101.GetResolvedTimestamp(), "Kind of Blue (Remastered)", refreshTime.Unix())
	}

	rec102, ok := tui2.GetCollectionByInstanceID(102)
	if !ok || !rec102.GetInCollection() || rec102.GetLastUpdatedTime() != 1699900500 ||
		rec102.GetArtist() != "John Coltrane" || rec102.GetTitle() != "Giant Steps" {
		t.Errorf("rec102 unexpected after fallback upsert: %+v (ok=%v)", rec102, ok)
	}

	if _, ok := tui2.GetCollectionByInstanceID(103); !ok {
		t.Errorf("GetCollectionByInstanceID(103) missing after reload")
	}
	if _, ok := tui2.GetCollectionByInstanceID(801); ok {
		t.Errorf("CLI fallback instance 801 leaked into collection index")
	}

	if formatted, fresh, found := tui2.LookupInstance(801, DefaultTTL); !found || !fresh || formatted != "Alpha - Beta - Gamma" {
		t.Errorf("LookupInstance(801) = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "Alpha - Beta - Gamma")
	}
	if formatted, fresh, found := tui2.LookupRelease(901, DefaultTTL); !found || !fresh || formatted != "Delta - Epsilon - Zeta" {
		t.Errorf("LookupRelease(901) = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "Delta - Epsilon - Zeta")
	}
}

func TestCLIReleaseOnlyIsolationAndNewestSelection(t *testing.T) {
	t0 := time.Unix(1700000000, 0)
	s := NewStore(filepath.Join(t.TempDir(), ".gramophile_cache"))
	s.nowFunc = func() time.Time { return t0 }

	s.UpsertCLIRelease(300, makeTestRelease(300, "Aphex Twin", "Selected Ambient Works"))
	if got := s.GetCollectionRecords(); len(got) != 0 {
		t.Errorf("GetCollectionRecords() len = %d, want 0", len(got))
	}
	if got := s.GetCollectionByReleaseID(300); len(got) != 0 {
		t.Errorf("GetCollectionByReleaseID(300) len = %d, want 0", len(got))
	}
	if _, ok := s.GetCollectionByInstanceID(300); ok {
		t.Errorf("GetCollectionByInstanceID(300) found, want not found")
	}
	if got := s.SearchCollection("Aphex"); len(got) != 0 {
		t.Errorf("SearchCollection(\"Aphex\") len = %d, want 0", len(got))
	}

	formatted, fresh, found := s.LookupRelease(300, DefaultTTL)
	if !found || !fresh || formatted != "Aphex Twin - Selected Ambient Works" {
		t.Errorf("LookupRelease(300) = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "Aphex Twin - Selected Ambient Works")
	}

	// Newer collection instance for the same release overrides older release entry.
	s.PopulateCollection([]*pb.Record{
		makeTestRecord(10, 300, "Aphex Twin", "SAW 85-92 (Collection)", 1699999000),
	}, t0.Add(time.Hour))
	formatted, fresh, found = s.LookupRelease(300, DefaultTTL)
	if !found || !fresh || formatted != "Aphex Twin - SAW 85-92 (Collection)" {
		t.Errorf("LookupRelease(300) with newer instance = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "Aphex Twin - SAW 85-92 (Collection)")
	}

	// Newer release-only entry overrides older collection instance.
	s.nowFunc = func() time.Time { return t0.Add(2 * time.Hour) }
	s.UpsertCLIRelease(300, makeTestRelease(300, "Aphex Twin", "SAW 85-92 (CLI Fresh)"))
	formatted, fresh, found = s.LookupRelease(300, DefaultTTL)
	if !found || !fresh || formatted != "Aphex Twin - SAW 85-92 (CLI Fresh)" {
		t.Errorf("LookupRelease(300) with newer release = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "Aphex Twin - SAW 85-92 (CLI Fresh)")
	}

	// TUI still sees only the collection instance record.
	recs := s.GetCollectionByReleaseID(300)
	if len(recs) != 1 || recs[0].GetTitle() != "SAW 85-92 (Collection)" {
		t.Errorf("GetCollectionByReleaseID(300) = %+v, want single collection record", recs)
	}
}

func TestMultipleCopiesOfSameRelease(t *testing.T) {
	t0 := time.Unix(1700000000, 0)
	s := NewStore(filepath.Join(t.TempDir(), ".gramophile_cache"))
	s.nowFunc = func() time.Time { return t0 }

	s.PopulateCollection([]*pb.Record{
		makeTestRecord(202, 500, "Radiohead", "OK Computer", 100),
		makeTestRecord(101, 500, "Radiohead", "OK Computer", 200),
	}, t0)

	byRel := s.GetCollectionByReleaseID(500)
	if len(byRel) != 2 || byRel[0].GetInstanceId() != 101 || byRel[1].GetInstanceId() != 202 {
		t.Fatalf("GetCollectionByReleaseID(500) = %+v, want instance IDs [101, 202]", byRel)
	}

	search := s.SearchCollection("radiohead - ok")
	if len(search) != 2 || search[0].GetInstanceId() != 101 || search[1].GetInstanceId() != 202 {
		t.Fatalf("SearchCollection() = %+v, want instance IDs [101, 202]", search)
	}

	if formatted, fresh, found := s.LookupRelease(500, DefaultTTL); !found || !fresh || formatted != "Radiohead - OK Computer" {
		t.Errorf("LookupRelease(500) = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "Radiohead - OK Computer")
	}

	for _, iid := range []int64{101, 202} {
		if formatted, fresh, found := s.LookupInstance(iid, DefaultTTL); !found || !fresh || formatted != "Radiohead - OK Computer" {
			t.Errorf("LookupInstance(%d) = (%q, %v, %v), want (%q, true, true)",
				iid, formatted, fresh, found, "Radiohead - OK Computer")
		}
	}
}

func TestDeletedSoldRecordPruning(t *testing.T) {
	t0 := time.Unix(1700000000, 0)
	s := NewStore(filepath.Join(t.TempDir(), ".gramophile_cache"))
	s.nowFunc = func() time.Time { return t0 }

	s.UpsertCLIRelease(900, makeTestRelease(900, "Nina Simone", "Pastel Blues"))
	s.UpsertCLIInstance(999, makeTestRelease(999, "Thelonious Monk", "Monk's Dream"))
	s.PopulateCollection([]*pb.Record{
		makeTestRecord(1, 10, "Artist One", "Album One", 100),
		makeTestRecord(2, 20, "Artist Two", "Album Two", 200),
	}, t0)

	// Re-sync omitting instance 2 (sold/deleted).
	s.PopulateCollection([]*pb.Record{
		makeTestRecord(1, 10, "Artist One", "Album One", 300),
	}, t0.Add(time.Hour))

	if _, ok := s.GetCollectionByInstanceID(2); ok {
		t.Errorf("sold/deleted instance 2 still present in collection")
	}
	if _, _, found := s.LookupInstance(2, DefaultTTL); found {
		t.Errorf("sold/deleted instance 2 still present in CLI instance cache")
	}
	if len(s.GetCollectionRecords()) != 1 {
		t.Errorf("GetCollectionRecords() len = %d, want 1", len(s.GetCollectionRecords()))
	}
	if formatted, _, found := s.LookupRelease(900, DefaultTTL); !found || formatted != "Nina Simone - Pastel Blues" {
		t.Errorf("CLI release 900 was not preserved: (%q, %v)", formatted, found)
	}
	if formatted, _, found := s.LookupInstance(999, DefaultTTL); !found || formatted != "Thelonious Monk - Monk's Dream" {
		t.Errorf("non-collection CLI instance 999 was not preserved: (%q, %v)", formatted, found)
	}
}

func TestDivergentTTLStates(t *testing.T) {
	t0 := time.Unix(1700000000, 0)
	now := t0
	s := NewStore(filepath.Join(t.TempDir(), ".gramophile_cache"))
	s.nowFunc = func() time.Time { return now }

	// Case 1: Fresh TUI sync (<= 7d) + stale CLI entry (> 7d).
	s.UpsertCLIRelease(800, makeTestRelease(800, "Stale Artist", "Stale Album"))
	tuiSyncTime := t0.Add(6 * 24 * time.Hour)
	now = tuiSyncTime
	s.PopulateCollection([]*pb.Record{
		makeTestRecord(1, 100, "Fresh Artist", "Fresh Album", 100),
	}, tuiSyncTime)

	now = t0.Add(DefaultTTL + time.Second)
	if s.IsFullSyncExpired(0) {
		t.Errorf("IsFullSyncExpired(0) = true, want false (fresh TUI sync)")
	}
	if _, fresh, found := s.LookupRelease(800, 0); !found || fresh {
		t.Errorf("LookupRelease(800, 0) = (fresh=%v, found=%v), want (false, true)", fresh, found)
	}

	// Exact boundary check: age == DefaultTTL is still fresh / not expired.
	now = tuiSyncTime.Add(DefaultTTL)
	if s.IsFullSyncExpired(DefaultTTL) {
		t.Errorf("IsFullSyncExpired at exact TTL = true, want false")
	}
	if _, fresh, found := s.LookupInstance(1, DefaultTTL); !found || !fresh {
		t.Errorf("LookupInstance(1) at exact TTL = (fresh=%v, found=%v), want (true, true)", fresh, found)
	}

	// Case 2: Expired TUI sync (> 7d) + recently CLI-refreshed entry (<= 7d).
	now = tuiSyncTime.Add(DefaultTTL + time.Second)
	s.UpsertCLIInstance(1, makeTestRelease(100, "Fresh Artist", "Fresh Album v2"))
	if !s.IsFullSyncExpired(DefaultTTL) {
		t.Errorf("IsFullSyncExpired after TTL = false, want true")
	}
	if formatted, fresh, found := s.LookupInstance(1, DefaultTTL); !found || !fresh || formatted != "Fresh Artist - Fresh Album v2" {
		t.Errorf("LookupInstance(1) after CLI refresh = (%q, %v, %v), want (%q, true, true)",
			formatted, fresh, found, "Fresh Artist - Fresh Album v2")
	}
}

func TestLegacyAndCorruptFileRejectionAndRemoval(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{name: "legacy CollectionCache", data: buildLegacyCollectionCacheBytes()},
		{name: "legacy RecordCache", data: buildLegacyRecordCacheBytes()},
		{name: "0-byte empty file", data: []byte{}},
		{name: "truncated payload", data: append([]byte("GRMC\x01"), 0x1a, 0x10, 0x01)},
		{name: "wrong magic", data: []byte("XXXX\x01hello")},
		{name: "wrong version", data: []byte("GRMC\x02hello")},
		{name: "arbitrary text", data: []byte("not protobuf at all")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".gramophile_cache")
			if err := os.WriteFile(path, tc.data, 0600); err != nil {
				t.Fatalf("os.WriteFile(): %v", err)
			}

			s := NewStore(path)
			s.PopulateCollection([]*pb.Record{
				makeTestRecord(1, 10, "Seeded", "Album", 1),
			}, time.Unix(1700000000, 0))

			status, err := s.Load()
			if err != nil {
				t.Errorf("Load() err = %v, want nil", err)
			}
			if status != LoadCorruptOrLegacy {
				t.Errorf("Load() status = %v, want %v", status, LoadCorruptOrLegacy)
			}
			if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
				t.Errorf("corrupt file still exists on disk (statErr=%v)", statErr)
			}
			if s.HasCompletedFullSync() {
				t.Errorf("HasCompletedFullSync() = true after corrupt reset, want false")
			}
			if len(s.GetCollectionRecords()) != 0 {
				t.Errorf("GetCollectionRecords() len = %d after corrupt reset, want 0", len(s.GetCollectionRecords()))
			}
		})
	}

	// Missing file returns LoadNotFound and resets state.
	missingPath := filepath.Join(t.TempDir(), "does_not_exist")
	s := NewStore(missingPath)
	s.PopulateCollection([]*pb.Record{
		makeTestRecord(1, 10, "Seeded", "Album", 1),
	}, time.Unix(1700000000, 0))
	status, err := s.Load()
	if err != nil || status != LoadNotFound {
		t.Fatalf("Load(missing) = (%v, %v), want (%v, nil)", status, err, LoadNotFound)
	}
	if s.HasCompletedFullSync() || len(s.GetCollectionRecords()) != 0 {
		t.Errorf("Load(missing) did not reset in-memory state")
	}
}

func TestEmptyCollectionPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gramophile_cache")
	syncTime := time.Unix(1700000000, 0)

	s := NewStore(path)
	s.nowFunc = func() time.Time { return syncTime }
	s.PopulateCollection(nil, syncTime)
	if err := s.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}

	reloaded := NewStore(path)
	reloaded.nowFunc = func() time.Time { return syncTime.Add(time.Hour) }
	status, err := reloaded.Load()
	if err != nil || status != LoadOK {
		t.Fatalf("Load() = (%v, %v), want (%v, nil)", status, err, LoadOK)
	}
	if !reloaded.HasCompletedFullSync() {
		t.Errorf("HasCompletedFullSync() = false for empty synced collection, want true")
	}
	if reloaded.IsFullSyncExpired(DefaultTTL) {
		t.Errorf("IsFullSyncExpired(DefaultTTL) = true for fresh empty synced collection, want false")
	}
	if len(reloaded.GetCollectionRecords()) != 0 {
		t.Errorf("GetCollectionRecords() len = %d, want 0", len(reloaded.GetCollectionRecords()))
	}
}

func TestSpecialCharactersAndMissingFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gramophile_cache")
	syncTime := time.Unix(1700000000, 0)

	s := NewStore(path)
	s.nowFunc = func() time.Time { return syncTime }
	s.PopulateCollection([]*pb.Record{
		makeTestRecord(1, 10, "A - B", "Björk — Homogenic - Deluxe", 100),
		makeTestRecord(2, 20, "", "Untitled (No Artist)", 200),
	}, syncTime)
	if err := s.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}

	r := NewStore(path)
	r.nowFunc = func() time.Time { return syncTime.Add(time.Minute) }
	if status, err := r.Load(); err != nil || status != LoadOK {
		t.Fatalf("Load() = (%v, %v), want (%v, nil)", status, err, LoadOK)
	}

	rec1, ok := r.GetCollectionByInstanceID(1)
	if !ok || rec1.GetArtist() != "A - B" || rec1.GetTitle() != "Björk — Homogenic - Deluxe" {
		t.Errorf("rec1 round-trip mismatch: %+v", rec1)
	}
	if f, fresh, found := r.LookupInstance(1, DefaultTTL); !found || !fresh || f != "A - B - Björk — Homogenic - Deluxe" {
		t.Errorf("LookupInstance(1) = (%q, %v, %v)", f, fresh, found)
	}

	rec2, ok := r.GetCollectionByInstanceID(2)
	if !ok || rec2.GetArtist() != "" || rec2.GetTitle() != "Untitled (No Artist)" {
		t.Errorf("rec2 round-trip mismatch: %+v", rec2)
	}
	if f, fresh, found := r.LookupInstance(2, DefaultTTL); !found || !fresh || f != "NO_ARTIST - Untitled (No Artist)" {
		t.Errorf("LookupInstance(2) = (%q, %v, %v), want %q", f, fresh, found, "NO_ARTIST - Untitled (No Artist)")
	}
}

func TestAtomicPermissionsAndIOErrorDegradation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gramophile_cache")

	s := NewStore(path)
	s.PopulateCollection([]*pb.Record{
		makeTestRecord(1, 10, "Miles Davis", "Bitches Brew", 100),
	}, time.Unix(1700000000, 0))
	if err := s.Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("os.Stat(): %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Errorf("file perms = %04o, want 0600", perm)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("os.ReadDir(): %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".gramophile_cache_tmp_") {
			t.Errorf("leftover temp file found: %s", e.Name())
		}
	}

	// LoadIOError on a directory path (fails even when running as root).
	dirAsCache := filepath.Join(t.TempDir(), "is_a_dir")
	if err := os.Mkdir(dirAsCache, 0700); err != nil {
		t.Fatalf("os.Mkdir(): %v", err)
	}
	sDir := NewStore(dirAsCache)
	sDir.PopulateCollection([]*pb.Record{
		makeTestRecord(1, 10, "Seeded", "Album", 1),
	}, time.Unix(1700000000, 0))
	status, err := sDir.Load()
	if status != LoadIOError || err == nil {
		t.Errorf("Load(dir) = (%v, %v), want (%v, non-nil err)", status, err, LoadIOError)
	}
	if _, statErr := os.Stat(dirAsCache); statErr != nil {
		t.Errorf("directory was removed on LoadIOError: %v", statErr)
	}
	if len(sDir.GetCollectionRecords()) != 0 {
		t.Errorf("LoadIOError did not reset in-memory state")
	}

	// Save failure when parent path is a regular file.
	parentFile := filepath.Join(t.TempDir(), "not_a_dir")
	if err := os.WriteFile(parentFile, []byte("x"), 0600); err != nil {
		t.Fatalf("os.WriteFile(): %v", err)
	}
	sBadSave := NewStore(filepath.Join(parentFile, ".gramophile_cache"))
	if err := sBadSave.Save(); err == nil {
		t.Errorf("Save() under regular file parent succeeded, want error")
	}

	// Permission-denied tests (meaningful when not running as root).
	if os.Geteuid() != 0 {
		unreadableDir := t.TempDir()
		unreadablePath := filepath.Join(unreadableDir, ".gramophile_cache")
		if err := os.WriteFile(unreadablePath, []byte("data"), 0000); err != nil {
			t.Fatalf("os.WriteFile(0000): %v", err)
		}
		defer os.Chmod(unreadablePath, 0600)

		sUnreadable := NewStore(unreadablePath)
		status, err := sUnreadable.Load()
		if status != LoadIOError || err == nil {
			t.Errorf("Load(0000) = (%v, %v), want (%v, non-nil err)", status, err, LoadIOError)
		}
		if _, statErr := os.Stat(unreadablePath); statErr != nil {
			t.Errorf("unreadable file was removed on LoadIOError: %v", statErr)
		}

		roDir := filepath.Join(t.TempDir(), "ro")
		if err := os.Mkdir(roDir, 0500); err != nil {
			t.Fatalf("os.Mkdir(0500): %v", err)
		}
		defer os.Chmod(roDir, 0700)
		sRO := NewStore(filepath.Join(roDir, ".gramophile_cache"))
		if err := sRO.Save(); err == nil {
			t.Errorf("Save() to read-only dir succeeded, want error")
		}
		roEntries, err := os.ReadDir(roDir)
		if err != nil {
			t.Fatalf("os.ReadDir(roDir): %v", err)
		}
		for _, e := range roEntries {
			if strings.HasPrefix(e.Name(), ".gramophile_cache_tmp_") {
				t.Errorf("leftover temp file in read-only dir: %s", e.Name())
			}
		}
	}
}

func TestConcurrencyRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".gramophile_cache")
	s := NewStore(path)
	now := time.Now()
	s.PopulateCollection([]*pb.Record{
		makeTestRecord(1, 10, "Miles Davis", "Kind of Blue", now.Unix()),
		makeTestRecord(2, 20, "John Coltrane", "Blue Train", now.Unix()),
	}, now)
	if err := s.Save(); err != nil {
		t.Fatalf("initial Save(): %v", err)
	}

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				iid := int64(100 + id*100 + i)
				relID := int64(1000 + id)
				switch i % 7 {
				case 0:
					s.UpsertCollectionRecord(makeTestRecord(iid, relID, fmt.Sprintf("Artist %d", id), "Title", now.Unix()))
				case 1:
					s.UpsertCLIInstance(iid, makeTestRelease(relID, fmt.Sprintf("Artist %d", id), "CLI Title"))
				case 2:
					s.UpsertCLIRelease(relID, makeTestRelease(relID, fmt.Sprintf("Artist %d", id), "CLI Release"))
				case 3:
					_ = s.SearchCollection("artist")
					_ = s.GetCollectionRecords()
					_ = s.GetCollectionByReleaseID(relID)
					_, _ = s.GetCollectionByInstanceID(iid)
				case 4:
					_, _, _ = s.LookupInstance(iid, DefaultTTL)
					_, _, _ = s.LookupRelease(relID, DefaultTTL)
					_ = s.HasCompletedFullSync()
					_ = s.IsFullSyncExpired(DefaultTTL)
				case 5:
					_ = s.Save()
				case 6:
					_, _ = s.Load()
				}
			}
		}(g)
	}
	wg.Wait()
}
