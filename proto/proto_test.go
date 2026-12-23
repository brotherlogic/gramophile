package proto

import (
	"testing"

	protov2 "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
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

func TestLegacyCacheProtosRemoved(t *testing.T) {
	removed := []string{
		"RecordCacheEntry",
		"RecordCache",
		"CachedRecord",
		"CollectionCache",
	}
	for _, name := range removed {
		if msg := File_gramophile_proto.Messages().ByName(protoreflect.Name(name)); msg != nil {
			t.Errorf("Expected legacy protobuf message %q to be removed, but it still exists", name)
		}
	}

	retained := []string{
		"LocalCache",
		"CachedInstance",
		"CachedRelease",
	}
	for _, name := range retained {
		if msg := File_gramophile_proto.Messages().ByName(protoreflect.Name(name)); msg == nil {
			t.Errorf("Expected unified protobuf message %q to exist, but it was not found", name)
		}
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

func TestLocateRecordProtoFields(t *testing.T) {
	t.Run("populated Location round-trip", func(t *testing.T) {
		loc := &Location{
			LocationName: "Main",
			Shelf:        "Shelf A",
			Slot:         2,
			Record:       "Artist - Title",
			SlotIndex:    3,
			SlotTotal:    10,
		}

		if loc.GetSlotIndex() != 3 {
			t.Errorf("Expected SlotIndex 3, got %d", loc.GetSlotIndex())
		}
		if loc.GetSlotTotal() != 10 {
			t.Errorf("Expected SlotTotal 10, got %d", loc.GetSlotTotal())
		}

		data, err := protov2.Marshal(loc)
		if err != nil {
			t.Fatalf("Failed to marshal Location: %v", err)
		}

		unmarshaled := &Location{}
		if err := protov2.Unmarshal(data, unmarshaled); err != nil {
			t.Fatalf("Failed to unmarshal Location: %v", err)
		}

		if !protov2.Equal(loc, unmarshaled) {
			t.Errorf("Unmarshaled Location does not match original.\ngot:  %+v\nwant: %+v", unmarshaled, loc)
		}
		if unmarshaled.GetSlotIndex() != 3 {
			t.Errorf("Expected unmarshaled SlotIndex 3, got %d", unmarshaled.GetSlotIndex())
		}
		if unmarshaled.GetSlotTotal() != 10 {
			t.Errorf("Expected unmarshaled SlotTotal 10, got %d", unmarshaled.GetSlotTotal())
		}
		if unmarshaled.GetLocationName() != "Main" || unmarshaled.GetShelf() != "Shelf A" || unmarshaled.GetSlot() != 2 || unmarshaled.GetRecord() != "Artist - Title" {
			t.Errorf("Legacy Location fields not preserved: %+v", unmarshaled)
		}
	})

	t.Run("omitted Location fields default to zero", func(t *testing.T) {
		legacy := &Location{
			LocationName: "Main",
			Shelf:        "Shelf A",
			Slot:         2,
			Record:       "Artist - Title",
		}

		data, err := protov2.Marshal(legacy)
		if err != nil {
			t.Fatalf("Failed to marshal legacy Location: %v", err)
		}

		unmarshaled := &Location{}
		if err := protov2.Unmarshal(data, unmarshaled); err != nil {
			t.Fatalf("Failed to unmarshal legacy Location: %v", err)
		}

		if unmarshaled.GetSlotIndex() != 0 {
			t.Errorf("Expected default SlotIndex 0, got %d", unmarshaled.GetSlotIndex())
		}
		if unmarshaled.GetSlotTotal() != 0 {
			t.Errorf("Expected default SlotTotal 0, got %d", unmarshaled.GetSlotTotal())
		}
		if unmarshaled.GetLocationName() != "Main" || unmarshaled.GetShelf() != "Shelf A" || unmarshaled.GetSlot() != 2 || unmarshaled.GetRecord() != "Artist - Title" {
			t.Errorf("Legacy Location fields not preserved: %+v", unmarshaled)
		}

		emptyData, err := protov2.Marshal(&Location{})
		if err != nil {
			t.Fatalf("Failed to marshal empty Location: %v", err)
		}
		emptyUnmarshaled := &Location{}
		if err := protov2.Unmarshal(emptyData, emptyUnmarshaled); err != nil {
			t.Fatalf("Failed to unmarshal empty Location: %v", err)
		}
		if emptyUnmarshaled.GetSlotIndex() != 0 || emptyUnmarshaled.GetSlotTotal() != 0 {
			t.Errorf("Expected empty Location SlotIndex/SlotTotal to be 0, got %d/%d", emptyUnmarshaled.GetSlotIndex(), emptyUnmarshaled.GetSlotTotal())
		}
	})

	t.Run("populated LocateRecordRequest round-trip", func(t *testing.T) {
		req := &LocateRecordRequest{
			ReleaseId:  12345,
			InstanceId: 67890,
		}

		if req.GetReleaseId() != 12345 {
			t.Errorf("Expected ReleaseId 12345, got %d", req.GetReleaseId())
		}
		if req.GetInstanceId() != 67890 {
			t.Errorf("Expected InstanceId 67890, got %d", req.GetInstanceId())
		}

		data, err := protov2.Marshal(req)
		if err != nil {
			t.Fatalf("Failed to marshal LocateRecordRequest: %v", err)
		}

		unmarshaled := &LocateRecordRequest{}
		if err := protov2.Unmarshal(data, unmarshaled); err != nil {
			t.Fatalf("Failed to unmarshal LocateRecordRequest: %v", err)
		}

		if !protov2.Equal(req, unmarshaled) {
			t.Errorf("Unmarshaled LocateRecordRequest does not match original.\ngot:  %+v\nwant: %+v", unmarshaled, req)
		}
		if unmarshaled.GetReleaseId() != 12345 || unmarshaled.GetInstanceId() != 67890 {
			t.Errorf("Expected ReleaseId 12345 and InstanceId 67890, got %d and %d", unmarshaled.GetReleaseId(), unmarshaled.GetInstanceId())
		}
	})

	t.Run("omitted LocateRecordRequest instance_id defaults to zero", func(t *testing.T) {
		legacy := &LocateRecordRequest{
			ReleaseId: 12345,
		}

		data, err := protov2.Marshal(legacy)
		if err != nil {
			t.Fatalf("Failed to marshal legacy LocateRecordRequest: %v", err)
		}

		unmarshaled := &LocateRecordRequest{}
		if err := protov2.Unmarshal(data, unmarshaled); err != nil {
			t.Fatalf("Failed to unmarshal legacy LocateRecordRequest: %v", err)
		}

		if unmarshaled.GetReleaseId() != 12345 {
			t.Errorf("Expected ReleaseId 12345, got %d", unmarshaled.GetReleaseId())
		}
		if unmarshaled.GetInstanceId() != 0 {
			t.Errorf("Expected default InstanceId 0, got %d", unmarshaled.GetInstanceId())
		}

		emptyData, err := protov2.Marshal(&LocateRecordRequest{})
		if err != nil {
			t.Fatalf("Failed to marshal empty LocateRecordRequest: %v", err)
		}
		emptyUnmarshaled := &LocateRecordRequest{}
		if err := protov2.Unmarshal(emptyData, emptyUnmarshaled); err != nil {
			t.Fatalf("Failed to unmarshal empty LocateRecordRequest: %v", err)
		}
		if emptyUnmarshaled.GetReleaseId() != 0 || emptyUnmarshaled.GetInstanceId() != 0 {
			t.Errorf("Expected empty LocateRecordRequest ReleaseId/InstanceId to be 0, got %d/%d", emptyUnmarshaled.GetReleaseId(), emptyUnmarshaled.GetInstanceId())
		}
	})

	t.Run("schema field numbers and kinds", func(t *testing.T) {
		locFields := (&Location{}).ProtoReflect().Descriptor().Fields()
		if f := locFields.ByNumber(7); f == nil || f.Name() != "slot_index" || f.Kind() != protoreflect.Int32Kind {
			t.Errorf("Expected Location field 7 to be int32 slot_index, got %v", f)
		}
		if f := locFields.ByNumber(8); f == nil || f.Name() != "slot_total" || f.Kind() != protoreflect.Int32Kind {
			t.Errorf("Expected Location field 8 to be int32 slot_total, got %v", f)
		}

		reqFields := (&LocateRecordRequest{}).ProtoReflect().Descriptor().Fields()
		if f := reqFields.ByNumber(2); f == nil || f.Name() != "instance_id" || f.Kind() != protoreflect.Int64Kind {
			t.Errorf("Expected LocateRecordRequest field 2 to be int64 instance_id, got %v", f)
		}
	})
}

