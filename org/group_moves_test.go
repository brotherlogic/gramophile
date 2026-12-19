package org

import (
	"slices"
	"testing"

	pbd "github.com/brotherlogic/discogs/proto"
	pb "github.com/brotherlogic/gramophile/proto"
)

func makeLabelRecord(iid int64, folder int32, labels ...*pbd.Label) *pb.Record {
	return &pb.Record{
		Release: &pbd.Release{
			InstanceId: iid,
			FolderId:   folder,
			Labels:     labels,
		},
	}
}

func makeGroupedOrg(foldersets ...*pb.FolderSet) *pb.Organisation {
	return &pb.Organisation{
		Name:       "Main",
		Grouping:   &pb.Grouping{Type: pb.GroupingType_GROUPING_GROUP},
		Foldersets: foldersets,
	}
}

func labelCatnoFS(index, folder int32) *pb.FolderSet {
	return &pb.FolderSet{
		Name:   "Labels",
		Index:  index,
		Folder: folder,
		Sort:   pb.Sort_LABEL_CATNO,
	}
}

func TestGroupAndOrderMoves_FullLabelGroupCollapse(t *testing.T) {
	o := makeGroupedOrg(labelCatnoFS(0, 10))
	records := map[int64]*pb.Record{
		1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Other Before"}),
		2: makeLabelRecord(2, 10, &pbd.Label{Id: 2, Name: "Blue Note"}),
		3: makeLabelRecord(3, 10, &pbd.Label{Id: 2, Name: "Blue Note"}),
		4: makeLabelRecord(4, 10, &pbd.Label{Id: 2, Name: "Blue Note"}),
		5: makeLabelRecord(5, 10, &pbd.Label{Id: 3, Name: "Other After"}),
		6: makeLabelRecord(6, 10, &pbd.Label{Id: 4, Name: "Dest Before"}),
		7: makeLabelRecord(7, 10, &pbd.Label{Id: 5, Name: "Dest After"}),
	}

	// Intentionally set Placement.Index to non-slice-index values (100+)
	// to verify StartFirstIdx/StartLastIdx/EndFirstIdx/EndLastIdx are 0-based slice indices.
	startSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{
			{Iid: 1, Space: "S1", Unit: 1, Index: 100}, // slice idx 0
			{Iid: 4, Space: "S1", Unit: 1, Index: 101}, // slice idx 1
			{Iid: 2, Space: "S1", Unit: 1, Index: 102}, // slice idx 2
			{Iid: 3, Space: "S1", Unit: 1, Index: 103}, // slice idx 3
			{Iid: 5, Space: "S1", Unit: 1, Index: 104}, // slice idx 4
			{Iid: 6, Space: "S1", Unit: 2, Index: 105}, // slice idx 5
			{Iid: 7, Space: "S1", Unit: 2, Index: 106}, // slice idx 6
		},
	}
	endSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{
			{Iid: 1, Space: "S1", Unit: 1, Index: 200}, // slice idx 0
			{Iid: 5, Space: "S1", Unit: 1, Index: 201}, // slice idx 1
			{Iid: 6, Space: "S1", Unit: 2, Index: 202}, // slice idx 2
			{Iid: 2, Space: "S1", Unit: 2, Index: 203}, // slice idx 3
			{Iid: 3, Space: "S1", Unit: 2, Index: 204}, // slice idx 4
			{Iid: 4, Space: "S1", Unit: 2, Index: 205}, // slice idx 5
			{Iid: 7, Space: "S1", Unit: 2, Index: 206}, // slice idx 6
		},
	}

	rawMoves := ComputeSlotMoves(startSnap, endSnap)
	got := GroupAndOrderMoves(o, nil, startSnap, endSnap, rawMoves, 999, 10, 10, records)
	if len(got) != 1 {
		t.Fatalf("expected 1 grouped LogicalMove, got %d: %+v", len(got), got)
	}

	lm := got[0]
	if !lm.IsGroup {
		t.Fatalf("expected IsGroup=true, got false: %+v", lm)
	}
	if lm.Move != nil {
		t.Errorf("expected Move=nil for grouped move, got %+v", lm.Move)
	}
	if lm.Label != "Blue Note" {
		t.Errorf("expected Label=%q, got %q", "Blue Note", lm.Label)
	}
	wantIids := []int64{4, 2, 3} // startSnap order
	if !slices.Equal(lm.Iids, wantIids) {
		t.Errorf("expected Iids=%v (startSnap order), got %v", wantIids, lm.Iids)
	}
	if lm.StartSlot != (SlotKey{Space: "S1", Unit: 1}) {
		t.Errorf("expected StartSlot={S1, 1}, got %+v", lm.StartSlot)
	}
	if lm.EndSlot != (SlotKey{Space: "S1", Unit: 2}) {
		t.Errorf("expected EndSlot={S1, 2}, got %+v", lm.EndSlot)
	}
	if lm.StartFirstIdx != 1 || lm.StartLastIdx != 3 {
		t.Errorf("expected StartFirstIdx=1, StartLastIdx=3; got %d..%d", lm.StartFirstIdx, lm.StartLastIdx)
	}
	if lm.EndFirstIdx != 3 || lm.EndLastIdx != 5 {
		t.Errorf("expected EndFirstIdx=3, EndLastIdx=5; got %d..%d", lm.EndFirstIdx, lm.EndLastIdx)
	}
}

