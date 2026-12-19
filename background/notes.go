package background

import (
	"context"
	"fmt"
	"log"
	"math"
	"time"

	pbd "github.com/brotherlogic/discogs/proto"
	ghbpb "github.com/brotherlogic/githubridge/proto"
	"github.com/brotherlogic/gramophile/db"
	"github.com/brotherlogic/gramophile/org"
	pb "github.com/brotherlogic/gramophile/proto"

	"github.com/brotherlogic/discogs"
	"github.com/brotherlogic/gramophile/config"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pbgd "github.com/brotherlogic/godiscogs/proto"
	pbrc "github.com/brotherlogic/recordcollection/proto"
)

func (b *BackgroundRunner) updateRecord(ctx context.Context, iid int64, id int32) error {
	conn, err := grpc.Dial("argon:57724", grpc.WithInsecure())
	if err != nil {
		return err
	}
	defer conn.Close()

	client := pbrc.NewRecordCollectionServiceClient(conn)
	tracev := fmt.Sprintf("gramophile-%v", time.Now().UnixNano())
	nctx := metadata.AppendToOutgoingContext(ctx, "trace-id", tracev)
	_, err = client.UpdateRecord(nctx, &pbrc.UpdateRecordRequest{
		Reason: "ping_from_gramophile",
		Update: &pbrc.Record{
			Release:  &pbgd.Release{Id: id, InstanceId: iid},
			Metadata: &pbrc.ReleaseMetadata{NeedsGramUpdate: true},
		},
	})
	return err
}

type refreshIntentsHandler struct {
	b *BackgroundRunner
}

func (h *refreshIntentsHandler) Execute(ctx context.Context, d discogs.Discogs, u *pb.StoredUser, entry *pb.QueueElement, enqueue func(context.Context, *pb.EnqueueRequest) (*pb.EnqueueResponse, error)) error {
	return h.b.ProcessRefreshIntents(ctx, d, entry, enqueue)
}

func (h *refreshIntentsHandler) Validate(ctx context.Context, db db.Database, entry *pb.QueueElement) error {
	return nil
}

func (h *refreshIntentsHandler) GetDeduplicationKey(entry *pb.QueueElement) string {
	return ""
}

func (b *BackgroundRunner) ProcessRefreshIntents(ctx context.Context, d discogs.Discogs, entry *pb.QueueElement, enqueue func(ctx context.Context, entry *pb.EnqueueRequest) (*pb.EnqueueResponse, error)) error {
	r, err := b.db.GetRecord(ctx, d.GetUserId(), entry.GetRefreshIntents().GetInstanceId())
	if err != nil {
		return fmt.Errorf("unable to get record from %v: %w", d.GetUserId(), err)
	}
	i, err := b.db.GetIntent(ctx, d.GetUserId(), entry.GetRefreshIntents().GetInstanceId(), entry.GetRefreshIntents().GetTimestamp())
	if err != nil {
		return fmt.Errorf("unable to get intent: %w", err)
	}
	v := b.ProcessIntents(ctx, d, r, i, entry.GetAuth(), enqueue)
	if v != nil {
		return v
	}
	qlog(ctx, "Processed intent (%v) -> %v", i, v)

	//Move records
	enqueue(ctx, &pb.EnqueueRequest{
		Element: &pb.QueueElement{
			Intention: entry.GetIntention(),
			RunDate:   time.Now().UnixNano(),
			Entry: &pb.QueueElement_MoveRecords{
				MoveRecords: &pb.MoveRecords{}},
			Auth: entry.GetAuth(),
		}})
	if d.GetUserId() == 150295 {
		nerr := b.updateRecord(ctx, int64(entry.GetRefreshIntents().GetInstanceId()), int32(r.GetRelease().GetId()))
		if nerr != nil {
			log.Printf("error on record update: %v", nerr)
		}
	}

	return b.db.DeleteIntent(ctx, d.GetUserId(), entry.GetRefreshIntents().GetInstanceId(), entry.GetRefreshIntents().GetTimestamp())
}

