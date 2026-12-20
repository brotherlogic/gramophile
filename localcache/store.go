package localcache

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	pbd "github.com/brotherlogic/discogs/proto"
	pb "github.com/brotherlogic/gramophile/proto"
)

// LoadStatus describes the outcome of loading the unified cache from disk.
type LoadStatus int

const (
	// LoadOK indicates a valid unified cache file was decoded and indexed.
	LoadOK LoadStatus = iota
	// LoadNotFound indicates no cache file existed at the configured path.
	LoadNotFound
	// LoadCorruptOrLegacy indicates a corrupt, truncated, or legacy file was detected, removed, and reset.
	LoadCorruptOrLegacy
	// LoadIOError indicates a filesystem error prevented reading the cache; the file was left untouched.
	LoadIOError
)

func (s LoadStatus) String() string {
	switch s {
	case LoadOK:
		return "OK"
	case LoadNotFound:
		return "NotFound"
	case LoadCorruptOrLegacy:
		return "CorruptOrLegacy"
	case LoadIOError:
		return "IOError"
	default:
		return fmt.Sprintf("LoadStatus(%d)", int(s))
	}
}

// DefaultCachePath returns the canonical shared cache path (~/.gramophile_cache).
func DefaultCachePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("unable to resolve user home directory: %w", err)
	}
	return filepath.Join(home, ".gramophile_cache"), nil
}

func expandHomePath(p string) string {
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return p
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func newEmptyCache() *pb.LocalCache {
	return &pb.LocalCache{
		SchemaVersion: SchemaVersion,
		Instances:     make(map[int64]*pb.CachedInstance),
		Releases:      make(map[int64]*pb.CachedRelease),
	}
}

func effectiveTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return DefaultTTL
	}
	return ttl
}

func cloneCachedInstance(in *pb.CachedInstance) *pb.CachedInstance {
	if in == nil {
		return nil
	}
	return &pb.CachedInstance{
		InstanceId:        in.GetInstanceId(),
		ReleaseId:         in.GetReleaseId(),
		Artist:            in.GetArtist(),
		Title:             in.GetTitle(),
		LastUpdatedTime:   in.GetLastUpdatedTime(),
		ResolvedTimestamp: in.GetResolvedTimestamp(),
		InCollection:      in.GetInCollection(),
		DisplayFallback:   in.GetDisplayFallback(),
	}
}

func cloneCachedInstanceSlice(in []*pb.CachedInstance) []*pb.CachedInstance {
	if len(in) == 0 {
		return nil
	}
	out := make([]*pb.CachedInstance, len(in))
	for i, inst := range in {
		out[i] = cloneCachedInstance(inst)
	}
	return out
}

// Store is the thread-safe unified storage engine backing both the Gramophile TUI and CLI.
// Lock ordering invariant: always acquire saveMu before mu.
type Store struct {
	filePath          string
	cache             *pb.LocalCache
	byInstanceID      map[int64]*pb.CachedInstance
	byReleaseID       map[int64][]*pb.CachedInstance
	allByReleaseID    map[int64][]*pb.CachedInstance
	collectionRecords []*pb.CachedInstance
	mu                sync.RWMutex
	saveMu            sync.Mutex
	nowFunc           func() time.Time
}

// NewStore creates a Store targeting filePath (or DefaultCachePath() when empty),
// expanding a leading "~/" against the current user's home directory.
func NewStore(filePath string) *Store {
	if filePath == "" {
		if p, err := DefaultCachePath(); err == nil {
			filePath = p
		} else {
			filePath = ".gramophile_cache"
		}
	} else {
		filePath = expandHomePath(filePath)
	}

	return &Store{
		filePath:       filePath,
		cache:          newEmptyCache(),
		byInstanceID:   make(map[int64]*pb.CachedInstance),
		byReleaseID:    make(map[int64][]*pb.CachedInstance),
		allByReleaseID: make(map[int64][]*pb.CachedInstance),
		nowFunc:        time.Now,
	}
}

// FilePath returns the resolved disk path used by this Store.
func (s *Store) FilePath() string {
	return s.filePath
}

func (s *Store) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

func (s *Store) resetLocked() {
	s.cache = newEmptyCache()
	s.byInstanceID = make(map[int64]*pb.CachedInstance)
	s.byReleaseID = make(map[int64][]*pb.CachedInstance)
	s.allByReleaseID = make(map[int64][]*pb.CachedInstance)
	s.collectionRecords = nil
}

