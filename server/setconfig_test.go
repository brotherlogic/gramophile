package server

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brotherlogic/discogs"
	pbd "github.com/brotherlogic/discogs/proto"
	"github.com/brotherlogic/gramophile/background"
	"github.com/brotherlogic/gramophile/db"
	queuelogic "github.com/brotherlogic/gramophile/queuelogic"
	pstore_client "github.com/brotherlogic/pstore/client"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/brotherlogic/gramophile/proto"
)

func TestConfigUpdate_UpdatesTime(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{&pbd.Folder{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: qc}

	c1, err := s.GetState(ctx, &pb.GetStateRequest{})
	if err != nil {
		t.Fatalf("Unable to get state: %v", err)
	}

	nconfig := &pb.GramophileConfig{Basis: pb.Basis_GRAMOPHILE}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err != nil {
		t.Fatalf("Bad initial config set: %v", err)
	}

	c2, err := s.GetState(ctx, &pb.GetStateRequest{})
	if err != nil {
		t.Fatalf("Unable to get state: %v", err)
	}

	if c1.GetLastConfigUpdate() == c2.GetLastConfigUpdate() {
		t.Errorf("Collection sync time was not updated: %v (%v)", c2.GetLastConfigUpdate(), time.Unix(0, c2.GetLastConfigUpdate()))
	}
}

func TestConfigUpdate_FailsOnMissingField(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{&pbd.Folder{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: qc}

	nconfig := &pb.GramophileConfig{
		Basis:            pb.Basis_GRAMOPHILE,
		GoalFolderConfig: &pb.GoalFolderConfig{Enabled: pb.Enabled_ENABLED_ENABLED}}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err == nil {
		t.Errorf("Set config should have failed on missing field")
	}
}

func TestConfigUpdate_FailsOnBadUser(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Name: "Goal Folder", Id: 12}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{&pbd.Folder{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("can't init save user: %v", err)
	}
	s := Server{d: d, di: di, qc: qc}

	ctx = getTestContext(1234)

	nconfig := &pb.GramophileConfig{
		Basis: pb.Basis_GRAMOPHILE, GoalFolderConfig: &pb.GoalFolderConfig{Enabled: pb.Enabled_ENABLED_ENABLED}}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err == nil {
		t.Errorf("Set config should have failed on missing field")
	}
}

func TestConfigUpdate_CreateWantlists(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{&pbd.Folder{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: qc}

	nconfig := &pb.GramophileConfig{
		Basis:       pb.Basis_GRAMOPHILE,
		WantsConfig: &pb.WantsConfig{MintUpWantList: true, DigitalWantList: true}}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err != nil {
		t.Fatalf("Bad initial config set: %v", err)
	}

	qc.FlushQueue(ctx)

	_, err = s.GetWantlist(ctx, &pb.GetWantlistRequest{
		Name: "digital_wantlist",
	})
	if err != nil {
		t.Errorf("Unable to get digital wnatlist")
	}

	_, err = s.GetWantlist(ctx, &pb.GetWantlistRequest{
		Name: "mint_up_wantlist",
	})
	if err != nil {
		t.Errorf("Unable to get mint_up wnatlist")
	}

}

func TestConfigIncludesFloats(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{&pbd.Folder{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: qc}

	nconfig := &pb.GramophileConfig{
		Basis:         pb.Basis_GRAMOPHILE,
		CreateFolders: pb.Create_AUTOMATIC,
		Validations:   []*pb.ValidationRule{{ValidationStrategy: pb.ValidationStrategy_LISTEN_TO_VALIDATE}},
		WantsConfig: &pb.WantsConfig{
			Origin:          pb.WantsBasis_WANTS_GRAMOPHILE,
			Existing:        pb.WantsExisting_EXISTING_LIST,
			DigitalWantList: true,
		},
	}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err != nil {
		t.Fatalf("Bad initial config set: %v", err)
	}

	config, err := s.GetUser(ctx, &pb.GetUserRequest{})
	if err != nil {
		t.Fatalf("Bad get user: %v", err)
	}

	wantlists := config.GetUser().GetConfig().GetWantsListConfig().GetWantlists()

	if len(wantlists) != 2 {
		t.Errorf("We are not returning the created wantlists: %v", wantlists)
	}

}

func TestConfigUpdate_CreateFolders(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{&pbd.Folder{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: qc}

	nconfig := &pb.GramophileConfig{
		Basis:         pb.Basis_GRAMOPHILE,
		CreateFolders: pb.Create_AUTOMATIC,
		Validations:   []*pb.ValidationRule{{ValidationStrategy: pb.ValidationStrategy_LISTEN_TO_VALIDATE}},
	}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err != nil {
		t.Fatalf("Bad initial config set: %v", err)
	}

	qc.FlushQueue(ctx)

	folders, err := di.GetUserFolders(ctx)
	if err != nil {
		t.Fatalf("Bad get folders: %v", err)
	}

	if len(folders) == 0 {
		t.Errorf("No folders created")
	}

}

func TestConfigUpdate_OrganisationValidationErrors(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: qc}

	// 1. Missing width mandate error propagation (FailedPrecondition)
	nconfig := &pb.GramophileConfig{
		Basis: pb.Basis_GRAMOPHILE,
		OrganisationConfig: &pb.OrganisationConfig{
			Organisations: []*pb.Organisation{
				{
					Name:    "Org1",
					Density: pb.Density_WIDTH,
				},
			},
		},
	}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err == nil {
		t.Fatalf("Expected error for missing width mandate, got nil")
	}
	if status.Code(err) != codes.FailedPrecondition {
		t.Errorf("Expected status code FailedPrecondition (%v), got: %v", codes.FailedPrecondition, status.Code(err))
	}

	// 2. Duplicate organisation name error propagation (AlreadyExists)
	nconfig2 := &pb.GramophileConfig{
		Basis: pb.Basis_GRAMOPHILE,
		OrganisationConfig: &pb.OrganisationConfig{
			Organisations: []*pb.Organisation{
				{Name: "Org1"},
				{Name: "Org1"},
			},
		},
	}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig2})
	if err == nil {
		t.Fatalf("Expected error for duplicate org name, got nil")
	}
	if status.Code(err) != codes.AlreadyExists {
		t.Errorf("Expected status code AlreadyExists (%v), got: %v", codes.AlreadyExists, status.Code(err))
	}

	// 3. Duplicate folder mapping error propagation (FailedPrecondition)
	nconfig3 := &pb.GramophileConfig{
		Basis: pb.Basis_GRAMOPHILE,
		OrganisationConfig: &pb.OrganisationConfig{
			Organisations: []*pb.Organisation{
				{
					Name: "Org1",
					Foldersets: []*pb.FolderSet{
						{Folder: 123},
					},
				},
				{
					Name: "Org2",
					Foldersets: []*pb.FolderSet{
						{Folder: 123},
					},
				},
			},
		},
	}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig3})
	if err == nil {
		t.Fatalf("Expected error for duplicate folder mapping, got nil")
	}
	if status.Code(err) != codes.FailedPrecondition {
		t.Errorf("Expected status code FailedPrecondition (%v), got: %v", codes.FailedPrecondition, status.Code(err))
	}
}

