package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pbd "github.com/brotherlogic/discogs/proto"
	"github.com/brotherlogic/gramophile/localcache"
	pb "github.com/brotherlogic/gramophile/proto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protowire"
)

type mockGramophileClient struct {
	pb.GramophileEServiceClient
	mu            sync.Mutex
	calls         int
	getRecordFunc func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error)
}

func (m *mockGramophileClient) GetRecord(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
	m.mu.Lock()
	m.calls++
	m.mu.Unlock()
	if m.getRecordFunc != nil {
		return m.getRecordFunc(ctx, in, opts...)
	}
	return nil, status.Errorf(codes.Unimplemented, "unimplemented")
}

func (m *mockGramophileClient) CallCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func createTestRecordResponse(artist, title string, iid, releaseId int64) *pb.GetRecordResponse {
	return &pb.GetRecordResponse{
		Records: []*pb.RecordResponse{
			{
				Record: &pb.Record{
					Release: &pbd.Release{
						Id:         releaseId,
						InstanceId: iid,
						Title:      title,
						Artists: []*pbd.Artist{
							{Name: artist},
						},
					},
				},
			},
		},
	}
}

func TestCache_ColdStartAndCreation(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "test_cache")

	mgr, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}

	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Fatalf("Expected cache file to not exist yet, but stat err was %v", err)
	}

	if err := mgr.Save(); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	info, err := os.Stat(cachePath)
	if err != nil {
		t.Fatalf("Stat failed after save: %v", err)
	}

	if perm := info.Mode().Perm(); perm != 0600 {
		t.Errorf("Expected permissions 0600, got %#o", perm)
	}

	raw, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatalf("ReadFile failed after save: %v", err)
	}
	decoded, err := localcache.Decode(raw)
	if err != nil {
		t.Fatalf("localcache.Decode failed: %v", err)
	}
	if decoded.GetSchemaVersion() != localcache.SchemaVersion {
		t.Errorf("Expected schema version %d, got %d", localcache.SchemaVersion, decoded.GetSchemaVersion())
	}
	if len(decoded.GetInstances()) != 0 || len(decoded.GetReleases()) != 0 {
		t.Errorf("Expected empty unified cache, got instances=%d, releases=%d",
			len(decoded.GetInstances()), len(decoded.GetReleases()))
	}

	mgr2, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("Reloading cache failed: %v", err)
	}
	if mgr2.HasInstance(101) || mgr2.HasRelease(201) {
		t.Errorf("Expected empty cache after reload")
	}
}

func TestCache_FreshHit(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "fresh_cache")

	mgr, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}

	mgr.SetInstanceFallback(101, "Pink Floyd - The Wall")
	mgr.SetReleaseFallback(201, "Pink Floyd - Animals")

	mock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			t.Fatalf("GetRecord should not be called on a fresh hit")
			return nil, nil
		},
	}

	ctx := context.Background()
	val, err := mgr.ResolveInstance(ctx, mock, 101)
	if err != nil {
		t.Fatalf("ResolveInstance failed: %v", err)
	}
	if val != "Pink Floyd - The Wall" {
		t.Errorf("Expected 'Pink Floyd - The Wall', got %q", val)
	}

	valRel, err := mgr.ResolveRelease(ctx, mock, 201)
	if err != nil {
		t.Fatalf("ResolveRelease failed: %v", err)
	}
	if valRel != "Pink Floyd - Animals" {
		t.Errorf("Expected 'Pink Floyd - Animals', got %q", valRel)
	}

	if mock.CallCount() != 0 {
		t.Errorf("Expected 0 remote calls on fresh hit, got %d", mock.CallCount())
	}
}