func (s *Store) rebuildIndexesLocked() {
	s.byInstanceID = make(map[int64]*pb.CachedInstance)
	s.byReleaseID = make(map[int64][]*pb.CachedInstance)
	s.allByReleaseID = make(map[int64][]*pb.CachedInstance)
	s.collectionRecords = nil

	if s.cache == nil {
		s.cache = newEmptyCache()
		return
	}
	if s.cache.Instances == nil {
		s.cache.Instances = make(map[int64]*pb.CachedInstance)
	}
	if s.cache.Releases == nil {
		s.cache.Releases = make(map[int64]*pb.CachedRelease)
	}

	keys := make([]int64, 0, len(s.cache.Instances))
	for iid := range s.cache.Instances {
		keys = append(keys, iid)
	}
	slices.Sort(keys)

	for _, iid := range keys {
		inst := s.cache.Instances[iid]
		if inst == nil {
			continue
		}
		relID := inst.GetReleaseId()
		if relID != 0 {
			s.allByReleaseID[relID] = append(s.allByReleaseID[relID], inst)
		}
		if inst.GetInCollection() {
			s.byInstanceID[iid] = inst
			if relID != 0 {
				s.byReleaseID[relID] = append(s.byReleaseID[relID], inst)
			}
			s.collectionRecords = append(s.collectionRecords, inst)
		}
	}
}

// Load reads and validates the cache file from disk, rebuilding all in-memory indexes.
// Missing files reset state and return (LoadNotFound, nil).
// Corrupt or legacy files are best-effort removed, reset, and return (LoadCorruptOrLegacy, nil).
// Filesystem read errors leave the file untouched, reset state, and return (LoadIOError, err).
func (s *Store) Load() (LoadStatus, error) {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		s.mu.Lock()
		s.resetLocked()
		s.mu.Unlock()
		if os.IsNotExist(err) {
			return LoadNotFound, nil
		}
		return LoadIOError, err
	}

	decoded, err := Decode(raw)
	if err != nil {
		if errors.Is(err, ErrCorruptOrLegacy) {
			_ = os.Remove(s.filePath)
			s.mu.Lock()
			s.resetLocked()
			s.mu.Unlock()
			return LoadCorruptOrLegacy, nil
		}
		s.mu.Lock()
		s.resetLocked()
		s.mu.Unlock()
		return LoadIOError, err
	}

	s.mu.Lock()
	s.cache = decoded
	s.rebuildIndexesLocked()
	s.mu.Unlock()
	return LoadOK, nil
}

// Save atomically persists the encoded cache to disk with 0600 permissions.
func (s *Store) Save() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	s.mu.RLock()
	data, err := Encode(s.cache)
	filePath := s.filePath
	s.mu.RUnlock()
	if err != nil {
		return fmt.Errorf("failed to encode local cache: %w", err)
	}

	dir := filepath.Dir(filePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("failed to create cache directory: %w", err)
	}

	tmpFile, err := os.CreateTemp(dir, ".gramophile_cache_tmp_*")
	if err != nil {
		return fmt.Errorf("failed to create temporary cache file: %w", err)
	}
	tmpName := tmpFile.Name()
	cleanup := true
	defer func() {
		if tmpFile != nil {
			_ = tmpFile.Close()
		}
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmpFile.Chmod(0600); err != nil {
		return fmt.Errorf("failed to chmod temporary cache file: %w", err)
	}
	if _, err := tmpFile.Write(data); err != nil {
		return fmt.Errorf("failed to write temporary cache file: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		return fmt.Errorf("failed to sync temporary cache file: %w", err)
	}

	f := tmpFile
	tmpFile = nil
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to close temporary cache file: %w", err)
	}

	if err := os.Rename(tmpName, filePath); err != nil {
		return fmt.Errorf("failed to atomically rename cache file: %w", err)
	}
	cleanup = false
	return nil
}

// HasCompletedFullSync reports whether a TUI full collection sync has completed.
func (s *Store) HasCompletedFullSync() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cache != nil && s.cache.GetLastFullSyncTime() > 0
}

// IsFullSyncExpired reports whether no full collection sync has completed or the
// last completed sync is older than ttl (defaulting ttl <= 0 to DefaultTTL).
func (s *Store) IsFullSyncExpired(ttl time.Duration) bool {
	ttl = effectiveTTL(ttl)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.cache == nil || s.cache.GetLastFullSyncTime() <= 0 {
		return true
	}
	return s.now().Sub(time.Unix(s.cache.GetLastFullSyncTime(), 0)) > ttl
}

