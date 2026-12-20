package org

import (
	"context"
	"crypto/sha1"
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/brotherlogic/gramophile/db"
	pb "github.com/brotherlogic/gramophile/proto"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"

	kbpb "github.com/brotherlogic/kubebrainz/proto"
)

func GetOrg(d db.Database, c ...kbpb.KubeBrainzServiceClient) (*Org, error) {
	var nc kbpb.KubeBrainzServiceClient
	if len(c) == 0 {
		conn, err := grpc.NewClient("kubebrain.musicbrainz:8080", grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return nil, fmt.Errorf("Unable to get kubebrainz client: %w", err)
		}
		nc = kbpb.NewKubeBrainzServiceClient(conn)
	} else {
		nc = c[0]
	}

	return &Org{d: d, c: nc}, nil
}

func GetOrgSwallow(d db.Database) *Org {
	org, _ := GetOrg(d)
	return org
}

type Org struct {
	d db.Database
	c kbpb.KubeBrainzServiceClient
}

type groupingElement struct {
	records []*pb.Record
	id      int64
}

type sortingElement struct {
	record     *pb.Record
	sort       pb.Sort
	artistYear string
	labelCatno string
}

// ResolvePrimaryLabel resolves the primary label name for a record using
// case-insensitive alphabetical tie-breaking and LabelRanking weight overrides,
// without mutating the caller's labels slice and preserving original casing.
func ResolvePrimaryLabel(r *pb.Record, ws []*pb.LabelWeight) string {
	if r == nil || len(r.GetRelease().GetLabels()) == 0 {
		return ""
	}

	sorted := slices.Clone(r.GetRelease().GetLabels())
	sort.SliceStable(sorted, func(i, j int) bool {
		return strings.ToLower(sorted[i].GetName()) < strings.ToLower(sorted[j].GetName())
	})

	bestWeight := float32(0.5)
	bestLabel := sorted[0]

	for _, label := range sorted[1:] {
		for _, weight := range ws {
			if weight.GetLabelId() == label.GetId() && weight.GetWeight() > bestWeight {
				bestLabel = label
				bestWeight = weight.GetWeight()
			}
		}
	}

	return bestLabel.GetName()
}

func (o *Org) getLabel(ctx context.Context, r *pb.Record, c *pb.Organisation, ws []*pb.LabelWeight) string {
	return strings.ToLower(ResolvePrimaryLabel(r, ws))
}

func (o *Org) getArtistYear(ctx context.Context, r *pb.Record) string {
	// Take the first artist
	artistName := ""
	if len(r.GetRelease().GetArtists()) > 0 {
		artistName = r.GetRelease().GetArtists()[0].GetName()
	} else {
		return "Various Artists"
	}

	// Call out to kubebrainz first
	res, err := o.c.GetArtist(ctx, &kbpb.GetArtistRequest{
		Artist: artistName,
	})
	if err == nil {
		return res.GetArtistSort()
	}
	log.Printf("Unable to get artist %v: %v", artistName, err)

	// Basic resolution
	if strings.HasPrefix(artistName, "The ") {
		artistName = artistName[4:] + ", The"
	}

	return artistName
}

func cleanCatNo(cat string) string {
	// Remove any non numer or letter
	reg, err := regexp.Compile("[^0-9a-zA-Z]+")
	if err != nil {
		panic(err) // Handle the error if regex compilation fails
	}

	return reg.ReplaceAllLiteralString(cat, "")
}

func (o *Org) getLabelCatno(ctx context.Context, r *pb.Record, c *pb.Organisation, ws []*pb.LabelWeight) string {
	// Release has no labels
	if len(r.GetRelease().GetLabels()) == 0 {
		return ""
	}

	// Sort labels alphabetically
	labels := r.GetRelease().GetLabels()
	sort.SliceStable(labels, func(i, j int) bool {
		return strings.ToLower(labels[i].GetName()) < strings.ToLower(labels[j].GetName())
	})

	bestWeight := float32(0.5)
	bestLabel := r.GetRelease().GetLabels()[0]

	for _, label := range r.GetRelease().GetLabels()[1:] {
		for _, weight := range ws {
			if weight.GetLabelId() == label.GetId() && (weight.GetWeight()) > bestWeight {
				bestLabel = label
				bestWeight = weight.GetWeight()
			}
		}
	}

	return strings.ToLower(bestLabel.GetName() + "-" + cleanCatNo(bestLabel.GetCatno()))
}

