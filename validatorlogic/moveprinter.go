package validatorlogic

import (
	"context"
	"fmt"
	"log"
	"sort"

	"github.com/brotherlogic/gramophile/db"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"

	gpb "github.com/brotherlogic/gramophile/proto"
	pqpb "github.com/brotherlogic/printqueue/proto"

	printqueueclient "github.com/brotherlogic/printqueue/client"
)

var (
	printQueueLen = promauto.NewGauge(prometheus.GaugeOpts{
		Name: "gramophile_print_queue_len",
		Help: "The length of the working queue I think yes",
	})
)

func appendLocationBlock(lines []string, loc *gpb.Location, centerLine string) []string {
	lines = append(lines, fmt.Sprintf("%v [%v-%v]", loc.GetLocationName(), loc.GetShelf(), loc.GetSlot()))
	for _, c := range loc.GetBefore() {
		lines = append(lines, fmt.Sprintf("%v", c.GetRecord()))
	}
	lines = append(lines, centerLine)
	for _, c := range loc.GetAfter() {
		lines = append(lines, fmt.Sprintf("%v", c.GetRecord()))
	}
	return lines
}

func buildRepresentation(move *gpb.PrintMove) []string {
	var lines []string

	lines = append(lines, fmt.Sprintf("Index %v", move.GetIndex()))
	if move.GetType() == gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE {
		lines = append(lines, "Gramophile Shuffle: ")
	} else {
		lines = append(lines, "Gramophile Move: ")
	}

	headerLine := fmt.Sprintf("%v", move.GetRecord())
	centerLine := headerLine
	if move.GetType() == gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE && move.GetLabel() != "" {
		headerLine = fmt.Sprintf("Label: %s", move.GetLabel())
		centerLine = fmt.Sprintf("Label Move: %s", move.GetLabel())
	}
	lines = append(lines, headerLine)

	lines = appendLocationBlock(lines, move.GetOrigin(), centerLine)
	lines = append(lines, "")
	lines = appendLocationBlock(lines, move.GetDestination(), centerLine)

	return lines
}

type printQueueClient interface {
	Print(ctx context.Context, req *pqpb.PrintRequest) (*pqpb.PrintResponse, error)
}

func runPrintLoop(ctx context.Context, d db.Database, user *gpb.StoredUser) error {
	pClient, err := printqueueclient.NewPrintQueueClient(ctx)
	if err != nil {
		return err
	}
	return runPrintLoopWithClient(ctx, d, user, pClient)
}

func runPrintLoopWithClient(ctx context.Context, d db.Database, user *gpb.StoredUser, pClient printQueueClient) error {
	if d == nil {
		d = db.NewDatabase(ctx)
	}

	moves, err := d.LoadPrintMoves(ctx, user.GetUser().GetDiscogsUserId())
	if err != nil {
		return err
	}

	var unprinted []*gpb.PrintMove
	for _, move := range moves {
		if !move.Printed {
			unprinted = append(unprinted, move)
		}
	}

	log.Printf("Found %v moves (%v unprinted)", len(moves), len(unprinted))

	printQueueLen.Set(float64(len(moves)))

	sort.Slice(unprinted, func(i, j int) bool {
		return unprinted[i].GetIndex() < unprinted[j].GetIndex()
	})

	for _, move := range unprinted {
		lines := buildRepresentation(move)

		resp, err := pClient.Print(ctx, &pqpb.PrintRequest{
			Lines:       lines,
			Origin:      "gram-move-loop",
			Urgency:     pqpb.Urgency_URGENCY_REGULAR,
			Destination: pqpb.Destination_DESTINATION_RECEIPT,
			Fanout:      pqpb.Fanout_FANOUT_ONE,
		})

		if err == nil {

			move.Printed = true
			move.PrintId = resp.GetId()
			err = d.SavePrintMove(ctx, user.GetUser().GetDiscogsUserId(), move)
			if move.GetLabel() != "" {
				log.Printf("Deleted print move for %v (label=%q) -> %v (%v)", move.GetIid(), move.GetLabel(), err, move)
			} else {
				log.Printf("Deleted print move for %v -> %v (%v)", move.GetIid(), err, move)
			}
		} else {
			log.Printf("Failed to move %v %v", resp, err)
		}
	}

	return nil
}