// PopulateCollection replaces all in-collection instances with records, pruning
// sold/deleted entries while preserving CLI release-only entries and non-collection
// CLI ad-hoc instance entries. Updates LastFullSyncTime to syncTime.Unix().
func (s *Store) PopulateCollection(records []*pb.Record, syncTime time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cache == nil {
		s.cache = newEmptyCache()
	}
	if s.cache.Instances == nil {
		s.cache.Instances = make(map[int64]*pb.CachedInstance)
	}
	if s.cache.Releases == nil {
		s.cache.Releases = make(map[int64]*pb.CachedRelease)
	}

	for iid, inst := range s.cache.Instances {
		if inst == nil || inst.GetInCollection() {
			delete(s.cache.Instances, iid)
		}
	}

	syncUnix := syncTime.Unix()
	for _, rec := range records {
		if rec == nil || rec.GetRelease() == nil {
			continue
		}
		rel := rec.GetRelease()
		iid := rel.GetInstanceId()
		s.cache.Instances[iid] = &pb.CachedInstance{
			InstanceId:        iid,
			ReleaseId:         rel.GetId(),
			Artist:            ExtractArtist(rel),
			Title:             ExtractTitle(rel),
			LastUpdatedTime:   rec.GetLastUpdateTime(),
			ResolvedTimestamp: syncUnix,
			InCollection:      true,
		}
	}

	s.cache.LastFullSyncTime = syncUnix
	s.rebuildIndexesLocked()
}

// UpsertCollectionRecord inserts or replaces a single in-collection record
// without modifying LastFullSyncTime.
func (s *Store) UpsertCollectionRecord(rec *pb.Record) {
	if rec == nil || rec.GetRelease() == nil {
		return
	}
	rel := rec.GetRelease()
	iid := rel.GetInstanceId()

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cache == nil {
		s.cache = newEmptyCache()
	}
	if s.cache.Instances == nil {
		s.cache.Instances = make(map[int64]*pb.CachedInstance)
	}

	s.cache.Instances[iid] = &pb.CachedInstance{
		InstanceId:        iid,
		ReleaseId:         rel.GetId(),
		Artist:            ExtractArtist(rel),
		Title:             ExtractTitle(rel),
		LastUpdatedTime:   rec.GetLastUpdateTime(),
		ResolvedTimestamp: s.now().Unix(),
		InCollection:      true,
	}
	s.rebuildIndexesLocked()
}

// GetCollectionByInstanceID returns a clone of the cached collection record for iid.
func (s *Store) GetCollectionByInstanceID(iid int64) (*pb.CachedInstance, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	inst, ok := s.byInstanceID[iid]
	if !ok {
		return nil, false
	}
	return cloneCachedInstance(inst), true
}

// GetCollectionByReleaseID returns clones of all cached collection records for releaseID.
func (s *Store) GetCollectionByReleaseID(releaseID int64) []*pb.CachedInstance {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return cloneCachedInstanceSlice(s.byReleaseID[releaseID])
}

// GetCollectionRecords returns clones of all cached collection records in deterministic InstanceId order.
func (s *Store) GetCollectionRecords() []*pb.CachedInstance {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return cloneCachedInstanceSlice(s.collectionRecords)
}

// SearchCollection performs a case-insensitive lexical search over artist and title
// strictly across in-collection records.
func (s *Store) SearchCollection(query string) []*pb.CachedInstance {
	s.mu.RLock()
	defer s.mu.RUnlock()

	q := strings.TrimSpace(strings.ToLower(query))
	if q == "" {
		return cloneCachedInstanceSlice(s.collectionRecords)
	}

	var matches []*pb.CachedInstance
	for _, rec := range s.collectionRecords {
		artist := strings.ToLower(rec.GetArtist())
		title := strings.ToLower(rec.GetTitle())
		combined := artist + " - " + title
		if strings.Contains(artist, q) || strings.Contains(title, q) || strings.Contains(combined, q) {
			matches = append(matches, cloneCachedInstance(rec))
		}
	}
	return matches
}

// LookupInstance looks up an instance entry for CLI display and evaluates freshness against ttl.
func (s *Store) LookupInstance(iid int64, ttl time.Duration) (formatted string, fresh bool, found bool) {
	ttl = effectiveTTL(ttl)
	s.mu.RLock()
	defer s.mu.RUnlock()

	entry := s.cache.GetInstances()[iid]
	if entry == nil {
		return "", false, false
	}
	formatted = FormatCLIArtistTitle(entry.GetArtist(), entry.GetTitle(), entry.GetDisplayFallback())
	fresh = s.now().Sub(time.Unix(entry.GetResolvedTimestamp(), 0)) <= ttl
	return formatted, fresh, true
}