func TestCache_StaleWhileRevalidate(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "stale_cache")

	// 8 days old
	staleTimestamp := time.Now().Add(-8 * 24 * time.Hour).Unix()
	encoded, err := localcache.Encode(&pb.LocalCache{
		SchemaVersion: localcache.SchemaVersion,
		Instances: map[int64]*pb.CachedInstance{
			102: {
				InstanceId:        102,
				Artist:            "Old Artist",
				Title:             "Old Title",
				ResolvedTimestamp: staleTimestamp,
			},
		},
		Releases: map[int64]*pb.CachedRelease{
			202: {
				ReleaseId:         202,
				Artist:            "Old Release Artist",
				Title:             "Old Release Title",
				ResolvedTimestamp: staleTimestamp,
			},
		},
	})
	if err != nil {
		t.Fatalf("localcache.Encode failed: %v", err)
	}
	if err := os.WriteFile(cachePath, encoded, 0600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	mgr, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}
	mgr.retryBackoffs = []time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}

	instRevalidateDone := make(chan struct{})
	relRevalidateDone := make(chan struct{})
	mock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			if in.GetGetRecordWithId().GetInstanceId() == 102 {
				defer close(instRevalidateDone)
				return createTestRecordResponse("New Artist", "New Title", 102, 202), nil
			}
			if in.GetGetRecordWithId().GetReleaseId() == 202 {
				defer close(relRevalidateDone)
				return createTestRecordResponse("New Release Artist", "New Release Title", 1020, 202), nil
			}
			return nil, status.Errorf(codes.NotFound, "unexpected request: %v", in)
		},
	}

	noCallMock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			t.Fatalf("GetRecord should not be called after revalidation settles")
			return nil, nil
		},
	}

	ctx := context.Background()
	val, err := mgr.ResolveInstance(ctx, mock, 102)
	if err != nil {
		t.Fatalf("ResolveInstance failed: %v", err)
	}
	if val != "Old Artist - Old Title" {
		t.Fatalf("Expected immediate stale return 'Old Artist - Old Title', got %q", val)
	}

	select {
	case <-instRevalidateDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("Timed out waiting for asynchronous instance revalidation")
	}

	// Poll until the background goroutine finishes updating the store and saving to disk.
	deadline := time.Now().Add(3 * time.Second)
	for {
		if mgr.HasInstance(102) {
			if got, err := mgr.ResolveInstance(ctx, noCallMock, 102); err == nil && got == "New Artist - New Title" {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Timed out waiting for refreshed instance entry to settle")
		}
		time.Sleep(10 * time.Millisecond)
	}

	if noCallMock.CallCount() != 0 {
		t.Errorf("Expected 0 calls after instance refresh settled, got %d", noCallMock.CallCount())
	}

	// Now test release stale-while-revalidate using a fresh file seeded with a stale release only.
	relCachePath := filepath.Join(tempDir, "stale_release_cache")
	relEncoded, err := localcache.Encode(&pb.LocalCache{
		SchemaVersion: localcache.SchemaVersion,
		Releases: map[int64]*pb.CachedRelease{
			202: {
				ReleaseId:         202,
				Artist:            "Old Release Artist",
				Title:             "Old Release Title",
				ResolvedTimestamp: staleTimestamp,
			},
		},
	})
	if err != nil {
		t.Fatalf("localcache.Encode failed: %v", err)
	}
	if err := os.WriteFile(relCachePath, relEncoded, 0600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	relMgr, err := NewRecordCacheManager(relCachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}
	relMgr.retryBackoffs = []time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}

	valRel, err := relMgr.ResolveRelease(ctx, mock, 202)
	if err != nil {
		t.Fatalf("ResolveRelease failed: %v", err)
	}
	if valRel != "Old Release Artist - Old Release Title" {
		t.Fatalf("Expected immediate stale return 'Old Release Artist - Old Release Title', got %q", valRel)
	}

	select {
	case <-relRevalidateDone:
	case <-time.After(3 * time.Second):
		t.Fatalf("Timed out waiting for asynchronous release revalidation")
	}

	deadline = time.Now().Add(3 * time.Second)
	for {
		if relMgr.HasRelease(202) {
			if got, err := relMgr.ResolveRelease(ctx, noCallMock, 202); err == nil && got == "New Release Artist - New Release Title" {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Timed out waiting for refreshed release entry to settle")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Verify disk persistence after both refreshes
	deadline = time.Now().Add(3 * time.Second)
	for {
		raw, err := os.ReadFile(cachePath)
		if err == nil {
			if decoded, err := localcache.Decode(raw); err == nil && decoded.GetInstances()[102] != nil && decoded.GetInstances()[102].GetResolvedTimestamp() > staleTimestamp {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Timed out waiting for refreshed instance cache to persist to disk")
		}
		time.Sleep(10 * time.Millisecond)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		raw, err := os.ReadFile(relCachePath)
		if err == nil {
			if decoded, err := localcache.Decode(raw); err == nil && decoded.GetReleases()[202] != nil && decoded.GetReleases()[202].GetResolvedTimestamp() > staleTimestamp {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("Timed out waiting for refreshed release cache to persist to disk")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCache_MissAndSave(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "miss_cache")

	mgr, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}
	mgr.retryBackoffs = []time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond}

	mock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			iid := in.GetGetRecordWithId().GetInstanceId()
			if iid == 103 {
				return createTestRecordResponse("Radiohead", "OK Computer", 103, 303), nil
			}
			relId := in.GetGetRecordWithId().GetReleaseId()
			if relId == 304 {
				return createTestRecordResponse("Radiohead", "Kid A", 104, 304), nil
			}
			return nil, status.Errorf(codes.NotFound, "not found")
		},
	}

	noCallMock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			t.Fatalf("GetRecord should not be called on warmed/reloaded cache hit: %v", in)
			return nil, nil
		},
	}

	ctx := context.Background()
	val, err := mgr.ResolveInstance(ctx, mock, 103)
	if err != nil {
		t.Fatalf("ResolveInstance failed: %v", err)
	}
	if val != "Radiohead - OK Computer" {
		t.Errorf("Expected 'Radiohead - OK Computer', got %q", val)
	}

	// Resolving instance 103 (release 303) also warms LookupRelease(303) with 0 RPCs.
	valWarmedRel, err := mgr.ResolveRelease(ctx, noCallMock, 303)
	if err != nil {
		t.Fatalf("ResolveRelease(303) failed: %v", err)
	}
	if valWarmedRel != "Radiohead - OK Computer" {
		t.Errorf("Expected warmed release 303 to return 'Radiohead - OK Computer', got %q", valWarmedRel)
	}

	// Distinct release 304 triggers a release-miss RPC and persists to Releases.
	valRel, err := mgr.ResolveRelease(ctx, mock, 304)
	if err != nil {
		t.Fatalf("ResolveRelease(304) failed: %v", err)
	}
	if valRel != "Radiohead - Kid A" {
		t.Errorf("Expected 'Radiohead - Kid A', got %q", valRel)
	}

	if mock.CallCount() != 2 {
		t.Errorf("Expected 2 RPC calls (instance 103 + release 304), got %d", mock.CallCount())
	}

	// Reload from disk to verify persistence with 0 RPC calls.
	mgrReloaded, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("Failed to reload cache from disk: %v", err)
	}
	gotInst, err := mgrReloaded.ResolveInstance(ctx, noCallMock, 103)
	if err != nil || gotInst != "Radiohead - OK Computer" {
		t.Errorf("Persisted instance 103 mismatch: got=%q, err=%v", gotInst, err)
	}
	gotWarmed, err := mgrReloaded.ResolveRelease(ctx, noCallMock, 303)
	if err != nil || gotWarmed != "Radiohead - OK Computer" {
		t.Errorf("Persisted warmed release 303 mismatch: got=%q, err=%v", gotWarmed, err)
	}
	gotRel, err := mgrReloaded.ResolveRelease(ctx, noCallMock, 304)
	if err != nil || gotRel != "Radiohead - Kid A" {
		t.Errorf("Persisted release 304 mismatch: got=%q, err=%v", gotRel, err)
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe failed: %v", err)
	}
	os.Stderr = w
	defer func() {
		os.Stderr = orig
	}()

	fn()

	_ = w.Close()
	out, err := io.ReadAll(r)
	_ = r.Close()
	if err != nil {
		t.Fatalf("io.ReadAll failed: %v", err)
	}
	return string(out)
}