func TestGroupAndOrderMoves_SingleRecordRemainsIndividual(t *testing.T) {
	o := makeGroupedOrg(labelCatnoFS(0, 10))
	records := map[int64]*pb.Record{
		1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Solo Label"}),
	}
	startSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{{Iid: 1, Space: "S1", Unit: 1}},
	}
	endSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{{Iid: 1, Space: "S1", Unit: 2}},
	}

	got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, records)
	if len(got) != 1 {
		t.Fatalf("expected 1 LogicalMove, got %d", len(got))
	}
	if got[0].IsGroup {
		t.Errorf("expected single-record label to remain individual, got group: %+v", got[0])
	}
	if got[0].Move == nil || got[0].Move.GetStart().GetIid() != 1 {
		t.Errorf("expected Move for iid 1, got %+v", got[0].Move)
	}
}

func TestGroupAndOrderMoves_SplitAndOversizedLabelRemainsIndividual(t *testing.T) {
	o := makeGroupedOrg(labelCatnoFS(0, 10))
	records := map[int64]*pb.Record{
		1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Huge Label"}),
		2: makeLabelRecord(2, 10, &pbd.Label{Id: 1, Name: "Huge Label"}),
		3: makeLabelRecord(3, 10, &pbd.Label{Id: 1, Name: "Huge Label"}),
	}

	t.Run("subset moves while one stays", func(t *testing.T) {
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},
				{Iid: 2, Space: "S1", Unit: 1},
				{Iid: 3, Space: "S1", Unit: 1},
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1}, // stays put
				{Iid: 2, Space: "S1", Unit: 2},
				{Iid: 3, Space: "S1", Unit: 2},
			},
		}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, records)
		if len(got) != 2 {
			t.Fatalf("expected 2 individual moves, got %d", len(got))
		}
		for _, lm := range got {
			if lm.IsGroup {
				t.Errorf("expected subset move to remain individual, got group: %+v", lm)
			}
		}
	})

	t.Run("different destination slots", func(t *testing.T) {
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},
				{Iid: 2, Space: "S1", Unit: 1},
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 2},
				{Iid: 2, Space: "S1", Unit: 3},
			},
		}
		subRecords := map[int64]*pb.Record{1: records[1], 2: records[2]}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, subRecords)
		if len(got) != 2 {
			t.Fatalf("expected 2 individual moves, got %d", len(got))
		}
		for _, lm := range got {
			if lm.IsGroup {
				t.Errorf("expected split destination moves to remain individual, got group: %+v", lm)
			}
		}
	})

	t.Run("different origin slots", func(t *testing.T) {
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},
				{Iid: 2, Space: "S1", Unit: 2},
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 3},
				{Iid: 2, Space: "S1", Unit: 3},
			},
		}
		subRecords := map[int64]*pb.Record{1: records[1], 2: records[2]}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, subRecords)
		if len(got) != 2 {
			t.Fatalf("expected 2 individual moves, got %d", len(got))
		}
		for _, lm := range got {
			if lm.IsGroup {
				t.Errorf("expected split origin moves to remain individual, got group: %+v", lm)
			}
		}
	})
}

