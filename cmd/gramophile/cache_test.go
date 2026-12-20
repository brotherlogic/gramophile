package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	pbd "github.com/brotherlogic/discogs/proto"
	"github.com/brotherlogic/gramophile/localcache"
	pb "github.com/brotherlogic/gramophile/proto"
	"google.golang.org/protobuf/encoding/protowire"
)

func createSampleRecord(iid int64, releaseID int64, artist string, title string) *pb.Record {
	return &pb.Record{
		Release: &pbd.Release{
			InstanceId: iid,
			Id:         releaseID,
			Title:      title,
			Artists: []*pbd.Artist{
				{Name: artist},
			},
		},
		LastUpdateTime: time.Now().Unix(),
	}
}

func TestCacheLoad_ValidDiskFile(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "cache.pb")

	now := time.Now().Unix()
	cache := &pb.LocalCache{
		SchemaVersion:    localcache.SchemaVersion,
		LastFullSyncTime: now,
		Instances: map[int64]*pb.CachedInstance{
			101: {
				InstanceId:        101,
				ReleaseId:         201,
				Artist:            "Pink Floyd",
				Title:             "The Dark Side of the Moon",
				LastUpdatedTime:   now,
				ResolvedTimestamp: now,
				InCollection:      true,
			},
			102: {
				InstanceId:        102,
				ReleaseId:         201,
				Artist:            "Pink Floyd",
				Title:             "The Dark Side of the Moon",
				LastUpdatedTime:   now,
				ResolvedTimestamp: now,
				InCollection:      true,
			},
			103: {
				InstanceId:        103,
				ReleaseId:         202,
				Artist:            "Miles Davis",
				Title:             "Kind of Blue",
				LastUpdatedTime:   now,
				ResolvedTimestamp: now,
				InCollection:      true,
			},
		},
	}

	data, err := localcache.Encode(cache)
	if err != nil {
		t.Fatalf("Failed to encode sample cache: %v", err)
	}

	if err := os.WriteFile(filePath, data, 0600); err != nil {
		t.Fatalf("Failed to write sample cache file: %v", err)
	}

	cm := NewCacheManager(filePath)
	if err := cm.LoadFromDisk(); err != nil {
		t.Fatalf("Expected LoadFromDisk to succeed, got %v", err)
	}

	if cm.GetStatus() != CacheStatusReady {
		t.Errorf("Expected CacheStatusReady, got %v", cm.GetStatus())
	}
	if !cm.HasCompletedFullSync() {
		t.Errorf("Expected HasCompletedFullSync to be true for completed full sync")
	}

	var rec101 *pb.CachedInstance
	var ok bool
	rec101, ok = cm.GetByInstanceID(101)
	if !ok || rec101 == nil {
		t.Fatalf("Expected record with instance ID 101 to be found")
	}
	if rec101.GetTitle() != "The Dark Side of the Moon" {
		t.Errorf("Expected title 'The Dark Side of the Moon', got %q", rec101.GetTitle())
	}

	recs201 := cm.GetByReleaseID(201)
	if len(recs201) != 2 {
		t.Fatalf("Expected 2 records for release ID 201, got %d", len(recs201))
	}

	searchResults := cm.Search("miles")
	if len(searchResults) != 1 {
		t.Fatalf("Expected 1 result for search 'miles', got %d", len(searchResults))
	}
	if searchResults[0].GetArtist() != "Miles Davis" {
		t.Errorf("Expected artist 'Miles Davis', got %q", searchResults[0].GetArtist())
	}
}

func TestCacheLoad_CorruptFileRecovery(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "corrupt_cache.pb")

	// Write invalid corrupt random bytes
	if err := os.WriteFile(filePath, []byte("NOT_A_VALID_PROTOBUF_DATA_CORRUPTED_BYTES"), 0600); err != nil {
		t.Fatalf("Failed to write corrupt file: %v", err)
	}

	cm := NewCacheManager(filePath)
	// Seed with an in-memory record to test that index is cleared on recovery
	cm.Populate([]*pb.Record{createSampleRecord(1, 1, "Artist", "Title")}, time.Now())
	if _, ok := cm.GetByInstanceID(1); !ok {
		t.Fatalf("Expected record 1 to be initially present")
	}

	// Verify LoadFromDisk returns cleanly and recovers without crashing
	if err := cm.LoadFromDisk(); err != nil {
		t.Fatalf("Expected LoadFromDisk() to handle corrupt file cleanly, returned err: %v", err)
	}

	if cm.GetStatus() != CacheStatusRebuilding {
		t.Errorf("Expected status CacheStatusRebuilding, got %v", cm.GetStatus())
	}

	if _, ok := cm.GetByInstanceID(1); ok {
		t.Errorf("Expected in-memory index to be reset, but instance ID 1 was found")
	}

	if len(cm.Search("")) != 0 {
		t.Errorf("Expected search slice to be reset, got %d items", len(cm.Search("")))
	}

	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Errorf("Expected corrupt file %s to be deleted from disk, stat err=%v", filePath, err)
	}
}

