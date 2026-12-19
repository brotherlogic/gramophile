package org

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brotherlogic/gramophile/db"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pbd "github.com/brotherlogic/discogs/proto"
	pb "github.com/brotherlogic/gramophile/proto"
	kbpb "github.com/brotherlogic/kubebrainz/proto"

	pstore_client "github.com/brotherlogic/pstore/client"
)

func getTestContext(userid int) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "auth-token", fmt.Sprintf("%v", userid))
}

func getTestContextBeta(userid int) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "auth-token", fmt.Sprintf("%v", userid))
}

func TestJoinOrdering(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	err := d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1234, FolderId: 12, Labels: []*pbd.Label{{Name: "CCC", Id: 1}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}
	err = d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1235, FolderId: 13, Labels: []*pbd.Label{{Name: "BBB", Id: 3}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}
	err = d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1236, FolderId: 14, Labels: []*pbd.Label{{Name: "AAA", Id: 3}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}

	user := &pb.StoredUser{User: &pbd.User{DiscogsUserId: 123}, Auth: &pb.GramophileAuth{Token: "123"}}

	orglogic, _ := GetOrg(d)
	snap, err := orglogic.BuildSnapshot(ctx, user, &pb.Organisation{
		Name: "testing",
		Foldersets: []*pb.FolderSet{
			{
				Name:   "testing",
				Folder: 12,
				Index:  1,
				Sort:   pb.Sort_LABEL_CATNO,
			},
			{
				Name:   "testing2",
				Folder: 14,
				Index:  1,
				Sort:   pb.Sort_LABEL_CATNO,
			},
			{
				Name:   "testing3",
				Folder: 13,
				Index:  2,
				Sort:   pb.Sort_LABEL_CATNO,
			}},
		Spaces: []*pb.Space{
			{
				Name:  "Main Shelves",
				Units: 1,
				Width: 100,
			}},
	}, &pb.OrganisationConfig{})

	for _, entry := range snap.GetPlacements() {
		if entry.GetIndex() == 1 {
			if entry.GetIid() != 1236 {
				t.Errorf("AAA was not first: %v", snap.GetPlacements())
			}
		}

		if entry.GetIndex() == 2 {
			if entry.GetIid() != 1234 {
				t.Errorf("CCC was not second: %v", snap.GetPlacements())
			}
		}

		if entry.GetIndex() == 3 {
			if entry.GetIid() != 1235 {
				t.Errorf("BBB was not third: %v", snap.GetPlacements())
			}
		}
	}

}

func TestLabelRanking(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	err := d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1234, FolderId: 12, Labels: []*pbd.Label{{Name: "AAA", Id: 1}, {Name: "ZZZ", Id: 2}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}
	err = d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1235, FolderId: 12, Labels: []*pbd.Label{{Name: "CCC", Id: 3}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}

	user := &pb.StoredUser{User: &pbd.User{DiscogsUserId: 123}, Auth: &pb.GramophileAuth{Token: "123"}}

	orglogic, _ := GetOrg(d)
	snap, err := orglogic.BuildSnapshot(ctx, user, &pb.Organisation{
		Name: "testing",
		Foldersets: []*pb.FolderSet{
			{
				Name:   "testing",
				Folder: 12,
				Index:  1,
				Sort:   pb.Sort_LABEL_CATNO,
			}},
		Spaces: []*pb.Space{
			{
				Name:  "Main Shelves",
				Units: 1,
				Width: 100,
			}},
	}, &pb.OrganisationConfig{
		LabelRanking: []*pb.LabelWeight{{LabelId: 2, Weight: 2.0}},
	})

	// First record should come after the second
	if len(snap.GetPlacements()) != 2 {
		t.Fatalf("SHould be two placements: %v", snap)
	}

	if snap.GetPlacements()[0].GetIid() == 1234 {
		t.Errorf("1234 should come after 1235: %v", snap)
	}
}

type fakeOrgClient struct{}

