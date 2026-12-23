package server

import (
	"context"
	"fmt"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/brotherlogic/gramophile/proto"
)

func formatRecordTitle(iid int64, rec *pb.Record) string {
	if rec != nil && rec.GetRelease() != nil {
		artists := rec.GetRelease().GetArtists()
		title := rec.GetRelease().GetTitle()
		if len(artists) > 0 && artists[0].GetName() != "" {
			if title != "" {
				return artists[0].GetName() + " - " + title
			}
			return artists[0].GetName()
		}
		if title != "" {
			return title
		}
	}
	return fmt.Sprintf("Unknown (%v)", iid)
}

type slotKey struct {
	space string
	unit  int32
}

func (s *Server) LocateRecord(ctx context.Context, req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
	user, err := s.getUser(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Unauthenticated, "unable to authenticate: %v", err)
	}

	records, err := s.d.LoadAllRecords(ctx, user.GetUser().GetDiscogsUserId())
	if err != nil {
		return nil, err
	}

	iidToRecord := make(map[int64]*pb.Record)
	for _, rec := range records {
		if rec.GetRelease() != nil {
			iidToRecord[rec.GetRelease().GetInstanceId()] = rec
		}
	}

	var matchingIids []int64
	if req.GetInstanceId() > 0 {
		rec, ok := iidToRecord[req.GetInstanceId()]
		if !ok || (req.GetReleaseId() > 0 && rec.GetRelease().GetId() != req.GetReleaseId()) {
			return nil, status.Errorf(codes.NotFound, "instance %v not found in user collection", req.GetInstanceId())
		}
		matchingIids = []int64{req.GetInstanceId()}
	} else {
		for _, rec := range records {
			if rec.GetRelease() != nil && rec.GetRelease().GetId() == req.GetReleaseId() {
				matchingIids = append(matchingIids, rec.GetRelease().GetInstanceId())
			}
		}
		if len(matchingIids) == 0 {
			return nil, status.Errorf(codes.NotFound, "release %v not found in user collection", req.GetReleaseId())
		}
	}

	matchingSet := make(map[int64]bool, len(matchingIids))
	for _, iid := range matchingIids {
		matchingSet[iid] = true
	}

	var locations []*pb.Location
	for _, org := range user.GetConfig().GetOrganisationConfig().GetOrganisations() {
		snapshot, err := s.d.GetLatestSnapshot(ctx, user.GetUser().GetDiscogsUserId(), org.GetName())
		if err != nil || snapshot == nil {
			continue // Ignore error if snapshot is not found
		}

		// Ensure placements are sorted by index without mutating the snapshot slice
		origPlacements := snapshot.GetPlacements()
		placements := make([]*pb.Placement, len(origPlacements))
		copy(placements, origPlacements)
		sort.SliceStable(placements, func(i, j int) bool {
			return placements[i].GetIndex() < placements[j].GetIndex()
		})

		slotTotals := make(map[slotKey]int32)
		slotPositions := make([]int32, len(placements))
		for idx, p := range placements {
			key := slotKey{space: p.GetSpace(), unit: p.GetUnit()}
			slotTotals[key]++
			slotPositions[idx] = slotTotals[key]
		}

		for idx, p := range placements {
			if !matchingSet[p.GetIid()] {
				continue
			}

			key := slotKey{space: p.GetSpace(), unit: p.GetUnit()}
			loc := &pb.Location{
				LocationName: org.GetName(),
				Shelf:        p.GetSpace(),
				Slot:         p.GetUnit(),
				Record:       formatRecordTitle(p.GetIid(), iidToRecord[p.GetIid()]),
				SlotIndex:    slotPositions[idx],
				SlotTotal:    slotTotals[key],
			}

			// Get before context (up to 2)
			beforeCount := 0
			for i := idx - 1; i >= 0 && beforeCount < 2; i-- {
				beforeP := placements[i]
				loc.Before = append(loc.Before, &pb.Context{
					Index:  beforeP.GetIndex(),
					Iid:    beforeP.GetIid(),
					Record: formatRecordTitle(beforeP.GetIid(), iidToRecord[beforeP.GetIid()]),
				})
				beforeCount++
			}

			// Get after context (up to 2)
			afterCount := 0
			for i := idx + 1; i < len(placements) && afterCount < 2; i++ {
				afterP := placements[i]
				loc.After = append(loc.After, &pb.Context{
					Index:  afterP.GetIndex(),
					Iid:    afterP.GetIid(),
					Record: formatRecordTitle(afterP.GetIid(), iidToRecord[afterP.GetIid()]),
				})
				afterCount++
			}
			locations = append(locations, loc)
		}
	}

	if len(locations) == 0 {
		return nil, status.Errorf(codes.InvalidArgument, "record not in any organization")
	}

	return &pb.LocateRecordResponse{Locations: locations}, nil
}