func TestGroupAndOrderMoves_PreconditionsAndFolderSetScoping(t *testing.T) {
	records := map[int64]*pb.Record{
		1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Warp"}),
		2: makeLabelRecord(2, 10, &pbd.Label{Id: 1, Name: "Warp"}),
	}
	startSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{
			{Iid: 1, Space: "S1", Unit: 1},
			{Iid: 2, Space: "S1", Unit: 1},
		},
	}
	endSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{
			{Iid: 1, Space: "S1", Unit: 2},
			{Iid: 2, Space: "S1", Unit: 2},
		},
	}
	rawMoves := ComputeSlotMoves(startSnap, endSnap)

	t.Run("nil org", func(t *testing.T) {
		got := GroupAndOrderMoves(nil, nil, startSnap, endSnap, rawMoves, 999, 10, 10, records)
		if len(got) != 2 || got[0].IsGroup || got[1].IsGroup {
			t.Fatalf("expected 2 individual moves for nil org, got %+v", got)
		}
	})

	t.Run("non-grouped org", func(t *testing.T) {
		o := &pb.Organisation{
			Name:       "Ungrouped",
			Grouping:   &pb.Grouping{Type: pb.GroupingType_GROUPING_NO_GROUPING},
			Foldersets: []*pb.FolderSet{labelCatnoFS(0, 10)},
		}
		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, rawMoves, 999, 10, 10, records)
		if len(got) != 2 || got[0].IsGroup || got[1].IsGroup {
			t.Fatalf("expected 2 individual moves for GROUPING_NO_GROUPING, got %+v", got)
		}
	})

	t.Run("non-LABEL_CATNO folderset", func(t *testing.T) {
		o := makeGroupedOrg(&pb.FolderSet{
			Name:   "Artists",
			Index:  0,
			Folder: 10,
			Sort:   pb.Sort_ARTIST_YEAR,
		})
		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, rawMoves, 999, 10, 10, records)
		if len(got) != 2 || got[0].IsGroup || got[1].IsGroup {
			t.Fatalf("expected 2 individual moves for Sort_ARTIST_YEAR, got %+v", got)
		}
	})

	t.Run("separate folderset indices scoped independently", func(t *testing.T) {
		o := makeGroupedOrg(labelCatnoFS(0, 10), labelCatnoFS(1, 20))
		recs := map[int64]*pb.Record{
			1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Warp"}),
			2: makeLabelRecord(2, 10, &pbd.Label{Id: 1, Name: "Warp"}),
			3: makeLabelRecord(3, 20, &pbd.Label{Id: 1, Name: "Warp"}), // different folderset index, stays put
		}
		ss := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},
				{Iid: 2, Space: "S1", Unit: 1},
				{Iid: 3, Space: "S2", Unit: 1},
			},
		}
		es := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 2},
				{Iid: 2, Space: "S1", Unit: 2},
				{Iid: 3, Space: "S2", Unit: 1},
			},
		}
		got := GroupAndOrderMoves(o, nil, ss, es, ComputeSlotMoves(ss, es), 999, 10, 10, recs)
		if len(got) != 1 || !got[0].IsGroup || !slices.Equal(got[0].Iids, []int64{1, 2}) {
			t.Fatalf("expected folderset 0 Warp group to collapse independently, got %+v", got)
		}
	})

	t.Run("multiple folders sharing folderset index share groupKey", func(t *testing.T) {
		o := makeGroupedOrg(labelCatnoFS(0, 10), labelCatnoFS(0, 11))
		recs := map[int64]*pb.Record{
			1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Warp"}),
			2: makeLabelRecord(2, 11, &pbd.Label{Id: 1, Name: "Warp"}),
		}
		ss := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},
				{Iid: 2, Space: "S1", Unit: 1},
			},
		}
		es := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 2},
				{Iid: 2, Space: "S1", Unit: 2},
			},
		}
		got := GroupAndOrderMoves(o, nil, ss, es, ComputeSlotMoves(ss, es), 999, 10, 10, recs)
		if len(got) != 1 || !got[0].IsGroup || !slices.Equal(got[0].Iids, []int64{1, 2}) {
			t.Fatalf("expected shared folderset index folders to group, got %+v", got)
		}
	})
}