func (f *fakeOrgClient) GetArtist(ctx context.Context, req *kbpb.GetArtistRequest, _ ...grpc.CallOption) (*kbpb.GetArtistResponse, error) {
	switch req.GetArtist() {
	case "The Beatles":
		return &kbpb.GetArtistResponse{ArtistSort: "Beatles, The"}, nil
	}
	return nil, status.Errorf(codes.NotFound, "could not find %v", req)
}

func (f *fakeOrgClient) GetStatus(ctx context.Context, req *kbpb.GetStatusRequest, _ ...grpc.CallOption) (*kbpb.GetStatusResponse, error) {
	return &kbpb.GetStatusResponse{}, nil
}

func TestOrderByArtist(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	err := d.SaveRecord(ctx, 123, &pb.Record{
		Release: &pbd.Release{
			InstanceId: 1234,
			FolderId:   12,
			Artists:    []*pbd.Artist{{Name: "The Beatles"}},
			Labels:     []*pbd.Label{{Name: "AAA", Id: 1}, {Name: "ZZZ", Id: 2}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}
	err = d.SaveRecord(ctx, 123, &pb.Record{
		Release: &pbd.Release{
			InstanceId: 1235,
			FolderId:   12,
			Artists:    []*pbd.Artist{{Name: "The Rolling Stones"}},
			Labels:     []*pbd.Label{{Name: "CCC", Id: 3}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}

	err = d.SaveRecord(ctx, 123, &pb.Record{
		Release: &pbd.Release{
			InstanceId: 1236,
			FolderId:   12,
			Artists:    []*pbd.Artist{{Name: "Black Sabbath"}},
			Labels:     []*pbd.Label{{Name: "CCC", Id: 3}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}

	user := &pb.StoredUser{User: &pbd.User{DiscogsUserId: 123}, Auth: &pb.GramophileAuth{Token: "123"}}

	orglogic, _ := GetOrg(d, &fakeOrgClient{})
	snap, err := orglogic.BuildSnapshot(ctx, user, &pb.Organisation{
		Name: "testing",
		Foldersets: []*pb.FolderSet{
			{
				Name:   "testing",
				Folder: 12,
				Index:  1,
				Sort:   pb.Sort_ARTIST_YEAR,
			}},
		Spaces: []*pb.Space{
			{
				Name:  "Main Shelves",
				Units: 1,
				Width: 100,
			}},
	}, &pb.OrganisationConfig{
		LabelRanking: []*pb.LabelWeight{{LabelId: 2, Weight: 2.0}},
	})

	// First record should come after the second
	if len(snap.GetPlacements()) != 3 {
		t.Fatalf("SHould be two placements: %v", snap)
	}

	if snap.GetPlacements()[0].GetIid() != 1234 {
		t.Errorf("1234 should be first: %v", snap.GetPlacements()[0])
	}

	if snap.GetPlacements()[1].GetIid() != 1236 {
		t.Errorf("1236 should be second: %v", snap.GetPlacements()[1])
	}

	if snap.GetPlacements()[2].GetIid() != 1235 {
		t.Errorf("1235 should be third: %v", snap.GetPlacements()[2])
	}
}

func TestSortingFallbackAdditionDate(t *testing.T) {
	ctx := getTestContext(123)
	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)

	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1234, FolderId: 12, DateAdded: 0}})
	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1235, FolderId: 12, DateAdded: 100}})
	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1236, FolderId: 12, DateAdded: 50}})

	user := &pb.StoredUser{User: &pbd.User{DiscogsUserId: 123}}
	orglogic, _ := GetOrg(d, &fakeOrgClient{})
	snap, _ := orglogic.BuildSnapshot(ctx, user, &pb.Organisation{
		Foldersets: []*pb.FolderSet{{Folder: 12, Index: 1, Sort: pb.Sort_ADDITION_DATE}},
		Spaces:     []*pb.Space{{Name: "Main", Units: 1, Width: 100}},
	}, &pb.OrganisationConfig{})

	if len(snap.GetPlacements()) != 3 {
		t.Fatalf("Should be 3 placements: %v", snap)
	}
	if snap.GetPlacements()[0].GetIid() != 1236 {
		t.Errorf("1236 should be first: %v", snap.GetPlacements()[0])
	}
	if snap.GetPlacements()[1].GetIid() != 1235 {
		t.Errorf("1235 should be second: %v", snap.GetPlacements()[1])
	}
	if snap.GetPlacements()[2].GetIid() != 1234 {
		t.Errorf("1234 should be third (fallback to end): %v", snap.GetPlacements()[2])
	}
}

