package org

import (
	"strings"

	pb "github.com/brotherlogic/gramophile/proto"
)

// SlotKey uniquely identifies a physical slot by shelf name (Space) and slot number (Unit).
type SlotKey struct {
	Space string
	Unit  int32
}

// LogicalMove represents either a single record move or a collapsed full-label shuffle group.
type LogicalMove struct {
	IsGroup       bool
	Move          *pb.Move // set when !IsGroup
	Label         string   // original-cased label name when IsGroup
	Iids          []int64  // ordered by startSnap index when IsGroup
	StartSlot     SlotKey
	EndSlot       SlotKey
	StartFirstIdx int32 // min placement slice index of full label block in startSnap
	StartLastIdx  int32 // max placement slice index of full label block in startSnap
	EndFirstIdx   int32 // min placement slice index of full label block in endSnap
	EndLastIdx    int32 // max placement slice index of full label block in endSnap
}

type groupKey struct {
	foldersetIndex  int32
	normalizedLabel string
}

type groupInfo struct {
	label          string
	startNonPrim   map[int64]SlotKey
	endNonPrim     map[int64]SlotKey
	startOrderIids []int64
	hasStartBounds bool
	startFirstIdx  int32
	startLastIdx   int32
	hasEndBounds   bool
	endFirstIdx    int32
	endLastIdx     int32
}

func wrapIndividualMove(m *pb.Move) *LogicalMove {
	lm := &LogicalMove{
		IsGroup: false,
		Move:    m,
	}
	if s := m.GetStart(); s != nil {
		lm.StartSlot = SlotKey{Space: s.GetSpace(), Unit: s.GetUnit()}
	}
	if e := m.GetEnd(); e != nil {
		lm.EndSlot = SlotKey{Space: e.GetSpace(), Unit: e.GetUnit()}
	}
	return lm
}

func wrapOrderedMoves(rawMoves []*pb.Move) []*LogicalMove {
	ordered := OrderSlotMoves(rawMoves)
	res := make([]*LogicalMove, 0, len(ordered))
	for _, m := range ordered {
		res = append(res, wrapIndividualMove(m))
	}
	return res
}