func TestGroupAndOrderMoves_UnlabeledNeverGrouped(t *testing.T) {
	o := makeGroupedOrg(labelCatnoFS(0, 10))
	records := map[int64]*pb.Record{
		1: makeLabelRecord(1, 10),
		2: makeLabelRecord(2, 10),
	}
	startSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{
			{Iid: 1, Space: "S1", Unit: 1},
			{Iid: 2, Space: "S1", Unit: 1},
		},
	}
	endSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{
			{Iid: 1, Space: "S1", Unit: 2},
			{Iid: 2, Space: "S1", Unit: 2},
		},
	}

	got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, records)
	if len(got) != 2 {
		t.Fatalf("expected 2 individual moves for unlabeled records, got %d", len(got))
	}
	for _, lm := range got {
		if lm.IsGroup {
			t.Errorf("expected unlabeled records never to be grouped, got %+v", lm)
		}
	}
}

func TestGroupAndOrderMoves_PrimaryAdditionAndRemoval(t *testing.T) {
	t.Run("addition from another folderset (same-org move, 2+ existing shuffle)", func(t *testing.T) {
		o := makeGroupedOrg(labelCatnoFS(0, 10), &pb.FolderSet{Name: "Unsorted", Index: 1, Folder: 20, Sort: pb.Sort_ARTIST_YEAR})
		// ProcessSetFolder already updated primaryIid=100's FolderId to primaryNewFolder (10).
		records := map[int64]*pb.Record{
			1:   makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Alpha"}),
			2:   makeLabelRecord(2, 10, &pbd.Label{Id: 2, Name: "ECM"}),
			3:   makeLabelRecord(3, 10, &pbd.Label{Id: 2, Name: "ECM"}),
			4:   makeLabelRecord(4, 10, &pbd.Label{Id: 3, Name: "Zed"}),
			100: makeLabelRecord(100, 10, &pbd.Label{Id: 2, Name: "ECM"}), // mutated to newFolder=10
		}
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},   // idx 0
				{Iid: 2, Space: "S1", Unit: 1},   // idx 1
				{Iid: 3, Space: "S1", Unit: 1},   // idx 2
				{Iid: 4, Space: "S1", Unit: 2},   // idx 3
				{Iid: 100, Space: "S1", Unit: 3}, // idx 4 (was in folder 20 via primaryOldFolder)
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},   // idx 0
				{Iid: 100, Space: "S1", Unit: 2}, // idx 1 (primary inserted before 2, 3)
				{Iid: 2, Space: "S1", Unit: 2},   // idx 2
				{Iid: 3, Space: "S1", Unit: 2},   // idx 3
				{Iid: 4, Space: "S1", Unit: 2},   // idx 4
			},
		}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 100, 20, 10, records)
		if len(got) != 2 {
			t.Fatalf("expected 2 logical moves (primary + ECM group), got %d: %+v", len(got), got)
		}

		var grp, prim *LogicalMove
		for _, lm := range got {
			if lm.IsGroup {
				grp = lm
			} else {
				prim = lm
			}
		}
		if grp == nil || prim == nil {
			t.Fatalf("expected 1 group and 1 individual primary move, got %+v", got)
		}
		if prim.Move.GetStart().GetIid() != 100 {
			t.Errorf("expected individual move for primary iid 100, got %d", prim.Move.GetStart().GetIid())
		}
		if !slices.Equal(grp.Iids, []int64{2, 3}) {
			t.Errorf("expected group Iids=[2 3] (excluding primary 100), got %v", grp.Iids)
		}
		if grp.StartFirstIdx != 1 || grp.StartLastIdx != 2 {
			t.Errorf("expected Start bounds 1..2, got %d..%d", grp.StartFirstIdx, grp.StartLastIdx)
		}
		// End bounds MUST include primary 100 at idx 1!
		if grp.EndFirstIdx != 1 || grp.EndLastIdx != 3 {
			t.Errorf("expected End bounds 1..3 (including primary 100 at idx 1), got %d..%d", grp.EndFirstIdx, grp.EndLastIdx)
		}
	})

	t.Run("removal to another folderset (2+ remaining shuffle)", func(t *testing.T) {
		o := makeGroupedOrg(labelCatnoFS(0, 10), &pb.FolderSet{Name: "Unsorted", Index: 1, Folder: 20, Sort: pb.Sort_ARTIST_YEAR})
		// ProcessSetFolder already updated primaryIid=100's FolderId to primaryNewFolder (20).
		records := map[int64]*pb.Record{
			1:   makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Alpha"}),
			2:   makeLabelRecord(2, 10, &pbd.Label{Id: 2, Name: "ECM"}),
			3:   makeLabelRecord(3, 10, &pbd.Label{Id: 2, Name: "ECM"}),
			4:   makeLabelRecord(4, 10, &pbd.Label{Id: 3, Name: "Zed"}),
			100: makeLabelRecord(100, 20, &pbd.Label{Id: 2, Name: "ECM"}), // mutated to newFolder=20
		}
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},   // idx 0
				{Iid: 2, Space: "S1", Unit: 2},   // idx 1
				{Iid: 100, Space: "S1", Unit: 2}, // idx 2 (in folder 10 via primaryOldFolder)
				{Iid: 3, Space: "S1", Unit: 2},   // idx 3
				{Iid: 4, Space: "S1", Unit: 2},   // idx 4
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},   // idx 0
				{Iid: 2, Space: "S1", Unit: 1},   // idx 1
				{Iid: 3, Space: "S1", Unit: 1},   // idx 2
				{Iid: 4, Space: "S1", Unit: 2},   // idx 3
				{Iid: 100, Space: "S1", Unit: 3}, // idx 4 (now in folder 20)
			},
		}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 100, 10, 20, records)
		if len(got) != 2 {
			t.Fatalf("expected 2 logical moves (primary + ECM group), got %d: %+v", len(got), got)
		}

		var grp *LogicalMove
		for _, lm := range got {
			if lm.IsGroup {
				grp = lm
			}
		}
		if grp == nil {
			t.Fatalf("expected ECM group move, got %+v", got)
		}
		if !slices.Equal(grp.Iids, []int64{2, 3}) {
			t.Errorf("expected group Iids=[2 3], got %v", grp.Iids)
		}
		// Start bounds MUST include primary 100 at idx 2!
		if grp.StartFirstIdx != 1 || grp.StartLastIdx != 3 {
			t.Errorf("expected Start bounds 1..3 (including primary 100 at idx 2), got %d..%d", grp.StartFirstIdx, grp.StartLastIdx)
		}
		if grp.EndFirstIdx != 1 || grp.EndLastIdx != 2 {
			t.Errorf("expected End bounds 1..2, got %d..%d", grp.EndFirstIdx, grp.EndLastIdx)
		}
	})

	t.Run("removal leaving only 1 record stays individual", func(t *testing.T) {
		o := makeGroupedOrg(labelCatnoFS(0, 10), &pb.FolderSet{Name: "Unsorted", Index: 1, Folder: 20, Sort: pb.Sort_ARTIST_YEAR})
		records := map[int64]*pb.Record{
			2:   makeLabelRecord(2, 10, &pbd.Label{Id: 2, Name: "ECM"}),
			100: makeLabelRecord(100, 20, &pbd.Label{Id: 2, Name: "ECM"}),
		}
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 2, Space: "S1", Unit: 2},
				{Iid: 100, Space: "S1", Unit: 2},
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 2, Space: "S1", Unit: 1},
				{Iid: 100, Space: "S1", Unit: 3},
			},
		}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 100, 10, 20, records)
		if len(got) != 2 {
			t.Fatalf("expected 2 individual moves, got %d", len(got))
		}
		for _, lm := range got {
			if lm.IsGroup {
				t.Errorf("expected 1 remaining record to stay individual, got group: %+v", lm)
			}
		}
	})
}