// LookupRelease evaluates both release-only cache entries and all cached instances
// matching releaseID, selecting the candidate with the highest resolved_timestamp
// (breaking ties in favor of structured artist/title fields over fallback-only strings).
func (s *Store) LookupRelease(releaseID int64, ttl time.Duration) (formatted string, fresh bool, found bool) {
	ttl = effectiveTTL(ttl)
	s.mu.RLock()
	defer s.mu.RUnlock()

	type candidate struct {
		artist          string
		title           string
		displayFallback string
		ts              int64
		structured      bool
	}

	var best candidate
	hasBest := false
	consider := func(artist, title, fallback string, ts int64) {
		structured := artist != "" || title != ""
		if !hasBest || ts > best.ts || (ts == best.ts && structured && !best.structured) {
			best = candidate{
				artist:          artist,
				title:           title,
				displayFallback: fallback,
				ts:              ts,
				structured:      structured,
			}
			hasBest = true
		}
	}

	if rel := s.cache.GetReleases()[releaseID]; rel != nil {
		consider(rel.GetArtist(), rel.GetTitle(), rel.GetDisplayFallback(), rel.GetResolvedTimestamp())
	}
	for _, inst := range s.allByReleaseID[releaseID] {
		if inst == nil {
			continue
		}
		consider(inst.GetArtist(), inst.GetTitle(), inst.GetDisplayFallback(), inst.GetResolvedTimestamp())
	}

	if !hasBest {
		return "", false, false
	}
	formatted = FormatCLIArtistTitle(best.artist, best.title, best.displayFallback)
	fresh = s.now().Sub(time.Unix(best.ts, 0)) <= ttl
	return formatted, fresh, true
}

// UpsertCLIInstance updates cache.Instances[iid] from a Discogs release without modifying LastFullSyncTime.
// If an in-collection entry already exists, InCollection and LastUpdatedTime are preserved.
func (s *Store) UpsertCLIInstance(iid int64, rel *pbd.Release) {
	if rel == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cache == nil {
		s.cache = newEmptyCache()
	}
	if s.cache.Instances == nil {
		s.cache.Instances = make(map[int64]*pb.CachedInstance)
	}

	existing := s.cache.Instances[iid]
	releaseID := rel.GetId()
	if releaseID == 0 && existing != nil {
		releaseID = existing.GetReleaseId()
	}

	entry := &pb.CachedInstance{
		InstanceId:        iid,
		ReleaseId:         releaseID,
		Artist:            ExtractArtist(rel),
		Title:             ExtractTitle(rel),
		ResolvedTimestamp: s.now().Unix(),
	}
	if existing != nil && existing.GetInCollection() {
		entry.InCollection = true
		entry.LastUpdatedTime = existing.GetLastUpdatedTime()
	}

	s.cache.Instances[iid] = entry
	s.rebuildIndexesLocked()
}

// UpsertCLIRelease updates cache.Releases[releaseID] without touching Instances or LastFullSyncTime.
func (s *Store) UpsertCLIRelease(releaseID int64, rel *pbd.Release) {
	if rel == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cache == nil {
		s.cache = newEmptyCache()
	}
	if s.cache.Releases == nil {
		s.cache.Releases = make(map[int64]*pb.CachedRelease)
	}

	s.cache.Releases[releaseID] = &pb.CachedRelease{
		ReleaseId:         releaseID,
		Artist:            ExtractArtist(rel),
		Title:             ExtractTitle(rel),
		ResolvedTimestamp: s.now().Unix(),
	}
}

// UpsertCLIInstanceFallback records an offline display fallback string for iid without
// splitting " - " or modifying LastFullSyncTime. Existing in-collection metadata and
// structured artist/title fields are preserved.
func (s *Store) UpsertCLIInstanceFallback(iid int64, display string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cache == nil {
		s.cache = newEmptyCache()
	}
	if s.cache.Instances == nil {
		s.cache.Instances = make(map[int64]*pb.CachedInstance)
	}

	existing := s.cache.Instances[iid]
	entry := &pb.CachedInstance{
		InstanceId:        iid,
		ResolvedTimestamp: s.now().Unix(),
		DisplayFallback:   display,
	}
	if existing != nil {
		entry.ReleaseId = existing.GetReleaseId()
		if existing.GetInCollection() {
			entry.InCollection = true
			entry.LastUpdatedTime = existing.GetLastUpdatedTime()
			entry.Artist = existing.GetArtist()
			entry.Title = existing.GetTitle()
		}
	}

	s.cache.Instances[iid] = entry
	s.rebuildIndexesLocked()
}

// UpsertCLIReleaseFallback records an offline display fallback string for releaseID
// without splitting " - " or modifying Instances or LastFullSyncTime.
func (s *Store) UpsertCLIReleaseFallback(releaseID int64, display string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.cache == nil {
		s.cache = newEmptyCache()
	}
	if s.cache.Releases == nil {
		s.cache.Releases = make(map[int64]*pb.CachedRelease)
	}

	s.cache.Releases[releaseID] = &pb.CachedRelease{
		ReleaseId:         releaseID,
		DisplayFallback:   display,
		ResolvedTimestamp: s.now().Unix(),
	}
}