func TestSortingFallbackReleaseYear(t *testing.T) {
	ctx := getTestContext(123)
	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)

	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1234, FolderId: 12, ReleaseDate: 0}})
	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1235, FolderId: 12, ReleaseDate: 2000}})
	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1236, FolderId: 12, ReleaseDate: 1990}})

	user := &pb.StoredUser{User: &pbd.User{DiscogsUserId: 123}}
	orglogic, _ := GetOrg(d, &fakeOrgClient{})
	snap, _ := orglogic.BuildSnapshot(ctx, user, &pb.Organisation{
		Foldersets: []*pb.FolderSet{{Folder: 12, Index: 1, Sort: pb.Sort_RELEASE_YEAR}},
		Spaces:     []*pb.Space{{Name: "Main", Units: 1, Width: 100}},
	}, &pb.OrganisationConfig{})

	if len(snap.GetPlacements()) != 3 {
		t.Fatalf("Should be 3 placements: %v", snap)
	}
	if snap.GetPlacements()[0].GetIid() != 1236 {
		t.Errorf("1236 should be first: %v", snap.GetPlacements()[0])
	}
	if snap.GetPlacements()[1].GetIid() != 1235 {
		t.Errorf("1235 should be second: %v", snap.GetPlacements()[1])
	}
	if snap.GetPlacements()[2].GetIid() != 1234 {
		t.Errorf("1234 should be third (fallback to end): %v", snap.GetPlacements()[2])
	}
}

func TestSortingFallbackLabelCatno(t *testing.T) {
	ctx := getTestContext(123)
	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)

	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1234, FolderId: 12, Labels: []*pbd.Label{}}})
	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1235, FolderId: 12, Labels: []*pbd.Label{{Name: "ZZZ", Catno: "1"}}}})
	d.SaveRecord(ctx, 123, &pb.Record{Release: &pbd.Release{InstanceId: 1236, FolderId: 12, Labels: []*pbd.Label{{Name: "AAA", Catno: "1"}}}})

	user := &pb.StoredUser{User: &pbd.User{DiscogsUserId: 123}}
	orglogic, _ := GetOrg(d, &fakeOrgClient{})
	snap, _ := orglogic.BuildSnapshot(ctx, user, &pb.Organisation{
		Foldersets: []*pb.FolderSet{{Folder: 12, Index: 1, Sort: pb.Sort_LABEL_CATNO}},
		Spaces:     []*pb.Space{{Name: "Main", Units: 1, Width: 100}},
	}, &pb.OrganisationConfig{})

	if len(snap.GetPlacements()) != 3 {
		t.Fatalf("Should be 3 placements: %v", snap)
	}
	if snap.GetPlacements()[0].GetIid() != 1236 {
		t.Errorf("1236 should be first: %v", snap.GetPlacements()[0])
	}
	if snap.GetPlacements()[1].GetIid() != 1235 {
		t.Errorf("1235 should be second: %v", snap.GetPlacements()[1])
	}
	if snap.GetPlacements()[2].GetIid() != 1234 {
		t.Errorf("1234 should be third (fallback to end): %v", snap.GetPlacements()[2])
	}
}

