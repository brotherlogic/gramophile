package proto

import (
	"testing"

	protov2 "google.golang.org/protobuf/proto"
)

func TestLocationRecord(t *testing.T) {
	loc := &Location{
		Record: "Test Artist - Test Title",
	}

	if loc.GetRecord() != "Test Artist - Test Title" {
		t.Errorf("Expected record 'Test Artist - Test Title', got %v", loc.GetRecord())
	}
}

func TestAdjustSalesProto(t *testing.T) {
	adjust := &AdjustSales{}
	elem := &QueueElement{
		Entry: &QueueElement_AdjustSales{
			AdjustSales: adjust,
		},
	}
	if elem.GetAdjustSales() == nil {
		t.Errorf("Expected non-nil AdjustSales in QueueElement")
	}

	user := &StoredUser{
		LastSaleAdjust: 123456789,
	}
	if user.GetLastSaleAdjust() != 123456789 {
		t.Errorf("Expected LastSaleAdjust to be 123456789, got %v", user.GetLastSaleAdjust())
	}
}

func TestSaleInfoSleeveCondition(t *testing.T) {
	sale := &SaleInfo{
		SleeveCondition: "Mint (M)",
	}
	if sale.GetSleeveCondition() != "Mint (M)" {
		t.Errorf("Expected sleeve condition 'Mint (M)', got %v", sale.GetSleeveCondition())
	}
}

func TestUpdateSaleSleeveCondition(t *testing.T) {
	update := &UpdateSale{
		SleeveCondition: "Near Mint (NM or M-)",
	}
	if update.GetSleeveCondition() != "Near Mint (NM or M-)" {
		t.Errorf("Expected sleeve condition 'Near Mint (NM or M-)', got %v", update.GetSleeveCondition())
	}
}

func TestSyncOrdersProto(t *testing.T) {
	syncOrders := &SyncOrders{
		Page:   1,
		SyncId: 12345,
	}
	elem := &QueueElement{
		Entry: &QueueElement_SyncOrders{
			SyncOrders: syncOrders,
		},
	}
	if elem.GetSyncOrders() == nil {
		t.Errorf("Expected non-nil SyncOrders in QueueElement")
	}
	if elem.GetSyncOrders().GetPage() != 1 {
		t.Errorf("Expected page 1, got %v", elem.GetSyncOrders().GetPage())
	}
	if elem.GetSyncOrders().GetSyncId() != 12345 {
		t.Errorf("Expected sync_id 12345, got %v", elem.GetSyncOrders().GetSyncId())
	}

	user := &StoredUser{
		LastOrderSync: 987654321,
	}
	if user.GetLastOrderSync() != 987654321 {
		t.Errorf("Expected LastOrderSync to be 987654321, got %v", user.GetLastOrderSync())
	}
}

func TestReconcileSalesProto(t *testing.T) {
	reconcileSales := &ReconcileSales{
		Page:      1,
		RefreshId: 12345,
	}
	elem := &QueueElement{
		Entry: &QueueElement_ReconcileSales{
			ReconcileSales: reconcileSales,
		},
	}
	if elem.GetReconcileSales() == nil {
		t.Errorf("Expected non-nil ReconcileSales in QueueElement")
	}
	if elem.GetReconcileSales().GetPage() != 1 {
		t.Errorf("Expected page 1, got %v", elem.GetReconcileSales().GetPage())
	}
	if elem.GetReconcileSales().GetRefreshId() != 12345 {
		t.Errorf("Expected refresh_id 12345, got %v", elem.GetReconcileSales().GetRefreshId())
	}

	user := &StoredUser{
		LastSaleReconcile: 987654321,
	}
	if user.GetLastSaleReconcile() != 987654321 {
		t.Errorf("Expected LastSaleReconcile to be 987654321, got %v", user.GetLastSaleReconcile())
	}
}

func TestGetRecordRequestGetAllRecords(t *testing.T) {
	req := &GetRecordRequest{
		Request: &GetRecordRequest_GetAllRecords{
			GetAllRecords: true,
		},
	}
	if !req.GetGetAllRecords() {
		t.Errorf("Expected GetAllRecords to be true, got %v", req.GetGetAllRecords())
	}
}

