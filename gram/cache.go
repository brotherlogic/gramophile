package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/brotherlogic/gramophile/localcache"
	pb "github.com/brotherlogic/gramophile/proto"
	"golang.org/x/sync/singleflight"
)

const (
	defaultCacheTTL = localcache.DefaultTTL
	workerPoolLimit = 8
)

// RecordCacheManager manages a thread-safe in-memory and persistent on-disk
// cache of record instance and release artist-title strings backed by localcache.Store.
type RecordCacheManager struct {
	store         *localcache.Store
	sfg           singleflight.Group
	workerSem     chan struct{}
	retryBackoffs []time.Duration
}

// NewRecordCacheManager initializes a new RecordCacheManager.
// If customPath is provided, it uses that path (with ~/ expansion); otherwise it defaults to ~/.gramophile_cache.
// If the file is missing, it initializes an empty cache.
// If the file is legacy or corrupted, it emits a warning to stderr, removes the file, resets an empty cache, and continues.
// On OS I/O errors, it returns a wrapped error so callers can degrade gracefully to live lookups.
func NewRecordCacheManager(customPath ...string) (*RecordCacheManager, error) {
	var filePath string
	if len(customPath) > 0 && customPath[0] != "" {
		filePath = customPath[0]
	} else {
		defaultPath, err := localcache.DefaultCachePath()
		if err != nil {
			return nil, err
		}
		filePath = defaultPath
	}

	store := localcache.NewStore(filePath)
	resolvedPath := store.FilePath()

	mgr := &RecordCacheManager{
		store:         store,
		workerSem:     make(chan struct{}, workerPoolLimit),
		retryBackoffs: []time.Duration{500 * time.Millisecond, 1 * time.Second, 2 * time.Second},
	}

	status, err := store.Load()
	switch status {
	case localcache.LoadCorruptOrLegacy:
		fmt.Fprintf(os.Stderr, "warning: legacy or corrupted cache at %v; removing and resetting empty cache\n", resolvedPath)
		return mgr, nil
	case localcache.LoadIOError:
		return nil, fmt.Errorf("unable to read cache file %v: %w", resolvedPath, err)
	default:
		return mgr, nil
	}
}

// Save atomically persists the unified local cache to disk via localcache.Store.
func (m *RecordCacheManager) Save() error {
	if m == nil || m.store == nil {
		return nil
	}
	return m.store.Save()
}

// HasInstance reports whether a fresh, non-expired cache entry exists for the given instance ID.
func (m *RecordCacheManager) HasInstance(iid int64) bool {
	if m == nil || m.store == nil {
		return false
	}
	_, fresh, found := m.store.LookupInstance(iid, defaultCacheTTL)
	return found && fresh
}

// HasRelease reports whether a fresh, non-expired cache entry exists for the given release ID.
func (m *RecordCacheManager) HasRelease(releaseId int64) bool {
	if m == nil || m.store == nil {
		return false
	}
	_, fresh, found := m.store.LookupRelease(releaseId, defaultCacheTTL)
	return found && fresh
}

// SetInstanceFallback records an offline display fallback string for an instance ID.
func (m *RecordCacheManager) SetInstanceFallback(iid int64, display string) {
	if m == nil || m.store == nil {
		return
	}
	m.store.UpsertCLIInstanceFallback(iid, display)
}

// SetReleaseFallback records an offline display fallback string for a release ID.
func (m *RecordCacheManager) SetReleaseFallback(releaseID int64, display string) {
	if m == nil || m.store == nil {
		return
	}
	m.store.UpsertCLIReleaseFallback(releaseID, display)
}

// ResolveInstance resolves the artist-title for an instance ID.
// Fresh hit (<= 7 days): returns cached value immediately.
// Stale hit (> 7 days): returns cached value immediately and triggers background refresh.
// Cache miss: fetches via singleflight with retry loop, saves to cache, and returns formatted Artist - Title.
// Fallback: returns [Unresolved: <iid>] on persistent failure without persisting it.
func (m *RecordCacheManager) ResolveInstance(ctx context.Context, client pb.GramophileEServiceClient, iid int64) (string, error) {
	if formatted, fresh, found := m.store.LookupInstance(iid, defaultCacheTTL); found {
		if fresh {
			return formatted, nil
		}

		// Stale hit: return immediately, dispatch background refresh if a client is available.
		if client != nil {
			go func() {
				_, _ = m.refreshInstance(context.Background(), client, iid)
			}()
		}
		return formatted, nil
	}

	return m.refreshInstance(ctx, client, iid)
}