func TestConfigUpdate_TriggersQueueOnValidConfig(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: qc}

	nconfig := &pb.GramophileConfig{
		Basis: pb.Basis_GRAMOPHILE,
		OrganisationConfig: &pb.OrganisationConfig{
			Organisations: []*pb.Organisation{
				{
					Name: "ValidOrg",
					Foldersets: []*pb.FolderSet{
						{Folder: 123},
					},
				},
			},
		},
	}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err != nil {
		t.Fatalf("SetConfig failed on valid organisation config: %v", err)
	}

	elems, err := qc.List(ctx, &pb.ListRequest{})
	if err != nil {
		t.Fatalf("Unable to list queue elements: %v", err)
	}

	if len(elems.GetElements()) == 0 {
		t.Errorf("Expected task queue elements to be enqueued on valid config submission, got 0 elements")
	}
}

func TestConfigUpdate_SucceedsWhenRefreshAlreadyEnqueued(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	// Pre-enqueue RefreshWantlists to trigger AlreadyExists
	_, err = qc.Enqueue(ctx, &pb.EnqueueRequest{
		Element: &pb.QueueElement{
			Intention:        "Existing task",
			RunDate:          time.Now().UnixNano(),
			Auth:             "123",
			BackoffInSeconds: 60,
			Entry: &pb.QueueElement_RefreshWantlists{
				RefreshWantlists: &pb.RefreshWantlists{},
			},
		},
	})
	if err != nil {
		t.Fatalf("Failed to pre-enqueue: %v", err)
	}

	s := Server{d: d, di: di, qc: qc}

	nconfig := &pb.GramophileConfig{Basis: pb.Basis_GRAMOPHILE}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err != nil {
		t.Fatalf("SetConfig failed with pre-existing queue element: %v", err)
	}

	// Verify user config was saved
	user, err := d.GetUser(ctx, "123")
	if err != nil {
		t.Fatalf("Unable to load user: %v", err)
	}
	if user.GetConfig().GetBasis() != pb.Basis_GRAMOPHILE {
		t.Errorf("Config was not saved: got %v, want %v", user.GetConfig().GetBasis(), pb.Basis_GRAMOPHILE)
	}
}

