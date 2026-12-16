package validatorlogic

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	dpb "github.com/brotherlogic/discogs/proto"
	"github.com/brotherlogic/gramophile/db"
	gpb "github.com/brotherlogic/gramophile/proto"
	pqpb "github.com/brotherlogic/printqueue/proto"
	pstore_client "github.com/brotherlogic/pstore/client"
	rspb "github.com/brotherlogic/pstore/proto"
)

type mockPrintQueueClient struct {
	printedMoves []*pqpb.PrintRequest
	attempts     int
	err          error
}

func (m *mockPrintQueueClient) Print(ctx context.Context, req *pqpb.PrintRequest) (*pqpb.PrintResponse, error) {
	m.attempts++
	if m.err != nil {
		return nil, m.err
	}
	m.printedMoves = append(m.printedMoves, req)
	return &pqpb.PrintResponse{Id: fmt.Sprintf("print-%d", len(m.printedMoves))}, nil
}

type mockMoveDB struct {
	db.Database
	moves []*gpb.PrintMove
	saved []*gpb.PrintMove
}

func (m *mockMoveDB) LoadPrintMoves(ctx context.Context, userId int32) ([]*gpb.PrintMove, error) {
	return m.moves, nil
}

func (m *mockMoveDB) SavePrintMove(ctx context.Context, userId int32, move *gpb.PrintMove) error {
	m.saved = append(m.saved, move)
	return nil
}

func TestBuildRepresentation_Shuffle(t *testing.T) {
	move := &gpb.PrintMove{
		Index:  1,
		Record: "Test Artist - Test Album",
		Type:   gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
		Origin: &gpb.Location{
			LocationName: "Shelf A",
			Shelf:        "1",
			Slot:         2,
		},
		Destination: &gpb.Location{
			LocationName: "Shelf B",
			Shelf:        "1",
			Slot:         3,
		},
	}

	lines := buildRepresentation(move)
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 lines, got %v", lines)
	}

	if lines[1] != "Gramophile Shuffle: " {
		t.Errorf("expected lines[1] to be 'Gramophile Shuffle: ', got %q", lines[1])
	}
}

func TestBuildRepresentation_Move(t *testing.T) {
	move := &gpb.PrintMove{
		Index:  1,
		Record: "Test Artist - Test Album",
		Type:   gpb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
		Origin: &gpb.Location{
			LocationName: "Shelf A",
			Shelf:        "1",
			Slot:         2,
		},
		Destination: &gpb.Location{
			LocationName: "Shelf B",
			Shelf:        "1",
			Slot:         3,
		},
	}

	lines := buildRepresentation(move)
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 lines, got %v", lines)
	}

	if lines[1] != "Gramophile Move: " {
		t.Errorf("expected lines[1] to be 'Gramophile Move: ', got %q", lines[1])
	}
}

func TestRunPrintLoop_SortsByIndex(t *testing.T) {
	ctx := context.Background()

	moves := []*gpb.PrintMove{
		{
			Index:   3,
			Iid:     300,
			Record:  "Artist 3 - Album 3",
			Type:    gpb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
			Printed: false,
			Origin: &gpb.Location{
				LocationName: "Shelf A",
				Shelf:        "1",
				Slot:         1,
			},
			Destination: &gpb.Location{
				LocationName: "Shelf B",
				Shelf:        "1",
				Slot:         1,
			},
		},
		{
			Index:   1,
			Iid:     100,
			Record:  "Artist 1 - Album 1",
			Type:    gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
			Printed: false,
			Origin: &gpb.Location{
				LocationName: "Shelf A",
				Shelf:        "1",
				Slot:         2,
			},
			Destination: &gpb.Location{
				LocationName: "Shelf B",
				Shelf:        "1",
				Slot:         2,
			},
		},
		{
			Index:   2,
			Iid:     200,
			Record:  "Artist 2 - Album 2",
			Type:    gpb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
			Printed: false,
			Origin: &gpb.Location{
				LocationName: "Shelf A",
				Shelf:        "1",
				Slot:         3,
			},
			Destination: &gpb.Location{
				LocationName: "Shelf B",
				Shelf:        "1",
				Slot:         3,
			},
		},
	}

	mockDB := &mockMoveDB{moves: moves}
	mockClient := &mockPrintQueueClient{}

	user := &gpb.StoredUser{
		User: &dpb.User{DiscogsUserId: 123},
	}

	err := runPrintLoopWithClient(ctx, mockDB, user, mockClient)
	if err != nil {
		t.Fatalf("runPrintLoopWithClient returned error: %v", err)
	}

	if len(mockClient.printedMoves) != 3 {
		t.Fatalf("expected 3 printed moves, got %d", len(mockClient.printedMoves))
	}

	expectedIndices := []string{"Index 1", "Index 2", "Index 3"}
	for i, req := range mockClient.printedMoves {
		if len(req.Lines) == 0 {
			t.Fatalf("move %d has empty lines", i)
		}
		if req.Lines[0] != expectedIndices[i] {
			t.Errorf("move %d: expected first line to be %q, got %q", i, expectedIndices[i], req.Lines[0])
		}
	}
}