func buildLegacyRecordCacheBytes() []byte {
	var entry []byte
	entry = protowire.AppendTag(entry, 1, protowire.BytesType)
	entry = protowire.AppendString(entry, "Legacy - Record")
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

func buildLegacyCollectionCacheBytes() []byte {
	var cachedRecord []byte
	cachedRecord = protowire.AppendTag(cachedRecord, 1, protowire.VarintType)
	cachedRecord = protowire.AppendVarint(cachedRecord, 2)
	cachedRecord = protowire.AppendTag(cachedRecord, 2, protowire.BytesType)
	cachedRecord = protowire.AppendString(cachedRecord, "Legacy")
	cachedRecord = protowire.AppendTag(cachedRecord, 3, protowire.BytesType)
	cachedRecord = protowire.AppendString(cachedRecord, "Collection")
	cachedRecord = protowire.AppendTag(cachedRecord, 4, protowire.VarintType)
	cachedRecord = protowire.AppendVarint(cachedRecord, 20)

	var out []byte
	out = protowire.AppendTag(out, 1, protowire.VarintType)
	out = protowire.AppendVarint(out, 123)
	out = protowire.AppendTag(out, 2, protowire.VarintType)
	out = protowire.AppendVarint(out, uint64(time.Now().Unix()))
	out = protowire.AppendTag(out, 3, protowire.BytesType)
	out = protowire.AppendBytes(out, cachedRecord)
	return out
}

func TestCache_CorruptAndLegacyFileRecovery(t *testing.T) {
	legacyRecordBytes := buildLegacyRecordCacheBytes()
	legacyCollectionBytes := buildLegacyCollectionCacheBytes()

	cases := []struct {
		name string
		data []byte
	}{
		{name: "corrupt_bytes", data: []byte("garbage binary data that cannot unmarshal")},
		{name: "legacy_record_cache", data: legacyRecordBytes},
		{name: "legacy_collection_cache", data: legacyCollectionBytes},
		{name: "empty_file", data: []byte{}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tempDir := t.TempDir()
			cachePath := filepath.Join(tempDir, "invalid_cache")

			if err := os.WriteFile(cachePath, tc.data, 0600); err != nil {
				t.Fatalf("Failed to write invalid cache file: %v", err)
			}

			var mgr *RecordCacheManager
			var loadErr error
			stderrOut := captureStderr(t, func() {
				mgr, loadErr = NewRecordCacheManager(cachePath)
			})

			if loadErr != nil {
				t.Fatalf("NewRecordCacheManager should not fail on %s, got: %v", tc.name, loadErr)
			}
			if !strings.Contains(stderrOut, "warning: legacy or corrupted cache at ") {
				t.Errorf("Expected warning on stderr for %s, got: %q", tc.name, stderrOut)
			}
			if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
				t.Errorf("Expected invalid cache file to be removed for %s, stat err=%v", tc.name, err)
			}
			if mgr.HasInstance(1) || mgr.HasInstance(2) {
				t.Errorf("Expected reset empty cache for %s", tc.name)
			}

			// Recover cleanly via live RPC and persist valid GRMC\x01 file.
			mgr.retryBackoffs = []time.Duration{time.Millisecond}
			mock := &mockGramophileClient{
				getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
					return createTestRecordResponse("Recovered", "Album", 999, 1999), nil
				},
			}
			val, err := mgr.ResolveInstance(context.Background(), mock, 999)
			if err != nil {
				t.Fatalf("ResolveInstance recovery failed: %v", err)
			}
			if val != "Recovered - Album" {
				t.Errorf("Expected 'Recovered - Album', got %q", val)
			}
			if err := mgr.Save(); err != nil {
				t.Fatalf("Save after recovery failed: %v", err)
			}

			raw, err := os.ReadFile(cachePath)
			if err != nil {
				t.Fatalf("ReadFile failed: %v", err)
			}
			decoded, err := localcache.Decode(raw)
			if err != nil {
				t.Fatalf("Saved file could not be decoded with localcache.Decode: %v", err)
			}
			inst := decoded.GetInstances()[999]
			if inst == nil || inst.GetArtist() != "Recovered" || inst.GetTitle() != "Album" {
				t.Errorf("Decoded content mismatch: %v", inst)
			}
		})
	}
}