func (b *BackgroundRunner) ProcessIntents(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, auth string, enqueue func(ctx context.Context, entry *pb.EnqueueRequest) (*pb.EnqueueResponse, error)) error {
	log.Printf("BOUNCE: %v", b.db)
	user, err := b.db.GetUser(ctx, auth)
	if err != nil {
		return err
	}

	fields, err := d.GetFields(ctx)
	if err != nil {
		return err
	}

	err = b.ProcessSetClean(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessSetWidth(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessSetWeight(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessGoalFolder(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessSleeve(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessArrived(ctx, d, r, i, user, fields, auth, enqueue)
	if err != nil {
		return err
	}

	err = b.ProcessKeep(ctx, d, r, i, user, fields, auth, enqueue)
	if err != nil {
		return err
	}

	err = b.ProcessScore(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessSetFolder(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessSetOversize(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessPurchasePrice(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessPurchaseLocation(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	err = b.ProcessSetPackageScore(ctx, d, r, i, user, fields)
	if err != nil {
		return err
	}

	return b.ProcessListenDate(ctx, d, r, i, user, fields)
}

func (b *BackgroundRunner) buildRecord(ctx context.Context, userid int32, iid int64) (string, error) {
	rec, err := b.db.GetRecord(ctx, userid, iid)
	if err != nil {
		return "", err
	}

	if len(rec.GetRelease().GetArtists()) == 0 {
		return fmt.Sprintf("Unknown artist - %v", rec.GetRelease().GetTitle()), nil
	}
	return fmt.Sprintf("%v - %v", rec.GetRelease().GetArtists()[0].GetName(), rec.GetRelease().GetTitle()), nil
}

func (b *BackgroundRunner) buildLocationRange(ctx context.Context, o *pb.Organisation, s *pb.OrganisationSnapshot, firstIdx, lastIdx int32, nc int32, userid int32) (*pb.Location, error) {
	placements := s.GetPlacements()
	if firstIdx < 0 || lastIdx < firstIdx || int(lastIdx) >= len(placements) {
		return nil, status.Errorf(codes.Internal, "Invalid placement range [%d..%d] for org %s (len %d)", firstIdx, lastIdx, o.GetName(), len(placements))
	}

	var before []*pb.Context
	var after []*pb.Context

	for i := firstIdx - 1; i >= max(0, firstIdx-nc); i-- {
		rec, err := b.buildRecord(ctx, userid, placements[i].GetIid())
		if err != nil {
			return nil, err
		}

		before = append(before, &pb.Context{
			Index:  i,
			Iid:    placements[i].GetIid(),
			Record: rec,
		})
	}

	for i := lastIdx + 1; i <= min(int32(len(placements)-1), lastIdx+nc); i++ {
		rec, err := b.buildRecord(ctx, userid, placements[i].GetIid())
		if err != nil {
			return nil, err
		}

		after = append(after, &pb.Context{
			Index:  i,
			Iid:    placements[i].GetIid(),
			Record: rec,
		})
	}

	return &pb.Location{
		LocationName: o.GetName(),
		Before:       before,
		After:        after,
		Slot:         placements[firstIdx].GetUnit(),
		Shelf:        placements[firstIdx].GetSpace(),
	}, nil
}

func (b *BackgroundRunner) buildLocation(ctx context.Context, org *pb.Organisation, s *pb.OrganisationSnapshot, index int32, nc int32, userid int32) (*pb.Location, error) {
	return b.buildLocationRange(ctx, org, s, index, index, nc, userid)
}

func (b *BackgroundRunner) buildPrintMovesForOrg(
	ctx context.Context,
	userId int32,
	o *pb.Organisation,
	startSnap, endSnap *pb.OrganisationSnapshot,
	primaryIid int64,
	oldFolder, newFolder int32,
	includePrimary bool,
	cfg *pb.GramophileConfig,
) ([]*pb.PrintMove, bool, error) {
	rawMoves := org.ComputeSlotMoves(startSnap, endSnap)
	if len(rawMoves) == 0 {
		return nil, false, nil
	}

	wrapOrdered := func() []*org.LogicalMove {
		ordered := org.OrderSlotMoves(rawMoves)
		res := make([]*org.LogicalMove, 0, len(ordered))
		for _, m := range ordered {
			res = append(res, &org.LogicalMove{IsGroup: false, Move: m})
		}
		return res
	}

	var logicalMoves []*org.LogicalMove
	if o.GetGrouping().GetType() == pb.GroupingType_GROUPING_GROUP {
		records := make(map[int64]*pb.Record)
		var lookupErr error
		for _, snap := range []*pb.OrganisationSnapshot{startSnap, endSnap} {
			for _, p := range snap.GetPlacements() {
				if p == nil {
					continue
				}
				iid := p.GetIid()
				if _, seen := records[iid]; seen {
					continue
				}
				rec, err := b.db.GetRecord(ctx, userId, iid)
				if err != nil {
					lookupErr = err
					break
				}
				records[iid] = rec
			}
			if lookupErr != nil {
				break
			}
		}

		if lookupErr != nil {
			log.Printf("Failed to load record metadata for grouping in org %v, falling back to individual moves: %v", o.GetName(), lookupErr)
			logicalMoves = wrapOrdered()
		} else {
			logicalMoves = org.GroupAndOrderMoves(o, cfg.GetOrganisationConfig(), startSnap, endSnap, rawMoves, primaryIid, oldFolder, newFolder, records)
		}
	} else {
		logicalMoves = wrapOrdered()
	}

	nc := int32(0)
	if cfg.GetPrintMoveConfig() != nil {
		nc = cfg.GetPrintMoveConfig().GetContext()
	}

	moves := make([]*pb.PrintMove, 0, len(logicalMoves))
	foundPrimary := false
	for _, lm := range logicalMoves {
		if lm.IsGroup {
			origin, err := b.buildLocationRange(ctx, o, startSnap, lm.StartFirstIdx, lm.StartLastIdx, nc, userId)
			if err != nil {
				return nil, foundPrimary, err
			}
			dest, err := b.buildLocationRange(ctx, o, endSnap, lm.EndFirstIdx, lm.EndLastIdx, nc, userId)
			if err != nil {
				return nil, foundPrimary, err
			}
			moves = append(moves, &pb.PrintMove{
				Timestamp:   time.Now().UnixNano(),
				Iid:         0,
				Origin:      origin,
				Destination: dest,
				Label:       lm.Label,
				GroupedIids: lm.Iids,
				Type:        pb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
			})
			continue
		}

		sm := lm.Move
		mType := pb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE
		if includePrimary && sm.GetStart().GetIid() == primaryIid {
			mType = pb.PrintMoveType_PRINT_MOVE_TYPE_MOVE
			foundPrimary = true
		}
		pm, err := b.buildPrintMoveFromSlotMove(ctx, userId, o, startSnap, endSnap, sm, mType, cfg)
		if err != nil {
			return nil, foundPrimary, err
		}
		moves = append(moves, pm)
	}

	return moves, foundPrimary, nil
}

func getOrg(folderId int32, config *pb.GramophileConfig) *pb.Organisation {
	for _, org := range config.GetOrganisationConfig().GetOrganisations() {
		for _, folder := range org.GetFoldersets() {
			if folder.GetFolder() == folderId {
				return org
			}
		}
	}
	return nil
}

func (b *BackgroundRunner) getLocation(ctx context.Context, userId int32, r *pb.Record, config *pb.GramophileConfig) (*pb.Location, error) {
	for _, org := range config.GetOrganisationConfig().GetOrganisations() {
		found := false
		for _, folder := range org.GetFoldersets() {
			if folder.GetFolder() == r.GetRelease().GetFolderId() {
				found = true
			}
		}

		if found {
			snapshot, err := b.db.GetLatestSnapshot(ctx, userId, org.GetName())
			if err != nil {
				return nil, err
			}

			index := -1
			for i, val := range snapshot.GetPlacements() {
				if val.GetIid() == r.GetRelease().GetInstanceId() {
					index = i
					break
				}
			}

			if index < 0 {
				return nil, status.Errorf(codes.Internal, "Record %v in %v is listed to be in %v but does not appear in latest snapshot (%v -> %v)", r.GetRelease().GetInstanceId(), r.GetRelease().GetFolderId(), org.GetName(), snapshot.GetHash(), time.Unix(0, snapshot.GetDate()))
			}

			return b.buildLocation(ctx, org, snapshot, int32(index), config.GetPrintMoveConfig().GetContext(), userId)
		}
	}

	gclient, err := b.getGHClient()
	if err != nil {
		return nil, err
	}
	_, err = gclient.CreateIssue(ctx, &ghbpb.CreateIssueRequest{
		User:  "brotherlogic",
		Repo:  "gramophile",
		Body:  fmt.Sprintf("Add %v to the org list", r.GetRelease().GetFolderId()),
		Title: "Add organisation",
	})
	log.Printf("Created issue -> %v", err)

	return nil, status.Errorf(codes.FailedPrecondition, "Unable to locate %v in an org (%v)", r.GetRelease().GetInstanceId(), r.GetRelease().GetFolderId())
}

func (b *BackgroundRunner) buildLocationFromSnapshot(ctx context.Context, org *pb.Organisation, s *pb.OrganisationSnapshot, iid int64, config *pb.GramophileConfig, userid int32) (*pb.Location, error) {
	if s == nil || org == nil {
		return nil, nil
	}
	index := -1
	for i, val := range s.GetPlacements() {
		if val.GetIid() == iid {
			index = i
			break
		}
	}
	if index < 0 {
		return nil, status.Errorf(codes.Internal, "Record %v is listed in %v but does not appear in snapshot (%v)", iid, org.GetName(), s.GetHash())
	}
	nc := int32(0)
	if config.GetPrintMoveConfig() != nil {
		nc = config.GetPrintMoveConfig().GetContext()
	}
	return b.buildLocation(ctx, org, s, int32(index), nc, userid)
}

func (b *BackgroundRunner) buildPrintMoveFromSlotMove(ctx context.Context, userid int32, o *pb.Organisation, startSnap, endSnap *pb.OrganisationSnapshot, m *pb.Move, moveType pb.PrintMoveType, config *pb.GramophileConfig) (*pb.PrintMove, error) {
	origin, err := b.buildLocationFromSnapshot(ctx, o, startSnap, m.GetStart().GetIid(), config, userid)
	if err != nil {
		return nil, err
	}
	dest, err := b.buildLocationFromSnapshot(ctx, o, endSnap, m.GetEnd().GetIid(), config, userid)
	if err != nil {
		return nil, err
	}
	recStr, err := b.buildRecord(ctx, userid, m.GetStart().GetIid())
	if err != nil {
		return nil, err
	}
	return &pb.PrintMove{
		Timestamp:   time.Now().UnixNano(),
		Iid:         m.GetStart().GetIid(),
		Origin:      origin,
		Destination: dest,
		Record:      recStr,
		Type:        moveType,
	}, nil
}

func (b *BackgroundRunner) ProcessSetFolder(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	log.Printf("Setting folder %v -> %v", r.GetRelease(), i.GetNewFolder())

	// We don't zero out the clean time
	if i.GetNewFolder() == 0 {
		return nil
	}

	oldFolder := r.GetRelease().GetFolderId()
	newFolder := i.GetNewFolder()

	// Quick exit if we're moving to where it already is
	if oldFolder == newFolder {
		return nil
	}

	printEnabled := user.GetConfig().GetPrintMoveConfig().GetEnabled() == pb.Enabled_ENABLED_ENABLED

	// If disabled, proceed with folder move on Discogs/DB without enqueueing print moves
	if !printEnabled {
		err := d.SetFolder(ctx,
			r.GetRelease().GetInstanceId(),
			r.GetRelease().GetId(),
			oldFolder, newFolder)
		if err != nil {
			return err
		}
		r.GetRelease().FolderId = newFolder
		return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
	}

	var exitOrg *pb.Organisation
	if oldFolder != 0 {
		exitOrg = getOrg(oldFolder, user.GetConfig())
		if exitOrg == nil {
			return status.Errorf(codes.Internal, "Unable to locate old organisation for %v", oldFolder)
		}
	}

	var destOrg *pb.Organisation
	if newFolder != 0 {
		destOrg = getOrg(newFolder, user.GetConfig())
		if destOrg == nil {
			return status.Errorf(codes.Internal, "Unable to locate new organisation for %v", newFolder)
		}
	}

	orglogic, err := org.GetOrg(b.db)
	if err != nil {
		return err
	}

	getSnapshotA := func(o *pb.Organisation) (*pb.OrganisationSnapshot, error) {
		snap, err := b.db.GetLatestSnapshot(ctx, user.GetUser().GetDiscogsUserId(), o.GetName())
		if err != nil {
			snap, err = orglogic.BuildSnapshot(ctx, user, o, user.GetConfig().GetOrganisationConfig())
		}
		return snap, err
	}

	var exitA, destA *pb.OrganisationSnapshot
	var snapErr error

	if exitOrg != nil {
		exitA, snapErr = getSnapshotA(exitOrg)
		if snapErr != nil {
			log.Printf("Failed to get State A for exit org %v: %v", exitOrg.GetName(), snapErr)
		}
	}

	if snapErr == nil && destOrg != nil {
		if exitOrg != nil && exitOrg.GetName() == destOrg.GetName() {
			destA = exitA
		} else {
			destA, snapErr = getSnapshotA(destOrg)
			if snapErr != nil {
				log.Printf("Failed to get State A for dest org %v: %v", destOrg.GetName(), snapErr)
			}
		}
	}

	// Move the record on Discogs and DB
	err = d.SetFolder(ctx,
		r.GetRelease().GetInstanceId(),
		r.GetRelease().GetId(),
		oldFolder, newFolder)
	if err != nil {
		return err
	}

	r.GetRelease().FolderId = newFolder
	err = b.db.SaveRecord(ctx, user.GetUser().GetDiscogsUserId(), r, &db.SaveOptions{})
	if err != nil {
		return err
	}

	// Fail closed on error (log error and cleanly bypass print generation)
	if snapErr != nil {
		return nil
	}

	// Rebuild and save State B snapshots for both organizations
	var exitB, destB *pb.OrganisationSnapshot
	if exitOrg != nil {
		exitB, err = orglogic.BuildSnapshot(ctx, user, exitOrg, user.GetConfig().GetOrganisationConfig())
		if err != nil {
			log.Printf("Failed to build State B for exit org %v: %v", exitOrg.GetName(), err)
			return nil
		}
		b.db.SaveSnapshot(ctx, user, exitOrg.GetName(), exitB)
	}

	if destOrg != nil {
		if exitOrg != nil && exitOrg.GetName() == destOrg.GetName() {
			destB = exitB
		} else {
			destB, err = orglogic.BuildSnapshot(ctx, user, destOrg, user.GetConfig().GetOrganisationConfig())
			if err != nil {
				log.Printf("Failed to build State B for dest org %v: %v", destOrg.GetName(), err)
				return nil
			}
			b.db.SaveSnapshot(ctx, user, destOrg.GetName(), destB)
		}
	}

	var generatedMoves []*pb.PrintMove
	userId := user.GetUser().GetDiscogsUserId()
	recordIid := r.GetRelease().GetInstanceId()

	if exitOrg != nil && destOrg != nil && exitOrg.GetName() == destOrg.GetName() {
		// Same-Org Move:
		orgMoves, foundPrimary, err := b.buildPrintMovesForOrg(ctx, userId, exitOrg, exitA, exitB, recordIid, oldFolder, newFolder, true, user.GetConfig())
		if err != nil {
			log.Printf("Failed to build print moves for same-org move in %v: %v", exitOrg.GetName(), err)
			return nil
		}
		generatedMoves = append(generatedMoves, orgMoves...)

		if !foundPrimary {
			oldLoc, err := b.buildLocationFromSnapshot(ctx, exitOrg, exitA, recordIid, user.GetConfig(), userId)
			if err != nil {
				log.Printf("Failed to build old location for same-org move: %v", err)
				return nil
			}
			newLoc, err := b.buildLocationFromSnapshot(ctx, exitOrg, exitB, recordIid, user.GetConfig(), userId)
			if err != nil {
				log.Printf("Failed to build new location for same-org move: %v", err)
				return nil
			}
			recStr, err := b.buildRecord(ctx, userId, recordIid)
			if err != nil {
				log.Printf("Failed to build record string: %v", err)
				return nil
			}
			primaryMove := &pb.PrintMove{
				Timestamp:   time.Now().UnixNano(),
				Iid:         recordIid,
				Origin:      oldLoc,
				Destination: newLoc,
				Record:      recStr,
				Type:        pb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
			}
			generatedMoves = append([]*pb.PrintMove{primaryMove}, generatedMoves...)
		}
	} else {
		// Cross-Org Move:
		// 1. Exit Org slot diffs (PRINT_MOVE_TYPE_SHUFFLE)
		if exitOrg != nil && exitA != nil && exitB != nil {
			exitMoves, _, err := b.buildPrintMovesForOrg(ctx, userId, exitOrg, exitA, exitB, recordIid, oldFolder, newFolder, false, user.GetConfig())
			if err != nil {
				log.Printf("Failed to build exit shuffle moves for %v: %v", exitOrg.GetName(), err)
				return nil
			}
			generatedMoves = append(generatedMoves, exitMoves...)
		}

		// 2. Main record pb.PrintMove (PRINT_MOVE_TYPE_MOVE)
		var oldLoc *pb.Location
		if oldFolder == 0 {
			oldLoc = &pb.Location{
				LocationName: "New",
				Slot:         1,
				Shelf:        "New",
				Before:       []*pb.Context{},
				After:        []*pb.Context{},
			}
		} else {
			var err error
			oldLoc, err = b.buildLocationFromSnapshot(ctx, exitOrg, exitA, recordIid, user.GetConfig(), userId)
			if err != nil {
				log.Printf("Failed to build exit location for record %v: %v", recordIid, err)
				return nil
			}
		}

		newLoc, err := b.buildLocationFromSnapshot(ctx, destOrg, destB, recordIid, user.GetConfig(), userId)
		if err != nil {
			log.Printf("Failed to build dest location for record %v: %v", recordIid, err)
			return nil
		}

		recStr, err := b.buildRecord(ctx, userId, recordIid)
		if err != nil {
			log.Printf("Failed to build record string for %v: %v", recordIid, err)
			return nil
		}

		mainMove := &pb.PrintMove{
			Timestamp:   time.Now().UnixNano(),
			Iid:         recordIid,
			Origin:      oldLoc,
			Destination: newLoc,
			Record:      recStr,
			Type:        pb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
		}
		generatedMoves = append(generatedMoves, mainMove)

		// 3. Destination Org slot diffs (PRINT_MOVE_TYPE_SHUFFLE)
		if destOrg != nil && destA != nil && destB != nil {
			destMoves, _, err := b.buildPrintMovesForOrg(ctx, userId, destOrg, destA, destB, recordIid, oldFolder, newFolder, false, user.GetConfig())
			if err != nil {
				log.Printf("Failed to build dest shuffle moves for %v: %v", destOrg.GetName(), err)
				return nil
			}
			generatedMoves = append(generatedMoves, destMoves...)
		}
	}

	// Enqueue all generated moves sequentially to b.db.SavePrintMove with monotonic indexes.
	for _, m := range generatedMoves {
		err := b.db.SavePrintMove(ctx, userId, m)
		if err != nil {
			return err
		}
	}

	return nil
}

func (b *BackgroundRunner) ProcessSetClean(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the clean time
	if i.GetCleanTime() == 0 {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == "Cleaned" {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate Cleaned field (from %+v)", fields)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, time.Unix(0, i.GetCleanTime()).Format("2006-01-02"))
	if err != nil {
		return err
	}

	r.LastCleanTime = i.GetCleanTime()
	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func (b *BackgroundRunner) ProcessListenDate(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the listen time
	if i.GetListenTime() == 0 {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.LISTEN_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate Listen field (from %+v)", fields)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, time.Unix(0, i.GetListenTime()).Format("2006-01-02"))
	if err != nil {
		return err
	}

	r.LastListenTime = i.GetListenTime()
	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func mapDiscogsScore(score int32, config *pb.ScoreConfig) int32 {
	if config.GetBottomRange() >= config.GetTopRange() {
		return score
	}
	rangeWidth := config.GetTopRange() - config.GetBottomRange()
	return int32(math.Ceil(5 * (float64(score) / float64(rangeWidth))))
}

func (b *BackgroundRunner) ProcessScore(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the listen time
	if i.GetNewScore() == 0 {
		return nil
	}

	// We use negative set scores to reset the score remotely
	if i.GetNewScore() < 0 {
		i.NewScore = 0
	}

	discogsScore := mapDiscogsScore(i.GetNewScore(), user.GetConfig().GetScoreConfig())

	qlog(ctx, "New score for %v (%v)", r.GetRelease().GetId(), i.GetNewScore())
	err := d.SetRating(ctx, r.GetRelease().GetId(), discogsScore)
	if err != nil {
		return err
	}

	r.GetRelease().Rating = discogsScore
	r.ScoreHistory = append(r.GetScoreHistory(), &pb.Score{
		ScoreValue:                i.GetNewScore(),
		ScoreMappedTo:             discogsScore,
		AppliedToDiscogsTimestamp: time.Now().UnixNano(),
	})

	config.Apply(user.GetConfig(), r)
	err = b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
	if err != nil {
		return err
	}

	if i.GetNewScore() > 0 {
		// Update a want with the given score
		want, err := b.db.GetWant(ctx, d.GetUserId(), r.GetRelease().GetId())
		if err != nil {
			if status.Code(err) != codes.NotFound {
				return err
			}
			return nil
		}

		want.Score = i.GetNewScore()
		return b.db.SaveWant(ctx, d.GetUserId(), want, "Saving with new score")
	}

	return nil

}

func (b *BackgroundRunner) ProcessGoalFolder(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the listen time
	if i.GetGoalFolder() == "" {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.GOAL_FOLDER_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate Goal Folder field (from %+v)", fields)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, i.GetGoalFolder())
	if err != nil {
		return err
	}

	r.GoalFolder = i.GetGoalFolder()
	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func (b *BackgroundRunner) ProcessPurchasePrice(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the listen time
	if i.GetPurchasePrice() == 0 {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.PURCHASED_PRICE_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate Purchase Price field (from %+v)", fields)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, fmt.Sprintf("%.2f", float32(i.GetPurchasePrice())/100.0))
	if err != nil {
		return err
	}

	r.PurchasePrice = i.GetPurchasePrice()
	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func (b *BackgroundRunner) ProcessPurchaseLocation(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the listen time
	if i.GetPurchaseLocation() == "" {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.PURCHASED_LOCATION_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate Purchase Location field (from %+v) -> %v", fields, config.PURCHASED_LOCATION_FIELD)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, i.GetPurchaseLocation())
	if err != nil {
		return err
	}

	r.PurchaseLocation = i.GetPurchaseLocation()
	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func (b *BackgroundRunner) ProcessSetPackageScore(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	if i.PackageScore == nil {
		return nil
	}

	score := i.GetPackageScore()
	if score < -1 || score > 5 {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.PACKAGE_FIELD {
			cfield = int(field.GetId())
			break
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate Package field (from %+v)", fields)
	}

	if score == -1 {
		err := d.SetField(ctx, r.GetRelease(), cfield, "")
		if err != nil {
			return err
		}
		r.PackageScore = 0
	} else if score >= 0 && score <= 5 {
		err := d.SetField(ctx, r.GetRelease(), cfield, fmt.Sprintf("%d", score))
		if err != nil {
			return err
		}
		r.PackageScore = score
	}

	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func (b *BackgroundRunner) ProcessSetWidth(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the clean time
	if i.GetWidth() == 0 {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.WIDTH_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate Width field (from %+v)", fields)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, fmt.Sprintf("%v", i.GetWidth()))
	if err != nil {
		return err
	}

	r.Width = i.GetWidth()
	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func (b *BackgroundRunner) ProcessSetWeight(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the clean time
	if i.GetWeight() == 0 {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.WEIGHT_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate weight field (from %+v)", fields)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, fmt.Sprintf("%v", i.GetWeight()))
	if err != nil {
		return err
	}

	r.Weight = i.GetWeight()
	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func (b *BackgroundRunner) ProcessSleeve(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	// We don't zero out the listen time
	if i.GetSleeve() == "" {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.SLEEVE_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate Sleeve field (from %+v)", fields)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, i.GetSleeve())
	if err != nil {
		return err
	}

	r.Sleeve = i.GetSleeve()
	config.Apply(user.GetConfig(), r)
	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}

func (b *BackgroundRunner) ProcessArrived(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field, auth string, enqueue func(context.Context, *pb.EnqueueRequest) (*pb.EnqueueResponse, error)) error {
	// We don't zero out the clean time
	if i.GetArrived() == 0 {
		return nil
	}

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.ARRIVED_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate arrived field (from %+v)", fields)
	}

	err := d.SetField(ctx, r.GetRelease(), cfield, fmt.Sprintf("%v", time.Unix(0, i.GetArrived()).Format("2006-01-02")))
	if err != nil {
		return err
	}

	r.Arrived = i.GetArrived()
	config.Apply(user.GetConfig(), r)
	err = b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
	if err != nil {
		return err
	}

	now := time.Now().UnixNano()
	_, err = enqueue(ctx, &pb.EnqueueRequest{
		Element: &pb.QueueElement{
			Intention: "From Arrived",
			RunDate:   now,
			Auth:      auth,
			Entry: &pb.QueueElement_RefreshWants{
				RefreshWants: &pb.RefreshWants{},
			},
		},
	})
	if err != nil {
		return err
	}

	_, err = enqueue(ctx, &pb.EnqueueRequest{
		Element: &pb.QueueElement{
			Intention: "From Arrived",
			RunDate:   now + 1,
			Auth:      auth,
			Entry: &pb.QueueElement_RefreshWantlists{
				RefreshWantlists: &pb.RefreshWantlists{},
			},
		},
	})
	return err
}

func (b *BackgroundRunner) ProcessSetOversize(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field) error {
	log.Printf("Processing Set Oversize")

	switch i.GetSetOversize() {
	case pb.Intent_SET:
		r.IsOversized = true
	case pb.Intent_UNSET:
		r.IsOversized = false
	}

	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})

}

func (b *BackgroundRunner) ProcessKeep(ctx context.Context, d discogs.Discogs, r *pb.Record, i *pb.Intent, user *pb.StoredUser, fields []*pbd.Field, auth string, enqueue func(context.Context, *pb.EnqueueRequest) (*pb.EnqueueResponse, error)) error {
	log.Printf("Processing Keep")

	// We don't zero out the clean time
	if i.GetKeep() == pb.KeepStatus_KEEP_UNKNOWN {
		return nil
	}

	oldKeepStatus := r.GetKeepStatus()

	cfield := -1
	for _, field := range fields {
		if field.GetName() == config.KEEP_FIELD {
			cfield = int(field.GetId())
		}
	}

	if cfield < 0 {
		return status.Errorf(codes.FailedPrecondition, "Unable to locate keep field (from %+v), looking for %v", fields, config.KEEP_FIELD)
	}

	newKeep := fmt.Sprintf("%v", i.GetKeep())
	if i.GetKeep() == pb.KeepStatus_RESET {
		newKeep = ""
	}
	err := d.SetField(ctx, r.GetRelease(), cfield, newKeep)
	if err != nil {
		return err
	}

	r.KeepStatus = i.GetKeep()
	if i.GetKeep() == pb.KeepStatus_RESET {
		r.KeepStatus = pb.KeepStatus_KEEP_UNKNOWN
	}
	config.Apply(user.GetConfig(), r)

	// If this is an adjust to DIGITAL_KEEP - let's reset the refresh date in
	// order to refresh the digital wants
	if user.GetConfig().GetWantsConfig().GetDigitalWantList() {
		if r.KeepStatus == pb.KeepStatus_DIGITAL_KEEP {
			r.LastEarliestReleaseUpdate = 0

			// Also enqueue an update for this relaese
			enqueue(ctx, &pb.EnqueueRequest{
				Element: &pb.QueueElement{
					Intention: "From Notes Update",
					Auth:      auth,
					RunDate:   time.Now().UnixNano(),
					Entry: &pb.QueueElement_RefreshEarliestReleaseDates{
						RefreshEarliestReleaseDates: &pb.RefreshEarliestReleaseDates{
							Iid:      r.GetRelease().GetInstanceId(),
							MasterId: r.GetRelease().GetMasterId(),
						}},
				},
			})

			for _, eid := range i.GetDigitalIds() {
				found := false
				for _, exid := range r.GetDigitalVersions() {
					if exid.GetId() == eid {
						exid.DigitalVersionSource = pb.DigitalVersion_DIGITAL_VERSION_SOURCE_PROVIDED
						found = true
					}
				}
				if !found {
					r.DigitalVersions = append(r.DigitalVersions, &pb.DigitalVersion{
						Id:                   eid,
						DigitalVersionSource: pb.DigitalVersion_DIGITAL_VERSION_SOURCE_PROVIDED,
					})
					log.Printf("BUTNOW %v", r.DigitalVersions)
				}
			}

			list, err := b.db.LoadWantlist(ctx, user.GetUser().GetDiscogsUserId(), "digital_wantlist")
			if err != nil {
				return err
			}
			for _, v := range r.GetDigitalVersions() {
				found := false
				for _, entry := range list.GetEntries() {
					if entry.GetId() == v.GetId() {
						found = true
						break
					}
				}

				if !found {
					list.Entries = append(list.Entries, &pb.WantlistEntry{
						Id:       v.GetId(),
						SourceId: r.GetRelease().GetInstanceId(),
					})
				}
			}

			err = b.db.SaveWantlist(ctx, user, list)
			if err != nil {
				return err
			}
		}

		// If we moved away from digital keep, ensure we remove the entries from the wantlist
		if oldKeepStatus == pb.KeepStatus_DIGITAL_KEEP && r.KeepStatus != pb.KeepStatus_DIGITAL_KEEP {
			list, err := b.db.LoadWantlist(ctx, user.GetUser().GetDiscogsUserId(), "digital_wantlist")
			if err != nil {
				return err
			}

			var nentries []*pb.WantlistEntry
			for _, entry := range list.GetEntries() {
				found := false
				for _, v := range r.GetDigitalVersions() {
					if v.GetId() == entry.GetId() {
						found = true
					}
				}

				if !found {
					nentries = append(nentries, entry)
				}
			}
			list.Entries = nentries
			err = b.db.SaveWantlist(ctx, user, list)
			if err != nil {
				return err
			}
		}
	}

	log.Printf("Trying to set: %v", r)
	if r.KeepStatus == pb.KeepStatus_MINT_UP_KEEP && user.GetConfig().GetWantsConfig().GetMintUpWantList() {
		for _, mid := range i.GetMintIds() {
			found := false
			for _, emid := range r.GetMintVersions() {
				if mid == emid {
					found = true
					break
				}
			}

			if !found {
				r.MintVersions = append(r.MintVersions, mid)
			}
		}

		// Now ensure that the mint up wantlist is up to date
		wl, err := b.db.LoadWantlist(ctx, user.GetUser().GetDiscogsUserId(), "mint_up_wantlist")
		if err != nil {
			return err
		}

		log.Printf("Working with %v", r.GetMintVersions())

		adjust := false
		for _, mid := range r.GetMintVersions() {
			found := false
			for _, entry := range wl.GetEntries() {
				if entry.GetId() == mid {
					found = true
					break
				}
			}

			if !found {
				wl.Entries = append(wl.Entries, &pb.WantlistEntry{
					Id: mid,
				})
				adjust = true
			}
		}

		if adjust {
			err = b.db.SaveWantlist(ctx, user, wl)
			if err != nil {
				return err
			}
		}
	}

	return b.db.SaveRecord(ctx, d.GetUserId(), r, &db.SaveOptions{})
}