func TestRunPrintLoop_SkipsAlreadyPrinted(t *testing.T) {
	ctx := context.Background()

	moves := []*gpb.PrintMove{
		{
			Index:   1,
			Iid:     100,
			Record:  "Artist 1 - Album 1",
			Type:    gpb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
			Printed: true,
			Origin: &gpb.Location{
				LocationName: "Shelf A",
				Shelf:        "1",
				Slot:         1,
			},
			Destination: &gpb.Location{
				LocationName: "Shelf B",
				Shelf:        "1",
				Slot:         1,
			},
		},
		{
			Index:   2,
			Iid:     200,
			Record:  "Artist 2 - Album 2",
			Type:    gpb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
			Printed: false,
			Origin: &gpb.Location{
				LocationName: "Shelf A",
				Shelf:        "1",
				Slot:         2,
			},
			Destination: &gpb.Location{
				LocationName: "Shelf B",
				Shelf:        "1",
				Slot:         2,
			},
		},
	}

	mockDB := &mockMoveDB{moves: moves}
	mockClient := &mockPrintQueueClient{}

	user := &gpb.StoredUser{
		User: &dpb.User{DiscogsUserId: 123},
	}

	err := runPrintLoopWithClient(ctx, mockDB, user, mockClient)
	if err != nil {
		t.Fatalf("runPrintLoopWithClient returned error: %v", err)
	}

	if len(mockClient.printedMoves) != 1 {
		t.Fatalf("expected 1 printed move, got %d", len(mockClient.printedMoves))
	}

	if mockClient.printedMoves[0].Lines[0] != "Index 2" {
		t.Errorf("expected printed move to have 'Index 2', got %q", mockClient.printedMoves[0].Lines[0])
	}
}

func TestRunPrintLoop_IntegrationWithTestDB(t *testing.T) {
	ctx := context.Background()
	pstore := pstore_client.GetTestClient()
	tdb := db.NewTestDB(pstore)

	userId := int32(456)
	move := &gpb.PrintMove{
		Index:   1,
		Iid:     101,
		Record:  "Artist - Album",
		Type:    gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
		Printed: false,
		Origin: &gpb.Location{
			LocationName: "Shelf A",
			Shelf:        "1",
			Slot:         1,
		},
		Destination: &gpb.Location{
			LocationName: "Shelf B",
			Shelf:        "1",
			Slot:         1,
		},
	}

	err := tdb.SavePrintMove(ctx, userId, move)
	if err != nil {
		t.Fatalf("unable to save print move: %v", err)
	}

	mockClient := &mockPrintQueueClient{}
	user := &gpb.StoredUser{
		User: &dpb.User{DiscogsUserId: userId},
	}

	err = runPrintLoopWithClient(ctx, tdb, user, mockClient)
	if err != nil {
		t.Fatalf("runPrintLoopWithClient failed: %v", err)
	}

	if len(mockClient.printedMoves) != 1 {
		t.Fatalf("expected 1 move printed, got %d", len(mockClient.printedMoves))
	}

	loadedMoves, err := tdb.LoadPrintMoves(ctx, userId)
	if err != nil {
		t.Fatalf("unable to load print moves: %v", err)
	}

	if len(loadedMoves) != 1 {
		t.Fatalf("expected 1 loaded move, got %d", len(loadedMoves))
	}

	if !loadedMoves[0].Printed {
		t.Errorf("expected move to be marked printed")
	}

	if loadedMoves[0].PrintId == "" {
		t.Errorf("expected PrintId to be set")
	}
}