func TestRecordCacheProto(t *testing.T) {
	entry1 := &RecordCacheEntry{
		ArtistTitle:       "Artist A - Album A",
		ResolvedTimestamp: 1700000000,
	}
	entry2 := &RecordCacheEntry{
		ArtistTitle:       "Artist B - Album B",
		ResolvedTimestamp: 1700000100,
	}

	if entry1.GetArtistTitle() != "Artist A - Album A" {
		t.Errorf("Expected ArtistTitle 'Artist A - Album A', got %v", entry1.GetArtistTitle())
	}
	if entry1.GetResolvedTimestamp() != 1700000000 {
		t.Errorf("Expected ResolvedTimestamp 1700000000, got %v", entry1.GetResolvedTimestamp())
	}

	cache := &RecordCache{
		InstanceCache: map[int64]*RecordCacheEntry{
			1001: entry1,
		},
		ReleaseCache: map[int64]*RecordCacheEntry{
			2001: entry2,
		},
	}

	if len(cache.GetInstanceCache()) != 1 || cache.GetInstanceCache()[1001].GetArtistTitle() != "Artist A - Album A" {
		t.Errorf("Unexpected instance cache content: %v", cache.GetInstanceCache())
	}
	if len(cache.GetReleaseCache()) != 1 || cache.GetReleaseCache()[2001].GetArtistTitle() != "Artist B - Album B" {
		t.Errorf("Unexpected release cache content: %v", cache.GetReleaseCache())
	}

	data, err := protov2.Marshal(cache)
	if err != nil {
		t.Fatalf("Failed to marshal RecordCache: %v", err)
	}

	unmarshaled := &RecordCache{}
	if err := protov2.Unmarshal(data, unmarshaled); err != nil {
		t.Fatalf("Failed to unmarshal RecordCache: %v", err)
	}

	if unmarshaled.GetInstanceCache()[1001].GetArtistTitle() != "Artist A - Album A" {
		t.Errorf("Unmarshaled instance cache mismatch: %v", unmarshaled.GetInstanceCache())
	}
	if unmarshaled.GetReleaseCache()[2001].GetArtistTitle() != "Artist B - Album B" {
		t.Errorf("Unmarshaled release cache mismatch: %v", unmarshaled.GetReleaseCache())
	}
}

func TestCollectionCacheProto(t *testing.T) {
	record := &CachedRecord{
		InstanceId:      12345,
		Artist:          "The Beatles",
		Title:           "Abbey Road",
		ReleaseId:       67890,
		LastUpdatedTime: 1700000000,
	}

	if record.GetInstanceId() != 12345 {
		t.Errorf("Expected InstanceId 12345, got %v", record.GetInstanceId())
	}
	if record.GetArtist() != "The Beatles" {
		t.Errorf("Expected Artist 'The Beatles', got %v", record.GetArtist())
	}
	if record.GetTitle() != "Abbey Road" {
		t.Errorf("Expected Title 'Abbey Road', got %v", record.GetTitle())
	}
	if record.GetReleaseId() != 67890 {
		t.Errorf("Expected ReleaseId 67890, got %v", record.GetReleaseId())
	}
	if record.GetLastUpdatedTime() != 1700000000 {
		t.Errorf("Expected LastUpdatedTime 1700000000, got %v", record.GetLastUpdatedTime())
	}

	cache := &CollectionCache{
		DiscogsUserId: 99999,
		LastSyncTime:  1700000500,
		Records:       []*CachedRecord{record},
	}

	if cache.GetDiscogsUserId() != 99999 {
		t.Errorf("Expected DiscogsUserId 99999, got %v", cache.GetDiscogsUserId())
	}
	if cache.GetLastSyncTime() != 1700000500 {
		t.Errorf("Expected LastSyncTime 1700000500, got %v", cache.GetLastSyncTime())
	}
	if len(cache.GetRecords()) != 1 {
		t.Fatalf("Expected 1 record, got %d", len(cache.GetRecords()))
	}
	if cache.GetRecords()[0].GetArtist() != "The Beatles" {
		t.Errorf("Expected record artist 'The Beatles', got %v", cache.GetRecords()[0].GetArtist())
	}

	data, err := protov2.Marshal(cache)
	if err != nil {
		t.Fatalf("Failed to marshal CollectionCache: %v", err)
	}

	unmarshaled := &CollectionCache{}
	if err := protov2.Unmarshal(data, unmarshaled); err != nil {
		t.Fatalf("Failed to unmarshal CollectionCache: %v", err)
	}

	if unmarshaled.GetDiscogsUserId() != 99999 {
		t.Errorf("Unmarshaled DiscogsUserId mismatch: got %v, expected 99999", unmarshaled.GetDiscogsUserId())
	}
	if unmarshaled.GetLastSyncTime() != 1700000500 {
		t.Errorf("Unmarshaled LastSyncTime mismatch: got %v, expected 1700000500", unmarshaled.GetLastSyncTime())
	}
	if len(unmarshaled.GetRecords()) != 1 {
		t.Fatalf("Unmarshaled records count mismatch: got %d, expected 1", len(unmarshaled.GetRecords()))
	}
	rec := unmarshaled.GetRecords()[0]
	if rec.GetInstanceId() != 12345 || rec.GetArtist() != "The Beatles" || rec.GetTitle() != "Abbey Road" || rec.GetReleaseId() != 67890 || rec.GetLastUpdatedTime() != 1700000000 {
		t.Errorf("Unmarshaled record content mismatch: got %+v", rec)
	}
}