func TestGroupAndOrderMoves_TopologicalOrderingAndCycles(t *testing.T) {
	o := makeGroupedOrg(labelCatnoFS(0, 10))

	t.Run("cascade across multiple label groups", func(t *testing.T) {
		records := map[int64]*pb.Record{
			1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Label A"}),
			2: makeLabelRecord(2, 10, &pbd.Label{Id: 1, Name: "Label A"}),
			3: makeLabelRecord(3, 10, &pbd.Label{Id: 2, Name: "Label B"}),
			4: makeLabelRecord(4, 10, &pbd.Label{Id: 2, Name: "Label B"}),
		}
		// Label A: S1:1 -> S1:2, Label B: S1:2 -> S1:3
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},
				{Iid: 2, Space: "S1", Unit: 1},
				{Iid: 3, Space: "S1", Unit: 2},
				{Iid: 4, Space: "S1", Unit: 2},
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 2},
				{Iid: 2, Space: "S1", Unit: 2},
				{Iid: 3, Space: "S1", Unit: 3},
				{Iid: 4, Space: "S1", Unit: 3},
			},
		}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, records)
		if len(got) != 2 {
			t.Fatalf("expected 2 grouped moves, got %d", len(got))
		}
		// Label B (2->3) must precede Label A (1->2)
		if got[0].Label != "Label B" || got[1].Label != "Label A" {
			t.Errorf("expected order [Label B, Label A], got [%s, %s]", got[0].Label, got[1].Label)
		}
	})

	t.Run("mixed primary and grouped cascade", func(t *testing.T) {
		records := map[int64]*pb.Record{
			1:   makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Label A"}),
			2:   makeLabelRecord(2, 10, &pbd.Label{Id: 1, Name: "Label A"}),
			100: makeLabelRecord(100, 10, &pbd.Label{Id: 2, Name: "Primary Label"}),
		}
		// Primary 100: S1:1 -> S1:2, Label A: S1:2 -> S1:3
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 100, Space: "S1", Unit: 1},
				{Iid: 1, Space: "S1", Unit: 2},
				{Iid: 2, Space: "S1", Unit: 2},
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 100, Space: "S1", Unit: 2},
				{Iid: 1, Space: "S1", Unit: 3},
				{Iid: 2, Space: "S1", Unit: 3},
			},
		}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 100, 10, 10, records)
		if len(got) != 2 {
			t.Fatalf("expected 2 logical moves, got %d", len(got))
		}
		if !got[0].IsGroup || got[0].Label != "Label A" {
			t.Errorf("expected Label A (2->3) first, got %+v", got[0])
		}
		if got[1].IsGroup || got[1].Move.GetStart().GetIid() != 100 {
			t.Errorf("expected primary move (1->2) second, got %+v", got[1])
		}
	})

	t.Run("independent groups tie-break by StartSlot.Unit ascending", func(t *testing.T) {
		records := map[int64]*pb.Record{
			1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "Late"}),
			2: makeLabelRecord(2, 10, &pbd.Label{Id: 1, Name: "Late"}),
			3: makeLabelRecord(3, 10, &pbd.Label{Id: 2, Name: "Early"}),
			4: makeLabelRecord(4, 10, &pbd.Label{Id: 2, Name: "Early"}),
		}
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 5},
				{Iid: 2, Space: "S1", Unit: 5},
				{Iid: 3, Space: "S1", Unit: 1},
				{Iid: 4, Space: "S1", Unit: 1},
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 6},
				{Iid: 2, Space: "S1", Unit: 6},
				{Iid: 3, Space: "S1", Unit: 2},
				{Iid: 4, Space: "S1", Unit: 2},
			},
		}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, records)
		if len(got) != 2 {
			t.Fatalf("expected 2 grouped moves, got %d", len(got))
		}
		if got[0].Label != "Early" || got[1].Label != "Late" {
			t.Errorf("expected order [Early, Late], got [%s, %s]", got[0].Label, got[1].Label)
		}
	})

	t.Run("cycle fallback sorts by StartSlot.Unit ascending", func(t *testing.T) {
		records := map[int64]*pb.Record{
			1: makeLabelRecord(1, 10, &pbd.Label{Id: 1, Name: "TwoToOne"}),
			2: makeLabelRecord(2, 10, &pbd.Label{Id: 1, Name: "TwoToOne"}),
			3: makeLabelRecord(3, 10, &pbd.Label{Id: 2, Name: "OneToTwo"}),
			4: makeLabelRecord(4, 10, &pbd.Label{Id: 2, Name: "OneToTwo"}),
		}
		startSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 2},
				{Iid: 2, Space: "S1", Unit: 2},
				{Iid: 3, Space: "S1", Unit: 1},
				{Iid: 4, Space: "S1", Unit: 1},
			},
		}
		endSnap := &pb.OrganisationSnapshot{
			Placements: []*pb.Placement{
				{Iid: 1, Space: "S1", Unit: 1},
				{Iid: 2, Space: "S1", Unit: 1},
				{Iid: 3, Space: "S1", Unit: 2},
				{Iid: 4, Space: "S1", Unit: 2},
			},
		}

		got := GroupAndOrderMoves(o, nil, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, records)
		if len(got) != 2 {
			t.Fatalf("expected 2 grouped moves, got %d", len(got))
		}
		if got[0].Label != "OneToTwo" || got[1].Label != "TwoToOne" {
			t.Errorf("expected cycle order [OneToTwo, TwoToOne], got [%s, %s]", got[0].Label, got[1].Label)
		}
	})
}

