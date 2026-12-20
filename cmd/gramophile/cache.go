package main

import (
	"sync"
	"time"

	"github.com/brotherlogic/gramophile/localcache"
	pb "github.com/brotherlogic/gramophile/proto"
)

// CacheStatus represents the current synchronization/health status of the cache.
type CacheStatus int

const (
	CacheStatusUninitialized CacheStatus = iota
	CacheStatusReady
	CacheStatusSyncing
	CacheStatusStale
	CacheStatusRebuilding
)

func (s CacheStatus) String() string {
	switch s {
	case CacheStatusReady:
		return "Ready"
	case CacheStatusSyncing:
		return "Syncing"
	case CacheStatusStale:
		return "Stale"
	case CacheStatusRebuilding:
		return "Rebuilding"
	default:
		return "Uninitialized"
	}
}

// DefaultCachePath returns the canonical path ~/.gramophile_cache for offline collection storage.
func DefaultCachePath() (string, error) {
	return localcache.DefaultCachePath()
}

// CacheManager adapts localcache.Store for thread-safe TUI persistence, index lookups, and TTL validation.
type CacheManager struct {
	store  *localcache.Store
	status CacheStatus
	mu     sync.RWMutex
}

// NewCacheManager creates a new CacheManager targeting filePath (or ~/.gramophile_cache if empty).
func NewCacheManager(filePath string) *CacheManager {
	return &CacheManager{
		store:  localcache.NewStore(filePath),
		status: CacheStatusUninitialized,
	}
}

// GetByInstanceID returns the cached collection record for a specific instance ID.
func (cm *CacheManager) GetByInstanceID(iid int64) (*pb.CachedInstance, bool) {
	return cm.store.GetCollectionByInstanceID(iid)
}

// GetByReleaseID returns all cached collection records associated with a release ID.
func (cm *CacheManager) GetByReleaseID(releaseID int64) []*pb.CachedInstance {
	return cm.store.GetCollectionByReleaseID(releaseID)
}

// GetCachedRecords returns a slice copy of all cached collection records currently indexed.
func (cm *CacheManager) GetCachedRecords() []*pb.CachedInstance {
	return cm.store.GetCollectionRecords()
}

// Search performs a case-insensitive lexical search over artist and title.
func (cm *CacheManager) Search(query string) []*pb.CachedInstance {
	return cm.store.SearchCollection(query)
}

// UpsertRecord updates or adds a single in-collection record in the cache and in-memory index maps.
func (cm *CacheManager) UpsertRecord(rec *pb.Record) {
	cm.store.UpsertCollectionRecord(rec)
}

// Populate replaces the in-collection cache contents and rebuilds all index mappings.
func (cm *CacheManager) Populate(records []*pb.Record, syncTime time.Time) {
	cm.store.PopulateCollection(records, syncTime)
	cm.SetStatus(CacheStatusReady)
}

// HasCompletedFullSync reports whether a full TUI collection sync has completed.
func (cm *CacheManager) HasCompletedFullSync() bool {
	return cm.store.HasCompletedFullSync()
}

// GetStatus returns the current CacheStatus.
func (cm *CacheManager) GetStatus() CacheStatus {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.status
}

// SetStatus updates the CacheStatus.
func (cm *CacheManager) SetStatus(status CacheStatus) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.status = status
}

// SaveToDisk atomically persists the unified cache to disk with 0600 permissions.
func (cm *CacheManager) SaveToDisk() error {
	return cm.store.Save()
}

// LoadFromDisk reads the unified cache from disk and maps localcache load statuses to CacheStatus.
func (cm *CacheManager) LoadFromDisk() error {
	loadStatus, err := cm.store.Load()
	switch loadStatus {
	case localcache.LoadNotFound:
		cm.SetStatus(CacheStatusUninitialized)
		return nil
	case localcache.LoadCorruptOrLegacy:
		cm.SetStatus(CacheStatusRebuilding)
		return nil
	case localcache.LoadOK:
		if cm.store.HasCompletedFullSync() {
			cm.SetStatus(CacheStatusReady)
		} else {
			cm.SetStatus(CacheStatusUninitialized)
		}
		return nil
	default:
		cm.SetStatus(CacheStatusUninitialized)
		return err
	}
}

// IsExpired checks whether the last completed full sync is missing or older than ttl (default 7 days).
func (cm *CacheManager) IsExpired(ttl time.Duration) bool {
	return cm.store.IsFullSyncExpired(ttl)
}