func TestPrintMoveType(t *testing.T) {
	move := &PrintMove{
		Type: PrintMoveType_PRINT_MOVE_TYPE_MOVE,
	}
	if move.GetType() != PrintMoveType_PRINT_MOVE_TYPE_MOVE {
		t.Errorf("Expected PRINT_MOVE_TYPE_MOVE, got %v", move.GetType())
	}

	shuffle := &PrintMove{
		Type: PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
	}
	if shuffle.GetType() != PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE {
		t.Errorf("Expected PRINT_MOVE_TYPE_SHUFFLE, got %v", shuffle.GetType())
	}

	data, err := protov2.Marshal(shuffle)
	if err != nil {
		t.Fatalf("Failed to marshal PrintMove: %v", err)
	}

	unmarshaled := &PrintMove{}
	if err := protov2.Unmarshal(data, unmarshaled); err != nil {
		t.Fatalf("Failed to unmarshal PrintMove: %v", err)
	}

	if unmarshaled.GetType() != PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE {
		t.Errorf("Expected unmarshaled type PRINT_MOVE_TYPE_SHUFFLE, got %v", unmarshaled.GetType())
	}
}

func TestPackageScoreProto(t *testing.T) {
	record := &Record{
		PackageScore: 4,
	}
	if record.GetPackageScore() != 4 {
		t.Errorf("Expected PackageScore 4, got %v", record.GetPackageScore())
	}

	data, err := protov2.Marshal(record)
	if err != nil {
		t.Fatalf("Failed to marshal Record: %v", err)
	}

	unmarshaledRecord := &Record{}
	if err := protov2.Unmarshal(data, unmarshaledRecord); err != nil {
		t.Fatalf("Failed to unmarshal Record: %v", err)
	}

	if unmarshaledRecord.GetPackageScore() != 4 {
		t.Errorf("Unmarshaled PackageScore mismatch: got %v, expected 4", unmarshaledRecord.GetPackageScore())
	}

	// Test unset (nil) package_score
	unsetIntent := &Intent{}
	if unsetIntent.PackageScore != nil {
		t.Errorf("Expected nil PackageScore on unset Intent, got %v", unsetIntent.PackageScore)
	}
	if unsetIntent.GetPackageScore() != 0 {
		t.Errorf("Expected GetPackageScore() == 0 on unset Intent, got %v", unsetIntent.GetPackageScore())
	}
	dataUnset, err := protov2.Marshal(unsetIntent)
	if err != nil {
		t.Fatalf("Failed to marshal unset Intent: %v", err)
	}
	unmarshaledUnset := &Intent{}
	if err := protov2.Unmarshal(dataUnset, unmarshaledUnset); err != nil {
		t.Fatalf("Failed to unmarshal unset Intent: %v", err)
	}
	if unmarshaledUnset.PackageScore != nil {
		t.Errorf("Expected nil PackageScore on unmarshaled unset Intent, got %v", unmarshaledUnset.PackageScore)
	}
	if unmarshaledUnset.GetPackageScore() != 0 {
		t.Errorf("Expected GetPackageScore() == 0 on unmarshaled unset Intent, got %v", unmarshaledUnset.GetPackageScore())
	}

	// Test score 0 package_score (presence distinct from unset)
	zeroIntent := &Intent{
		PackageScore: protov2.Int32(0),
	}
	if zeroIntent.PackageScore == nil || *zeroIntent.PackageScore != 0 {
		t.Errorf("Expected non-nil PackageScore 0, got %v", zeroIntent.PackageScore)
	}
	if zeroIntent.GetPackageScore() != 0 {
		t.Errorf("Expected GetPackageScore() == 0 on zero Intent, got %v", zeroIntent.GetPackageScore())
	}
	dataZero, err := protov2.Marshal(zeroIntent)
	if err != nil {
		t.Fatalf("Failed to marshal zero Intent: %v", err)
	}
	unmarshaledZero := &Intent{}
	if err := protov2.Unmarshal(dataZero, unmarshaledZero); err != nil {
		t.Fatalf("Failed to unmarshal zero Intent: %v", err)
	}
	if unmarshaledZero.PackageScore == nil || *unmarshaledZero.PackageScore != 0 {
		t.Errorf("Expected unmarshaled PackageScore to be 0, got %v", unmarshaledZero.PackageScore)
	}

	// Test score 3
	intent := &Intent{
		PackageScore: protov2.Int32(3),
	}
	if intent.PackageScore == nil || *intent.PackageScore != 3 {
		t.Errorf("Expected PackageScore 3, got %v", intent.PackageScore)
	}
	if intent.GetPackageScore() != 3 {
		t.Errorf("Expected GetPackageScore() 3, got %v", intent.GetPackageScore())
	}
	dataIntent, err := protov2.Marshal(intent)
	if err != nil {
		t.Fatalf("Failed to marshal Intent: %v", err)
	}
	unmarshaledIntent := &Intent{}
	if err := protov2.Unmarshal(dataIntent, unmarshaledIntent); err != nil {
		t.Fatalf("Failed to unmarshal Intent: %v", err)
	}
	if unmarshaledIntent.PackageScore == nil || *unmarshaledIntent.PackageScore != 3 {
		t.Errorf("Unmarshaled Intent PackageScore mismatch: got %v, expected 3", unmarshaledIntent.PackageScore)
	}

	// Test score -1 (reset)
	sentinelIntent := &Intent{
		PackageScore: protov2.Int32(-1),
	}
	if sentinelIntent.PackageScore == nil || *sentinelIntent.PackageScore != -1 {
		t.Errorf("Expected PackageScore -1, got %v", sentinelIntent.PackageScore)
	}
	if sentinelIntent.GetPackageScore() != -1 {
		t.Errorf("Expected GetPackageScore() -1, got %v", sentinelIntent.GetPackageScore())
	}
	dataSentinel, err := protov2.Marshal(sentinelIntent)
	if err != nil {
		t.Fatalf("Failed to marshal sentinel Intent: %v", err)
	}
	unmarshaledSentinel := &Intent{}
	if err := protov2.Unmarshal(dataSentinel, unmarshaledSentinel); err != nil {
		t.Fatalf("Failed to unmarshal sentinel Intent: %v", err)
	}
	if unmarshaledSentinel.PackageScore == nil || *unmarshaledSentinel.PackageScore != -1 {
		t.Errorf("Expected sentinel PackageScore -1, got %v", unmarshaledSentinel.PackageScore)
	}
}