func TestBuildRepresentation_GroupedLabelShuffle(t *testing.T) {
	tests := []struct {
		name     string
		move     *gpb.PrintMove
		expected []string
	}{
		{
			name: "standard grouped label shuffle with context",
			move: &gpb.PrintMove{
				Index:       7,
				Iid:         0,
				Record:      "Ignored Record",
				Type:        gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
				Label:       "Blue Note",
				GroupedIids: []int64{101, 205, 309},
				Origin: &gpb.Location{
					LocationName: "Main",
					Shelf:        "A",
					Slot:         1,
					Before: []*gpb.Context{
						{Record: "Prev Artist 1 - Prev Album 1"},
						{Record: "Prev Artist 2 - Prev Album 2"},
					},
					After: []*gpb.Context{
						{Record: "Next Artist 1 - Next Album 1"},
					},
				},
				Destination: &gpb.Location{
					LocationName: "Main",
					Shelf:        "A",
					Slot:         2,
					Before: []*gpb.Context{
						{Record: "Dest Prev Artist - Dest Prev Album"},
					},
					After: []*gpb.Context{
						{Record: "Dest Next Artist 1 - Dest Next Album 1"},
						{Record: "Dest Next Artist 2 - Dest Next Album 2"},
					},
				},
			},
			expected: []string{
				"Index 7",
				"Gramophile Shuffle: ",
				"Label: Blue Note",
				"Main [A-1]",
				"Prev Artist 1 - Prev Album 1",
				"Prev Artist 2 - Prev Album 2",
				"Label Move: Blue Note",
				"Next Artist 1 - Next Album 1",
				"",
				"Main [A-2]",
				"Dest Prev Artist - Dest Prev Album",
				"Label Move: Blue Note",
				"Dest Next Artist 1 - Dest Next Album 1",
				"Dest Next Artist 2 - Dest Next Album 2",
			},
		},
		{
			name: "zero or empty context",
			move: &gpb.PrintMove{
				Index:       12,
				Iid:         0,
				Type:        gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
				Label:       "Sub Pop",
				GroupedIids: []int64{11, 22},
				Origin: &gpb.Location{
					LocationName: "Shelf A",
					Shelf:        "1",
					Slot:         3,
				},
				Destination: &gpb.Location{
					LocationName: "Shelf A",
					Shelf:        "1",
					Slot:         4,
				},
			},
			expected: []string{
				"Index 12",
				"Gramophile Shuffle: ",
				"Label: Sub Pop",
				"Shelf A [1-3]",
				"Label Move: Sub Pop",
				"",
				"Shelf A [1-4]",
				"Label Move: Sub Pop",
			},
		},
		{
			name: "asymmetric snapshot boundaries",
			move: &gpb.PrintMove{
				Index:       3,
				Iid:         0,
				Type:        gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
				Label:       "4AD",
				GroupedIids: []int64{1, 2},
				Origin: &gpb.Location{
					LocationName: "Main",
					Shelf:        "B",
					Slot:         1,
					After: []*gpb.Context{
						{Record: "After Origin - Track"},
					},
				},
				Destination: &gpb.Location{
					LocationName: "Main",
					Shelf:        "B",
					Slot:         2,
					Before: []*gpb.Context{
						{Record: "Before Dest - Track"},
					},
				},
			},
			expected: []string{
				"Index 3",
				"Gramophile Shuffle: ",
				"Label: 4AD",
				"Main [B-1]",
				"Label Move: 4AD",
				"After Origin - Track",
				"",
				"Main [B-2]",
				"Before Dest - Track",
				"Label Move: 4AD",
			},
		},
		{
			name: "verbatim mixed-case punctuation and non-ASCII label name",
			move: &gpb.PrintMove{
				Index:       99,
				Iid:         0,
				Type:        gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
				Label:       "Éditions Mego — Sub Pop, Inc. (USA) & Co. [日本盤]",
				GroupedIids: []int64{10, 20, 30, 40},
				Origin: &gpb.Location{
					LocationName: "Rack 1",
					Shelf:        "2",
					Slot:         5,
					Before:       []*gpb.Context{{Record: "Before Artist - Album"}},
				},
				Destination: &gpb.Location{
					LocationName: "Rack 1",
					Shelf:        "2",
					Slot:         6,
					After:        []*gpb.Context{{Record: "After Artist - Album"}},
				},
			},
			expected: []string{
				"Index 99",
				"Gramophile Shuffle: ",
				"Label: Éditions Mego — Sub Pop, Inc. (USA) & Co. [日本盤]",
				"Rack 1 [2-5]",
				"Before Artist - Album",
				"Label Move: Éditions Mego — Sub Pop, Inc. (USA) & Co. [日本盤]",
				"",
				"Rack 1 [2-6]",
				"Label Move: Éditions Mego — Sub Pop, Inc. (USA) & Co. [日本盤]",
				"After Artist - Album",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildRepresentation(tc.move)
			if !reflect.DeepEqual(got, tc.expected) {
				t.Errorf("buildRepresentation mismatch:\n got: %#v\nwant: %#v", got, tc.expected)
			}
		})
	}
}