func TestDensityCalculations(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	// Add a Double LP (quantity 2) and a Single LP (quantity 1)
	err := d.SaveRecord(ctx, 123, &pb.Record{
		Release: &pbd.Release{
			InstanceId: 1234,
			FolderId:   12,
			Formats:    []*pbd.Format{{Quantity: 2}},
			Labels:     []*pbd.Label{{Name: "AAA", Id: 1}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}
	err = d.SaveRecord(ctx, 123, &pb.Record{
		Release: &pbd.Release{
			InstanceId: 1235,
			FolderId:   12,
			Formats:    []*pbd.Format{{Quantity: 1}},
			Labels:     []*pbd.Label{{Name: "BBB", Id: 2}}}})
	if err != nil {
		t.Fatalf("Can't init save record: %v", err)
	}

	user := &pb.StoredUser{User: &pbd.User{DiscogsUserId: 123}, Auth: &pb.GramophileAuth{Token: "123"}}

	orglogic, _ := GetOrg(d, &fakeOrgClient{})

	// Shelf width is 2. Double LP takes 2, Single takes 1.
	// With pb.Density_COUNT, they both take 1.
	// With pb.Density_DISKS, Double takes 2, Single takes 1.

	snap, err := orglogic.BuildSnapshot(ctx, user, &pb.Organisation{
		Name:    "testing",
		Density: pb.Density_DISKS,
		Foldersets: []*pb.FolderSet{
			{
				Name:   "testing",
				Folder: 12,
				Index:  1,
				Sort:   pb.Sort_LABEL_CATNO,
			}},
		Spaces: []*pb.Space{
			{
				Name:  "Main Shelves",
				Units: 1,
				Width: 2, // Only space for 2 disks
			}},
	}, &pb.OrganisationConfig{})

	if err != nil {
		t.Fatalf("BuildSnapshot failed: %v", err)
	}

	// 1234 has label AAA, so it should be first. It takes 2 disks, filling the shelf.
	// 1235 has label BBB, so it should be second. It takes 1 disk, spilling the shelf.
	if len(snap.GetPlacements()) != 2 {
		t.Fatalf("Should be two placements: %v", snap)
	}

	for _, p := range snap.GetPlacements() {
		if p.GetIid() == 1234 && p.GetSpace() != "Main Shelves" {
			t.Errorf("1234 should be in Main Shelves, got %v", p.GetSpace())
		}
		if p.GetIid() == 1235 && p.GetSpace() != "Spill" {
			t.Errorf("1235 should be in Spill, got %v", p.GetSpace())
		}
	}
}

func TestResolvePrimaryLabel(t *testing.T) {
	tests := []struct {
		name    string
		record  *pb.Record
		weights []*pb.LabelWeight
		want    string
	}{
		{
			name:   "nil record returns empty string",
			record: nil,
			want:   "",
		},
		{
			name:   "nil release returns empty string",
			record: &pb.Record{},
			want:   "",
		},
		{
			name:   "unlabeled release with nil labels returns empty string",
			record: &pb.Record{Release: &pbd.Release{InstanceId: 1}},
			want:   "",
		},
		{
			name:   "unlabeled release with empty labels returns empty string",
			record: &pb.Record{Release: &pbd.Release{InstanceId: 2, Labels: []*pbd.Label{}}},
			want:   "",
		},
		{
			name: "single label release preserves verbatim name",
			record: &pb.Record{Release: &pbd.Release{
				Labels: []*pbd.Label{{Id: 10, Name: "Blue Note"}},
			}},
			want: "Blue Note",
		},
		{
			name: "multi-label case-insensitive alphabetical tie-breaking",
			record: &pb.Record{Release: &pbd.Release{
				Labels: []*pbd.Label{
					{Id: 1, Name: "Zebra"},
					{Id: 2, Name: "alpha"},
					{Id: 3, Name: "Beta"},
				},
			}},
			want: "alpha",
		},
		{
			name: "multi-label numeric prefix alphabetical tie-breaking",
			record: &pb.Record{Release: &pbd.Release{
				Labels: []*pbd.Label{
					{Id: 1, Name: "Sub Pop"},
					{Id: 2, Name: "4AD"},
				},
			}},
			want: "4AD",
		},
		{
			name: "weight strictly greater than 0.5 overrides alphabetically first label",
			record: &pb.Record{Release: &pbd.Release{
				Labels: []*pbd.Label{
					{Id: 1, Name: "AAA"},
					{Id: 2, Name: "ZZZ"},
				},
			}},
			weights: []*pb.LabelWeight{{LabelId: 2, Weight: 2.0}},
			want:    "ZZZ",
		},
		{
			name: "weight equal to threshold 0.5 does not override",
			record: &pb.Record{Release: &pbd.Release{
				Labels: []*pbd.Label{
					{Id: 1, Name: "AAA"},
					{Id: 2, Name: "ZZZ"},
				},
			}},
			weights: []*pb.LabelWeight{{LabelId: 2, Weight: 0.5}},
			want:    "AAA",
		},
		{
			name: "weight below threshold 0.5 does not override",
			record: &pb.Record{Release: &pbd.Release{
				Labels: []*pbd.Label{
					{Id: 1, Name: "AAA"},
					{Id: 2, Name: "ZZZ"},
				},
			}},
			weights: []*pb.LabelWeight{{LabelId: 2, Weight: 0.4}},
			want:    "AAA",
		},
		{
			name: "multiple weighted labels pick highest weight above 0.5 and keep earlier on tie",
			record: &pb.Record{Release: &pbd.Release{
				Labels: []*pbd.Label{
					{Id: 1, Name: "AAA"},
					{Id: 2, Name: "MMM"},
					{Id: 3, Name: "ZZZ"},
				},
			}},
			weights: []*pb.LabelWeight{
				{LabelId: 2, Weight: 1.5},
				{LabelId: 3, Weight: 1.5},
			},
			want: "MMM",
		},
		{
			name: "preserves original casing, punctuation, and non-ASCII characters",
			record: &pb.Record{Release: &pbd.Release{
				Labels: []*pbd.Label{
					{Id: 1, Name: "Warp Records (UK) — Café & Co."},
					{Id: 2, Name: "zzz"},
				},
			}},
			want: "Warp Records (UK) — Café & Co.",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolvePrimaryLabel(tc.record, tc.weights)
			if got != tc.want {
				t.Errorf("ResolvePrimaryLabel() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolvePrimaryLabel_DoesNotMutateInputSlice(t *testing.T) {
	labels := []*pbd.Label{
		{Id: 1, Name: "ZZZ"},
		{Id: 2, Name: "MMM"},
		{Id: 3, Name: "AAA"},
	}
	rec := &pb.Record{
		Release: &pbd.Release{
			InstanceId: 42,
			Labels:     labels,
		},
	}

	got := ResolvePrimaryLabel(rec, nil)
	if got != "AAA" {
		t.Fatalf("ResolvePrimaryLabel() = %q, want %q", got, "AAA")
	}

	wantOrder := []string{"ZZZ", "MMM", "AAA"}
	if len(rec.GetRelease().GetLabels()) != len(wantOrder) {
		t.Fatalf("labels length = %d, want %d", len(rec.GetRelease().GetLabels()), len(wantOrder))
	}
	for i, wantName := range wantOrder {
		if gotName := rec.GetRelease().GetLabels()[i].GetName(); gotName != wantName {
			t.Errorf("labels[%d].Name = %q, want %q (input slice was mutated)", i, gotName, wantName)
		}
	}
}

func TestGetLabelDelegatesToResolvePrimaryLabel(t *testing.T) {
	rec := &pb.Record{
		Release: &pbd.Release{
			InstanceId: 99,
			Labels: []*pbd.Label{
				{Id: 1, Name: "ZZZ"},
				{Id: 2, Name: "Warp Records (UK)"},
			},
		},
	}
	ws := []*pb.LabelWeight{{LabelId: 1, Weight: 1.5}}

	resolved := ResolvePrimaryLabel(rec, ws)
	got := (&Org{}).getLabel(context.Background(), rec, nil, ws)
	want := strings.ToLower(resolved)
	if got != want {
		t.Errorf("getLabel() = %q, want %q", got, want)
	}

	if rec.GetRelease().GetLabels()[0].GetName() != "ZZZ" || rec.GetRelease().GetLabels()[1].GetName() != "Warp Records (UK)" {
		t.Errorf("getLabel() mutated input labels order: %v", rec.GetRelease().GetLabels())
	}
}