func TestGetSaleCandidateProto(t *testing.T) {
	candidate := &GetSaleCandidate{
		OrgName: "test-org",
	}
	if candidate.GetOrgName() != "test-org" {
		t.Errorf("Expected OrgName 'test-org', got %v", candidate.GetOrgName())
	}

	req := &GetRecordRequest{
		Request: &GetRecordRequest_GetSaleCandidate{
			GetSaleCandidate: candidate,
		},
	}
	if req.GetGetSaleCandidate() == nil || req.GetGetSaleCandidate().GetOrgName() != "test-org" {
		t.Errorf("Expected GetSaleCandidate with org 'test-org', got %v", req.GetGetSaleCandidate())
	}

	data, err := protov2.Marshal(req)
	if err != nil {
		t.Fatalf("Failed to marshal GetRecordRequest: %v", err)
	}

	unmarshaledReq := &GetRecordRequest{}
	if err := protov2.Unmarshal(data, unmarshaledReq); err != nil {
		t.Fatalf("Failed to unmarshal GetRecordRequest: %v", err)
	}

	if unmarshaledReq.GetGetSaleCandidate() == nil || unmarshaledReq.GetGetSaleCandidate().GetOrgName() != "test-org" {
		t.Errorf("Unmarshaled GetSaleCandidate mismatch: got %v", unmarshaledReq.GetGetSaleCandidate())
	}
}