type testCustomQueueClient struct {
	failOnMoveRecords      bool
	failOnRefreshWantlists bool
}

func (c *testCustomQueueClient) Enqueue(ctx context.Context, req *pb.EnqueueRequest) (*pb.EnqueueResponse, error) {
	if c.failOnMoveRecords && req.GetElement().GetMoveRecords() != nil {
		return nil, status.Errorf(codes.ResourceExhausted, "queue is full")
	}
	if c.failOnRefreshWantlists && req.GetElement().GetRefreshWantlists() != nil {
		return nil, status.Errorf(codes.Internal, "fatal queue error")
	}
	return &pb.EnqueueResponse{}, nil
}

func TestConfigUpdate_FailsOnMoveRecordsFatalEnqueueError(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: &testCustomQueueClient{failOnMoveRecords: true}}

	nconfig := &pb.GramophileConfig{Basis: pb.Basis_GRAMOPHILE}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err == nil {
		t.Fatalf("Expected error when MoveRecords enqueue fails fatally, got nil")
	}
}

func TestConfigUpdate_FailsOnRefreshWantlistsFatalEnqueueError(t *testing.T) {
	ctx := getTestContext(123)

	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: 123, Fields: []*pbd.Field{{Id: 10, Name: "Goal Folder"}}}
	err := d.SaveUser(ctx, &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"}})
	if err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}

	s := Server{d: d, di: di, qc: &testCustomQueueClient{failOnRefreshWantlists: true}}

	nconfig := &pb.GramophileConfig{Basis: pb.Basis_GRAMOPHILE}
	_, err = s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err == nil {
		t.Fatalf("Expected error when RefreshWantlists enqueue fails fatally, got nil")
	}
}

func setupSetConfigTestServer(t *testing.T, user *pb.StoredUser, fields []*pbd.Field) (*Server, db.Database) {
	t.Helper()
	pstore := pstore_client.GetTestClient()
	d := db.NewTestDB(pstore)
	di := &discogs.TestDiscogsClient{UserId: user.GetUser().GetDiscogsUserId(), Fields: fields}
	qc := queuelogic.GetQueue(pstore, background.GetBackgroundRunner(d, "", "", ""), di, d)
	if err := d.SaveUser(context.Background(), user); err != nil {
		t.Fatalf("Can't init save user: %v", err)
	}
	return &Server{d: d, di: di, qc: qc}, d
}