func TestCacheSave_AtomicPermissions(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "nested", "cache.pb")

	cm := NewCacheManager(filePath)
	records := []*pb.Record{
		createSampleRecord(501, 601, "Radiohead", "OK Computer"),
		createSampleRecord(502, 602, "Radiohead", "Kid A"),
	}
	syncTime := time.Now()
	cm.Populate(records, syncTime)

	if err := cm.SaveToDisk(); err != nil {
		t.Fatalf("SaveToDisk failed: %v", err)
	}

	// Verify target file exists
	fi, err := os.Stat(filePath)
	if err != nil {
		t.Fatalf("Expected cache file to exist: %v", err)
	}

	// Verify strict 0600 permissions
	perm := fi.Mode().Perm()
	if perm != 0600 {
		t.Errorf("Expected file permissions 0600, got %#o", perm)
	}

	// Verify no temporary files are left behind
	entries, err := os.ReadDir(filepath.Dir(filePath))
	if err != nil {
		t.Fatalf("Failed to read cache directory: %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != filepath.Base(filePath) {
			t.Errorf("Unexpected leftover file in cache directory: %s", entry.Name())
		}
	}

	// Verify content on disk by loading in fresh manager
	cm2 := NewCacheManager(filePath)
	if err := cm2.LoadFromDisk(); err != nil {
		t.Fatalf("Failed to reload saved file: %v", err)
	}
	if rec, ok := cm2.GetByInstanceID(501); !ok || rec.GetTitle() != "OK Computer" {
		t.Errorf("Expected to reload OK Computer record, got %v", rec)
	}
}

func TestCacheTTL_Expiration(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "ttl_cache.pb")

	cm := NewCacheManager(filePath)

	// Uninitialized or empty cache should be expired
	if !cm.IsExpired(7 * 24 * time.Hour) {
		t.Errorf("Expected uninitialized cache to be expired")
	}

	// Cache populated 8 days ago (expired past default 7-day TTL)
	eightDaysAgo := time.Now().Add(-8 * 24 * time.Hour)
	cm.Populate([]*pb.Record{createSampleRecord(1, 1, "Artist", "Title")}, eightDaysAgo)

	if !cm.IsExpired(0) {
		t.Errorf("Expected 8-day-old cache to be expired with default TTL")
	}
	if !cm.IsExpired(7 * 24 * time.Hour) {
		t.Errorf("Expected 8-day-old cache to be expired with 7-day TTL")
	}

	// Cache populated 1 day ago (not expired past 7-day TTL, but expired past 12-hour TTL)
	oneDayAgo := time.Now().Add(-24 * time.Hour)
	cm.Populate([]*pb.Record{createSampleRecord(1, 1, "Artist", "Title")}, oneDayAgo)

	if cm.IsExpired(0) {
		t.Errorf("Expected 1-day-old cache to NOT be expired with default 7-day TTL")
	}
	if cm.IsExpired(7 * 24 * time.Hour) {
		t.Errorf("Expected 1-day-old cache to NOT be expired with 7-day TTL")
	}
	if !cm.IsExpired(12 * time.Hour) {
		t.Errorf("Expected 1-day-old cache to be expired with 12-hour TTL")
	}
}