func TestStoredUserSaleSyncActiveTime(t *testing.T) {
	user := &StoredUser{
		SaleSyncActiveTime: 1234567890,
	}
	if user.GetSaleSyncActiveTime() != 1234567890 {
		t.Errorf("Expected SaleSyncActiveTime to be 1234567890, got %v", user.GetSaleSyncActiveTime())
	}

	data, err := protov2.Marshal(user)
	if err != nil {
		t.Fatalf("Failed to marshal StoredUser: %v", err)
	}

	unmarshaledUser := &StoredUser{}
	if err := protov2.Unmarshal(data, unmarshaledUser); err != nil {
		t.Fatalf("Failed to unmarshal StoredUser: %v", err)
	}

	if unmarshaledUser.GetSaleSyncActiveTime() != 1234567890 {
		t.Errorf("Expected unmarshaled SaleSyncActiveTime to be 1234567890, got %v", unmarshaledUser.GetSaleSyncActiveTime())
	}
}

func TestLocalCacheProto(t *testing.T) {
	// Multiple copies of the same release (distinct instance_ids sharing release_id 5001)
	instCopy1 := &CachedInstance{
		InstanceId:        1001,
		ReleaseId:         5001,
		Artist:            "Miles Davis",
		Title:             "Kind of Blue",
		LastUpdatedTime:   1700000100,
		ResolvedTimestamp: 1700001000,
		InCollection:      true,
	}
	instCopy2 := &CachedInstance{
		InstanceId:        1002,
		ReleaseId:         5001,
		Artist:            "Miles Davis",
		Title:             "Kind of Blue",
		LastUpdatedTime:   1700000200,
		ResolvedTimestamp: 1700001000,
		InCollection:      true,
	}
	// Ad-hoc CLI instance not in synced collection, with display_fallback
	instAdHoc := &CachedInstance{
		InstanceId:        1003,
		ReleaseId:         5002,
		Artist:            "",
		Title:             "",
		LastUpdatedTime:   0,
		ResolvedTimestamp: 1700001100,
		InCollection:      false,
		DisplayFallback:   "Offline Fallback - Context Record",
	}
	// Special characters: " - ", Unicode, and punctuation
	instSpecial := &CachedInstance{
		InstanceId:        1004,
		ReleaseId:         5003,
		Artist:            "Sigur Rós & Friends - Live",
		Title:             "Ágætis byrjun — Deluxe (20th Anniv.) - Disc 1",
		LastUpdatedTime:   1700000300,
		ResolvedTimestamp: 1700001200,
		InCollection:      true,
	}

	relFallback := &CachedRelease{
		ReleaseId:         6001,
		Artist:            "",
		Title:             "",
		ResolvedTimestamp: 1700001300,
		DisplayFallback:   "Target Release Fallback - Shelf A",
	}
	relSpecial := &CachedRelease{
		ReleaseId:         6002,
		Artist:            "Björk - Guest",
		Title:             "Homogenic [LP, Reissue] — \"Special\" - Vol. 2",
		ResolvedTimestamp: 1700001400,
	}

	cache := &LocalCache{
		SchemaVersion:    1,
		LastFullSyncTime: 1700001000,
		Instances: map[int64]*CachedInstance{
			1001: instCopy1,
			1002: instCopy2,
			1003: instAdHoc,
			1004: instSpecial,
		},
		Releases: map[int64]*CachedRelease{
			6001: relFallback,
			6002: relSpecial,
		},
	}

	if cache.GetSchemaVersion() != 1 {
		t.Errorf("Expected SchemaVersion 1, got %d", cache.GetSchemaVersion())
	}
	if cache.GetLastFullSyncTime() != 1700001000 {
		t.Errorf("Expected LastFullSyncTime 1700001000, got %d", cache.GetLastFullSyncTime())
	}
	if got := cache.GetInstances()[1001].GetReleaseId(); got != 5001 {
		t.Errorf("Expected instance 1001 ReleaseId 5001, got %d", got)
	}
	if got := cache.GetInstances()[1002].GetReleaseId(); got != 5001 {
		t.Errorf("Expected instance 1002 ReleaseId 5001, got %d", got)
	}
	if cache.GetInstances()[1003].GetInCollection() {
		t.Errorf("Expected instance 1003 InCollection false")
	}

	data, err := protov2.Marshal(cache)
	if err != nil {
		t.Fatalf("Failed to marshal LocalCache: %v", err)
	}

	unmarshaled := &LocalCache{}
	if err := protov2.Unmarshal(data, unmarshaled); err != nil {
		t.Fatalf("Failed to unmarshal LocalCache: %v", err)
	}

	if !protov2.Equal(cache, unmarshaled) {
		t.Errorf("Unmarshaled LocalCache does not match original.\ngot:  %+v\nwant: %+v", unmarshaled, cache)
	}

	// Spot-check individual fields on unmarshaled entries
	if len(unmarshaled.GetInstances()) != 4 {
		t.Fatalf("Expected 4 instances, got %d", len(unmarshaled.GetInstances()))
	}
	u1 := unmarshaled.GetInstances()[1001]
	u2 := unmarshaled.GetInstances()[1002]
	if u1.GetInstanceId() != 1001 || u2.GetInstanceId() != 1002 || u1.GetReleaseId() != 5001 || u2.GetReleaseId() != 5001 {
		t.Errorf("Multi-copy instance round-trip mismatch: u1=%+v, u2=%+v", u1, u2)
	}
	if !u1.GetInCollection() || u1.GetLastUpdatedTime() != 1700000100 || u1.GetResolvedTimestamp() != 1700001000 {
		t.Errorf("Instance 1001 metadata mismatch: %+v", u1)
	}
	u3 := unmarshaled.GetInstances()[1003]
	if u3.GetInCollection() || u3.GetDisplayFallback() != "Offline Fallback - Context Record" {
		t.Errorf("Ad-hoc instance 1003 mismatch: %+v", u3)
	}
	u4 := unmarshaled.GetInstances()[1004]
	if u4.GetArtist() != "Sigur Rós & Friends - Live" || u4.GetTitle() != "Ágætis byrjun — Deluxe (20th Anniv.) - Disc 1" {
		t.Errorf("Special character instance 1004 mismatch: %+v", u4)
	}

	if len(unmarshaled.GetReleases()) != 2 {
		t.Fatalf("Expected 2 releases, got %d", len(unmarshaled.GetReleases()))
	}
	ur1 := unmarshaled.GetReleases()[6001]
	if ur1.GetReleaseId() != 6001 || ur1.GetResolvedTimestamp() != 1700001300 || ur1.GetDisplayFallback() != "Target Release Fallback - Shelf A" {
		t.Errorf("Release 6001 mismatch: %+v", ur1)
	}
	ur2 := unmarshaled.GetReleases()[6002]
	if ur2.GetArtist() != "Björk - Guest" || ur2.GetTitle() != "Homogenic [LP, Reissue] — \"Special\" - Vol. 2" {
		t.Errorf("Special character release 6002 mismatch: %+v", ur2)
	}

	// Empty-collection state (last_full_sync_time > 0 with empty instances)
	emptyCache := &LocalCache{
		SchemaVersion:    1,
		LastFullSyncTime: 1700002000,
	}
	emptyData, err := protov2.Marshal(emptyCache)
	if err != nil {
		t.Fatalf("Failed to marshal empty LocalCache: %v", err)
	}
	unmarshaledEmpty := &LocalCache{}
	if err := protov2.Unmarshal(emptyData, unmarshaledEmpty); err != nil {
		t.Fatalf("Failed to unmarshal empty LocalCache: %v", err)
	}
	if unmarshaledEmpty.GetSchemaVersion() != 1 {
		t.Errorf("Expected empty cache SchemaVersion 1, got %d", unmarshaledEmpty.GetSchemaVersion())
	}
	if unmarshaledEmpty.GetLastFullSyncTime() != 1700002000 {
		t.Errorf("Expected empty cache LastFullSyncTime 1700002000, got %d", unmarshaledEmpty.GetLastFullSyncTime())
	}
	if len(unmarshaledEmpty.GetInstances()) != 0 {
		t.Errorf("Expected 0 instances in empty cache, got %d", len(unmarshaledEmpty.GetInstances()))
	}
	if len(unmarshaledEmpty.GetReleases()) != 0 {
		t.Errorf("Expected 0 releases in empty cache, got %d", len(unmarshaledEmpty.GetReleases()))
	}
}