func TestCache_IOErrorDegradation(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "cache_is_a_dir")
	if err := os.Mkdir(cachePath, 0700); err != nil {
		t.Fatalf("Mkdir failed: %v", err)
	}

	mgr, err := NewRecordCacheManager(cachePath)
	if err == nil {
		t.Fatalf("Expected error when cache path is a directory, got nil (mgr=%v)", mgr)
	}
	if !strings.Contains(err.Error(), "unable to read cache file") {
		t.Errorf("Expected wrapped read error, got: %v", err)
	}
	if info, statErr := os.Stat(cachePath); statErr != nil || !info.IsDir() {
		t.Errorf("Expected directory to remain untouched on IO error, info=%v, err=%v", info, statErr)
	}
}

func TestCache_WarmedByTUIFullSync(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "shared_cache")

	store := localcache.NewStore(cachePath)
	store.PopulateCollection([]*pb.Record{
		{
			Release: &pbd.Release{
				Id:         555,
				InstanceId: 777,
				Title:      "In Rainbows",
				Artists:    []*pbd.Artist{{Name: "Radiohead"}},
			},
		},
	}, time.Now())
	if err := store.Save(); err != nil {
		t.Fatalf("store.Save failed: %v", err)
	}

	mgr, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}
	if !mgr.HasInstance(777) {
		t.Errorf("Expected HasInstance(777) to be true after TUI full sync")
	}
	if !mgr.HasRelease(555) {
		t.Errorf("Expected HasRelease(555) to be true after TUI full sync")
	}

	noCallMock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			t.Fatalf("GetRecord should not be called when warmed by TUI full sync")
			return nil, nil
		},
	}

	instVal, err := mgr.ResolveInstance(context.Background(), noCallMock, 777)
	if err != nil || instVal != "Radiohead - In Rainbows" {
		t.Errorf("ResolveInstance mismatch: got=%q, err=%v", instVal, err)
	}
	relVal, err := mgr.ResolveRelease(context.Background(), noCallMock, 555)
	if err != nil || relVal != "Radiohead - In Rainbows" {
		t.Errorf("ResolveRelease mismatch: got=%q, err=%v", relVal, err)
	}
	if noCallMock.CallCount() != 0 {
		t.Errorf("Expected 0 RPC calls, got %d", noCallMock.CallCount())
	}
}