func TestBuildRepresentation_PreservesNonGrouped(t *testing.T) {
	tests := []struct {
		name     string
		move     *gpb.PrintMove
		expected []string
	}{
		{
			name: "individual shuffle with empty label",
			move: &gpb.PrintMove{
				Index:  4,
				Iid:    555,
				Record: "Solo Artist - Solo Album",
				Type:   gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
				Label:  "",
				Origin: &gpb.Location{
					LocationName: "Shelf A",
					Shelf:        "1",
					Slot:         2,
					Before:       []*gpb.Context{{Record: "Origin Before - Record"}},
					After:        []*gpb.Context{{Record: "Origin After - Record"}},
				},
				Destination: &gpb.Location{
					LocationName: "Shelf A",
					Shelf:        "1",
					Slot:         3,
					Before:       []*gpb.Context{{Record: "Dest Before - Record"}},
					After:        []*gpb.Context{{Record: "Dest After - Record"}},
				},
			},
			expected: []string{
				"Index 4",
				"Gramophile Shuffle: ",
				"Solo Artist - Solo Album",
				"Shelf A [1-2]",
				"Origin Before - Record",
				"Solo Artist - Solo Album",
				"Origin After - Record",
				"",
				"Shelf A [1-3]",
				"Dest Before - Record",
				"Solo Artist - Solo Album",
				"Dest After - Record",
			},
		},
		{
			name: "primary move with empty label",
			move: &gpb.PrintMove{
				Index:  5,
				Iid:    666,
				Record: "Primary Artist - Primary Album",
				Type:   gpb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
				Label:  "",
				Origin: &gpb.Location{
					LocationName: "Shelf A",
					Shelf:        "1",
					Slot:         2,
				},
				Destination: &gpb.Location{
					LocationName: "Shelf B",
					Shelf:        "2",
					Slot:         1,
				},
			},
			expected: []string{
				"Index 5",
				"Gramophile Move: ",
				"Primary Artist - Primary Album",
				"Shelf A [1-2]",
				"Primary Artist - Primary Album",
				"",
				"Shelf B [2-1]",
				"Primary Artist - Primary Album",
			},
		},
		{
			name: "primary move with non-empty label stays individual",
			move: &gpb.PrintMove{
				Index:  6,
				Iid:    777,
				Record: "Primary Artist - Blue Note Album",
				Type:   gpb.PrintMoveType_PRINT_MOVE_TYPE_MOVE,
				Label:  "Blue Note",
				Origin: &gpb.Location{
					LocationName: "Shelf A",
					Shelf:        "1",
					Slot:         2,
					Before:       []*gpb.Context{{Record: "Before - One"}},
				},
				Destination: &gpb.Location{
					LocationName: "Shelf A",
					Shelf:        "1",
					Slot:         4,
					After:        []*gpb.Context{{Record: "After - Two"}},
				},
			},
			expected: []string{
				"Index 6",
				"Gramophile Move: ",
				"Primary Artist - Blue Note Album",
				"Shelf A [1-2]",
				"Before - One",
				"Primary Artist - Blue Note Album",
				"",
				"Shelf A [1-4]",
				"Primary Artist - Blue Note Album",
				"After - Two",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := buildRepresentation(tc.move)
			if !reflect.DeepEqual(got, tc.expected) {
				t.Errorf("buildRepresentation mismatch:\n got: %#v\nwant: %#v", got, tc.expected)
			}
		})
	}
}