func TestSetConfig_PreservesStoredUserLevel_BlocksSelfEscalation(t *testing.T) {
	cases := []struct {
		name          string
		userID        int32
		storedConfig  *pb.GramophileConfig
		requestConfig *pb.GramophileConfig
		wantLevel     pb.UserConfig_UserLevel
		wantErrCode   codes.Code
	}{
		{
			name:         "standard (nil config) cannot self-escalate to beta",
			userID:       123,
			storedConfig: nil,
			requestConfig: &pb.GramophileConfig{
				Basis:      pb.Basis_GRAMOPHILE,
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_BETA},
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_STANDARD,
			wantErrCode: codes.OK,
		},
		{
			name:   "standard (explicit config) cannot self-escalate to beta",
			userID: 123,
			storedConfig: &pb.GramophileConfig{
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_STANDARD},
			},
			requestConfig: &pb.GramophileConfig{
				Basis:      pb.Basis_GRAMOPHILE,
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_BETA},
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_STANDARD,
			wantErrCode: codes.OK,
		},
		{
			name:   "standard cannot self-escalate to omnipotent",
			userID: 123,
			storedConfig: &pb.GramophileConfig{
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_STANDARD},
			},
			requestConfig: &pb.GramophileConfig{
				Basis:      pb.Basis_GRAMOPHILE,
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_OMNIPOTENT},
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_STANDARD,
			wantErrCode: codes.OK,
		},
		{
			name:   "standard cannot self-escalate to beta and enable MovingConfig",
			userID: 123,
			storedConfig: &pb.GramophileConfig{
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_STANDARD},
			},
			requestConfig: &pb.GramophileConfig{
				Basis:        pb.Basis_GRAMOPHILE,
				UserConfig:   &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_BETA},
				MovingConfig: &pb.MovingConfig{},
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_STANDARD,
			wantErrCode: codes.PermissionDenied,
		},
		{
			name:   "beta level preserved when request omits UserConfig",
			userID: 123,
			storedConfig: &pb.GramophileConfig{
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_BETA},
			},
			requestConfig: &pb.GramophileConfig{
				Basis: pb.Basis_GRAMOPHILE,
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_BETA,
			wantErrCode: codes.OK,
		},
		{
			name:   "beta level preserved on downgrade attempt to standard",
			userID: 123,
			storedConfig: &pb.GramophileConfig{
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_BETA},
			},
			requestConfig: &pb.GramophileConfig{
				Basis:      pb.Basis_GRAMOPHILE,
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_STANDARD},
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_BETA,
			wantErrCode: codes.OK,
		},
		{
			name:   "beta level preserved on escalation attempt to omnipotent",
			userID: 123,
			storedConfig: &pb.GramophileConfig{
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_BETA},
			},
			requestConfig: &pb.GramophileConfig{
				Basis:      pb.Basis_GRAMOPHILE,
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_OMNIPOTENT},
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_BETA,
			wantErrCode: codes.OK,
		},
		{
			name:   "omnipotent level preserved when request omits UserConfig",
			userID: 150295,
			storedConfig: &pb.GramophileConfig{
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_OMNIPOTENT},
			},
			requestConfig: &pb.GramophileConfig{
				Basis: pb.Basis_GRAMOPHILE,
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_OMNIPOTENT,
			wantErrCode: codes.OK,
		},
		{
			name:   "omnipotent level preserved on downgrade attempt to standard",
			userID: 150295,
			storedConfig: &pb.GramophileConfig{
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_OMNIPOTENT},
			},
			requestConfig: &pb.GramophileConfig{
				Basis:      pb.Basis_GRAMOPHILE,
				UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_STANDARD},
			},
			wantLevel:   pb.UserConfig_USER_LEVEL_OMNIPOTENT,
			wantErrCode: codes.OK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			token := fmt.Sprintf("%d", tc.userID)
			ctx := getTestContext(int(tc.userID))
			s, d := setupSetConfigTestServer(t, &pb.StoredUser{
				Folders: []*pbd.Folder{{Name: "12 Inches", Id: 123}},
				User:    &pbd.User{DiscogsUserId: tc.userID},
				Auth:    &pb.GramophileAuth{Token: token},
				Config:  tc.storedConfig,
			}, []*pbd.Field{{Id: 10, Name: "Goal Folder"}})

			_, err := s.SetConfig(ctx, &pb.SetConfigRequest{Config: tc.requestConfig})
			if tc.wantErrCode == codes.OK {
				if err != nil {
					t.Fatalf("SetConfig unexpected error: %v", err)
				}
			} else {
				if err == nil {
					t.Fatalf("SetConfig expected error code %v, got nil", tc.wantErrCode)
				}
				if status.Code(err) != tc.wantErrCode {
					t.Fatalf("SetConfig error code = %v, want %v (err=%v)", status.Code(err), tc.wantErrCode, err)
				}
			}

			stored, err := d.GetUser(ctx, token)
			if err != nil {
				t.Fatalf("GetUser failed: %v", err)
			}
			gotLevel := stored.GetConfig().GetUserConfig().GetUserLevel()
			if gotLevel != tc.wantLevel {
				t.Errorf("stored UserLevel = %v, want %v", gotLevel, tc.wantLevel)
			}
		})
	}
}