func TestGroupAndOrderMoves_MultiLabelRankingAndOriginalCasing(t *testing.T) {
	o := makeGroupedOrg(labelCatnoFS(0, 10))
	orgCfg := &pb.OrganisationConfig{
		LabelRanking: []*pb.LabelWeight{
			{LabelId: 20, Weight: 0.9},
		},
	}

	records := map[int64]*pb.Record{
		// Both records resolve to label id 20 ("Sub Pop! — Café" / "sub pop! — café") via weight override over alphabetical "Aardvark".
		1: makeLabelRecord(1, 10,
			&pbd.Label{Id: 10, Name: "Aardvark"},
			&pbd.Label{Id: 20, Name: "Sub Pop! — Café"},
		),
		2: makeLabelRecord(2, 10,
			&pbd.Label{Id: 10, Name: "Aardvark"},
			&pbd.Label{Id: 20, Name: "sub pop! — café"},
		),
	}

	startSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{
			{Iid: 1, Space: "S1", Unit: 1},
			{Iid: 2, Space: "S1", Unit: 1},
		},
	}
	endSnap := &pb.OrganisationSnapshot{
		Placements: []*pb.Placement{
			{Iid: 1, Space: "S1", Unit: 2},
			{Iid: 2, Space: "S1", Unit: 2},
		},
	}

	got := GroupAndOrderMoves(o, orgCfg, startSnap, endSnap, ComputeSlotMoves(startSnap, endSnap), 999, 10, 10, records)
	if len(got) != 1 || !got[0].IsGroup {
		t.Fatalf("expected 1 grouped move following LabelRanking, got %+v", got)
	}
	if got[0].Label != "Sub Pop! — Café" {
		t.Errorf("expected first-seen original-cased label %q, got %q", "Sub Pop! — Café", got[0].Label)
	}
	if !slices.Equal(got[0].Iids, []int64{1, 2}) {
		t.Errorf("expected Iids=[1 2], got %v", got[0].Iids)
	}
}