func TestPrintMoveLabelAndGroupedIids(t *testing.T) {
	tests := []struct {
		name        string
		label       string
		groupedIids []int64
		iid         int64
		index       int64
	}{
		{
			name:        "mixed casing",
			label:       "Blue Note Records",
			groupedIids: []int64{101, 205, 309},
			iid:         0,
			index:       42,
		},
		{
			name:        "punctuation",
			label:       "Sub Pop Records, Inc. (USA) & Co.",
			groupedIids: []int64{101, 205, 309},
			iid:         0,
			index:       42,
		},
		{
			name:        "non-ASCII characters",
			label:       "Éditions Mego — Café Musique (日本盤)",
			groupedIids: []int64{101, 205, 309},
			iid:         0,
			index:       42,
		},
		{
			name:        "backward-compatible single-record shuffle",
			label:       "",
			groupedIids: nil,
			iid:         555,
			index:       7,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			move := &PrintMove{
				Iid:         tc.iid,
				Index:       tc.index,
				Type:        PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
				Label:       tc.label,
				GroupedIids: tc.groupedIids,
			}

			if move.GetLabel() != tc.label {
				t.Errorf("Expected Label %q, got %q", tc.label, move.GetLabel())
			}
			if move.GetType() != PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE {
				t.Errorf("Expected Type PRINT_MOVE_TYPE_SHUFFLE, got %v", move.GetType())
			}
			if len(move.GetGroupedIids()) != len(tc.groupedIids) {
				t.Fatalf("Expected %d GroupedIids, got %d", len(tc.groupedIids), len(move.GetGroupedIids()))
			}
			for i, want := range tc.groupedIids {
				if move.GetGroupedIids()[i] != want {
					t.Errorf("Expected GroupedIids[%d] == %d, got %d", i, want, move.GetGroupedIids()[i])
				}
			}

			data, err := protov2.Marshal(move)
			if err != nil {
				t.Fatalf("Failed to marshal PrintMove: %v", err)
			}

			unmarshaled := &PrintMove{}
			if err := protov2.Unmarshal(data, unmarshaled); err != nil {
				t.Fatalf("Failed to unmarshal PrintMove: %v", err)
			}

			if unmarshaled.GetType() != PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE {
				t.Errorf("Unmarshaled Type mismatch: expected PRINT_MOVE_TYPE_SHUFFLE, got %v", unmarshaled.GetType())
			}
			if unmarshaled.GetIid() != tc.iid {
				t.Errorf("Unmarshaled Iid mismatch: expected %d, got %d", tc.iid, unmarshaled.GetIid())
			}
			if unmarshaled.GetIndex() != tc.index {
				t.Errorf("Unmarshaled Index mismatch: expected %d, got %d", tc.index, unmarshaled.GetIndex())
			}
			if unmarshaled.GetLabel() != tc.label {
				t.Errorf("Unmarshaled Label mismatch: expected %q, got %q", tc.label, unmarshaled.GetLabel())
			}
			if len(unmarshaled.GetGroupedIids()) != len(tc.groupedIids) {
				t.Fatalf("Unmarshaled GroupedIids length mismatch: expected %d, got %d", len(tc.groupedIids), len(unmarshaled.GetGroupedIids()))
			}
			for i, want := range tc.groupedIids {
				if unmarshaled.GetGroupedIids()[i] != want {
					t.Errorf("Unmarshaled GroupedIids[%d] mismatch: expected %d, got %d", i, want, unmarshaled.GetGroupedIids()[i])
				}
			}
		})
	}
}