func TestSetConfig_MovingConfigAccessControl(t *testing.T) {
	cases := []struct {
		name        string
		userID      int32
		storedLevel pb.UserConfig_UserLevel
		moving      *pb.MovingConfig
		wantErrCode codes.Code
	}{
		{
			name:        "standard rejected for non-nil MovingConfig",
			userID:      123,
			storedLevel: pb.UserConfig_USER_LEVEL_STANDARD,
			moving:      &pb.MovingConfig{},
			wantErrCode: codes.PermissionDenied,
		},
		{
			name:        "standard allowed when MovingConfig is nil",
			userID:      123,
			storedLevel: pb.UserConfig_USER_LEVEL_STANDARD,
			moving:      nil,
			wantErrCode: codes.OK,
		},
		{
			name:        "beta allowed for non-nil MovingConfig",
			userID:      123,
			storedLevel: pb.UserConfig_USER_LEVEL_BETA,
			moving:      &pb.MovingConfig{},
			wantErrCode: codes.OK,
		},
		{
			name:        "omnipotent allowed for enabled MovingConfig",
			userID:      150295,
			storedLevel: pb.UserConfig_USER_LEVEL_OMNIPOTENT,
			moving:      &pb.MovingConfig{Enabled: true, FormatClassifier: &pb.FormatClassifier{}},
			wantErrCode: codes.OK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			token := fmt.Sprintf("%d", tc.userID)
			ctx := getTestContext(int(tc.userID))
			s, d := setupSetConfigTestServer(t, &pb.StoredUser{
				Folders: []*pbd.Folder{{Name: "12 Inches", Id: 123}},
				User:    &pbd.User{DiscogsUserId: tc.userID},
				Auth:    &pb.GramophileAuth{Token: token},
				Config: &pb.GramophileConfig{
					UserConfig: &pb.UserConfig{UserLevel: tc.storedLevel},
				},
			}, []*pbd.Field{{Id: 10, Name: "Goal Folder"}})

			_, err := s.SetConfig(ctx, &pb.SetConfigRequest{
				Config: &pb.GramophileConfig{
					Basis:        pb.Basis_GRAMOPHILE,
					MovingConfig: tc.moving,
				},
			})
			if tc.wantErrCode == codes.OK {
				if err != nil {
					t.Fatalf("SetConfig unexpected error: %v", err)
				}
			} else {
				if err == nil {
					t.Fatalf("SetConfig expected error code %v, got nil", tc.wantErrCode)
				}
				if status.Code(err) != tc.wantErrCode {
					t.Fatalf("SetConfig error code = %v, want %v (err=%v)", status.Code(err), tc.wantErrCode, err)
				}
			}

			stored, err := d.GetUser(ctx, token)
			if err != nil {
				t.Fatalf("GetUser failed: %v", err)
			}
			if got := stored.GetConfig().GetUserConfig().GetUserLevel(); got != tc.storedLevel {
				t.Errorf("stored UserLevel = %v, want %v", got, tc.storedLevel)
			}
		})
	}
}