func (o *Org) getRecords(ctx context.Context, user *pb.StoredUser) ([]*pb.Record, error) {
	t1 := time.Now()
	defer func() {
		log.Printf("Ran get_records in %v", time.Since(t1))
	}()

	ids, err := o.d.GetRecords(ctx, user.GetUser().GetDiscogsUserId())
	if err != nil {
		return nil, fmt.Errorf("Unable to load record ids: %w", err)
	}
	log.Printf("Ran db_read_records (%v) in %v", len(ids), time.Since(t1))

	t2 := time.Now()
	records := make([]*pb.Record, len(ids))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(10)

	for i, id := range ids {
		i, id := i, id
		g.Go(func() error {
			rec, err := o.d.GetRecord(gctx, user.GetUser().GetDiscogsUserId(), id)
			if err != nil {
				return fmt.Errorf("unable to load record %v -> %w", id, err)
			}
			records[i] = rec
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	log.Printf("Ran read_records (%v) in %v", len(ids), time.Since(t2))

	return records, nil
}

func oneIfZero(in float32) float32 {
	if in == 0 {
		return 1
	}
	return in
}

func getWidth(r *groupingElement, d pb.Density, sleeveMap map[string]*pb.Sleeve, defaultWidth float32) float32 {
	log.Printf("PROC %+v", r)
	switch d {
	case pb.Density_COUNT:
		return float32(len(r.records))
	case pb.Density_DISKS:
		count := float32(0)
		for _, rec := range r.records {
			formats := rec.GetRelease().GetFormats()
			if len(formats) == 0 {
				count += 1
				continue
			}
			for _, format := range formats {
				qty := format.GetQuantity()
				if qty == 0 {
					qty = 1
				}
				count += float32(qty)
			}
		}
		return count
	case pb.Density_WIDTH:
		twidth := float32(0)
		for _, r := range r.records {
			if r.GetWidth() == 0 {
				twidth += defaultWidth * oneIfZero(sleeveMap[r.GetSleeve()].GetWidthMultiplier())
			} else {
				twidth += r.GetWidth() * oneIfZero(sleeveMap[r.GetSleeve()].GetWidthMultiplier())
			}
		}
		return twidth
	}

	log.Printf("Unknown Width Calculation: %v", d)
	return -1
}

func getHash(placements []*pb.Placement) string {
	sort.SliceStable(placements, func(i, j int) bool {
		return placements[i].GetIndex() < placements[j].GetIndex()
	})

	val := &pb.OrganisationSnapshot{Placements: placements}
	bytes, _ := proto.Marshal(val)
	log.Printf("HASH %v -> %x", val, (sha1.Sum(bytes)))
	return fmt.Sprintf("%x", sha1.Sum(bytes))
}

var (
	recordCount = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "gramophile_org_record_count",
	}, []string{"org"})
)

func (o *Org) BuildSnapshot(ctx context.Context, user *pb.StoredUser, org *pb.Organisation, c *pb.OrganisationConfig) (*pb.OrganisationSnapshot, error) {
	log.Printf("Building Snapshot for %v", org)
	t1 := time.Now()
	defer func() {
		log.Printf("Ran build_snapshot in %v", time.Since(t1))
	}()
	allRecords, err := o.getRecords(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("unable to load records: %w", err)
	}
	recordCount.With(prometheus.Labels{"org": org.GetName()}).Set(float64(len(allRecords)))

	log.Printf("ORG found %v records overall", len(allRecords))

	// Pre-compute sort keys to avoid O(N*M) RPC calls and satisfy review
	artistYearMap := make(map[int64]string)
	labelCatnoMap := make(map[int64]string)
	for _, record := range allRecords {
		artistYearMap[record.GetRelease().GetInstanceId()] = o.getArtistYear(ctx, record)
		labelCatnoMap[record.GetRelease().GetInstanceId()] = o.getLabelCatno(ctx, record, org, c.GetLabelRanking())
	}

	// Find the max index in the group of foldersets
	maxIndex := int32(1)
	for _, fs := range org.GetFoldersets() {
		if fs.GetIndex() > maxIndex {
			maxIndex = fs.GetIndex()
		}
	}

	// First sort the records into order
	var records []*sortingElement
	for index := int32(0); index <= maxIndex; index++ {
		var s pb.Sort
		var recs []*sortingElement
		for _, folderset := range org.GetFoldersets() {
			for _, record := range allRecords {
				if record.GetRelease().GetFolderId() == folderset.GetFolder() && folderset.GetIndex() == index {
					s = folderset.GetSort()
					recs = append(recs, &sortingElement{
						record:     record,
						sort:       folderset.GetSort(),
						artistYear: artistYearMap[record.GetRelease().GetInstanceId()],
						labelCatno: labelCatnoMap[record.GetRelease().GetInstanceId()],
					})
				}
			}
		}

		switch s {
		case pb.Sort_ADDITION_DATE:
			sort.SliceStable(recs, func(i, j int) bool {
				valI := recs[i].record.GetRelease().GetDateAdded()
				valJ := recs[j].record.GetRelease().GetDateAdded()
				if valI == 0 && valJ != 0 {
					return false
				}
				if valJ == 0 && valI != 0 {
					return true
				}
				return valI < valJ
			})
		case pb.Sort_ARTIST_YEAR:
			sort.SliceStable(recs, func(i, j int) bool {
				valI := recs[i].artistYear
				valJ := recs[j].artistYear
				if valI == "" && valJ != "" {
					return false
				}
				if valJ == "" && valI != "" {
					return true
				}
				return valI < valJ
			})
		case pb.Sort_LABEL_CATNO:
			sort.SliceStable(recs, func(i, j int) bool {
				valI := recs[i].labelCatno
				valJ := recs[j].labelCatno
				if valI == "" && valJ != "" {
					return false
				}
				if valJ == "" && valI != "" {
					return true
				}
				return valI < valJ
			})
		case pb.Sort_RELEASE_YEAR:
			sort.SliceStable(recs, func(i, j int) bool {
				valI := recs[i].record.GetRelease().GetReleaseDate()
				valJ := recs[j].record.GetRelease().GetReleaseDate()
				if valI == 0 && valJ != 0 {
					return false
				}
				if valJ == 0 && valI != 0 {
					return true
				}
				return valI < valJ
			})
		case pb.Sort_EARLIEST_RELEASE_YEAR:
			sort.SliceStable(recs, func(i, j int) bool {
				valI := recs[i].record.GetEarliestReleaseDate()
				valJ := recs[j].record.GetEarliestReleaseDate()
				if valI == 0 && valJ != 0 {
					return false
				}
				if valJ == 0 && valI != 0 {
					return true
				}
				if valI == valJ {
					rI := recs[i].record.GetRelease().GetReleaseDate()
					rJ := recs[j].record.GetRelease().GetReleaseDate()
					if rI == 0 && rJ != 0 {
						return false
					}
					if rJ == 0 && rI != 0 {
						return true
					}
					return rI < rJ
				}
				return valI < valJ
			})

		}

		records = append(records, recs...)
	}
	log.Printf("ORG found %v records for %v", len(records), org.GetName())

	ogMap := make(map[int64]int)
	for i, r := range records {
		log.Printf("POST SORT %v -> %v", i, r.record.GetRelease().GetInstanceId())
		ogMap[r.record.GetRelease().GetInstanceId()] = i
	}

	// Build out the width map
	sleeveMap := make(map[string]*pb.Sleeve)
	for _, sleeve := range user.GetConfig().GetSleeveConfig().GetAllowedSleeves() {
		sleeveMap[sleeve.GetName()] = sleeve
	}

	// Now lay out the records in the units
	var placements []*pb.Placement

	currSlot := 0
	currSlotWidth := float32(0)
	index := int32(0)
	currUnit := int32(1)

	// Add an infinite spill slot to the end of the slots
	org.Spaces = append(org.Spaces, &pb.Space{
		Name:  "Spill",
		Width: math.MaxFloat32,
		Units: 1,
	})

	var ordList []*groupingElement
	if org.GetGrouping().GetType() == pb.GroupingType_GROUPING_GROUP {
		currLabel := ""
		currElement := &groupingElement{records: make([]*pb.Record, 0)}
		for _, r := range records {
			if r.sort == pb.Sort_LABEL_CATNO {
				if o.getLabel(ctx, r.record, org, c.GetLabelRanking()) == currLabel {
					currElement.records = append(currElement.records, r.record)
				} else {
					if len(currElement.records) > 0 {
						ordList = append(ordList, currElement)
					}
					currLabel = o.getLabel(ctx, r.record, org, c.GetLabelRanking())
					currElement = &groupingElement{records: []*pb.Record{r.record}, id: time.Now().UnixNano()}
				}
			} else {
				if len(currElement.records) > 0 {
					ordList = append(ordList, currElement)
					currElement = &groupingElement{records: make([]*pb.Record, 0)}
				}
				ordList = append(ordList, &groupingElement{records: []*pb.Record{r.record}, id: time.Now().UnixNano()})
			}
		}

		if len(currElement.records) > 0 {
			ordList = append(ordList, currElement)
		}
	} else {
		nid := int64(1)
		for _, r := range records {
			ordList = append(ordList, &groupingElement{
				records: []*pb.Record{r.record},
				id:      nid,
			})
			nid++
		}
	}

	// Validate here
	seen := make(map[int64]bool)
	for _, entry := range ordList {
		if seen[entry.id] {
			log.Printf("ID CLASH")
		} else {
			seen[entry.id] = true
		}
	}

	log.Printf("ORDLIST: %v", len(ordList))

	defaultWidth := float32(0.0)
	defaultCount := float32(0.0)
	for _, element := range ordList {
		for _, r := range element.records {
			defaultWidth += r.GetWidth()
			if r.GetWidth() > 0 {
				defaultCount++
			}
		}
	}
	if defaultCount > 0 && org.GetMissingWidthHandling() == pb.MissingWidthHandling_MISSING_WIDTH_AVERAGE {
		defaultWidth /= defaultCount
	} else if org.GetMissingWidthHandling() == pb.MissingWidthHandling_MISSING_WIDTH_AVERAGE {
		defaultWidth = 1.0
	} else {
		defaultWidth = 0
	}

	log.Printf("FOUND DEFAULT WIDHT: %v", defaultWidth)

	// Let's run a check that these groups will actually fit on the shelves
	var nordList []*groupingElement
	for _, element := range ordList {
		fits := false
		for _, shelves := range org.GetSpaces() {
			if getWidth(element, org.GetDensity(), sleeveMap, defaultWidth) <= shelves.GetWidth() && shelves.GetName() != "Spill" {
				fits = true
			}
		}

		log.Printf("%v fits %v", element, fits)

		// Break out the group if it can't possible fit anywhere
		if !fits {
			for _, r := range element.records {
				nordList = append(nordList, &groupingElement{records: []*pb.Record{r}, id: r.GetRelease().GetInstanceId()})
			}
		} else {
			nordList = append(nordList, element)
		}
	}
	ordList = nordList

	log.Printf("NOW ORDLIST %v", len(ordList))

	ordMap := make(map[int64]*groupingElement)
	for _, entry := range ordList {
		log.Printf("ENTRY: %+v", entry)
		ordMap[entry.id] = entry
	}

	log.Printf("ORD MAP %v", len(ordMap))

	placed := make(map[int64]bool)
	i := 0
	for i < len(ordList) {
		log.Printf("Running %v", i)
		r := ordList[i]
		tripped := false

		// Skip records we've already placed
		if _, ok := placed[r.id]; ok {
			i++
			continue
		}

		width := getWidth(r, org.GetDensity(), sleeveMap, defaultWidth)

		log.Printf("Current %v with %v taken from %v", width, currSlotWidth, org.GetSpaces()[currSlot].GetWidth())

		// Current slot is full - move on to the next unit
		if currSlotWidth+width > org.GetSpaces()[currSlot].GetWidth() {
			log.Printf("Slot is full")

			if org.GetSpill().GetType() == pb.GroupSpill_SPILL_BREAK_ORDERING {
				// Fill out the slot
				edge := i + 1 + int(org.GetSpill().GetLookAhead())
				if org.GetSpill().GetLookAhead() < 0 {
					edge = len(ordList)
				}
				edge = min(edge, len(ordList))
				log.Printf("Looking ahead: %v -> %v", i+1, edge)
				for _, tr := range ordList[i+1 : edge] {
					if tr != nil {
						width := getWidth(tr, org.GetDensity(), sleeveMap, defaultWidth)
						log.Printf("Trying %v", width)
						if currSlotWidth+width <= org.GetSpaces()[currSlot].GetWidth() {
							str := fmt.Sprintf("Placing %v -> %v + %v / %v", tr.id, currSlotWidth, width, org.GetSpaces()[currSlot].GetWidth())
							placed[tr.id] = true
							placements = append(placements, &pb.Placement{
								Iid:           tr.id,
								Space:         org.GetSpaces()[currSlot].GetName(),
								Unit:          currUnit,
								Index:         index + 1,
								Width:         width,
								OriginalIndex: int32(ogMap[tr.id]),
								Observations:  str,
							})
							index += int32(len(tr.records))
							currSlotWidth += width
						}
					}
				}
			}

			tripped = true
			currUnit++
			currSlotWidth = 0
		}

		if currUnit > org.GetSpaces()[currSlot].GetUnits() {
			currUnit = 1
			currSlot++
			currSlotWidth = 0

			// If we're starting a new slot, let's start afresh
			tripped = true
		}

		// If we've moved to a new slot or a new unit, let's start afresh to avoid misplacing
		if tripped {
			continue
		}

		placed[r.id] = true
		placements = append(placements, &pb.Placement{
			Iid:           r.id,
			Space:         org.GetSpaces()[currSlot].GetName(),
			Unit:          currUnit,
			Index:         index + 1,
			Width:         width,
			OriginalIndex: int32(ogMap[r.id]),
			Observations:  "regular",
		})
		index += int32(len(r.records))
		currSlotWidth += width
		i++
	}

	log.Printf("PLACEMENTS %v", len(placements))

	// Expand the placements
	var nplacements []*pb.Placement
	for _, entry := range placements {
		log.Printf("EXPANDING: %v -> %+v", entry, ordMap[entry.GetIid()])
		for ri, r := range ordMap[entry.GetIid()].records {
			nplacements = append(nplacements, &pb.Placement{
				Iid:           r.GetRelease().GetInstanceId(),
				Space:         entry.GetSpace(),
				Unit:          entry.GetUnit(),
				Index:         entry.GetIndex() + int32(ri),
				Width:         getWidth(&groupingElement{records: []*pb.Record{r}}, org.GetDensity(), sleeveMap, defaultWidth),
				OriginalIndex: int32(ogMap[r.GetRelease().GetInstanceId()]),
				Observations:  entry.GetObservations(),
			})
		}
	}

	return &pb.OrganisationSnapshot{
		Hash:       getHash(nplacements),
		Placements: nplacements,
		Date:       time.Now().UnixNano(),
	}, nil
}