func (m *RecordCacheManager) refreshInstance(ctx context.Context, client pb.GramophileEServiceClient, iid int64) (string, error) {
	if client == nil {
		return fmt.Sprintf("[Unresolved: %d]", iid), nil
	}

	key := fmt.Sprintf("iid:%d", iid)
	val, err, _ := m.sfg.Do(key, func() (interface{}, error) {
		if formatted, fresh, found := m.store.LookupInstance(iid, defaultCacheTTL); found && fresh {
			return formatted, nil
		}

		select {
		case m.workerSem <- struct{}{}:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		defer func() { <-m.workerSem }()

		req := &pb.GetRecordRequest{
			Request: &pb.GetRecordRequest_GetRecordWithId{
				GetRecordWithId: &pb.GetRecordWithId{
					InstanceId: iid,
				},
			},
		}

		backoffs := m.retryBackoffs
		if len(backoffs) == 0 {
			backoffs = []time.Duration{500 * time.Millisecond, 1 * time.Second, 2 * time.Second}
		}

		var lastErr error
		var resp *pb.GetRecordResponse
		for attempt := 0; attempt < len(backoffs); attempt++ {
			resp, lastErr = client.GetRecord(ctx, req)
			if lastErr == nil && resp != nil && len(resp.GetRecords()) > 0 && resp.GetRecords()[0].GetRecord() != nil && resp.GetRecords()[0].GetRecord().GetRelease() != nil {
				break
			}
			if attempt < len(backoffs)-1 {
				select {
				case <-time.After(backoffs[attempt]):
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
		}

		if lastErr != nil || resp == nil || len(resp.GetRecords()) == 0 || resp.GetRecords()[0].GetRecord() == nil || resp.GetRecords()[0].GetRecord().GetRelease() == nil {
			return fmt.Sprintf("[Unresolved: %d]", iid), nil
		}

		release := resp.GetRecords()[0].GetRecord().GetRelease()
		m.store.UpsertCLIInstance(iid, release)
		_ = m.Save()
		return localcache.FormatCLIArtistTitle(localcache.ExtractArtist(release), localcache.ExtractTitle(release), ""), nil
	})

	if err != nil {
		return "", err
	}
	return val.(string), nil
}

// ResolveRelease resolves the artist-title for a release ID.
// Fresh hit (<= 7 days): returns cached value immediately.
// Stale hit (> 7 days): returns cached value immediately and triggers background refresh.
// Cache miss: fetches via singleflight with retry loop, saves to cache, and returns formatted Artist - Title.
// Fallback: returns [Unresolved: <releaseId>] on persistent failure without persisting it.
func (m *RecordCacheManager) ResolveRelease(ctx context.Context, client pb.GramophileEServiceClient, releaseId int64) (string, error) {
	if formatted, fresh, found := m.store.LookupRelease(releaseId, defaultCacheTTL); found {
		if fresh {
			return formatted, nil
		}

		// Stale hit: return immediately, dispatch background refresh if a client is available.
		if client != nil {
			go func() {
				_, _ = m.refreshRelease(context.Background(), client, releaseId)
			}()
		}
		return formatted, nil
	}

	return m.refreshRelease(ctx, client, releaseId)
}

func (m *RecordCacheManager) refreshRelease(ctx context.Context, client pb.GramophileEServiceClient, releaseId int64) (string, error) {
	if client == nil {
		return fmt.Sprintf("[Unresolved: %d]", releaseId), nil
	}

	key := fmt.Sprintf("release:%d", releaseId)
	val, err, _ := m.sfg.Do(key, func() (interface{}, error) {
		if formatted, fresh, found := m.store.LookupRelease(releaseId, defaultCacheTTL); found && fresh {
			return formatted, nil
		}

		select {
		case m.workerSem <- struct{}{}:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		defer func() { <-m.workerSem }()

		req := &pb.GetRecordRequest{
			Request: &pb.GetRecordRequest_GetRecordWithId{
				GetRecordWithId: &pb.GetRecordWithId{
					ReleaseId: releaseId,
				},
			},
		}

		backoffs := m.retryBackoffs
		if len(backoffs) == 0 {
			backoffs = []time.Duration{500 * time.Millisecond, 1 * time.Second, 2 * time.Second}
		}

		var lastErr error
		var resp *pb.GetRecordResponse
		for attempt := 0; attempt < len(backoffs); attempt++ {
			resp, lastErr = client.GetRecord(ctx, req)
			if lastErr == nil && resp != nil && len(resp.GetRecords()) > 0 && resp.GetRecords()[0].GetRecord() != nil && resp.GetRecords()[0].GetRecord().GetRelease() != nil {
				break
			}
			if attempt < len(backoffs)-1 {
				select {
				case <-time.After(backoffs[attempt]):
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
		}

		if lastErr != nil || resp == nil || len(resp.GetRecords()) == 0 || resp.GetRecords()[0].GetRecord() == nil || resp.GetRecords()[0].GetRecord().GetRelease() == nil {
			return fmt.Sprintf("[Unresolved: %d]", releaseId), nil
		}

		release := resp.GetRecords()[0].GetRecord().GetRelease()
		m.store.UpsertCLIRelease(releaseId, release)
		_ = m.Save()
		return localcache.FormatCLIArtistTitle(localcache.ExtractArtist(release), localcache.ExtractTitle(release), ""), nil
	})

	if err != nil {
		return "", err
	}
	return val.(string), nil
}