func TestCache_RetryAndBackoff(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "retry_cache")

	mgr, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}
	mgr.retryBackoffs = []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond}

	var attempts int32
	mock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			att := atomic.AddInt32(&attempts, 1)
			if att < 3 {
				return nil, status.Errorf(codes.Unavailable, "transient error attempt %d", att)
			}
			return createTestRecordResponse("Retry Artist", "Retry Title", 104, 204), nil
		},
	}

	start := time.Now()
	ctx := context.Background()
	val, err := mgr.ResolveInstance(ctx, mock, 104)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("ResolveInstance failed: %v", err)
	}
	if val != "Retry Artist - Retry Title" {
		t.Errorf("Expected 'Retry Artist - Retry Title', got %q", val)
	}
	if atomic.LoadInt32(&attempts) != 3 {
		t.Errorf("Expected 3 attempts, got %d", attempts)
	}
	if elapsed < 30*time.Millisecond {
		t.Errorf("Expected elapsed time >= 30ms (backoff sum), got %v", elapsed)
	}
}

func TestCache_UnresolvedExhaustion(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "unresolved_cache")

	mgr, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}
	mgr.retryBackoffs = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}

	mock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			return nil, status.Errorf(codes.NotFound, "not found")
		},
	}

	ctx := context.Background()
	valIid, err := mgr.ResolveInstance(ctx, mock, 105)
	if err != nil {
		t.Fatalf("Expected nil error on unresolved fallback, got %v", err)
	}
	if valIid != "[Unresolved: 105]" {
		t.Errorf("Expected '[Unresolved: 105]', got %q", valIid)
	}

	valRel, err := mgr.ResolveRelease(ctx, mock, 205)
	if err != nil {
		t.Fatalf("Expected nil error on unresolved fallback, got %v", err)
	}
	if valRel != "[Unresolved: 205]" {
		t.Errorf("Expected '[Unresolved: 205]', got %q", valRel)
	}

	if count := mock.CallCount(); count != 6 { // 3 for instance, 3 for release
		t.Errorf("Expected 6 total calls (3 retries each), got %d", count)
	}
	if mgr.HasInstance(105) {
		t.Errorf("Expected unresolved instance 105 not to be persisted")
	}
	if mgr.HasRelease(205) {
		t.Errorf("Expected unresolved release 205 not to be persisted")
	}
}

func TestCache_ConcurrentAccess(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "concurrent_cache")

	mgr, err := NewRecordCacheManager(cachePath)
	if err != nil {
		t.Fatalf("NewRecordCacheManager failed: %v", err)
	}
	mgr.retryBackoffs = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}

	mock := &mockGramophileClient{
		getRecordFunc: func(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
			time.Sleep(5 * time.Millisecond)
			iid := in.GetGetRecordWithId().GetInstanceId()
			relId := in.GetGetRecordWithId().GetReleaseId()
			if iid > 0 {
				return createTestRecordResponse(fmt.Sprintf("Artist %d", iid), fmt.Sprintf("Title %d", iid), iid, iid+1000), nil
			}
			return createTestRecordResponse(fmt.Sprintf("Artist Rel %d", relId), fmt.Sprintf("Title Rel %d", relId), relId+1000, relId), nil
		},
	}

	var wg sync.WaitGroup
	ctx := context.Background()
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			iid := int64(id % 10)
			relId := int64(id % 10)
			_, _ = mgr.ResolveInstance(ctx, mock, iid)
			_, _ = mgr.ResolveRelease(ctx, mock, relId)
			_ = mgr.Save()
		}(i)
	}

	wg.Wait()
}