func TestSetConfig_StandardUserAllowedStandardAndExperimentalConfigs(t *testing.T) {
	ctx := getTestContext(123)
	fields := []*pbd.Field{
		{Id: 1, Name: "Goal Folder"},
		{Id: 2, Name: "Cleaned"},
		{Id: 3, Name: "LastListenDate"},
		{Id: 4, Name: "LastSaleUpdate"},
		{Id: 5, Name: "Width"},
		{Id: 6, Name: "Weight"},
		{Id: 7, Name: "Arrived"},
		{Id: 8, Name: "Keep"},
		{Id: 9, Name: "Sleeve"},
	}

	s, d := setupSetConfigTestServer(t, &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "12 Inches", Id: 123}},
		User:    &pbd.User{DiscogsUserId: 123},
		Auth:    &pb.GramophileAuth{Token: "123"},
		Config: &pb.GramophileConfig{
			UserConfig: &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_STANDARD},
		},
	}, fields)

	nconfig := &pb.GramophileConfig{
		Basis: pb.Basis_GRAMOPHILE,
		OrganisationConfig: &pb.OrganisationConfig{
			Organisations: []*pb.Organisation{
				{
					Name:       "Main",
					Foldersets: []*pb.FolderSet{{Folder: 123}},
				},
			},
		},
		SaleConfig: &pb.SaleConfig{
			Enabled:                pb.Enabled_ENABLED_ENABLED,
			HandlePriceUpdates:     pb.Enabled_ENABLED_ENABLED,
			UpdateFrequencySeconds: 3600,
		},
		WantsConfig: &pb.WantsConfig{
			Origin:   pb.WantsBasis_WANTS_GRAMOPHILE,
			Existing: pb.WantsExisting_EXISTING_LIST,
		},
		CleaningConfig:       &pb.CleaningConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
		ListenConfig:         &pb.ListenConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
		WidthConfig:          &pb.WidthConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
		WeightConfig:         &pb.WeightConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
		GoalFolderConfig:     &pb.GoalFolderConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
		SleeveConfig:         &pb.SleeveConfig{Enabled: pb.Enabled_ENABLED_ENABLED, AllowedSleeves: []*pb.Sleeve{{Name: "Poly", WidthMultiplier: 1.0}}},
		ArrivedConfig:        &pb.ArrivedConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
		KeepConfig:           &pb.KeepConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
		PrintMoveConfig:      &pb.PrintMoveConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
		MintUpConfig:         &pb.MintUpConfig{PeriodInSeconds: 3600},
		WantsListConfig:      &pb.WantslistConfig{MinCount: 1},
		ScoreConfig:          &pb.ScoreConfig{BottomRange: 1, TopRange: 5},
		ClassificationConfig: &pb.ClassificationConfig{},
		AddConfig:            &pb.AddConfig{DefaultFolder: "12 Inches"},
		UserConfig:           &pb.UserConfig{UserLevel: pb.UserConfig_USER_LEVEL_STANDARD},
		MovingConfig:         nil,
	}

	_, err := s.SetConfig(ctx, &pb.SetConfigRequest{Config: nconfig})
	if err != nil {
		t.Fatalf("SetConfig failed for standard user with standard/experimental configs: %v", err)
	}

	stored, err := d.GetUser(ctx, "123")
	if err != nil {
		t.Fatalf("GetUser failed: %v", err)
	}
	if stored.GetConfig().GetUserConfig().GetUserLevel() != pb.UserConfig_USER_LEVEL_STANDARD {
		t.Errorf("stored UserLevel = %v, want %v", stored.GetConfig().GetUserConfig().GetUserLevel(), pb.UserConfig_USER_LEVEL_STANDARD)
	}
	if len(stored.GetConfig().GetOrganisationConfig().GetOrganisations()) != 1 {
		t.Errorf("expected persisted OrganisationConfig, got %v", stored.GetConfig().GetOrganisationConfig())
	}
}