func TestRunPrintLoop_GroupedLabelShuffle_IntegrationAndAtomicRetry(t *testing.T) {
	ctx := context.Background()
	pstore := pstore_client.GetTestClient()
	tdb := db.NewTestDB(pstore)

	userId := int32(456)
	move := &gpb.PrintMove{
		Index:       1,
		Iid:         0,
		Type:        gpb.PrintMoveType_PRINT_MOVE_TYPE_SHUFFLE,
		Label:       "Warp Records",
		GroupedIids: []int64{101, 102, 103},
		Printed:     false,
		Origin: &gpb.Location{
			LocationName: "Main",
			Shelf:        "A",
			Slot:         1,
			Before:       []*gpb.Context{{Record: "Before Origin - Album"}},
			After:        []*gpb.Context{{Record: "After Origin - Album"}},
		},
		Destination: &gpb.Location{
			LocationName: "Main",
			Shelf:        "A",
			Slot:         2,
			Before:       []*gpb.Context{{Record: "Before Dest - Album"}},
			After:        []*gpb.Context{{Record: "After Dest - Album"}},
		},
	}

	if err := tdb.SavePrintMove(ctx, userId, move); err != nil {
		t.Fatalf("unable to save print move: %v", err)
	}

	expectedKey := fmt.Sprintf("gramophile/%v/pmoves/0-%v", userId, move.GetIndex())
	keysResp, err := pstore.GetKeys(ctx, &rspb.GetKeysRequest{
		Prefix: fmt.Sprintf("gramophile/%v/pmoves/", userId),
	})
	if err != nil {
		t.Fatalf("GetKeys failed: %v", err)
	}
	if !reflect.DeepEqual(keysResp.GetKeys(), []string{expectedKey}) {
		t.Fatalf("expected pstore keys [%q], got %v", expectedKey, keysResp.GetKeys())
	}

	user := &gpb.StoredUser{
		User: &dpb.User{DiscogsUserId: userId},
	}

	// Pass 1: print fails -> move stays unprinted in DB.
	mockClient := &mockPrintQueueClient{
		err: errors.New("print service unavailable"),
	}
	if err := runPrintLoopWithClient(ctx, tdb, user, mockClient); err != nil {
		t.Fatalf("runPrintLoopWithClient pass 1 returned unexpected error: %v", err)
	}
	if mockClient.attempts != 1 {
		t.Fatalf("expected 1 print attempt on pass 1, got %d", mockClient.attempts)
	}
	if len(mockClient.printedMoves) != 0 {
		t.Fatalf("expected 0 successful printed moves on pass 1, got %d", len(mockClient.printedMoves))
	}

	loadedMoves, err := tdb.LoadPrintMoves(ctx, userId)
	if err != nil {
		t.Fatalf("LoadPrintMoves pass 1 failed: %v", err)
	}
	if len(loadedMoves) != 1 {
		t.Fatalf("expected 1 loaded move after pass 1, got %d", len(loadedMoves))
	}
	if loadedMoves[0].GetPrinted() {
		t.Errorf("expected move to remain unprinted after print failure")
	}
	if loadedMoves[0].GetPrintId() != "" {
		t.Errorf("expected empty PrintId after print failure, got %q", loadedMoves[0].GetPrintId())
	}
	if loadedMoves[0].GetIid() != 0 {
		t.Errorf("expected Iid == 0, got %d", loadedMoves[0].GetIid())
	}
	if loadedMoves[0].GetLabel() != "Warp Records" {
		t.Errorf("expected Label 'Warp Records', got %q", loadedMoves[0].GetLabel())
	}
	if !reflect.DeepEqual(loadedMoves[0].GetGroupedIids(), []int64{101, 102, 103}) {
		t.Errorf("expected GroupedIids [101 102 103], got %v", loadedMoves[0].GetGroupedIids())
	}

	// Pass 2: print recovers -> retries as a single grouped move and marks printed.
	mockClient.err = nil
	if err := runPrintLoopWithClient(ctx, tdb, user, mockClient); err != nil {
		t.Fatalf("runPrintLoopWithClient pass 2 returned unexpected error: %v", err)
	}
	if mockClient.attempts != 2 {
		t.Fatalf("expected 2 total print attempts after pass 2, got %d", mockClient.attempts)
	}
	if len(mockClient.printedMoves) != 1 {
		t.Fatalf("expected 1 successful printed move on pass 2, got %d", len(mockClient.printedMoves))
	}

	expectedLines := []string{
		fmt.Sprintf("Index %v", move.GetIndex()),
		"Gramophile Shuffle: ",
		"Label: Warp Records",
		"Main [A-1]",
		"Before Origin - Album",
		"Label Move: Warp Records",
		"After Origin - Album",
		"",
		"Main [A-2]",
		"Before Dest - Album",
		"Label Move: Warp Records",
		"After Dest - Album",
	}
	if !reflect.DeepEqual(mockClient.printedMoves[0].GetLines(), expectedLines) {
		t.Errorf("printed lines mismatch:\n got: %#v\nwant: %#v", mockClient.printedMoves[0].GetLines(), expectedLines)
	}

	loadedMoves, err = tdb.LoadPrintMoves(ctx, userId)
	if err != nil {
		t.Fatalf("LoadPrintMoves pass 2 failed: %v", err)
	}
	if len(loadedMoves) != 1 {
		t.Fatalf("expected 1 loaded move after pass 2, got %d", len(loadedMoves))
	}
	if !loadedMoves[0].GetPrinted() {
		t.Errorf("expected move to be marked printed after pass 2")
	}
	if loadedMoves[0].GetPrintId() == "" {
		t.Errorf("expected PrintId to be set after pass 2")
	}
	if loadedMoves[0].GetIid() != 0 {
		t.Errorf("expected Iid == 0 after pass 2, got %d", loadedMoves[0].GetIid())
	}
	if loadedMoves[0].GetLabel() != "Warp Records" {
		t.Errorf("expected Label 'Warp Records' after pass 2, got %q", loadedMoves[0].GetLabel())
	}
	if !reflect.DeepEqual(loadedMoves[0].GetGroupedIids(), []int64{101, 102, 103}) {
		t.Errorf("expected GroupedIids [101 102 103] after pass 2, got %v", loadedMoves[0].GetGroupedIids())
	}

	keysResp, err = pstore.GetKeys(ctx, &rspb.GetKeysRequest{
		Prefix: fmt.Sprintf("gramophile/%v/pmoves/", userId),
	})
	if err != nil {
		t.Fatalf("GetKeys pass 2 failed: %v", err)
	}
	if !reflect.DeepEqual(keysResp.GetKeys(), []string{expectedKey}) {
		t.Fatalf("expected pstore keys [%q] after pass 2, got %v", expectedKey, keysResp.GetKeys())
	}

	// Pass 3: no duplicate print on subsequent pass.
	if err := runPrintLoopWithClient(ctx, tdb, user, mockClient); err != nil {
		t.Fatalf("runPrintLoopWithClient pass 3 returned unexpected error: %v", err)
	}
	if len(mockClient.printedMoves) != 1 {
		t.Fatalf("expected still 1 printed move after pass 3, got %d", len(mockClient.printedMoves))
	}
}