func TestCache_ConcurrentAccess(t *testing.T) {
	tempDir := t.TempDir()
	filePath := filepath.Join(tempDir, "concurrent_cache.pb")

	cm := NewCacheManager(filePath)
	cm.Populate([]*pb.Record{
		createSampleRecord(1, 10, "Artist 1", "Title 1"),
		createSampleRecord(2, 20, "Artist 2", "Title 2"),
	}, time.Now())

	var wg sync.WaitGroup
	workers := 8
	iterations := 100

	for i := 0; i < workers; i++ {
		workerID := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iterations; j++ {
				switch (workerID + j) % 6 {
				case 0:
					cm.Search("Artist")
				case 1:
					cm.GetByInstanceID(int64(j % 10))
				case 2:
					cm.GetByReleaseID(int64(j % 5))
				case 3:
					cm.UpsertRecord(createSampleRecord(int64(j), int64(j%5), fmt.Sprintf("Artist %d", j), fmt.Sprintf("Title %d", j)))
				case 4:
					status := cm.GetStatus()
					cm.SetStatus(status)
				case 5:
					cm.IsExpired(7 * 24 * time.Hour)
				}
			}
		}()
	}

	wg.Wait()
}

func TestConcurrentAccess(t *testing.T) {
	TestCache_ConcurrentAccess(t)
}

func buildLegacyCollectionCacheBytes() []byte {
	var cachedRecord []byte
	cachedRecord = protowire.AppendTag(cachedRecord, 1, protowire.VarintType)
	cachedRecord = protowire.AppendVarint(cachedRecord, 1)
	cachedRecord = protowire.AppendTag(cachedRecord, 2, protowire.BytesType)
	cachedRecord = protowire.AppendString(cachedRecord, "A")
	cachedRecord = protowire.AppendTag(cachedRecord, 3, protowire.BytesType)
	cachedRecord = protowire.AppendString(cachedRecord, "B")
	cachedRecord = protowire.AppendTag(cachedRecord, 4, protowire.VarintType)
	cachedRecord = protowire.AppendVarint(cachedRecord, 10)

	var out []byte
	out = protowire.AppendTag(out, 1, protowire.VarintType)
	out = protowire.AppendVarint(out, 12345)
	out = protowire.AppendTag(out, 2, protowire.VarintType)
	out = protowire.AppendVarint(out, uint64(time.Now().Unix()))
	out = protowire.AppendTag(out, 3, protowire.BytesType)
	out = protowire.AppendBytes(out, cachedRecord)
	return out
}

func buildLegacyRecordCacheBytes() []byte {
	var entry []byte
	entry = protowire.AppendTag(entry, 1, protowire.BytesType)
	entry = protowire.AppendString(entry, "A - B")
	entry = protowire.AppendTag(entry, 2, protowire.VarintType)
	entry = protowire.AppendVarint(entry, uint64(time.Now().Unix()))

	var mapEntry []byte
	mapEntry = protowire.AppendTag(mapEntry, 1, protowire.VarintType)
	mapEntry = protowire.AppendVarint(mapEntry, 1)
	mapEntry = protowire.AppendTag(mapEntry, 2, protowire.BytesType)
	mapEntry = protowire.AppendBytes(mapEntry, entry)

	var out []byte
	out = protowire.AppendTag(out, 1, protowire.BytesType)
	out = protowire.AppendBytes(out, mapEntry)
	return out
}

func TestCacheLoad_LegacyFormatsRemoved(t *testing.T) {
	tests := []struct {
		name string
		raw  []byte
	}{
		{
			name: "legacy CollectionCache",
			raw:  buildLegacyCollectionCacheBytes(),
		},
		{
			name: "legacy RecordCache",
			raw:  buildLegacyRecordCacheBytes(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			filePath := filepath.Join(t.TempDir(), "legacy_cache")
			if err := os.WriteFile(filePath, tc.raw, 0600); err != nil {
				t.Fatalf("Failed to write legacy cache file: %v", err)
			}

			cm := NewCacheManager(filePath)
			cm.Populate([]*pb.Record{createSampleRecord(99, 199, "Seed", "Record")}, time.Now())

			if err := cm.LoadFromDisk(); err != nil {
				t.Fatalf("Expected LoadFromDisk() to return nil on legacy file, got %v", err)
			}
			if cm.GetStatus() != CacheStatusRebuilding {
				t.Errorf("Expected CacheStatusRebuilding, got %v", cm.GetStatus())
			}
			if cm.HasCompletedFullSync() {
				t.Errorf("Expected HasCompletedFullSync() to be false after legacy reset")
			}
			if len(cm.GetCachedRecords()) != 0 {
				t.Errorf("Expected in-memory index to be cleared, got %d records", len(cm.GetCachedRecords()))
			}
			if _, err := os.Stat(filePath); !os.IsNotExist(err) {
				t.Errorf("Expected legacy file to be deleted from disk, stat err=%v", err)
			}
		})
	}
}