// GroupAndOrderMoves collapses eligible full-label shuffle moves into LogicalMove groups
// with exact origin/destination placement slice index bounds before running Kahn's
// topological slot-dependency ordering.
func GroupAndOrderMoves(
	o *pb.Organisation,
	orgCfg *pb.OrganisationConfig,
	startSnap, endSnap *pb.OrganisationSnapshot,
	rawMoves []*pb.Move,
	primaryIid int64,
	primaryOldFolder, primaryNewFolder int32,
	records map[int64]*pb.Record,
) []*LogicalMove {
	if o == nil || o.GetGrouping().GetType() != pb.GroupingType_GROUPING_GROUP || startSnap == nil || endSnap == nil || len(rawMoves) == 0 {
		return wrapOrderedMoves(rawMoves)
	}

	folderToFS := make(map[int32]*pb.FolderSet, len(o.GetFoldersets()))
	for _, fs := range o.GetFoldersets() {
		if fs != nil {
			folderToFS[fs.GetFolder()] = fs
		}
	}

	labelRanking := orgCfg.GetLabelRanking()
	groups := make(map[groupKey]*groupInfo)

	getOrCreate := func(gk groupKey) *groupInfo {
		gi, ok := groups[gk]
		if !ok {
			gi = &groupInfo{
				startNonPrim: make(map[int64]SlotKey),
				endNonPrim:   make(map[int64]SlotKey),
			}
			groups[gk] = gi
		}
		return gi
	}

	resolveGroupKey := func(iid int64, isStart bool) (groupKey, string, bool) {
		rec, ok := records[iid]
		if !ok || rec == nil {
			return groupKey{}, "", false
		}
		folderID := rec.GetRelease().GetFolderId()
		if iid == primaryIid {
			if isStart {
				folderID = primaryOldFolder
			} else {
				folderID = primaryNewFolder
			}
		}
		fs := folderToFS[folderID]
		if fs == nil || fs.GetSort() != pb.Sort_LABEL_CATNO {
			return groupKey{}, "", false
		}
		rawLabel := ResolvePrimaryLabel(rec, labelRanking)
		if rawLabel == "" {
			return groupKey{}, "", false
		}
		return groupKey{
			foldersetIndex:  fs.GetIndex(),
			normalizedLabel: strings.ToLower(rawLabel),
		}, rawLabel, true
	}

	for idx, p := range startSnap.GetPlacements() {
		if p == nil {
			continue
		}
		iid := p.GetIid()
		gk, rawLabel, ok := resolveGroupKey(iid, true)
		if !ok {
			continue
		}
		gi := getOrCreate(gk)
		pos := int32(idx)
		if !gi.hasStartBounds {
			gi.hasStartBounds = true
			gi.startFirstIdx = pos
			gi.startLastIdx = pos
		} else {
			if pos < gi.startFirstIdx {
				gi.startFirstIdx = pos
			}
			if pos > gi.startLastIdx {
				gi.startLastIdx = pos
			}
		}
		if iid != primaryIid {
			if _, seen := gi.startNonPrim[iid]; !seen {
				if gi.label == "" {
					gi.label = rawLabel
				}
				gi.startNonPrim[iid] = SlotKey{Space: p.GetSpace(), Unit: p.GetUnit()}
				gi.startOrderIids = append(gi.startOrderIids, iid)
			}
		}
	}

	for idx, p := range endSnap.GetPlacements() {
		if p == nil {
			continue
		}
		iid := p.GetIid()
		gk, _, ok := resolveGroupKey(iid, false)
		if !ok {
			continue
		}
		gi := getOrCreate(gk)
		pos := int32(idx)
		if !gi.hasEndBounds {
			gi.hasEndBounds = true
			gi.endFirstIdx = pos
			gi.endLastIdx = pos
		} else {
			if pos < gi.endFirstIdx {
				gi.endFirstIdx = pos
			}
			if pos > gi.endLastIdx {
				gi.endLastIdx = pos
			}
		}
		if iid != primaryIid {
			if _, seen := gi.endNonPrim[iid]; !seen {
				gi.endNonPrim[iid] = SlotKey{Space: p.GetSpace(), Unit: p.GetUnit()}
			}
		}
	}

	nonPrimaryMoves := make(map[int64]*pb.Move, len(rawMoves))
	for _, m := range rawMoves {
		if m == nil || m.GetStart() == nil || m.GetEnd() == nil {
			continue
		}
		iid := m.GetStart().GetIid()
		if iid != primaryIid {
			nonPrimaryMoves[iid] = m
		}
	}

	eligibleGroups := make(map[groupKey]*LogicalMove)
	iidToEligibleGroup := make(map[int64]groupKey)

	for gk, gi := range groups {
		if len(gi.startOrderIids) < 2 {
			continue
		}
		if len(gi.startNonPrim) != len(gi.endNonPrim) {
			continue
		}

		eligible := true
		var commonStart, commonEnd SlotKey
		for i, iid := range gi.startOrderIids {
			startSlot := gi.startNonPrim[iid]
			endSlot, inEnd := gi.endNonPrim[iid]
			mv, inMoves := nonPrimaryMoves[iid]
			if !inEnd || !inMoves {
				eligible = false
				break
			}
			mvStart := SlotKey{Space: mv.GetStart().GetSpace(), Unit: mv.GetStart().GetUnit()}
			mvEnd := SlotKey{Space: mv.GetEnd().GetSpace(), Unit: mv.GetEnd().GetUnit()}
			if mvStart != startSlot || mvEnd != endSlot || startSlot == endSlot {
				eligible = false
				break
			}
			if i == 0 {
				commonStart = startSlot
				commonEnd = endSlot
			} else if startSlot != commonStart || endSlot != commonEnd {
				eligible = false
				break
			}
		}
		if !eligible {
			continue
		}

		eligibleGroups[gk] = &LogicalMove{
			IsGroup:       true,
			Label:         gi.label,
			Iids:          gi.startOrderIids,
			StartSlot:     commonStart,
			EndSlot:       commonEnd,
			StartFirstIdx: gi.startFirstIdx,
			StartLastIdx:  gi.startLastIdx,
			EndFirstIdx:   gi.endFirstIdx,
			EndLastIdx:    gi.endLastIdx,
		}
		for _, iid := range gi.startOrderIids {
			iidToEligibleGroup[iid] = gk
		}
	}

	emittedGroups := make(map[groupKey]bool, len(eligibleGroups))
	logicalMoves := make([]*LogicalMove, 0, len(rawMoves))

	for _, m := range rawMoves {
		if m == nil {
			continue
		}
		if s := m.GetStart(); s != nil && s.GetIid() != primaryIid {
			if gk, ok := iidToEligibleGroup[s.GetIid()]; ok {
				if !emittedGroups[gk] {
					emittedGroups[gk] = true
					logicalMoves = append(logicalMoves, eligibleGroups[gk])
				}
				continue
			}
		}
		logicalMoves = append(logicalMoves, wrapIndividualMove(m))
	}

	return topologicalSortBySlot(
		logicalMoves,
		func(lm *LogicalMove) (SlotKey, bool) {
			if !lm.IsGroup && lm.Move.GetStart() == nil {
				return SlotKey{}, false
			}
			return lm.StartSlot, true
		},
		func(lm *LogicalMove) (SlotKey, bool) {
			if !lm.IsGroup && lm.Move.GetEnd() == nil {
				return SlotKey{}, false
			}
			return lm.EndSlot, true
		},
	)
}