func TestCacheLoad_NotFound(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "missing_cache")
	cm := NewCacheManager(filePath)
	if err := cm.LoadFromDisk(); err != nil {
		t.Fatalf("Expected LoadFromDisk() to return nil for missing file, got %v", err)
	}
	if cm.GetStatus() != CacheStatusUninitialized {
		t.Errorf("Expected CacheStatusUninitialized, got %v", cm.GetStatus())
	}
	if cm.HasCompletedFullSync() {
		t.Errorf("Expected HasCompletedFullSync() to be false for missing file")
	}
}

func TestCacheLoad_CLIPopulatedPreSync(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "cli_presync_cache")
	store := localcache.NewStore(filePath)
	store.UpsertCLIInstance(701, &pbd.Release{
		Id:      801,
		Title:   "CLI Cached Album",
		Artists: []*pbd.Artist{{Name: "CLI Artist"}},
	})
	if err := store.Save(); err != nil {
		t.Fatalf("Failed to save CLI-populated store: %v", err)
	}

	cm := NewCacheManager(filePath)
	if err := cm.LoadFromDisk(); err != nil {
		t.Fatalf("Expected LoadFromDisk() to succeed on CLI-populated cache, got %v", err)
	}
	if cm.GetStatus() != CacheStatusUninitialized {
		t.Errorf("Expected CacheStatusUninitialized for CLI-only pre-sync cache, got %v", cm.GetStatus())
	}
	if cm.HasCompletedFullSync() {
		t.Errorf("Expected HasCompletedFullSync() to be false when LastFullSyncTime == 0")
	}
	if !cm.IsExpired(7 * 24 * time.Hour) {
		t.Errorf("Expected IsExpired(7d) to be true when LastFullSyncTime == 0")
	}
	if recs := cm.GetCachedRecords(); len(recs) != 0 {
		t.Errorf("Expected non-collection CLI entries to be excluded from GetCachedRecords(), got %d", len(recs))
	}
}

func TestCacheLoad_EmptyCollectionCompletedSync(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "empty_collection_cache")
	cm := NewCacheManager(filePath)
	cm.Populate(nil, time.Now())
	if err := cm.SaveToDisk(); err != nil {
		t.Fatalf("SaveToDisk failed: %v", err)
	}

	cm2 := NewCacheManager(filePath)
	if err := cm2.LoadFromDisk(); err != nil {
		t.Fatalf("LoadFromDisk failed: %v", err)
	}
	if cm2.GetStatus() != CacheStatusReady {
		t.Errorf("Expected CacheStatusReady for completed 0-record sync, got %v", cm2.GetStatus())
	}
	if !cm2.HasCompletedFullSync() {
		t.Errorf("Expected HasCompletedFullSync() to be true for completed 0-record sync")
	}
	if cm2.IsExpired(7 * 24 * time.Hour) {
		t.Errorf("Expected IsExpired(7d) to be false for freshly completed 0-record sync")
	}
	if len(cm2.GetCachedRecords()) != 0 {
		t.Errorf("Expected 0 cached records, got %d", len(cm2.GetCachedRecords()))
	}
}

func TestCacheLoad_IOError(t *testing.T) {
	dirPath := t.TempDir()
	cm := NewCacheManager(dirPath)
	if err := cm.LoadFromDisk(); err == nil {
		t.Fatalf("Expected LoadFromDisk() to return an error when reading a directory")
	}
	if cm.GetStatus() != CacheStatusUninitialized {
		t.Errorf("Expected CacheStatusUninitialized on I/O error, got %v", cm.GetStatus())
	}
	if _, err := os.Stat(dirPath); err != nil {
		t.Errorf("Expected unreadable directory to remain untouched, got stat err=%v", err)
	}
}

func TestDefaultCachePath(t *testing.T) {
	got, err := DefaultCachePath()
	if err != nil {
		t.Fatalf("DefaultCachePath failed: %v", err)
	}
	want, err := localcache.DefaultCachePath()
	if err != nil {
		t.Fatalf("localcache.DefaultCachePath failed: %v", err)
	}
	if got != want {
		t.Errorf("Expected DefaultCachePath()=%q, got %q", want, got)
	}
}

