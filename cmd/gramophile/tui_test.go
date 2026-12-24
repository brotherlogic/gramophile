package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pbd "github.com/brotherlogic/discogs/proto"
	"github.com/brotherlogic/gramophile/localcache"
	pb "github.com/brotherlogic/gramophile/proto"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type mockClient struct {
	getURLFunc       func() (*pb.GetURLResponse, error)
	getLoginFunc     func() (*pb.GetLoginResponse, error)
	getUserFunc      func() (*pb.GetUserResponse, error)
	getUserCtxFunc   func(context.Context) (*pb.GetUserResponse, error)
	getStateFunc     func() (*pb.GetStateResponse, error)
	getOrgFunc       func(*pb.GetOrgRequest) (*pb.GetOrgResponse, error)
	getRecordFunc    func(*pb.GetRecordRequest) (*pb.GetRecordResponse, error)
	locateRecordFunc func(*pb.LocateRecordRequest) (*pb.LocateRecordResponse, error)
}

func (m *mockClient) GetURL(ctx context.Context, in *pb.GetURLRequest, opts ...grpc.CallOption) (*pb.GetURLResponse, error) {
	if m.getURLFunc != nil {
		return m.getURLFunc()
	}
	return &pb.GetURLResponse{URL: "http://test", Token: "test-token"}, nil
}

func (m *mockClient) GetLogin(ctx context.Context, in *pb.GetLoginRequest, opts ...grpc.CallOption) (*pb.GetLoginResponse, error) {
	if m.getLoginFunc != nil {
		return m.getLoginFunc()
	}
	return &pb.GetLoginResponse{Auth: &pb.GramophileAuth{Token: "final-auth"}}, nil
}

func (m *mockClient) GetUser(ctx context.Context, in *pb.GetUserRequest, opts ...grpc.CallOption) (*pb.GetUserResponse, error) {
	if m.getUserCtxFunc != nil {
		return m.getUserCtxFunc(ctx)
	}
	if m.getUserFunc != nil {
		return m.getUserFunc()
	}
	return &pb.GetUserResponse{User: &pb.StoredUser{ExpectedCollectionSize: 100, State: pb.StoredUser_USER_STATE_REFRESHING}}, nil
}

func (m *mockClient) GetState(ctx context.Context, in *pb.GetStateRequest, opts ...grpc.CallOption) (*pb.GetStateResponse, error) {
	if m.getStateFunc != nil {
		return m.getStateFunc()
	}
	return &pb.GetStateResponse{CollectionSize: 50}, nil
}

func (m *mockClient) SetConfig(ctx context.Context, in *pb.SetConfigRequest, opts ...grpc.CallOption) (*pb.SetConfigResponse, error) {
	return &pb.SetConfigResponse{}, nil
}

func (m *mockClient) GetOrg(ctx context.Context, in *pb.GetOrgRequest, opts ...grpc.CallOption) (*pb.GetOrgResponse, error) {
	if m.getOrgFunc != nil {
		return m.getOrgFunc(in)
	}
	return &pb.GetOrgResponse{}, nil
}

func (m *mockClient) GetRecord(ctx context.Context, in *pb.GetRecordRequest, opts ...grpc.CallOption) (*pb.GetRecordResponse, error) {
	if m.getRecordFunc != nil {
		return m.getRecordFunc(in)
	}
	return &pb.GetRecordResponse{}, nil
}

func (m *mockClient) LocateRecord(ctx context.Context, in *pb.LocateRecordRequest, opts ...grpc.CallOption) (*pb.LocateRecordResponse, error) {
	if m.locateRecordFunc != nil {
		return m.locateRecordFunc(in)
	}
	return &pb.LocateRecordResponse{}, nil
}

func TestInitialModel_LocateClient(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	if m.locateClient == nil {
		t.Errorf("Expected locateClient to be initialized")
	}
	expectedPlaceholder := "locate <release_id> | org [name] | configure | quit"
	if m.textInput.Placeholder != expectedPlaceholder {
		t.Errorf("Expected placeholder %q, got %q", expectedPlaceholder, m.textInput.Placeholder)
	}
}


func TestStateTransitions(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.tokenLoader = func() (string, error) {
		return "", fmt.Errorf("no token")
	}

	if m.state != StateMainApp {
		t.Errorf("Expected initial state to be StateMainApp, got %v", m.state)
	}

	// Init should immediately trigger startup transition without requiring a key press
	initCmd := m.Init()
	if initCmd == nil {
		t.Fatalf("Expected non-nil init command")
	}
	newModel, cmd := m.Update(initCmd())

	updatedModel, ok := newModel.(Model)
	if !ok {
		t.Fatalf("Expected model to be of type Model")
	}

	if updatedModel.state != StateLogin {
		t.Errorf("Expected state to transition to StateLogin when no token is present, got %v", updatedModel.state)
	}

	// And it should return a command to fetch the URL
	if cmd == nil {
		t.Errorf("Expected a command to be returned to fetch URL")
	}
}

func TestStartupLogoView(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	view := m.View()

	if !strings.Contains(view, "██████╗") {
		t.Errorf("Expected initial view to contain ASCII art logo with '██████╗', got:\n%s", view)
	}
	if !strings.Contains(view, "Command: ") {
		t.Errorf("Expected initial view to load straight into the TUI with 'Command: ' prompt, got:\n%s", view)
	}
	if strings.Contains(view, "Press any key to continue...") {
		t.Errorf("Expected initial view not to require a keypress ('Press any key to continue...'), got:\n%s", view)
	}
}

func TestLogoPersistsAcrossViews(t *testing.T) {
	mock := &mockClient{}
	states := []appState{
		StateStartupLogo,
		StateLogin,
		StateLoadingSync,
		StateWaitlist,
		StateMainApp,
		StateOrgConfig,
		StateOrgView,
		StateLocateView,
		StateConfigSelect,
	}

	for _, s := range states {
		m := InitialModel(mock, mock, mock)
		m.state = s
		view := m.View()
		if !strings.Contains(view, "██████╗") {
			t.Errorf("Expected state %v view to contain ASCII art logo with '██████╗', got:\n%s", s, view)
		}
	}
}

func TestTimerTransition(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	
	// A timeout message should transition to StateLogin
	msg := timeoutMsg{}
	newModel, _ := m.Update(msg)
	
	updatedModel, ok := newModel.(Model)
	if !ok {
		t.Fatalf("Expected model to be of type Model")
	}

	if updatedModel.state != StateLogin {
		t.Errorf("Expected state to transition to StateLogin on timeout, got %v", updatedModel.state)
	}
}

func TestStateLogin_GetURL(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateLogin

	// Test getting the URL successfully
	msg := urlFetchedMsg{url: "http://test", token: "test-token"}
	newModel, cmd := m.Update(msg)
	updatedModel := newModel.(Model)
	
	if updatedModel.loginURL != "http://test" {
		t.Errorf("Expected loginURL to be http://test, got %v", updatedModel.loginURL)
	}
	
	if cmd == nil {
		t.Errorf("Expected command to poll for login")
	}
}

func TestStateLogin_LoginSuccess(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateLogin
	m.tokenSaver = func(token string) error { return nil } // mock saver
	
	msg := loginSuccessMsg{auth: &pb.GramophileAuth{Token: "test-auth-token"}}
	newModel, _ := m.Update(msg)
	updatedModel := newModel.(Model)
	
	if updatedModel.state != StateLoadingSync {
		t.Errorf("Expected state to transition to StateLoadingSync, got %v", updatedModel.state)
	}
}

func TestStateLoadingSync_Progress(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateLoadingSync

	// Trigger sync poll
	msg := syncPollMsg{}
	newModel, cmd := m.Update(msg)
	updatedModel := newModel.(Model)

	if cmd == nil {
		t.Errorf("Expected command to fetch sync status")
	}

	// Fake the response
	respMsg := syncStatusMsg{
		expectedSize: 100,
		currentSize:  50,
		userState:    pb.StoredUser_USER_STATE_REFRESHING,
	}

	newModel, _ = updatedModel.Update(respMsg)
	updatedModel = newModel.(Model)

	if updatedModel.progress != 0.5 {
		t.Errorf("Expected progress to be 0.5, got %v", updatedModel.progress)
	}

	view := updatedModel.View()
	if view == "" {
		t.Errorf("Expected a progress bar view")
	}
}

func TestStateLoadingSync_Complete(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateLoadingSync

	respMsg := syncStatusMsg{
		expectedSize: 100,
		currentSize:  100,
		userState:    pb.StoredUser_USER_STATE_IN_WAITLIST,
	}

	newModel, _ := m.Update(respMsg)
	updatedModel := newModel.(Model)

	if updatedModel.state != StateWaitlist {
		t.Errorf("Expected state to transition to StateWaitlist on complete, got %v", updatedModel.state)
	}
}

func TestStateWaitlist_Poll(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateWaitlist

	msg := syncPollMsg{}
	newModel, cmd := m.Update(msg)
	updatedModel := newModel.(Model)

	if cmd == nil {
		t.Errorf("Expected command to fetch sync status in waitlist")
	}

	respMsg := syncStatusMsg{
		userState: pb.StoredUser_USER_STATE_IN_WAITLIST,
	}

	newModel, _ = updatedModel.Update(respMsg)
	updatedModel = newModel.(Model)

	if updatedModel.state != StateWaitlist {
		t.Errorf("Expected state to remain StateWaitlist, got %v", updatedModel.state)
	}
}

func TestStateWaitlist_Promoted(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateWaitlist

	respMsg := syncStatusMsg{
		userState: pb.StoredUser_USER_STATE_LIVE,
	}

	newModel, _ := m.Update(respMsg)
	updatedModel := newModel.(Model)

	if updatedModel.state != StateMainApp {
		t.Errorf("Expected state to transition to StateMainApp on promotion, got %v", updatedModel.state)
	}
}

func TestStateLoadingSync_LiveUserSkipsWaitlist(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateLoadingSync

	respMsg := syncStatusMsg{
		expectedSize: 100,
		currentSize:  100,
		userState:    pb.StoredUser_USER_STATE_LIVE,
	}

	newModel, _ := m.Update(respMsg)
	updatedModel := newModel.(Model)

	if updatedModel.state != StateMainApp {
		t.Errorf("Expected state to transition to StateMainApp for live user, got %v", updatedModel.state)
	}
}

func TestStateWaitlist_View(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateWaitlist

	// Default view without user
	view := m.View()
	if !strings.Contains(view, "Waiting for Admin Approval (USER_STATE_UNKNOWN)...") {
		t.Errorf("Expected default waitlist message with enum, got %q", view)
	}

	// View with user and username
	m.user = &pb.StoredUser{
		State: pb.StoredUser_USER_STATE_IN_WAITLIST,
		User: &pbd.User{
			Username: "brotherlogic",
		},
	}
	view = m.View()
	if !strings.Contains(view, "Waiting for Admin Approval for brotherlogic (USER_STATE_IN_WAITLIST)...") {
		t.Errorf("Expected waitlist message with username and enum, got %q", view)
	}

	// View with user but empty username
	m.user = &pb.StoredUser{
		State: pb.StoredUser_USER_STATE_IN_WAITLIST,
		User: &pbd.User{
			Username: "",
		},
	}
	view = m.View()
	if !strings.Contains(view, "Waiting for Admin Approval (USER_STATE_IN_WAITLIST)...") || strings.Contains(view, "Waiting for Admin Approval for") {
		t.Errorf("Expected fallback waitlist message for empty username with enum, got %q", view)
	}
}

func TestStateWaitlist_UpdateUser(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateWaitlist

	respMsg := syncStatusMsg{
		userState: pb.StoredUser_USER_STATE_IN_WAITLIST,
		user: &pb.StoredUser{
			State: pb.StoredUser_USER_STATE_IN_WAITLIST,
			User: &pbd.User{
				Username: "testuser",
			},
		},
	}

	newModel, _ := m.Update(respMsg)
	updatedModel := newModel.(Model)

	if updatedModel.user == nil || updatedModel.user.GetUser().GetUsername() != "testuser" {
		t.Errorf("Expected user to be updated in StateWaitlist")
	}

	view := updatedModel.View()
	if !strings.Contains(view, "Waiting for Admin Approval for testuser (USER_STATE_IN_WAITLIST)...") {
		t.Errorf("Expected waitlist view to render testuser and state enum, got %q", view)
	}
}

func TestFaultTolerance_ExponentialBackoff(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateLoadingSync

	if m.syncRetryCount != 0 {
		t.Errorf("Expected initial syncRetryCount to be 0")
	}

	respMsg := syncStatusMsg{err: fmt.Errorf("connection refused")}

	newModel, _ := m.Update(respMsg)
	updatedModel := newModel.(Model)

	if updatedModel.syncRetryCount != 1 {
		t.Errorf("Expected syncRetryCount to be 1, got %v", updatedModel.syncRetryCount)
	}
	
	// Test it again to see backoff increase
	newModel, _ = updatedModel.Update(respMsg)
	updatedModel = newModel.(Model)
	
	if updatedModel.syncRetryCount != 2 {
		t.Errorf("Expected syncRetryCount to be 2, got %v", updatedModel.syncRetryCount)
	}
}

func TestOrgErrorInlineReporting(t *testing.T) {
	client := &mockOrgClient{
		setConfigFunc: func(req *pb.SetConfigRequest) (*pb.SetConfigResponse, error) {
			return nil, fmt.Errorf("gRPC communication failure")
		},
	}

	m := InitialModel(client, client, client)
	m.user = &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "Inbox", Id: 123}},
		Config:  &pb.GramophileConfig{},
	}
	m, _ = openOrgEditor(m, "")
	m.draftOrg.Name = "Valid Org"
	m.draftOrg.Spaces = []*pb.Space{{Name: "Main Shelf", Units: 2, Width: 12.5}}
	m.draftOrg.Foldersets = []*pb.FolderSet{{Name: "Inbox", Folder: 123, Sort: pb.Sort_RELEASE_YEAR}}

	m, cmd := selectHubItem(m, "Save Organisation")
	if cmd == nil {
		t.Fatalf("Expected cmd to call SetConfig (orgErr=%q)", m.orgErr)
	}

	msg := cmd()
	newModel, _ := m.Update(msg)
	updatedModel := newModel.(Model)

	if updatedModel.state != StateOrgConfig {
		t.Errorf("Expected state to remain StateOrgConfig on gRPC error, got %v", updatedModel.state)
	}
	if updatedModel.draftOrg == nil {
		t.Errorf("Expected draftOrg to remain intact on gRPC error")
	}
	view := updatedModel.View()
	if !strings.Contains(view, "gRPC communication failure") {
		t.Errorf("Expected view to contain inline error message 'gRPC communication failure', got:\n%s", view)
	}

	// Test case 2: Empty organization name validation
	m2 := InitialModel(client, client, client)
	m2.user = &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "Inbox", Id: 123}},
		Config:  &pb.GramophileConfig{},
	}
	m2, _ = openOrgEditor(m2, "")
	m2.draftOrg.Name = ""
	m2.draftOrg.Spaces = []*pb.Space{{Name: "Main Shelf", Units: 2, Width: 12.5}}
	m2.draftOrg.Foldersets = []*pb.FolderSet{{Name: "Inbox", Folder: 123, Sort: pb.Sort_RELEASE_YEAR}}

	m2, _ = selectHubItem(m2, "Save Organisation")
	if m2.state != StateOrgConfig {
		t.Errorf("Expected state to remain StateOrgConfig on invalid org name, got %v", m2.state)
	}
	view2 := m2.View()
	if !strings.Contains(view2, "cannot be empty") {
		t.Errorf("Expected view to contain inline error message for empty org name, got:\n%s", view2)
	}

	// Test case 3: Empty folder list validation
	m3 := InitialModel(client, client, client)
	m3.user = &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "Inbox", Id: 123}},
		Config:  &pb.GramophileConfig{},
	}
	m3, _ = openOrgEditor(m3, "")
	m3.draftOrg.Name = "Valid Org"
	m3.draftOrg.Spaces = []*pb.Space{{Name: "Main Shelf", Units: 2, Width: 12.5}}
	m3.draftOrg.Foldersets = nil

	m3, _ = selectHubItem(m3, "Save Organisation")
	if m3.state != StateOrgConfig {
		t.Errorf("Expected state to remain StateOrgConfig on empty folder list, got %v", m3.state)
	}
	view3 := m3.View()
	if !strings.Contains(strings.ToLower(view3), "folder") {
		t.Errorf("Expected view to contain inline error message for empty folder list, got:\n%s", view3)
	}
}

func TestOrgCommandParsing(t *testing.T) {
	orgName, slot, hash, debug, err := parseOrgCommand("org --org MyCollection --slot 2 --hash abc1234 --debug")
	if err != nil {
		t.Fatalf("Unexpected error parsing org command: %v", err)
	}
	if orgName != "MyCollection" {
		t.Errorf("Expected orgName to be MyCollection, got %v", orgName)
	}
	if slot != 2 {
		t.Errorf("Expected slot to be 2, got %v", slot)
	}
	if hash != "abc1234" {
		t.Errorf("Expected hash to be abc1234, got %v", hash)
	}
	if !debug {
		t.Errorf("Expected debug to be true, got %v", debug)
	}

	// Test positional org name with orgview
	orgName2, slot2, hash2, debug2, err2 := parseOrgCommand("orgview PositionalOrg")
	if err2 != nil {
		t.Fatalf("Unexpected error parsing orgview command: %v", err2)
	}
	if orgName2 != "PositionalOrg" {
		t.Errorf("Expected orgName to be PositionalOrg, got %v", orgName2)
	}
	if slot2 != 0 || hash2 != "" || debug2 {
		t.Errorf("Expected default values for slot/hash/debug, got slot=%v, hash=%v, debug=%v", slot2, hash2, debug2)
	}

	// Test multi-word positional org name without flag (Issue #2356: org 12 Inches -> "12 Inches")
	orgName3, _, _, _, err3 := parseOrgCommand("org 12 Inches")
	if err3 != nil {
		t.Fatalf("Unexpected error parsing multi-word org: %v", err3)
	}
	if orgName3 != "12 Inches" {
		t.Errorf("Expected orgName to be '12 Inches', got %q", orgName3)
	}

	// Test multi-word positional org name with flags
	orgName4, slot4, _, _, err4 := parseOrgCommand("org 12 Inches --slot 3")
	if err4 != nil {
		t.Fatalf("Unexpected error parsing multi-word org with flags: %v", err4)
	}
	if orgName4 != "12 Inches" {
		t.Errorf("Expected orgName to be '12 Inches', got %q", orgName4)
	}
	if slot4 != 3 {
		t.Errorf("Expected slot to be 3, got %d", slot4)
	}

	// Test flags before multi-word positional org name
	orgName5, slot5, _, _, err5 := parseOrgCommand("org --slot 4 12 Inches")
	if err5 != nil {
		t.Fatalf("Unexpected error parsing flags before multi-word org: %v", err5)
	}
	if orgName5 != "12 Inches" {
		t.Errorf("Expected orgName to be '12 Inches', got %q", orgName5)
	}
	if slot5 != 4 {
		t.Errorf("Expected slot to be 4, got %d", slot5)
	}

	// Test invalid command prefix
	_, _, _, _, errInvalid := parseOrgCommand("invalidcommand MyOrg")
	if errInvalid == nil {
		t.Errorf("Expected error for non-org command prefix")
	}
}

func TestStateOrgViewTransition(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateMainApp

	newModel, _ := m.handleCommandInput("org --org MyOrg --slot 1")
	updatedModel, ok := newModel.(Model)
	if !ok {
		t.Fatalf("Expected model to be of type Model")
	}

	if updatedModel.state != StateOrgView {
		t.Errorf("Expected state to transition to StateOrgView, got %v", updatedModel.state)
	}
	if updatedModel.activeOrgName != "MyOrg" {
		t.Errorf("Expected activeOrgName to be MyOrg, got %v", updatedModel.activeOrgName)
	}
	if updatedModel.activeSlot != 1 {
		t.Errorf("Expected activeSlot to be 1, got %v", updatedModel.activeSlot)
	}
}

func TestMockClientGetOrgAndGetRecord(t *testing.T) {
	var client OrgClient = &mockClient{
		getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
			return &pb.GetOrgResponse{
				Snapshot: &pb.OrganisationSnapshot{
					Hash: "test-hash",
				},
			}, nil
		},
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			return &pb.GetRecordResponse{
				Records: []*pb.RecordResponse{
					{
						Record: &pb.Record{
							Release: &pbd.Release{
								Id: 12345,
							},
						},
					},
				},
			}, nil
		},
	}

	orgResp, err := client.GetOrg(context.Background(), &pb.GetOrgRequest{OrgName: "test-org"})
	if err != nil {
		t.Fatalf("GetOrg returned error: %v", err)
	}
	if orgResp.GetSnapshot().GetHash() != "test-hash" {
		t.Errorf("Expected snapshot hash 'test-hash', got '%s'", orgResp.GetSnapshot().GetHash())
	}

	recResp, err := client.GetRecord(context.Background(), &pb.GetRecordRequest{})
	if err != nil {
		t.Fatalf("GetRecord returned error: %v", err)
	}
	if len(recResp.GetRecords()) != 1 || recResp.GetRecords()[0].GetRecord().GetRelease().GetId() != 12345 {
		t.Errorf("Unexpected GetRecord response: %+v", recResp)
	}
}

func TestOrgFetchedAndRecordResolution(t *testing.T) {
	mock := &mockClient{
		getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
			return &pb.GetOrgResponse{
				Snapshot: &pb.OrganisationSnapshot{
					Hash: "hash-123",
					Placements: []*pb.Placement{
						{Iid: 101, Space: "MainShelf", Unit: 1, Index: 1, Width: 12.5},
						{Iid: 102, Space: "MainShelf", Unit: 1, Index: 2, Width: 15.0},
					},
				},
			}, nil
		},
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			return &pb.GetRecordResponse{
				Records: []*pb.RecordResponse{
					{
						Record: &pb.Record{
							Release: &pbd.Release{
								Id:      101,
								Title:   "Blue Train",
								Artists: []*pbd.Artist{{Name: "John Coltrane"}},
							},
							Width: 12.5,
						},
					},
				},
			}, nil
		},
	}

	m := InitialModel(mock, mock, mock)
	m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
	m.state = StateMainApp

	newModel, cmd := m.handleCommandInput("org --org TestOrg")
	m = newModel.(Model)

	if m.state != StateOrgView {
		t.Fatalf("Expected state StateOrgView, got %v", m.state)
	}

	if cmd == nil {
		t.Fatalf("Expected fetchOrgCmd to be returned")
	}
	orgMsg := cmd()
	fetchedMsg, ok := orgMsg.(orgFetchedMsg)
	if !ok {
		t.Fatalf("Expected orgFetchedMsg, got %T", orgMsg)
	}

	newModel, batchCmd := m.Update(fetchedMsg)
	m = newModel.(Model)

	if len(m.orgPlacements) != 2 {
		t.Errorf("Expected 2 placements, got %d", len(m.orgPlacements))
	}

	viewContent := m.orgViewport.View()
	if !strings.Contains(viewContent, m.orgSpinner.View()) {
		t.Errorf("Expected viewport to initially contain spinner %q, got:\n%s", m.orgSpinner.View(), viewContent)
	}
	if strings.Contains(viewContent, "Loading...") {
		t.Errorf("Expected viewport not to contain placeholder 'Loading...', got:\n%s", viewContent)
	}

	if batchCmd == nil {
		t.Fatalf("Expected batch fetchRecordCmd batch to be returned")
	}

	recMsg1 := recordFetchedMsg{
		iid: 101,
		gen: m.orgViewGen,
		record: &pb.Record{
			Release: &pbd.Release{
				Id:      101,
				Title:   "Blue Train",
				Artists: []*pbd.Artist{{Name: "John Coltrane"}},
			},
		},
	}
	newModel, _ = m.Update(recMsg1)
	m = newModel.(Model)

	viewContentUpdated := m.orgViewport.View()
	expectedLine := "[1] John Coltrane - Blue Train [ MainShelf / 1]"
	if !strings.Contains(viewContentUpdated, expectedLine) {
		t.Errorf("Expected viewport to contain %q, got:\n%s", expectedLine, viewContentUpdated)
	}
	if strings.Contains(viewContentUpdated, "Space:") || strings.Contains(viewContentUpdated, "Width:") || strings.Contains(viewContentUpdated, "Organization:") {
		t.Errorf("Expected viewport not to contain verbose labels, got:\n%s", viewContentUpdated)
	}

	fullView := m.View()
	if strings.Contains(fullView, "Organization View:") || strings.Contains(fullView, "Organization:") {
		t.Errorf("Expected full view not to contain redundant Organization headers, got:\n%s", fullView)
	}
	if !strings.Contains(fullView, "hash-123") {
		t.Errorf("Expected full view header to contain snapshot hash 'hash-123', got:\n%s", fullView)
	}
}

func TestOrgViewDisplaysSpinnerWhileLoadingRecords(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
	m.state = StateOrgView
	m.orgPlacements = []*pb.Placement{
		{
			Iid:   301,
			Space: "Shelf A",
			Unit:  1,
			Index: 1,
		},
		{
			Iid:   302,
			Space: "Shelf A",
			Unit:  2,
			Index: 2,
		},
	}
	m.resolvedRecords = make(map[int64]*pb.Record)
	m.renderOrgViewport()

	initialView := m.orgViewport.View()
	if strings.Contains(initialView, "Loading...") {
		t.Errorf("Expected viewport not to contain 'Loading...', got:\n%s", initialView)
	}
	if !strings.Contains(initialView, m.orgSpinner.View()) {
		t.Errorf("Expected viewport to contain initial spinner frame %q, got:\n%s", m.orgSpinner.View(), initialView)
	}

	// Advance spinner by sending TickMsg
	tickMsg := m.orgSpinner.Tick()
	newModel, tickCmd := m.Update(tickMsg)
	m = newModel.(Model)

	tickedView := m.orgViewport.View()
	if !strings.Contains(tickedView, m.orgSpinner.View()) {
		t.Errorf("Expected viewport after tick to contain updated spinner frame %q, got:\n%s", m.orgSpinner.View(), tickedView)
	}
	if tickCmd == nil {
		t.Fatalf("Expected tickCmd to be returned while records are unresolved")
	}

	// Resolve one record
	newModel, _ = m.Update(recordFetchedMsg{
		iid: 301,
		record: &pb.Record{
			Release: &pbd.Release{Title: "Record One", Artists: []*pbd.Artist{{Name: "Artist One"}}},
		},
	})
	m = newModel.(Model)

	partialView := m.orgViewport.View()
	if !strings.Contains(partialView, "Artist One - Record One") {
		t.Errorf("Expected viewport to contain resolved record one, got:\n%s", partialView)
	}
	if !strings.Contains(partialView, m.orgSpinner.View()) {
		t.Errorf("Expected unresolved record two to still display spinner, got:\n%s", partialView)
	}

	// Resolve the second record
	newModel, _ = m.Update(recordFetchedMsg{
		iid: 302,
		record: &pb.Record{
			Release: &pbd.Release{Title: "Record Two", Artists: []*pbd.Artist{{Name: "Artist Two"}}},
		},
	})
	m = newModel.(Model)

	resolvedView := m.orgViewport.View()
	if !strings.Contains(resolvedView, "Artist One - Record One") {
		t.Errorf("Expected viewport to contain Artist One - Record One, got:\n%s", resolvedView)
	}
	if !strings.Contains(resolvedView, "Artist Two - Record Two") {
		t.Errorf("Expected viewport to contain Artist Two - Record Two, got:\n%s", resolvedView)
	}

	// Subsequent tick should stop returning commands since all records are resolved
	tickMsg = m.orgSpinner.Tick()
	newModel, finalCmd := m.Update(tickMsg)
	if finalCmd != nil {
		t.Errorf("Expected nil command after all records resolved, got %v", finalCmd)
	}
}

func TestOrgViewFormattingAndHashHeader(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateOrgView
	m.activeHash = "my-test-org-hash-999"
	m.orgPlacements = []*pb.Placement{
		{
			Iid:   200,
			Space: "Main Shelves",
			Unit:  1,
			Index: 1,
		},
	}
	m.resolvedRecords = map[int64]*pb.Record{
		200: {
			Release: &pbd.Release{
				Id:      200,
				Title:   "Are You Serious",
				Artists: []*pbd.Artist{{Name: "Andrew Bird"}},
			},
		},
	}
	m.renderOrgViewport()

	expectedPlacement := "[1] Andrew Bird - Are You Serious [ Main Shelves / 1]"
	vpContent := m.orgViewport.View()
	if !strings.Contains(vpContent, expectedPlacement) {
		t.Errorf("Expected viewport content to contain %q, got:\n%s", expectedPlacement, vpContent)
	}
	if strings.Contains(vpContent, "Space:") || strings.Contains(vpContent, "Organization:") {
		t.Errorf("Expected viewport content not to contain 'Space:' or 'Organization:', got:\n%s", vpContent)
	}

	view := m.View()
	if !strings.Contains(view, "my-test-org-hash-999") {
		t.Errorf("Expected View() to contain the org hash in header, got:\n%s", view)
	}
	if strings.Contains(view, "Organization View:") || strings.Contains(view, "Organization:") {
		t.Errorf("Expected View() not to contain 'Organization View:' or 'Organization:', got:\n%s", view)
	}
}

func TestOrgViewNavigationAndExit(t *testing.T) {
	m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
	m.state = StateOrgView
	m.orgViewport = viewport.New(80, 5)
	m.orgViewport.SetContent("Line 1\nLine 2\nLine 3\nLine 4\nLine 5\nLine 6\nLine 7\nLine 8\nLine 9\nLine 10")

	navKeys := []string{"down", "j", "up", "k", "pgdown", "pgup"}
	for _, k := range navKeys {
		var keyMsg tea.KeyMsg
		switch k {
		case "down":
			keyMsg = tea.KeyMsg{Type: tea.KeyDown}
		case "up":
			keyMsg = tea.KeyMsg{Type: tea.KeyUp}
		case "pgdown":
			keyMsg = tea.KeyMsg{Type: tea.KeyPgDown}
		case "pgup":
			keyMsg = tea.KeyMsg{Type: tea.KeyPgUp}
		default:
			keyMsg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		newModel, _ := m.Update(keyMsg)
		m = newModel.(Model)
		if m.state != StateOrgView {
			t.Errorf("Key %s changed state unexpectedly to %v", k, m.state)
		}
	}

	exitKeys := []string{"x", "q", "esc"}
	for _, ek := range exitKeys {
		m.state = StateOrgView
		var keyMsg tea.KeyMsg
		if ek == "esc" {
			keyMsg = tea.KeyMsg{Type: tea.KeyEsc}
		} else {
			keyMsg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(ek)}
		}
		newModel, _ := m.Update(keyMsg)
		m = newModel.(Model)
		if m.state != StateMainApp {
			t.Errorf("Expected exit key %s to transition to StateMainApp, got %v", ek, m.state)
		}
	}
}

func TestStateLocateView_FieldsAndMsg(t *testing.T) {
	m := Model{
		state:            StateLocateView,
		locateViewport:   viewport.New(80, 20),
		activeLocateID:   12345,
		locateResponse:   &pb.LocateRecordResponse{},
	}

	if m.state != StateLocateView {
		t.Errorf("Expected state to be StateLocateView, got %v", m.state)
	}
	if m.activeLocateID != 12345 {
		t.Errorf("Expected activeLocateID to be 12345, got %d", m.activeLocateID)
	}

	msg := locateFetchedMsg{
		releaseID: 12345,
		response:  &pb.LocateRecordResponse{},
		err:       nil,
	}
	if msg.releaseID != 12345 {
		t.Errorf("Expected releaseID 12345, got %d", msg.releaseID)
	}
}

func TestParseLocateCommand_ZeroArgs(t *testing.T) {
	id, isSearch, err := parseLocateCommand("locate")
	if err != nil {
		t.Fatalf("Unexpected error for 'locate': %v", err)
	}
	if !isSearch {
		t.Errorf("Expected isSearch=true for 'locate', got false")
	}
	if id != 0 {
		t.Errorf("Expected id=0 for zero-argument locate, got %d", id)
	}

	// Whitespace variations
	id, isSearch, err = parseLocateCommand("   locate   ")
	if err != nil {
		t.Fatalf("Unexpected error for '   locate   ': %v", err)
	}
	if !isSearch || id != 0 {
		t.Errorf("Expected isSearch=true and id=0, got isSearch=%v, id=%d", isSearch, id)
	}
}

func TestParseLocateCommand_DirectID(t *testing.T) {
	tests := []struct {
		input      string
		expectedID int64
	}{
		{"locate 12345", 12345},
		{"locate --id 67890", 67890},
		{"locate --id=54321", 54321},
	}

	for _, tt := range tests {
		id, isSearch, err := parseLocateCommand(tt.input)
		if err != nil {
			t.Fatalf("Unexpected error for %q: %v", tt.input, err)
		}
		if isSearch {
			t.Errorf("Expected isSearch=false for %q, got true", tt.input)
		}
		if id != tt.expectedID {
			t.Errorf("Expected id=%d for %q, got %d", tt.expectedID, tt.input, id)
		}
	}
}

func TestParseLocateCommand_InvalidArgs(t *testing.T) {
	tests := []string{
		"locate invalid",
		"locate --id invalid",
		"locate --invalidflag",
		"locate 0",
		"locate -10",
		"locate --id 0",
		"locate --id -5",
		"locate 12345 67890",
		"",
		"othercommand",
	}

	for _, input := range tests {
		_, _, err := parseLocateCommand(input)
		if err == nil {
			t.Errorf("Expected error for input %q, got nil", input)
		}
	}
}

func TestFetchCollectionIndexCmd(t *testing.T) {
	var requestedWithGetAllRecords bool
	mock := &mockClient{
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			requestedWithGetAllRecords = req.GetGetAllRecords()
			return &pb.GetRecordResponse{
				Records: []*pb.RecordResponse{
					{Record: &pb.Record{Release: &pbd.Release{Id: 101, Title: "Test Record 1"}}},
					{Record: &pb.Record{Release: &pbd.Release{Id: 102, Title: "Test Record 2"}}},
				},
			}, nil
		},
	}
	m := InitialModel(mock, mock, mock)
	cmd := m.fetchCollectionIndexCmd()
	if cmd == nil {
		t.Fatalf("Expected fetchCollectionIndexCmd to return a tea.Cmd")
	}

	msg := cmd()
	fetchedMsg, ok := msg.(collectionFetchedMsg)
	if !ok {
		t.Fatalf("Expected collectionFetchedMsg, got %T", msg)
	}
	if fetchedMsg.err != nil {
		t.Fatalf("Unexpected error in collectionFetchedMsg: %v", fetchedMsg.err)
	}
	if !requestedWithGetAllRecords {
		t.Errorf("Expected GetRecord to be called with GetAllRecords=true")
	}
	if len(fetchedMsg.records) != 2 {
		t.Errorf("Expected 2 records in collectionFetchedMsg, got %d", len(fetchedMsg.records))
	}

	// Test error branch
	mockErr := &mockClient{
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			return nil, fmt.Errorf("injected fetch error")
		},
	}
	mErr := InitialModel(mockErr, mockErr, mockErr)
	cmdErr := mErr.fetchCollectionIndexCmd()
	msgErr := cmdErr()
	fetchedMsgErr, ok := msgErr.(collectionFetchedMsg)
	if !ok {
		t.Fatalf("Expected collectionFetchedMsg, got %T", msgErr)
	}
	if fetchedMsgErr.err == nil || !strings.Contains(fetchedMsgErr.err.Error(), "injected fetch error") {
		t.Errorf("Expected injected fetch error, got %v", fetchedMsgErr.err)
	}
}

func TestHandleCommandInput_LocateSearch(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Zero-arg locate should transition to StateLocateSearch and dispatch fetchCollectionIndexCmd if collectionIndex is nil
	newModel, cmd := m.handleCommandInput("locate")
	updatedModel, ok := newModel.(Model)
	if !ok {
		t.Fatalf("Expected model to be of type Model")
	}
	if updatedModel.state != StateLocateSearch {
		t.Errorf("Expected state to transition to StateLocateSearch, got %v", updatedModel.state)
	}
	if !updatedModel.collectionLoading {
		t.Errorf("Expected collectionLoading=true when collectionIndex is nil")
	}
	if cmd == nil {
		t.Errorf("Expected fetchCollectionIndexCmd to be returned")
	}
	if updatedModel.locateSearchCursor != 0 {
		t.Errorf("Expected locateSearchCursor to be reset to 0, got %d", updatedModel.locateSearchCursor)
	}

	// When collectionIndex is already cached, does not dispatch cmd and populates filteredLocateRecords
	cachedRecords := []*pb.Record{
		{Release: &pbd.Release{Id: 999, Title: "Cached Record"}},
	}
	updatedModel.collectionIndex = cachedRecords
	updatedModel.collectionLoading = false
	updatedModel.state = StateMainApp

	newModelCached, cmdCached := updatedModel.handleCommandInput("locate")
	cachedModel := newModelCached.(Model)
	if cachedModel.state != StateLocateSearch {
		t.Errorf("Expected state to be StateLocateSearch, got %v", cachedModel.state)
	}
	if cmdCached != nil {
		t.Errorf("Expected cmd to be nil when collectionIndex is already cached")
	}
	if len(cachedModel.filteredLocateRecords) != 1 {
		t.Errorf("Expected filteredLocateRecords to be populated from cache, got %d", len(cachedModel.filteredLocateRecords))
	}
}

func TestUpdate_CollectionFetchedMsg(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch
	m.collectionLoading = true

	records := []*pb.Record{
		{Release: &pbd.Release{Id: 201, Title: "Record A"}},
		{Release: &pbd.Release{Id: 202, Title: "Record B"}},
	}

	newModel, _ := m.Update(collectionFetchedMsg{records: records})
	updatedModel := newModel.(Model)

	if updatedModel.collectionLoading {
		t.Errorf("Expected collectionLoading=false after collectionFetchedMsg")
	}
	if len(updatedModel.collectionIndex) != 2 {
		t.Errorf("Expected collectionIndex to have 2 records, got %d", len(updatedModel.collectionIndex))
	}
	if len(updatedModel.filteredLocateRecords) != 2 {
		t.Errorf("Expected filteredLocateRecords to have 2 records, got %d", len(updatedModel.filteredLocateRecords))
	}
	if updatedModel.locateSearchErr != "" {
		t.Errorf("Expected locateSearchErr to be empty, got %s", updatedModel.locateSearchErr)
	}

	// Test error handling
	newModelErr, _ := m.Update(collectionFetchedMsg{err: fmt.Errorf("failed to fetch")})
	updatedModelErr := newModelErr.(Model)
	if updatedModelErr.collectionLoading {
		t.Errorf("Expected collectionLoading=false after error")
	}
	if updatedModelErr.locateSearchErr != "failed to fetch" {
		t.Errorf("Expected locateSearchErr='failed to fetch', got %s", updatedModelErr.locateSearchErr)
	}
}

func TestFetchLocateCmd(t *testing.T) {
	var gotReq *pb.LocateRecordRequest
	mock := &mockClient{
		locateRecordFunc: func(req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
			gotReq = req
			return &pb.LocateRecordResponse{}, nil
		},
	}
	m := InitialModel(mock, mock, mock)
	cmd := m.fetchLocateCmd(12345, 67890)
	if cmd == nil {
		t.Fatalf("Expected fetchLocateCmd to return a tea.Cmd")
	}

	msg := cmd()
	fetchedMsg, ok := msg.(locateFetchedMsg)
	if !ok {
		t.Fatalf("Expected locateFetchedMsg, got %T", msg)
	}
	if fetchedMsg.releaseID != 12345 {
		t.Errorf("Expected releaseID 12345, got %d", fetchedMsg.releaseID)
	}
	if gotReq == nil || gotReq.GetReleaseId() != 12345 || gotReq.GetInstanceId() != 67890 {
		t.Errorf("Expected LocateRecordRequest{ReleaseId: 12345, InstanceId: 67890}, got %+v", gotReq)
	}

	// Zero instance ID queries all copies matching release_id.
	cmdZero := m.fetchLocateCmd(12345, 0)
	_ = cmdZero()
	if gotReq == nil || gotReq.GetReleaseId() != 12345 || gotReq.GetInstanceId() != 0 {
		t.Errorf("Expected LocateRecordRequest{ReleaseId: 12345, InstanceId: 0}, got %+v", gotReq)
	}
}

func TestHandleCommandInput_Locate(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Valid locate command
	newModel, cmd := m.handleCommandInput("locate 12345")
	updatedModel, ok := newModel.(Model)
	if !ok {
		t.Fatalf("Expected model to be of type Model")
	}

	if updatedModel.state != StateLocateView {
		t.Errorf("Expected state to transition to StateLocateView, got %v", updatedModel.state)
	}
	if updatedModel.activeLocateID != 12345 {
		t.Errorf("Expected activeLocateID to be 12345, got %d", updatedModel.activeLocateID)
	}
	if cmd == nil {
		t.Errorf("Expected fetchLocateCmd to be returned")
	}

	// Invalid locate command
	m2 := InitialModel(mock, mock, mock)
	m2.state = StateMainApp

	newModel2, cmd2 := m2.handleCommandInput("locate invalid")
	updatedModel2 := newModel2.(Model)

	if updatedModel2.inlineErrMsg != "Invalid release ID format. Usage: locate <release_id> or locate --id <release_id>" {
		t.Errorf("Expected inlineErrMsg to be set for invalid locate syntax, got %q", updatedModel2.inlineErrMsg)
	}
	if cmd2 != nil {
		t.Errorf("Expected cmd to be nil for invalid locate syntax")
	}
}

func TestFormatLocateOutput(t *testing.T) {
	resp := &pb.LocateRecordResponse{
		Locations: []*pb.Location{
			{
				LocationName: "Shelf A",
				Slot:         3,
				Record:       "Target Album",
				Before: []*pb.Context{
					{Record: "Before Album 1"},
					{Record: "Before Album 2"},
				},
				After: []*pb.Context{
					{Record: "After Album 1"},
				},
			},
		},
	}

	out := formatLocateOutput(resp)
	if !strings.Contains(out, "Target Album is in Shelf A, Slot 3 (75%):") && !strings.Contains(out, "Target Album is in Shelf A, Slot 3 (75 %):") {
		t.Errorf("Expected location header, got:\n%s", out)
	}
	if !strings.Contains(out, "Before Album 1") || !strings.Contains(out, "Before Album 2") {
		t.Errorf("Expected preceding records in output, got:\n%s", out)
	}
	if !strings.Contains(out, "After Album 1") {
		t.Errorf("Expected following records in output, got:\n%s", out)
	}

	// Empty locations edge case
	emptyResp := &pb.LocateRecordResponse{}
	emptyOut := formatLocateOutput(emptyResp)
	if !strings.Contains(emptyOut, "No location found for Release ID") && !strings.Contains(emptyOut, "No location found") {
		t.Errorf("Expected empty location error message, got %q", emptyOut)
	}
}

func TestStateLocateView_UpdateAndNavigation(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateView
	m.activeLocateID = 999

	// Process locateFetchedMsg
	fetchedMsg := locateFetchedMsg{
		releaseID: 999,
		response: &pb.LocateRecordResponse{
			Locations: []*pb.Location{
				{
					LocationName: "Shelf 1",
					Slot:         1,
					Record:       "Record 999",
				},
			},
		},
	}
	newModel, _ := m.Update(fetchedMsg)
	mUpdated := newModel.(Model)

	if !strings.Contains(mUpdated.locateViewport.View(), "Record 999 is in Shelf 1") {
		t.Errorf("Expected viewport to contain formatted location output, got %q", mUpdated.locateViewport.View())
	}

	// Key bindings: esc or q to return to StateMainApp
	escMsg := tea.KeyMsg{Type: tea.KeyEsc}
	mEsc, _ := mUpdated.Update(escMsg)
	if mEsc.(Model).state != StateMainApp {
		t.Errorf("Expected esc to transition to StateMainApp, got %v", mEsc.(Model).state)
	}

	qMsg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}
	mQ, _ := mUpdated.Update(qMsg)
	if mQ.(Model).state != StateMainApp {
		t.Errorf("Expected 'q' to transition to StateMainApp, got %v", mQ.(Model).state)
	}

	// Key bindings: viewport scrolling
	downMsg := tea.KeyMsg{Type: tea.KeyDown}
	mDown, _ := mUpdated.Update(downMsg)
	if mDown.(Model).state != StateLocateView {
		t.Errorf("Expected state to stay StateLocateView on scroll, got %v", mDown.(Model).state)
	}

	// Error handling: locateFetchedMsg with error
	errMsg := locateFetchedMsg{
		releaseID: 999,
		err:       fmt.Errorf("gRPC failure"),
	}
	mErrModel, _ := m.Update(errMsg)
	mErr := mErrModel.(Model)
	if mErr.inlineErrMsg != "gRPC failure" {
		t.Errorf("Expected inlineErrMsg to be 'gRPC failure', got %q", mErr.inlineErrMsg)
	}
	viewErr := mErr.View()
	if !strings.Contains(viewErr, "gRPC failure") {
		t.Errorf("Expected View() to contain error message, got %q", viewErr)
	}
}

func TestLocateCommand_Success(t *testing.T) {
	mock := &mockClient{
		locateRecordFunc: func(req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
			return &pb.LocateRecordResponse{
				Locations: []*pb.Location{
					{
						LocationName: "Box A",
						Slot:         12,
						Record:       "Kind of Blue",
					},
				},
			}, nil
		},
	}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	newModel, cmd := m.handleCommandInput("locate 12345")
	if cmd == nil {
		t.Fatalf("Expected non-nil cmd for valid locate command")
	}

	msg := cmd()
	fetchedMsg, ok := msg.(locateFetchedMsg)
	if !ok {
		t.Fatalf("Expected locateFetchedMsg, got %T", msg)
	}
	if fetchedMsg.err != nil {
		t.Fatalf("Unexpected error in locateFetchedMsg: %v", fetchedMsg.err)
	}

	m2, _ := newModel.(Model).Update(fetchedMsg)
	mUpdated := m2.(Model)
	if mUpdated.state != StateLocateView {
		t.Errorf("Expected state StateLocateView, got %v", mUpdated.state)
	}
	if !strings.Contains(mUpdated.locateViewport.View(), "Kind of Blue is in Box A") {
		t.Errorf("Expected viewport to contain 'Kind of Blue is in Box A', got:\n%s", mUpdated.locateViewport.View())
	}
}

func TestLocateCommand_NotFound(t *testing.T) {
	mock := &mockClient{
		locateRecordFunc: func(req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
			return &pb.LocateRecordResponse{
				Locations: []*pb.Location{},
			}, nil
		},
	}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	newModel, cmd := m.handleCommandInput("locate 99999")
	if cmd == nil {
		t.Fatalf("Expected non-nil cmd for valid locate command")
	}

	msg := cmd()
	fetchedMsg, ok := msg.(locateFetchedMsg)
	if !ok {
		t.Fatalf("Expected locateFetchedMsg, got %T", msg)
	}

	m2, _ := newModel.(Model).Update(fetchedMsg)
	mUpdated := m2.(Model)
	if !strings.Contains(mUpdated.locateViewport.View(), "No location found") {
		t.Errorf("Expected viewport to state no location found, got:\n%s", mUpdated.locateViewport.View())
	}
}

func TestLocateCommand_RPCError(t *testing.T) {
	mock := &mockClient{
		locateRecordFunc: func(req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
			return nil, fmt.Errorf("rpc error: code = Unavailable desc = transport is closing")
		},
	}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	newModel, cmd := m.handleCommandInput("locate 12345")
	if cmd == nil {
		t.Fatalf("Expected non-nil cmd for valid locate command")
	}

	msg := cmd()
	fetchedMsg, ok := msg.(locateFetchedMsg)
	if !ok {
		t.Fatalf("Expected locateFetchedMsg, got %T", msg)
	}
	if fetchedMsg.err == nil {
		t.Fatalf("Expected error in locateFetchedMsg, got nil")
	}

	m2, _ := newModel.(Model).Update(fetchedMsg)
	mUpdated := m2.(Model)
	if mUpdated.inlineErrMsg != "rpc error: code = Unavailable desc = transport is closing" {
		t.Errorf("Expected inlineErrMsg to be set on RPC error, got %q", mUpdated.inlineErrMsg)
	}
}

func TestStartup_ExistingToken(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "test_cache"))
	m.tokenLoader = func() (string, error) {
		return "test-stored-token", nil
	}

	// Startup via Init() without requiring a key press
	initCmd := m.Init()
	if initCmd == nil {
		t.Fatalf("Expected non-nil init command")
	}
	newModel, cmd := m.Update(initCmd())
	updatedModel, ok := newModel.(Model)
	if !ok {
		t.Fatalf("Expected model to be of type Model")
	}
	if updatedModel.state != StateMainApp {
		t.Errorf("Expected state to load straight into StateMainApp, got %v", updatedModel.state)
	}
	if updatedModel.authToken != "test-stored-token" {
		t.Errorf("Expected authToken to be 'test-stored-token', got %v", updatedModel.authToken)
	}
	if !strings.Contains(updatedModel.View(), "Command: ") {
		t.Errorf("Expected view to display 'Command: ' prompt, got:\n%s", updatedModel.View())
	}
	if cmd == nil {
		t.Errorf("Expected background cache sync cmd to be returned")
	}
}

func TestStartup_NoToken(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.tokenLoader = func() (string, error) {
		return "", fmt.Errorf("file not found")
	}

	initCmd := m.Init()
	if initCmd == nil {
		t.Fatalf("Expected non-nil init command")
	}
	newModel, cmd := m.Update(initCmd())
	updatedModel := newModel.(Model)

	if updatedModel.state != StateLogin {
		t.Errorf("Expected state to transition to StateLogin when no token exists, got %v", updatedModel.state)
	}
	if updatedModel.authToken != "" {
		t.Errorf("Expected authToken to be empty, got %v", updatedModel.authToken)
	}
	if cmd == nil {
		t.Errorf("Expected fetchURL cmd to be returned")
	}
}

func TestDefaultTokenLoader_SuccessAndFailure(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("HOME", tempDir)

	// Failure when file does not exist
	_, err := defaultTokenLoader()
	if err == nil {
		t.Errorf("Expected error when ~/.gramophile does not exist, got nil")
	}

	// Failure when token is empty
	err = defaultTokenSaver("")
	if err != nil {
		t.Fatalf("Unexpected error saving empty token: %v", err)
	}
	_, err = defaultTokenLoader()
	if err == nil {
		t.Errorf("Expected error when token is empty, got nil")
	}

	// Success when valid token is saved
	err = defaultTokenSaver("valid-auth-token-12345")
	if err != nil {
		t.Fatalf("Unexpected error saving token: %v", err)
	}

	token, err := defaultTokenLoader()
	if err != nil {
		t.Fatalf("Unexpected error loading token: %v", err)
	}
	if token != "valid-auth-token-12345" {
		t.Errorf("Expected token 'valid-auth-token-12345', got %q", token)
	}
}

func TestContextAuthTokenPropagation(t *testing.T) {
	var capturedUserMD metadata.MD

	mock := &mockClient{
		getUserCtxFunc: func(ctx context.Context) (*pb.GetUserResponse, error) {
			capturedUserMD, _ = metadata.FromOutgoingContext(ctx)
			return &pb.GetUserResponse{User: &pb.StoredUser{}}, nil
		},
	}

	m := InitialModel(mock, mock, mock)
	m.authToken = "secret-token-xyz"

	// pollSync with custom client to inspect metadata
	pollSyncCmd := m.pollSync()
	pollSyncCmd()
	if vals := capturedUserMD.Get("auth-token"); len(vals) == 0 || vals[0] != "secret-token-xyz" {
		t.Errorf("Expected auth-token metadata in pollSync, got %v", vals)
	}

	// buildContext directly
	ctx, cancel := m.buildContext(10)
	defer cancel()
	md, ok := metadata.FromOutgoingContext(ctx)
	if !ok || len(md.Get("auth-token")) == 0 || md.Get("auth-token")[0] != "secret-token-xyz" {
		t.Errorf("Expected buildContext to attach auth-token metadata, got %v", md)
	}
}

func TestStateMainApp_View_ContainsInputBarAndCommands(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Initially, commands list is hidden and footer shows "press h for help"
	view := m.View()
	if strings.Contains(view, "Handoff to main application complete") {
		t.Errorf("Expected view not to contain handoff message, got:\n%s", view)
	}
	if strings.Contains(view, "Commands:\n") || strings.Contains(view, "Locate a record in your organization") {
		t.Errorf("Expected commands list to be hidden initially, got:\n%s", view)
	}
	if !strings.Contains(view, "press h for help") {
		t.Errorf("Expected view to prompt 'press h for help', got:\n%s", view)
	}
	if !strings.Contains(view, "Command: ") {
		t.Errorf("Expected view to contain 'Command: ' input prompt, got:\n%s", view)
	}

	// Press 'h' to toggle commands visible
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = newModel.(Model)

	viewHelp := m.View()
	if !strings.Contains(viewHelp, "Commands:\n") || !strings.Contains(viewHelp, "Locate a record in your organization") {
		t.Errorf("Expected view to list supported commands after pressing 'h', got:\n%s", viewHelp)
	}
	if !strings.Contains(viewHelp, "locate <release_id>") || !strings.Contains(viewHelp, "org [name]") || !strings.Contains(viewHelp, "configure") {
		t.Errorf("Expected view to list supported commands (locate, org, configure), got:\n%s", viewHelp)
	}
	if strings.Contains(viewHelp, "  o   ") {
		t.Errorf("Expected view to not list 'o' as command, got:\n%s", viewHelp)
	}
	if !strings.Contains(viewHelp, "press h to hide help") {
		t.Errorf("Expected view to prompt 'press h to hide help', got:\n%s", viewHelp)
	}

	// Press 'h' again to toggle commands hidden
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = newModel.(Model)

	viewHidden := m.View()
	if strings.Contains(viewHidden, "Commands:\n") || strings.Contains(viewHidden, "Locate a record in your organization") {
		t.Errorf("Expected commands list to be hidden after pressing 'h' again, got:\n%s", viewHidden)
	}
	if !strings.Contains(viewHidden, "press h for help") {
		t.Errorf("Expected view to prompt 'press h for help', got:\n%s", viewHidden)
	}
}

func TestStateMainApp_ExecuteLocate(t *testing.T) {
	mock := &mockClient{
		locateRecordFunc: func(req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
			return &pb.LocateRecordResponse{}, nil
		},
	}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Type "locate 12345"
	for _, r := range "locate 12345" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}
	if m.textInput.Value() != "locate 12345" {
		t.Fatalf("Expected textInput value 'locate 12345', got %q", m.textInput.Value())
	}

	// Press Enter
	newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateLocateView {
		t.Errorf("Expected state to transition to StateLocateView, got %v", m.state)
	}
	if m.activeLocateID != 12345 {
		t.Errorf("Expected activeLocateID 12345, got %d", m.activeLocateID)
	}
	if cmd == nil {
		t.Errorf("Expected cmd to fetch locate record")
	}
}

func TestStateMainApp_ExecuteOrg(t *testing.T) {
	mock := &mockClient{
		getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
			return &pb.GetOrgResponse{}, nil
		},
	}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Type "org --org MyShelf --slot 2"
	for _, r := range "org --org MyShelf --slot 2" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}

	// Press Enter
	newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateOrgView {
		t.Errorf("Expected state to transition to StateOrgView, got %v", m.state)
	}
	if m.activeOrgName != "MyShelf" {
		t.Errorf("Expected activeOrgName 'MyShelf', got %q", m.activeOrgName)
	}
	if m.activeSlot != 2 {
		t.Errorf("Expected activeSlot 2, got %d", m.activeSlot)
	}
	if cmd == nil {
		t.Errorf("Expected cmd to fetch org")
	}

	// Test multi-word org command: "org 12 Inches"
	m2 := InitialModel(mock, mock, mock)
	m2.state = StateMainApp
	for _, r := range "org 12 Inches" {
		newModel, _ := m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m2 = newModel.(Model)
	}
	newModel2, cmd2 := m2.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 = newModel2.(Model)
	if m2.state != StateOrgView {
		t.Errorf("Expected state to transition to StateOrgView, got %v", m2.state)
	}
	if m2.activeOrgName != "12 Inches" {
		t.Errorf("Expected activeOrgName '12 Inches', got %q", m2.activeOrgName)
	}
	if cmd2 == nil {
		t.Errorf("Expected cmd to fetch org")
	}

	// Test "org" with configured organization defaults to first org
	m3 := InitialModel(mock, mock, mock)
	m3.state = StateMainApp
	m3.user = &pb.StoredUser{
		Config: &pb.GramophileConfig{
			OrganisationConfig: &pb.OrganisationConfig{
				Organisations: []*pb.Organisation{
					{Name: "Default Shelf"},
				},
			},
		},
	}
	for _, r := range "org" {
		newModel, _ := m3.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m3 = newModel.(Model)
	}
	newModel3, cmd3 := m3.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m3 = newModel3.(Model)
	if m3.state != StateOrgView {
		t.Errorf("Expected state to transition to StateOrgView, got %v", m3.state)
	}
	if m3.activeOrgName != "Default Shelf" {
		t.Errorf("Expected activeOrgName 'Default Shelf', got %q", m3.activeOrgName)
	}
	if cmd3 == nil {
		t.Errorf("Expected cmd to fetch org")
	}

	// Test "org" without configured organization shows inline error
	m4 := InitialModel(mock, mock, mock)
	m4.state = StateMainApp
	for _, r := range "org" {
		newModel, _ := m4.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m4 = newModel.(Model)
	}
	newModel4, cmd4 := m4.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m4 = newModel4.(Model)
	if m4.state != StateMainApp {
		t.Errorf("Expected state to remain StateMainApp when no org configured, got %v", m4.state)
	}
	if m4.inlineErrMsg != "No organisations configured. Run 'configure' to create one." {
		t.Errorf("Expected inline error message for missing org, got %q", m4.inlineErrMsg)
	}
	if cmd4 != nil {
		t.Errorf("Expected cmd to be nil when org validation fails")
	}
}

func TestStateMainApp_ExecuteConfigure_TransitionsToConfigSelect(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp
	m.user = &pb.StoredUser{}

	// Type "configure" and press enter
	for _, r := range "configure" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}

	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateConfigSelect {
		t.Fatalf("Expected state to transition to StateConfigSelect on 'configure' command, got %v", m.state)
	}
	if m.form == nil {
		t.Fatalf("Expected config selection form to be initialized")
	}

	view := m.View()
	if !strings.Contains(view, "Configuration Target") || !strings.Contains(view, "org") {
		t.Errorf("Expected StateConfigSelect view to show configuration selection, got:\n%s", view)
	}

	// Completing selection with "org" transitions to StateOrgConfig
	m.configTarget = "org"
	m.form.State = huh.StateCompleted
	newModel, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = newModel.(Model)

	if m.state != StateOrgConfig {
		t.Fatalf("Expected state to transition to StateOrgConfig after selecting 'org', got %v", m.state)
	}
	if m.draftOrg == nil {
		t.Errorf("Expected org editor draftOrg to be initialized")
	}
}

func TestStateMainApp_ExecuteConfigure_AbortReturnsToMainApp(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp
	m.user = &pb.StoredUser{}

	for _, r := range "configure" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateConfigSelect {
		t.Fatalf("Expected StateConfigSelect, got %v", m.state)
	}

	// Pressing Esc aborts back to StateMainApp
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = newModel.(Model)

	if m.state != StateMainApp {
		t.Errorf("Expected state to return to StateMainApp on Esc, got %v", m.state)
	}
}

func TestStateMainApp_ExecuteConfigureOrg_DirectTransition(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp
	m.user = &pb.StoredUser{}

	// Type "configure org" and press enter
	for _, r := range "configure org" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateOrgConfig {
		t.Errorf("Expected state to transition directly to StateOrgConfig on 'configure org', got %v", m.state)
	}
	if m.draftOrg == nil {
		t.Errorf("Expected org editor draftOrg to be initialized")
	}

	// Test "config org" command
	m2 := InitialModel(mock, mock, mock)
	m2.state = StateMainApp
	m2.user = &pb.StoredUser{}
	for _, r := range "config org" {
		newModel, _ := m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m2 = newModel.(Model)
	}
	newModel2, _ := m2.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 = newModel2.(Model)
	if m2.state != StateOrgConfig {
		t.Errorf("Expected state to transition to StateOrgConfig on 'config org', got %v", m2.state)
	}

	// Test "config" command transitions to StateConfigSelect
	m3 := InitialModel(mock, mock, mock)
	m3.state = StateMainApp
	m3.user = &pb.StoredUser{}
	for _, r := range "config" {
		newModel, _ := m3.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m3 = newModel.(Model)
	}
	newModel3, _ := m3.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m3 = newModel3.(Model)
	if m3.state != StateConfigSelect {
		t.Errorf("Expected state to transition to StateConfigSelect on 'config', got %v", m3.state)
	}
}

func TestStateMainApp_ExecuteConfigure_InvalidTarget(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	for _, r := range "configure unknown" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateMainApp {
		t.Errorf("Expected state to remain StateMainApp on invalid configure target, got %v", m.state)
	}
	if !strings.Contains(m.inlineErrMsg, "Unknown configuration target: unknown") {
		t.Errorf("Expected inline error for unknown configuration target, got %q", m.inlineErrMsg)
	}
}

func TestStateMainApp_ExecuteO_NoLongerConfigures(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Typing "o" should no longer configure org
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	m = newModel.(Model)

	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state == StateOrgConfig || m.state == StateConfigSelect {
		t.Errorf("Expected state NOT to transition to OrgConfig/ConfigSelect on 'o', got %v", m.state)
	}
	if m.inlineErrMsg != "unknown command: o" {
		t.Errorf("Expected inlineErrMsg 'unknown command: o', got %q", m.inlineErrMsg)
	}
}

func TestStateMainApp_ExecuteQuit(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	for _, r := range "quit" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("Expected quit command to return tea.Quit cmd")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Errorf("Expected tea.QuitMsg, got %T", msg)
	}
}

func TestStateMainApp_InvalidCommand_ShowsError(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	for _, r := range "unknown_command 123" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}

	newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateMainApp {
		t.Errorf("Expected state to remain StateMainApp on invalid command, got %v", m.state)
	}
	if cmd != nil {
		t.Errorf("Expected no command to be returned on invalid input")
	}
	if m.inlineErrMsg == "" {
		t.Errorf("Expected inlineErrMsg to be set on invalid command")
	}
	view := m.View()
	if !strings.Contains(view, m.inlineErrMsg) {
		t.Errorf("Expected view to render inline error message %q, got:\n%s", m.inlineErrMsg, view)
	}

	// Test Esc clears inline error and text input
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = newModel.(Model)
	if m.inlineErrMsg != "" {
		t.Errorf("Expected Esc to clear inlineErrMsg, got %q", m.inlineErrMsg)
	}
	if m.textInput.Value() != "" {
		t.Errorf("Expected Esc to clear textInput value, got %q", m.textInput.Value())
	}
}

func TestStateMainApp_TypingQ_DoesNotQuit(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Type 'q'
	newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = newModel.(Model)

	if cmd != nil {
		msg := cmd()
		if _, isQuit := msg.(tea.QuitMsg); isQuit {
			t.Fatalf("Typing 'q' in StateMainApp should not immediately quit the application")
		}
	}
	if m.textInput.Value() != "q" {
		t.Errorf("Expected textInput value 'q', got %q", m.textInput.Value())
	}
}

func TestStateMainApp_TypingHWithText_DoesNotToggleHelp(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Type "locate 12"
	for _, r := range "locate 12" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}

	// Type 'h'
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = newModel.(Model)

	if m.textInput.Value() != "locate 12h" {
		t.Errorf("Expected textInput value 'locate 12h', got %q", m.textInput.Value())
	}
	if m.showHelp {
		t.Errorf("Expected showHelp to remain false when typing 'h' in non-empty input")
	}
}

func TestStateMainApp_EscDismissesHelp(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Toggle help on with 'h'
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'h'}})
	m = newModel.(Model)
	if !m.showHelp {
		t.Fatalf("Expected showHelp to be true after pressing 'h'")
	}

	// Press Esc
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = newModel.(Model)
	if m.showHelp {
		t.Errorf("Expected Esc to dismiss help (showHelp=false)")
	}
}

func TestStateMainApp_HelpCommand_TogglesHelp(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp

	// Type "help" and press Enter
	for _, r := range "help" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}
	newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if !m.showHelp {
		t.Errorf("Expected 'help' command to enable showHelp")
	}

	// Type "h" and press Enter to toggle off
	for _, r := range "h" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}
	newModel, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.showHelp {
		t.Errorf("Expected 'h' command to toggle showHelp off")
	}
}
func TestLocateSearch_Filtering(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch
	m.collectionIndex = []*pb.Record{
		{Release: &pbd.Release{Id: 101, Title: "The Wall", Artists: []*pbd.Artist{{Name: "Pink Floyd"}}}},
		{Release: &pbd.Release{Id: 102, Title: "Kind of Blue", Artists: []*pbd.Artist{{Name: "Miles Davis"}}}},
		{Release: &pbd.Release{Id: 103, Title: "Blue Train", Artists: []*pbd.Artist{{Name: "John Coltrane"}}}},
	}
	m.filteredLocateRecords = m.collectionIndex

	// Type "mIlEs" (case-insensitive substring match on artist)
	for _, r := range "mIlEs" {
		newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newM.(Model)
	}
	if len(m.filteredLocateRecords) != 1 {
		t.Fatalf("Expected 1 match for 'mIlEs', got %d", len(m.filteredLocateRecords))
	}
	if m.filteredLocateRecords[0].GetRelease().GetId() != 102 {
		t.Errorf("Expected release ID 102, got %d", m.filteredLocateRecords[0].GetRelease().GetId())
	}

	// Change search cursor to non-zero, then change query to verify cursor resets
	m.locateSearchCursor = 1

	// Clear and search for "blue" (case-insensitive substring match on title)
	m.locateSearchInput.SetValue("")
	for _, r := range "blue" {
		newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newM.(Model)
	}
	if len(m.filteredLocateRecords) != 2 {
		t.Fatalf("Expected 2 matches for 'blue', got %d", len(m.filteredLocateRecords))
	}
	if m.locateSearchCursor != 0 {
		t.Errorf("Expected locateSearchCursor to be reset to 0, got %d", m.locateSearchCursor)
	}

	// Non-matching query
	for _, r := range "xyz123" {
		newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newM.(Model)
	}
	if len(m.filteredLocateRecords) != 0 {
		t.Errorf("Expected 0 matches for non-matching query, got %d", len(m.filteredLocateRecords))
	}
}

func TestLocateSearch_Disambiguation(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch
	m.user = &pb.StoredUser{
		Folders: []*pbd.Folder{
			{Id: 12, Name: "Listening Pile"},
		},
	}
	// Two records with identical artist and title (duplicate pressings) + one unique record
	rec1 := &pb.Record{
		Release: &pbd.Release{
			Id:       102,
			Title:    "Kind of Blue",
			Artists:  []*pbd.Artist{{Name: "Miles Davis"}},
			FolderId: 12,
		},
	}
	rec2 := &pb.Record{
		Release: &pbd.Release{
			Id:       104,
			Title:    "Kind of Blue",
			Artists:  []*pbd.Artist{{Name: "Miles Davis"}},
			FolderId: 99, // not in user.Folders -> fallback to GoalFolder
		},
		GoalFolder: "Archive Box",
	}
	rec3 := &pb.Record{
		Release: &pbd.Release{
			Id:       103,
			Title:    "Blue Train",
			Artists:  []*pbd.Artist{{Name: "John Coltrane"}},
			FolderId: 12,
		},
	}
	m.collectionIndex = []*pb.Record{rec1, rec2, rec3}
	m.filteredLocateRecords = m.collectionIndex

	view := m.View()

	// rec1 has folder resolved from user.Folders
	expectedRec1 := "Miles Davis - Kind of Blue [ID: 102 | Location: Listening Pile]"
	if !strings.Contains(view, expectedRec1) {
		t.Errorf("Expected view to contain disambiguated record 1 %q, got:\n%s", expectedRec1, view)
	}

	// rec2 has folder resolved from GoalFolder
	expectedRec2 := "Miles Davis - Kind of Blue [ID: 104 | Location: Archive Box]"
	if !strings.Contains(view, expectedRec2) {
		t.Errorf("Expected view to contain disambiguated record 2 %q, got:\n%s", expectedRec2, view)
	}

	// rec3 is unique, so should render standard <Artist> - <Title> without ID or Location
	if !strings.Contains(view, "John Coltrane - Blue Train") {
		t.Errorf("Expected view to contain standard format for unique record %q, got:\n%s", "John Coltrane - Blue Train", view)
	}
	if strings.Contains(view, "John Coltrane - Blue Train [ID:") {
		t.Errorf("Expected unique record not to contain disambiguation metadata, got:\n%s", view)
	}
}

func TestLocateSearch_NavigationAndSelection(t *testing.T) {
	mock := &mockClient{
		locateRecordFunc: func(req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
			return &pb.LocateRecordResponse{}, nil
		},
	}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch
	m.filteredLocateRecords = []*pb.Record{
		{Release: &pbd.Release{Id: 101, Title: "Record 1"}},
		{Release: &pbd.Release{Id: 102, Title: "Record 2"}},
		{Release: &pbd.Release{Id: 103, Title: "Record 3"}},
	}
	m.locateSearchCursor = 0

	// Test arrow down navigation
	newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = newM.(Model)
	if m.locateSearchCursor != 1 {
		t.Errorf("Expected cursor 1 after down arrow, got %d", m.locateSearchCursor)
	}

	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = newM.(Model)
	if m.locateSearchCursor != 2 {
		t.Errorf("Expected cursor 2 after down arrow, got %d", m.locateSearchCursor)
	}

	// Down arrow clamped at end
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = newM.(Model)
	if m.locateSearchCursor != 2 {
		t.Errorf("Expected cursor clamped to 2, got %d", m.locateSearchCursor)
	}

	// Test up arrow navigation
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = newM.(Model)
	if m.locateSearchCursor != 1 {
		t.Errorf("Expected cursor 1 after up arrow, got %d", m.locateSearchCursor)
	}

	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = newM.(Model)
	if m.locateSearchCursor != 0 {
		t.Errorf("Expected cursor 0 after up arrow, got %d", m.locateSearchCursor)
	}

	// Up arrow clamped at 0
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = newM.(Model)
	if m.locateSearchCursor != 0 {
		t.Errorf("Expected cursor clamped to 0, got %d", m.locateSearchCursor)
	}

	// Also test j / k navigation
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = newM.(Model)
	if m.locateSearchCursor != 1 {
		t.Errorf("Expected cursor 1 after 'j', got %d", m.locateSearchCursor)
	}

	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	m = newM.(Model)
	if m.locateSearchCursor != 0 {
		t.Errorf("Expected cursor 0 after 'k', got %d", m.locateSearchCursor)
	}

	// Move cursor to 1 (Record 2, ID 102) and press Enter to select
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = newM.(Model)
	if m.locateSearchCursor != 1 {
		t.Fatalf("Expected cursor at 1 before Enter, got %d", m.locateSearchCursor)
	}

	newM, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newM.(Model)

	if m.state != StateLocateView {
		t.Errorf("Expected state StateLocateView after Enter, got %v", m.state)
	}
	if m.activeLocateID != 102 {
		t.Errorf("Expected activeLocateID 102, got %d", m.activeLocateID)
	}
	if cmd == nil {
		t.Fatalf("Expected cmd to fetch locate record on Enter")
	}

	msg := cmd()
	fetchedMsg, ok := msg.(locateFetchedMsg)
	if !ok {
		t.Fatalf("Expected locateFetchedMsg, got %T", msg)
	}
	if fetchedMsg.releaseID != 102 {
		t.Errorf("Expected fetchedMsg.releaseID 102, got %d", fetchedMsg.releaseID)
	}
}

func TestLocateSearch_EmptySelectionDisabled(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch
	m.filteredLocateRecords = []*pb.Record{}
	m.filteredReleases = []*releaseEntry{}

	// When filtered records are empty, pressing Enter does nothing (returns m, nil)
	newM, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newM.(Model)

	if m.state != StateLocateSearch {
		t.Errorf("Expected state to remain StateLocateSearch, got %v", m.state)
	}
	if cmd != nil {
		t.Errorf("Expected nil cmd when selecting from empty results")
	}

	// Verify View() displays "No matching records found."
	view := m.View()
	if !strings.Contains(view, "No matching records found.") {
		t.Errorf("Expected view to contain 'No matching records found.', got:\n%s", view)
	}
	// Verify footer
	if !strings.Contains(view, "↑/↓: Navigate • Enter: Locate • Esc: Cancel") {
		t.Errorf("Expected view to contain footer '↑/↓: Navigate • Enter: Locate • Esc: Cancel', got:\n%s", view)
	}
}

func TestLocateSearch_Cancellation(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch
	m.locateSearchInput.SetValue("some query")
	m.locateSearchCursor = 3

	// Press Esc
	newM, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = newM.(Model)

	if m.state != StateMainApp {
		t.Errorf("Expected state to transition to StateMainApp on Esc, got %v", m.state)
	}
	if m.locateSearchInput.Value() != "" {
		t.Errorf("Expected search input to be cleared, got %q", m.locateSearchInput.Value())
	}
	if m.locateSearchCursor != 0 {
		t.Errorf("Expected locateSearchCursor to be reset to 0, got %d", m.locateSearchCursor)
	}
	if cmd != nil {
		t.Errorf("Expected nil cmd on cancel, got %v", cmd)
	}
}

func (m *mockUpdater) CheckForUpdate(ctx context.Context, currentVersion string) (*UpdateRelease, error) {
	if m.checkFunc != nil {
		return m.checkFunc(ctx, currentVersion)
	}
	return nil, nil
}

func (m *mockUpdater) DownloadAndApply(ctx context.Context, release *UpdateRelease, targetPath string) error {
	if m.downloadAndApplyFunc != nil {
		return m.downloadAndApplyFunc(ctx, release, targetPath)
	}
	return nil
}

func (m *mockUpdater) Restart(targetPath string) error {
	if m.restartFunc != nil {
		return m.restartFunc(targetPath)
	}
	return nil
}

type mockUpdater struct {
	checkFunc            func(ctx context.Context, currentVersion string) (*UpdateRelease, error)
	downloadAndApplyFunc func(ctx context.Context, release *UpdateRelease, targetPath string) error
	restartFunc          func(targetPath string) error
}

func TestTUI_DevMode_Disabled(t *testing.T) {
	mock := &mockClient{}
	checked := false
	mu := &mockUpdater{
		checkFunc: func(ctx context.Context, currentVersion string) (*UpdateRelease, error) {
			checked = true
			return &UpdateRelease{Version: "v1.2.0"}, nil
		},
	}

	for _, devVer := range []string{"dev", "", "(devel)", "v0.0.0-dev+abc1234"} {
		t.Run("ver_"+devVer, func(t *testing.T) {
			checked = false
			m := InitialModel(mock, mock, mock)
			m.version = devVer
			m.updater = mu

			initCmd := m.Init()
			if initCmd == nil {
				t.Fatalf("Expected non-nil initCmd for version %q", devVer)
			}

			// Dev mode: init should only produce timeoutMsg (logo ticker), not a BatchMsg with checkUpdateCmd or periodic tick
			msg := initCmd()
			if _, ok := msg.(timeoutMsg); !ok {
				t.Errorf("Expected timeoutMsg from Init in dev mode (%q), got %T", devVer, msg)
			}
			if checked {
				t.Errorf("Expected updater.CheckForUpdate NOT to be called in dev mode (%q)", devVer)
			}
		})
	}

	// In non-dev mode, Init should return a batch command that dispatches update checking
	mNonDev := InitialModel(mock, mock, mock)
	mNonDev.version = "v1.0.0"
	mNonDev.updater = mu

	nonDevCmd := mNonDev.Init()
	if nonDevCmd == nil {
		t.Fatalf("Expected non-nil nonDevCmd")
	}
	// Execute checkUpdateCmd directly on non-dev model
	cmd := checkUpdateCmd(mNonDev)
	if cmd == nil {
		t.Fatalf("Expected non-nil checkUpdateCmd")
	}
	resultMsg := cmd()
	if !checked {
		t.Errorf("Expected CheckForUpdate to be called for non-dev version")
	}
	availMsg, ok := resultMsg.(updateAvailableMsg)
	if !ok || availMsg.release == nil || availMsg.release.Version != "v1.2.0" {
		t.Errorf("Expected updateAvailableMsg with version v1.2.0, got %#v", resultMsg)
	}
}

func TestTUI_UpdateLifecycle(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.version = "v1.0.0"

	downloadCalled := false
	restartCalled := false
	var gotRelease *UpdateRelease

	m.updater = &mockUpdater{
		checkFunc: func(ctx context.Context, currentVersion string) (*UpdateRelease, error) {
			return &UpdateRelease{
				Version:     "v1.5.0",
				DownloadURL: "https://example.com/bin",
				AssetName:   "gramophile_linux_amd64",
				ChecksumURL: "https://example.com/checksums.txt",
			}, nil
		},
		downloadAndApplyFunc: func(ctx context.Context, release *UpdateRelease, targetPath string) error {
			downloadCalled = true
			gotRelease = release
			return nil
		},
		restartFunc: func(targetPath string) error {
			restartCalled = true
			return nil
		},
	}

	// 1. Test checkForUpdateMsg dispatches checkUpdateCmd
	newModel, cmd := m.Update(checkForUpdateMsg{})
	m = newModel.(Model)
	if cmd == nil {
		t.Fatalf("Expected cmd from checkForUpdateMsg")
	}

	// 2. Test updateAvailableMsg transitions status and sets isUpdating
	release := &UpdateRelease{
		Version:     "v1.5.0",
		DownloadURL: "https://example.com/bin",
		AssetName:   "gramophile_linux_amd64",
		ChecksumURL: "https://example.com/checksums.txt",
	}
	newModel, cmd = m.Update(updateAvailableMsg{release: release})
	m = newModel.(Model)

	if !m.isUpdating {
		t.Errorf("Expected isUpdating=true after updateAvailableMsg")
	}
	if !strings.Contains(m.updateStatus, "v1.5.0") {
		t.Errorf("Expected updateStatus to mention v1.5.0, got %q", m.updateStatus)
	}
	if cmd == nil {
		t.Fatalf("Expected cmd for downloadAndRestartCmd")
	}

	// Execute download and restart command
	doneMsg := cmd()
	if !downloadCalled {
		t.Errorf("Expected downloadAndApply to be called")
	}
	if gotRelease == nil {
		t.Fatalf("Expected non-nil release passed to DownloadAndApply")
	}
	if gotRelease.DownloadURL != release.DownloadURL {
		t.Errorf("Expected DownloadURL %q, got %q", release.DownloadURL, gotRelease.DownloadURL)
	}
	if gotRelease.AssetName != release.AssetName {
		t.Errorf("Expected AssetName %q, got %q", release.AssetName, gotRelease.AssetName)
	}
	if gotRelease.ChecksumURL != release.ChecksumURL {
		t.Errorf("Expected ChecksumURL %q, got %q", release.ChecksumURL, gotRelease.ChecksumURL)
	}
	if !restartCalled {
		t.Errorf("Expected restart to be called")
	}
	if _, ok := doneMsg.(updateCompleteMsg); !ok {
		t.Errorf("Expected updateCompleteMsg, got %T", doneMsg)
	}

	// 3. Test updateStatusMsg updates updateStatus
	newModel, _ = m.Update(updateStatusMsg{status: "Custom progress status"})
	m = newModel.(Model)
	if m.updateStatus != "Custom progress status" {
		t.Errorf("Expected updateStatus to be 'Custom progress status', got %q", m.updateStatus)
	}

	// 4. Test updateErrorMsg resets isUpdating
	newModel, _ = m.Update(updateErrorMsg{err: fmt.Errorf("download failed")})
	m = newModel.(Model)
	if m.isUpdating {
		t.Errorf("Expected isUpdating=false after updateErrorMsg")
	}

	// 5. Test download error handling in downloadAndRestartCmd
	mErr := InitialModel(mock, mock, mock)
	mErr.version = "v1.0.0"
	mErr.updater = &mockUpdater{
		downloadAndApplyFunc: func(ctx context.Context, release *UpdateRelease, targetPath string) error {
			return fmt.Errorf("permission denied")
		},
	}
	errCmd := downloadAndRestartCmd(mErr, release)
	errMsg := errCmd()
	if uErr, ok := errMsg.(updateErrorMsg); !ok || uErr.err == nil || !strings.Contains(uErr.err.Error(), "permission denied") {
		t.Errorf("Expected updateErrorMsg with permission denied, got %#v", errMsg)
	}
}

func TestTUI_Footer_AllStates(t *testing.T) {
	mock := &mockClient{}
	states := []appState{
		StateStartupLogo,
		StateLogin,
		StateLoadingSync,
		StateWaitlist,
		StateMainApp,
		StateOrgConfig,
		StateOrgView,
		StateLocateView,
		StateConfigSelect,
		StateLocateSearch,
	}

	for _, s := range states {
		m := InitialModel(mock, mock, mock)
		m.state = s
		m.version = "v0.1561.0"
		view := m.View()

		expectedFooter := "Gramophile v0.1561.0"
		if !strings.Contains(view, expectedFooter) {
			t.Errorf("State %v: expected view to contain footer %q, got:\n%s", s, expectedFooter, view)
		}

		// Also verify dev mode footer rendering
		mDev := InitialModel(mock, mock, mock)
		mDev.state = s
		mDev.version = "dev"
		devView := mDev.View()
		expectedDevFooter := "vdev (auto-update disabled)"
		if !strings.Contains(devView, expectedDevFooter) {
			t.Errorf("State %v: expected view to contain dev footer %q, got:\n%s", s, expectedDevFooter, devView)
		}
	}
}

func TestTUI_Footer_UpdateStatuses(t *testing.T) {
	mock := &mockClient{}

	// 1. Dev mode
	mDev := InitialModel(mock, mock, mock)
	mDev.version = "dev"
	if footer := renderFooter(mDev); !strings.Contains(footer, "vdev (auto-update disabled)") {
		t.Errorf("Expected dev footer 'vdev (auto-update disabled)', got %q", footer)
	}

	// 1b. VCS dev mode
	mVCSDev := InitialModel(mock, mock, mock)
	mVCSDev.version = "v0.0.0-dev+abc1234"
	if footer := renderFooter(mVCSDev); !strings.Contains(footer, "v0.0.0-dev+abc1234 (auto-update disabled)") {
		t.Errorf("Expected VCS dev footer 'v0.0.0-dev+abc1234 (auto-update disabled)', got %q", footer)
	}
	mVCSDev.cacheStatus = CacheStatusReady
	if footer := renderFooter(mVCSDev); !strings.Contains(footer, "v0.0.0-dev+abc1234 (auto-update disabled) | ") || !strings.Contains(footer, "[Cache: Ready]") {
		t.Errorf("Expected VCS dev footer with cache badge, got %q", footer)
	}

	// 2. Idle state
	mIdle := InitialModel(mock, mock, mock)
	mIdle.version = "v0.1561.0"
	mIdle.updateStatus = ""
	if footer := renderFooter(mIdle); !strings.Contains(footer, "Gramophile v0.1561.0") {
		t.Errorf("Expected idle footer 'Gramophile v0.1561.0', got %q", footer)
	}

	// Idle state without leading 'v' in version
	mIdleNoV := InitialModel(mock, mock, mock)
	mIdleNoV.version = "0.1561.0"
	if footer := renderFooter(mIdleNoV); !strings.Contains(footer, "Gramophile v0.1561.0") {
		t.Errorf("Expected idle footer 'Gramophile v0.1561.0' for un-prefixed version, got %q", footer)
	}

	// 3. Checking state
	mChecking := InitialModel(mock, mock, mock)
	mChecking.version = "v0.1561.0"
	mChecking.updateStatus = "Checking for updates..."
	if footer := renderFooter(mChecking); !strings.Contains(footer, "v0.1561.0 | Checking for updates...") {
		t.Errorf("Expected checking footer 'v0.1561.0 | Checking for updates...', got %q", footer)
	}

	// 4. Updating / Downloading state
	mUpdating := InitialModel(mock, mock, mock)
	mUpdating.version = "v0.1561.0"
	mUpdating.updateStatus = "Updating to v0.1562.0..."
	if footer := renderFooter(mUpdating); !strings.Contains(footer, "v0.1561.0 | Updating to v0.1562.0...") {
		t.Errorf("Expected updating footer 'v0.1561.0 | Updating to v0.1562.0...', got %q", footer)
	}

	// 5. Restarting state
	mRestarting := InitialModel(mock, mock, mock)
	mRestarting.version = "v0.1561.0"
	mRestarting.updateStatus = "Restarting..."
	if footer := renderFooter(mRestarting); !strings.Contains(footer, "v0.1561.0 | Restarting...") {
		t.Errorf("Expected restarting footer 'v0.1561.0 | Restarting...', got %q", footer)
	}

	// 6. Error state
	mError := InitialModel(mock, mock, mock)
	mError.version = "v0.1561.0"
	mError.updateStatus = "Update check failed (retrying in 15m)"
	if footer := renderFooter(mError); !strings.Contains(footer, "v0.1561.0 | Update check failed (retrying in 15m)") {
		t.Errorf("Expected error footer 'v0.1561.0 | Update check failed (retrying in 15m)', got %q", footer)
	}

	// 7. Lifecycle Update() handling for updateErrorMsg setting error status
	mUpdateLifecycle := InitialModel(mock, mock, mock)
	mUpdateLifecycle.version = "v0.1561.0"
	newModel, _ := mUpdateLifecycle.Update(updateErrorMsg{err: fmt.Errorf("connection timeout")})
	mUpdated := newModel.(Model)
	if footer := renderFooter(mUpdated); !strings.Contains(footer, "v0.1561.0 | Update check failed (retrying in 15m)") {
		t.Errorf("Expected footer after updateErrorMsg to contain error message, got %q", footer)
	}
}

func TestTUI_V1ScopeAudit(t *testing.T) {
	mock := &mockClient{}
	for _, cmd := range []string{"sales", "want", "wantlist", "clean", "listen", "score"} {
		t.Run("reject_"+cmd, func(t *testing.T) {
			m := InitialModel(mock, mock, mock)
			m.state = StateMainApp
			gotModel, _ := m.handleCommandInput(cmd)
			gm := gotModel.(Model)
			if gm.state != StateMainApp {
				t.Errorf("expected command %q to remain in StateMainApp, got state %v", cmd, gm.state)
			}
			if !strings.Contains(strings.ToLower(gm.inlineErrMsg), "unknown command") {
				t.Errorf("expected unknown command inline error for %q, got %q", cmd, gm.inlineErrMsg)
			}
		})
	}

	m := InitialModel(mock, mock, mock)
	m.state = StateMainApp
	m.showHelp = true
	view := m.View()
	for _, want := range []string{"locate <release_id>", "org [name]", "configure", "quit"} {
		if !strings.Contains(view, want) {
			t.Errorf("expected main help view to list %q, got:\n%s", want, view)
		}
	}
	for _, forbidden := range []string{"sales", "wantlist", "clean", "listen", "score"} {
		if strings.Contains(strings.ToLower(view), forbidden) {
			t.Errorf("expected main help view NOT to expose %q, got:\n%s", forbidden, view)
		}
	}
}

func TestLocateSearch_InitialAlphabeticalOrdering(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch

	records := []*pb.Record{
		{Release: &pbd.Release{Id: 1, Title: "Abbey Road", Artists: []*pbd.Artist{{Name: "The Beatles"}}}},
		{Release: &pbd.Release{Id: 2, Title: "Kind of Blue", Artists: []*pbd.Artist{{Name: "Miles Davis"}}}},
		{Release: &pbd.Release{Id: 3, Title: "Bitches Brew", Artists: []*pbd.Artist{{Name: "Miles Davis"}}}},
		{Release: &pbd.Release{Id: 4, Title: "Journey in Satchidananda", Artists: []*pbd.Artist{{Name: "Alice Coltrane"}}}},
		{Release: &pbd.Release{Id: 5, Title: "A Love Supreme", Artists: []*pbd.Artist{{Name: "john coltrane"}}}},
	}

	newM, _ := m.Update(collectionFetchedMsg{records: records})
	m = newM.(Model)

	if len(m.indexedReleases) != 5 {
		t.Fatalf("Expected 5 indexed releases, got %d", len(m.indexedReleases))
	}
	if len(m.filteredReleases) != 5 {
		t.Fatalf("Expected 5 filtered releases, got %d", len(m.filteredReleases))
	}

	expectedOrder := []struct {
		artist string
		title  string
	}{
		{"Alice Coltrane", "Journey in Satchidananda"},
		{"john coltrane", "A Love Supreme"},
		{"Miles Davis", "Bitches Brew"},
		{"Miles Davis", "Kind of Blue"},
		{"The Beatles", "Abbey Road"},
	}

	for i, expected := range expectedOrder {
		if m.indexedReleases[i].artist != expected.artist || m.indexedReleases[i].title != expected.title {
			t.Errorf("Index %d: expected %s - %s, got %s - %s", i, expected.artist, expected.title, m.indexedReleases[i].artist, m.indexedReleases[i].title)
		}
		if m.filteredReleases[i].artist != expected.artist || m.filteredReleases[i].title != expected.title {
			t.Errorf("Filtered %d: expected %s - %s, got %s - %s", i, expected.artist, expected.title, m.filteredReleases[i].artist, m.filteredReleases[i].title)
		}
	}
}

func TestLocateSearch_MultiTermFiltering(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch

	records := []*pb.Record{
		{Release: &pbd.Release{Id: 1, Title: "Blue Train", Artists: []*pbd.Artist{{Name: "John Coltrane"}}}},
		{Release: &pbd.Release{Id: 2, Title: "Kind of Blue", Artists: []*pbd.Artist{{Name: "Miles Davis"}}}},
		{Release: &pbd.Release{Id: 3, Title: "The Wall", Artists: []*pbd.Artist{{Name: "Pink Floyd"}}}},
		{Release: &pbd.Release{Id: 4, Title: "Fire of Unknown Origin", Artists: []*pbd.Artist{{Name: "Blue Oyster Cult"}}}},
	}

	newM, _ := m.Update(collectionFetchedMsg{records: records})
	m = newM.(Model)

	// Search multi-term "coltrane blue" across artist and title
	m.locateSearchInput.SetValue("coltrane blue")
	m.filterCollectionIndex()

	if len(m.filteredReleases) != 1 {
		t.Fatalf("Expected 1 match for 'coltrane blue', got %d", len(m.filteredReleases))
	}
	if m.filteredReleases[0].releaseID != 1 {
		t.Errorf("Expected release ID 1, got %d", m.filteredReleases[0].releaseID)
	}

	// Space-delimited reversed "blue coltrane" with uppercase
	m.locateSearchCursor = 3
	m.locateViewportOffset = 2
	m.locateSearchInput.SetValue("  BLUE   COLTRANE  ")
	m.filterCollectionIndex()

	if len(m.filteredReleases) != 1 {
		t.Fatalf("Expected 1 match for '  BLUE   COLTRANE  ', got %d", len(m.filteredReleases))
	}
	if m.filteredReleases[0].releaseID != 1 {
		t.Errorf("Expected release ID 1, got %d", m.filteredReleases[0].releaseID)
	}
	if m.locateSearchCursor != 0 {
		t.Errorf("Expected locateSearchCursor reset to 0, got %d", m.locateSearchCursor)
	}
	if m.locateViewportOffset != 0 {
		t.Errorf("Expected locateViewportOffset reset to 0, got %d", m.locateViewportOffset)
	}

	// Query matching multiple releases "blue"
	m.locateSearchInput.SetValue("blue")
	m.filterCollectionIndex()
	if len(m.filteredReleases) != 3 {
		t.Fatalf("Expected 3 matches for 'blue', got %d", len(m.filteredReleases))
	}

	// Empty query resets to full indexed releases
	m.locateSearchInput.SetValue("")
	m.filterCollectionIndex()
	if len(m.filteredReleases) != 4 {
		t.Fatalf("Expected 4 releases on empty query reset, got %d", len(m.filteredReleases))
	}

	// Non-matching query
	m.locateSearchInput.SetValue("xyz987")
	m.filterCollectionIndex()
	if len(m.filteredReleases) != 0 {
		t.Errorf("Expected 0 matches for non-matching query, got %d", len(m.filteredReleases))
	}
}

func TestLocateSearch_PrimaryDeduplication(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch

	records := []*pb.Record{
		{Release: &pbd.Release{Id: 100, InstanceId: 1001, Title: "OK Computer", Artists: []*pbd.Artist{{Name: "Radiohead"}}}},
		{Release: &pbd.Release{Id: 100, InstanceId: 1002, Title: "OK Computer", Artists: []*pbd.Artist{{Name: "Radiohead"}}}},
		{Release: &pbd.Release{Id: 200, InstanceId: 2001, Title: "Kid A", Artists: []*pbd.Artist{{Name: "Radiohead"}}}},
	}

	newM, _ := m.Update(collectionFetchedMsg{records: records})
	m = newM.(Model)

	if len(m.indexedReleases) != 2 {
		t.Fatalf("Expected 2 deduplicated releases, got %d", len(m.indexedReleases))
	}

	// Find release 100
	var rel100 *releaseEntry
	var rel200 *releaseEntry
	for _, r := range m.indexedReleases {
		if r.releaseID == 100 {
			rel100 = r
		} else if r.releaseID == 200 {
			rel200 = r
		}
	}

	if rel100 == nil {
		t.Fatalf("Release 100 not found in indexedReleases")
	}
	if len(rel100.records) != 2 {
		t.Errorf("Expected 2 physical copies collapsed for release 100, got %d", len(rel100.records))
	}
	if rel100.artist != "Radiohead" || rel100.title != "OK Computer" {
		t.Errorf("Expected Radiohead - OK Computer, got %s - %s", rel100.artist, rel100.title)
	}
	if rel100.searchKey != "radiohead ok computer" {
		t.Errorf("Expected searchKey 'radiohead ok computer', got %q", rel100.searchKey)
	}

	if rel200 == nil {
		t.Fatalf("Release 200 not found in indexedReleases")
	}
	if len(rel200.records) != 1 {
		t.Errorf("Expected 1 physical copy for release 200, got %d", len(rel200.records))
	}
}

func TestLocateSearch_SecondaryCopyFallbacks(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.user = &pb.StoredUser{
		Folders: []*pbd.Folder{
			{Id: 10, Name: "Main Shelf"},
		},
	}

	// 1. Complete metadata: Name + Description and known shelf
	recComplete := &pb.Record{
		Release: &pbd.Release{
			InstanceId: 101,
			FolderId:   10,
			Formats: []*pbd.Format{
				{
					Name:         "Vinyl",
					Descriptions: []string{"LP", "Album"},
				},
			},
		},
	}
	if fmtStr := formatRecordFormat(recComplete); fmtStr != "Vinyl, LP" {
		t.Errorf("Expected format 'Vinyl, LP', got %q", fmtStr)
	}
	if shelfStr := m.formatRecordShelfLocation(recComplete); shelfStr != "Main Shelf" {
		t.Errorf("Expected shelf 'Main Shelf', got %q", shelfStr)
	}
	if rowStr := m.formatVersionRow(recComplete); rowStr != "101 - Vinyl, LP - Main Shelf" {
		t.Errorf("Expected version row '101 - Vinyl, LP - Main Shelf', got %q", rowStr)
	}

	// 2. Format with name only (no descriptions)
	recNameOnly := &pb.Record{
		Release: &pbd.Release{
			InstanceId: 102,
			Formats: []*pbd.Format{
				{
					Name: "CD",
				},
			},
		},
	}
	if fmtStr := formatRecordFormat(recNameOnly); fmtStr != "CD" {
		t.Errorf("Expected format 'CD', got %q", fmtStr)
	}

	// 3. Fallback: missing/empty formats list
	recNoFormats := &pb.Record{
		Release: &pbd.Release{
			InstanceId: 103,
		},
	}
	if fmtStr := formatRecordFormat(recNoFormats); fmtStr != "Unknown Format" {
		t.Errorf("Expected format 'Unknown Format', got %q", fmtStr)
	}

	// 4. Fallback: format name is whitespace or empty
	recEmptyFormatName := &pb.Record{
		Release: &pbd.Release{
			InstanceId: 104,
			Formats: []*pbd.Format{
				{
					Name:         "   ",
					Descriptions: []string{"LP"},
				},
			},
		},
	}
	if fmtStr := formatRecordFormat(recEmptyFormatName); fmtStr != "Unknown Format" {
		t.Errorf("Expected format 'Unknown Format' for empty format name, got %q", fmtStr)
	}

	// 5. Fallback: unassigned shelf location (no matching folder ID, no goal folder)
	recUnassignedShelf := &pb.Record{
		Release: &pbd.Release{
			InstanceId: 105,
			FolderId:   999, // Unmatched folder
			Formats: []*pbd.Format{
				{
					Name: "Vinyl",
				},
			},
		},
	}
	if shelfStr := m.formatRecordShelfLocation(recUnassignedShelf); shelfStr != "Unassigned Shelf" {
		t.Errorf("Expected shelf 'Unassigned Shelf', got %q", shelfStr)
	}
	if rowStr := m.formatVersionRow(recUnassignedShelf); rowStr != "105 - Vinyl - Unassigned Shelf" {
		t.Errorf("Expected version row '105 - Vinyl - Unassigned Shelf', got %q", rowStr)
	}

	// 6. Nil records safety
	if fmtStr := formatRecordFormat(nil); fmtStr != "Unknown Format" {
		t.Errorf("Expected format 'Unknown Format' for nil record, got %q", fmtStr)
	}
	if shelfStr := m.formatRecordShelfLocation(nil); shelfStr != "Unassigned Shelf" {
		t.Errorf("Expected shelf 'Unassigned Shelf' for nil record, got %q", shelfStr)
	}
	if rowStr := m.formatVersionRow(nil); rowStr != "0 - Unknown Format - Unassigned Shelf" {
		t.Errorf("Expected version row '0 - Unknown Format - Unassigned Shelf' for nil record, got %q", rowStr)
	}
}

func TestLocateSearch_SingleCopyBypass(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch

	singleRelease := &releaseEntry{
		releaseID: 101,
		artist:    "Miles Davis",
		title:     "Kind of Blue",
		records: []*pb.Record{
			{Release: &pbd.Release{Id: 101, InstanceId: 1001, Title: "Kind of Blue"}},
		},
	}
	m.filteredReleases = []*releaseEntry{singleRelease}
	m.locateSearchCursor = 0

	newM, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := newM.(Model)

	if updated.state != StateLocateView {
		t.Fatalf("Expected state StateLocateView, got %v", updated.state)
	}
	if updated.activeLocateID != 101 {
		t.Errorf("Expected activeLocateID 101, got %d", updated.activeLocateID)
	}
	if cmd == nil {
		t.Errorf("Expected fetchLocateCmd to be emitted, got nil")
	}
}

func TestLocateSearch_MultiCopySecondaryTransition(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch

	multiRelease := &releaseEntry{
		releaseID: 202,
		artist:    "John Coltrane",
		title:     "Blue Train",
		records: []*pb.Record{
			{Release: &pbd.Release{Id: 202, InstanceId: 2001, Title: "Blue Train"}},
			{Release: &pbd.Release{Id: 202, InstanceId: 2002, Title: "Blue Train"}},
			{Release: &pbd.Release{Id: 202, InstanceId: 2003, Title: "Blue Train"}},
		},
	}
	m.filteredReleases = []*releaseEntry{multiRelease}
	m.locateSearchCursor = 0

	// Press Enter in StateLocateSearch on multi-copy release
	newM, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := newM.(Model)

	if updated.state != StateLocateVersionSelect {
		t.Fatalf("Expected transition to StateLocateVersionSelect, got %v", updated.state)
	}
	if updated.activeReleaseChoice != multiRelease {
		t.Fatalf("Expected activeReleaseChoice to be set to multiRelease, got %v", updated.activeReleaseChoice)
	}
	if updated.versionSelectCursor != 0 {
		t.Errorf("Expected versionSelectCursor initialized to 0, got %d", updated.versionSelectCursor)
	}
	if cmd != nil {
		t.Errorf("Expected no command emitted on version select transition, got %v", cmd)
	}

	// Test navigation in StateLocateVersionSelect
	// Down / j increment cursor
	newM, _ = updated.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated = newM.(Model)
	if updated.versionSelectCursor != 1 {
		t.Errorf("Expected versionSelectCursor 1 after down, got %d", updated.versionSelectCursor)
	}

	newM, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	updated = newM.(Model)
	if updated.versionSelectCursor != 2 {
		t.Errorf("Expected versionSelectCursor 2 after j, got %d", updated.versionSelectCursor)
	}

	// Clamped to len(records)-1 (2)
	newM, _ = updated.Update(tea.KeyMsg{Type: tea.KeyDown})
	updated = newM.(Model)
	if updated.versionSelectCursor != 2 {
		t.Errorf("Expected versionSelectCursor clamped at 2, got %d", updated.versionSelectCursor)
	}

	// Up / k decrement cursor
	newM, _ = updated.Update(tea.KeyMsg{Type: tea.KeyUp})
	updated = newM.(Model)
	if updated.versionSelectCursor != 1 {
		t.Errorf("Expected versionSelectCursor 1 after up, got %d", updated.versionSelectCursor)
	}

	newM, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	updated = newM.(Model)
	if updated.versionSelectCursor != 0 {
		t.Errorf("Expected versionSelectCursor 0 after k, got %d", updated.versionSelectCursor)
	}

	// Clamped to 0
	newM, _ = updated.Update(tea.KeyMsg{Type: tea.KeyUp})
	updated = newM.(Model)
	if updated.versionSelectCursor != 0 {
		t.Errorf("Expected versionSelectCursor clamped at 0, got %d", updated.versionSelectCursor)
	}

	// Pressing 'q' in StateLocateVersionSelect should NOT quit
	newM, cmd = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd != nil {
		msg := cmd()
		if _, ok := msg.(tea.QuitMsg); ok {
			t.Errorf("Pressing 'q' in StateLocateVersionSelect should not quit")
		}
	}

	// Pressing Enter in StateLocateVersionSelect selects the version
	newM, cmd = updated.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated = newM.(Model)
	if updated.state != StateLocateView {
		t.Fatalf("Expected transition to StateLocateView after selecting version, got %v", updated.state)
	}
	if updated.activeLocateID != 202 {
		t.Errorf("Expected activeLocateID 202, got %d", updated.activeLocateID)
	}
	if cmd == nil {
		t.Errorf("Expected fetchLocateCmd to be emitted, got nil")
	}
}

func TestLocateSearch_EscNavigationPreservation(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)

	multiRelease := &releaseEntry{
		releaseID: 303,
		artist:    "The Beatles",
		title:     "Abbey Road",
		records: []*pb.Record{
			{Release: &pbd.Release{Id: 303, InstanceId: 3001}},
			{Release: &pbd.Release{Id: 303, InstanceId: 3002}},
		},
	}
	m.indexedReleases = []*releaseEntry{multiRelease}
	m.filteredReleases = []*releaseEntry{multiRelease}

	// 1. In StateLocateVersionSelect: Esc returns to StateLocateSearch preserving query and cursor
	m.state = StateLocateVersionSelect
	m.activeReleaseChoice = multiRelease
	m.versionSelectCursor = 1
	m.locateSearchInput.SetValue("abbey")
	m.locateSearchCursor = 3

	newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	updated := newM.(Model)

	if updated.state != StateLocateSearch {
		t.Fatalf("Expected Esc in StateLocateVersionSelect to return to StateLocateSearch, got %v", updated.state)
	}
	if updated.locateSearchInput.Value() != "abbey" {
		t.Errorf("Expected search input to be preserved as 'abbey', got %q", updated.locateSearchInput.Value())
	}
	if updated.locateSearchCursor != 3 {
		t.Errorf("Expected locateSearchCursor preserved as 3, got %d", updated.locateSearchCursor)
	}

	// 2. In StateLocateSearch: Esc returns to StateMainApp and resets search state
	newM, _ = updated.Update(tea.KeyMsg{Type: tea.KeyEsc})
	mainAppM := newM.(Model)

	if mainAppM.state != StateMainApp {
		t.Fatalf("Expected Esc in StateLocateSearch to return to StateMainApp, got %v", mainAppM.state)
	}
	if mainAppM.locateSearchInput.Value() != "" {
		t.Errorf("Expected search input cleared on Esc to StateMainApp, got %q", mainAppM.locateSearchInput.Value())
	}
	if mainAppM.locateSearchCursor != 0 {
		t.Errorf("Expected locateSearchCursor reset to 0, got %d", mainAppM.locateSearchCursor)
	}
	if len(mainAppM.filteredReleases) != len(mainAppM.indexedReleases) {
		t.Errorf("Expected filteredReleases reset to indexedReleases, got %d vs %d",
			len(mainAppM.filteredReleases), len(mainAppM.indexedReleases))
	}
}

func TestInstantStartupWithCache(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "test_cache")
	cm := NewCacheManager(cachePath)

	testRecords := []*pb.Record{
		{
			Release: &pbd.Release{
				Id:         1001,
				InstanceId: 2001,
				Title:      "Kind of Blue",
				Artists:    []*pbd.Artist{{Name: "Miles Davis"}},
			},
			LastUpdateTime: time.Now().Unix(),
		},
		{
			Release: &pbd.Release{
				Id:         1002,
				InstanceId: 2002,
				Title:      "A Love Supreme",
				Artists:    []*pbd.Artist{{Name: "John Coltrane"}},
			},
			LastUpdateTime: time.Now().Unix(),
		},
	}
	cm.Populate(testRecords, time.Now())
	if err := cm.SaveToDisk(); err != nil {
		t.Fatalf("Failed to save cache to disk: %v", err)
	}

	mock := &mockClient{
		getUserFunc: func() (*pb.GetUserResponse, error) {
			t.Fatalf("Network call GetUser should not be made on instant startup with cache")
			return nil, nil
		},
	}

	m := InitialModel(mock, mock, mock)
	m.tokenLoader = func() (string, error) {
		return "valid-auth-token", nil
	}
	m.cacheManager = cm

	newModel, _ := m.Update(m.Init()())
	updatedModel, ok := newModel.(Model)
	if !ok {
		t.Fatalf("Expected Model type")
	}

	if updatedModel.state != StateMainApp {
		t.Errorf("Expected state StateMainApp on instant startup with cache, got %v", updatedModel.state)
	}

	if len(updatedModel.collectionIndex) != 2 {
		t.Errorf("Expected 2 records in collectionIndex, got %d", len(updatedModel.collectionIndex))
	}

	if updatedModel.cacheStatus != CacheStatusReady {
		t.Errorf("Expected cacheStatus CacheStatusReady, got %v", updatedModel.cacheStatus)
	}
}

func TestBackgroundSyncWhenExpired(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "test_cache_expired")
	cm := NewCacheManager(cachePath)

	oldRecords := []*pb.Record{
		{
			Release: &pbd.Release{
				Id:         1001,
				InstanceId: 2001,
				Title:      "Old Record",
				Artists:    []*pbd.Artist{{Name: "Old Artist"}},
			},
			LastUpdateTime: time.Now().Add(-10 * 24 * time.Hour).Unix(),
		},
	}
	cm.Populate(oldRecords, time.Now().Add(-10*24*time.Hour))
	if err := cm.SaveToDisk(); err != nil {
		t.Fatalf("Failed to save cache to disk: %v", err)
	}

	freshRecords := []*pb.Record{
		{
			Release: &pbd.Release{
				Id:         1001,
				InstanceId: 2001,
				Title:      "Old Record",
				Artists:    []*pbd.Artist{{Name: "Old Artist"}},
			},
			LastUpdateTime: time.Now().Unix(),
		},
		{
			Release: &pbd.Release{
				Id:         1002,
				InstanceId: 2002,
				Title:      "New Record",
				Artists:    []*pbd.Artist{{Name: "New Artist"}},
			},
			LastUpdateTime: time.Now().Unix(),
		},
	}

	getRecordCalled := false
	mock := &mockClient{
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			if req.GetGetAllRecords() {
				getRecordCalled = true
				var recWrappers []*pb.RecordResponse
				for _, r := range freshRecords {
					recWrappers = append(recWrappers, &pb.RecordResponse{Record: r})
				}
				return &pb.GetRecordResponse{Records: recWrappers}, nil
			}
			return &pb.GetRecordResponse{}, nil
		},
	}

	m := InitialModel(mock, mock, mock)
	m.tokenLoader = func() (string, error) {
		return "valid-token", nil
	}
	m.cacheManager = cm

	newModel, cmd := m.Update(m.Init()())
	updatedModel := newModel.(Model)

	if updatedModel.state != StateMainApp {
		t.Errorf("Expected immediate transition to StateMainApp, got %v", updatedModel.state)
	}

	if updatedModel.cacheStatus != CacheStatusSyncing {
		t.Errorf("Expected cacheStatus CacheStatusSyncing when expired, got %v", updatedModel.cacheStatus)
	}

	if cmd == nil {
		t.Fatalf("Expected background sync command to be returned when cache is expired")
	}

	msg := cmd()
	syncedModelRaw, _ := updatedModel.Update(msg)
	syncedModel := syncedModelRaw.(Model)

	if !getRecordCalled {
		t.Errorf("Expected GetAllRecords to be invoked during background sync")
	}

	if syncedModel.cacheStatus != CacheStatusReady {
		t.Errorf("Expected cacheStatus CacheStatusReady after background sync, got %v", syncedModel.cacheStatus)
	}

	if len(syncedModel.collectionIndex) != 2 {
		t.Errorf("Expected 2 records in collectionIndex after sync, got %d", len(syncedModel.collectionIndex))
	}
}

func TestOfflineDegradedMode(t *testing.T) {
	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "test_cache_offline")
	cm := NewCacheManager(cachePath)

	testRecords := []*pb.Record{
		{
			Release: &pbd.Release{
				Id:         1001,
				InstanceId: 2001,
				Title:      "Offline Album",
				Artists:    []*pbd.Artist{{Name: "Offline Artist"}},
			},
			LastUpdateTime: time.Now().Add(-10 * 24 * time.Hour).Unix(),
		},
	}
	cm.Populate(testRecords, time.Now().Add(-10*24*time.Hour))
	if err := cm.SaveToDisk(); err != nil {
		t.Fatalf("Failed to save cache to disk: %v", err)
	}

	mock := &mockClient{
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			return nil, status.Error(codes.Unavailable, "connection refused")
		},
	}

	m := InitialModel(mock, mock, mock)
	m.tokenLoader = func() (string, error) {
		return "valid-token", nil
	}
	m.cacheManager = cm

	newModel, cmd := m.Update(m.Init()())
	updatedModel := newModel.(Model)

	if cmd == nil {
		t.Fatalf("Expected sync command")
	}

	msg := cmd()

	degradedModelRaw, _ := updatedModel.Update(msg)
	degradedModel := degradedModelRaw.(Model)

	if degradedModel.cacheStatus != CacheStatusStale {
		t.Errorf("Expected cacheStatus CacheStatusStale on gRPC failure, got %v", degradedModel.cacheStatus)
	}

	if degradedModel.cacheManager.GetStatus() != CacheStatusStale {
		t.Errorf("Expected CacheManager status CacheStatusStale, got %v", degradedModel.cacheManager.GetStatus())
	}

	if len(degradedModel.collectionIndex) != 1 {
		t.Errorf("Expected collectionIndex to retain 1 cached record, got %d", len(degradedModel.collectionIndex))
	}

	if degradedModel.state != StateMainApp {
		t.Errorf("Expected model to remain in StateMainApp without interrupting user, got %v", degradedModel.state)
	}
}

func TestPriorityResolution(t *testing.T) {
	requestedReleaseID := int64(0)
	mock := &mockClient{
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			if idReq := req.GetGetRecordWithId(); idReq != nil {
				requestedReleaseID = idReq.GetReleaseId()
				return &pb.GetRecordResponse{
					Records: []*pb.RecordResponse{
						{
							Record: &pb.Record{
								Release: &pbd.Release{
									Id:      idReq.GetReleaseId(),
									Title:   "Abbey Road",
									Artists: []*pbd.Artist{{Name: "The Beatles"}},
								},
							},
						},
					},
				}, nil
			}
			return &pb.GetRecordResponse{}, nil
		},
	}

	tempDir := t.TempDir()
	cachePath := filepath.Join(tempDir, "cache.pb")
	cm := NewCacheManager(cachePath)

	m := InitialModel(mock, mock, mock)
	m.cacheManager = cm
	m.state = StateLocateSearch

	// 1. Query an uncached record (e.g. typing "99999")
	var fetchCmd tea.Cmd
	for _, r := range "99999" {
		newM, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newM.(Model)
		if cmd != nil {
			fetchCmd = cmd
		}
	}

	// Verify placeholder is rendered in View()
	view := m.View()
	expectedPlaceholder := "> Loading Release #99999... [Fetching]"
	if !strings.Contains(view, expectedPlaceholder) {
		t.Fatalf("Expected view to contain %q, but got:\n%s", expectedPlaceholder, view)
	}

	// Verify priority tracking map contains 99999
	if !m.pendingPriorities[99999] {
		t.Errorf("Expected pendingPriorities[99999] to be true")
	}

	if fetchCmd == nil {
		t.Fatalf("Expected fetchCmd to be dispatched for uncached query")
	}

	// 2. Dispatch the priority resolution message via the returned command
	resolvedMsg := fetchCmd()
	newM, _ := m.Update(resolvedMsg)
	m = newM.(Model)

	// Verify pendingPriorities no longer has 99999
	if m.pendingPriorities[99999] {
		t.Errorf("Expected pendingPriorities[99999] to be removed after resolution")
	}

	// Verify placeholder is replaced by Artist - Title in View()
	viewAfter := m.View()
	expectedResolved := "The Beatles - Abbey Road"
	if !strings.Contains(viewAfter, expectedResolved) {
		t.Fatalf("Expected view to contain %q after resolution, but got:\n%s", expectedResolved, viewAfter)
	}
	if strings.Contains(viewAfter, "Loading Release #99999") {
		t.Errorf("View still contains placeholder text after resolution")
	}

	// Verify record is upserted into cacheManager
	if recs := cm.GetByReleaseID(99999); len(recs) == 0 || recs[0].GetTitle() != "Abbey Road" {
		t.Errorf("Expected record to be upserted into cacheManager, got %v", recs)
	}
	if requestedReleaseID != 99999 {
		t.Errorf("Expected requested release ID 99999, got %d", requestedReleaseID)
	}
}

func TestFetchPriorityRecordCmd(t *testing.T) {
	var requestedIID, requestedReleaseID int64
	mock := &mockClient{
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			if idReq := req.GetGetRecordWithId(); idReq != nil {
				requestedIID = idReq.GetInstanceId()
				requestedReleaseID = idReq.GetReleaseId()
				return &pb.GetRecordResponse{
					Records: []*pb.RecordResponse{
						{
							Record: &pb.Record{
								Release: &pbd.Release{
									Id:         idReq.GetReleaseId(),
									InstanceId: idReq.GetInstanceId(),
									Title:      "Kind of Blue",
									Artists:    []*pbd.Artist{{Name: "Miles Davis"}},
								},
							},
						},
					},
				}, nil
			}
			return &pb.GetRecordResponse{}, nil
		},
	}

	m := InitialModel(mock, mock, mock)
	cmd := m.fetchPriorityRecordCmd(456, 123)
	if cmd == nil {
		t.Fatalf("Expected non-nil cmd from fetchPriorityRecordCmd")
	}

	msg := cmd()
	resolved, ok := msg.(priorityRecordResolvedMsg)
	if !ok {
		t.Fatalf("Expected priorityRecordResolvedMsg, got %T", msg)
	}
	if resolved.record == nil || resolved.record.GetRelease().GetId() != 123 {
		t.Errorf("Expected resolved record release ID 123, got %v", resolved.record)
	}
	if requestedIID != 456 || requestedReleaseID != 123 {
		t.Errorf("Expected requested IDs (456, 123), got (%d, %d)", requestedIID, requestedReleaseID)
	}
}

func TestGetOrFetchPriorityRecord_Cached(t *testing.T) {
	mock := &mockClient{}
	tempDir := t.TempDir()
	cm := NewCacheManager(filepath.Join(tempDir, "cache.pb"))
	cachedRec := &pb.Record{
		Release: &pbd.Release{
			Id:         555,
			InstanceId: 666,
			Title:      "A Love Supreme",
			Artists:    []*pbd.Artist{{Name: "John Coltrane"}},
		},
	}
	cm.UpsertRecord(cachedRec)

	m := InitialModel(mock, mock, mock)
	m.cacheManager = cm

	// Query cached record by release ID: should return cached record immediately with nil cmd
	rec, cmd := m.getOrFetchPriorityRecord(0, 555)
	if cmd != nil {
		t.Errorf("Expected nil cmd for cached record, got %v", cmd)
	}
	if rec == nil || getRecordTitle(rec) != "A Love Supreme" {
		t.Errorf("Expected cached record 'A Love Supreme', got %v", rec)
	}

	// Query cached record by instance ID: should return cached record immediately with nil cmd
	recIID, cmdIID := m.getOrFetchPriorityRecord(666, 0)
	if cmdIID != nil {
		t.Errorf("Expected nil cmd for cached instance ID, got %v", cmdIID)
	}
	if recIID == nil || getRecordArtist(recIID) != "John Coltrane" {
		t.Errorf("Expected cached record artist 'John Coltrane', got %v", recIID)
	}
}

func TestLocateSearch_ViewportScrolling(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLocateSearch

	// Create 25 dummy release entries
	releases := make([]*releaseEntry, 25)
	for i := 0; i < 25; i++ {
		releases[i] = &releaseEntry{
			releaseID: int64(1000 + i),
			artist:    fmt.Sprintf("Artist %02d", i),
			title:     fmt.Sprintf("Album %02d", i),
			records: []*pb.Record{
				{Release: &pbd.Release{Id: int64(1000 + i), InstanceId: int64(2000 + i)}},
			},
		}
	}
	m.filteredReleases = releases
	m.locateSearchCursor = 0
	m.locateViewportOffset = 0

	// 1. Move cursor down from 0 to 9: offset remains 0
	for i := 1; i <= 9; i++ {
		newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = newM.(Model)
		if m.locateSearchCursor != i {
			t.Fatalf("Step %d down: expected cursor %d, got %d", i, i, m.locateSearchCursor)
		}
		if m.locateViewportOffset != 0 {
			t.Fatalf("Step %d down: expected offset 0, got %d", i, m.locateViewportOffset)
		}
	}

	// 2. Move cursor down to 10 (past offset + 9): offset increments to 1
	newM, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = newM.(Model)
	if m.locateSearchCursor != 10 {
		t.Fatalf("Expected cursor 10, got %d", m.locateSearchCursor)
	}
	if m.locateViewportOffset != 1 {
		t.Fatalf("Expected offset 1 when cursor moves to 10, got %d", m.locateViewportOffset)
	}

	// 3. Move cursor down to 14: offset should increment to 5
	for i := 11; i <= 14; i++ {
		newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = newM.(Model)
	}
	if m.locateSearchCursor != 14 {
		t.Fatalf("Expected cursor 14, got %d", m.locateSearchCursor)
	}
	if m.locateViewportOffset != 5 {
		t.Fatalf("Expected offset 5 when cursor is at 14, got %d", m.locateViewportOffset)
	}

	// 4. Move cursor all the way down to 24 (last item): offset should clamp to 15 (25 - 10)
	for i := 15; i <= 24; i++ {
		newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		m = newM.(Model)
	}
	if m.locateSearchCursor != 24 {
		t.Fatalf("Expected cursor 24 at bottom, got %d", m.locateSearchCursor)
	}
	if m.locateViewportOffset != 15 {
		t.Fatalf("Expected offset 15 clamped at bottom, got %d", m.locateViewportOffset)
	}

	// 5. Down at bottom is clamped
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = newM.(Model)
	if m.locateSearchCursor != 24 {
		t.Fatalf("Expected cursor clamped to 24, got %d", m.locateSearchCursor)
	}
	if m.locateViewportOffset != 15 {
		t.Fatalf("Expected offset clamped to 15, got %d", m.locateViewportOffset)
	}

	// 6. Navigate up from 24 down to 15: cursor >= offset (15), so offset remains 15
	for i := 23; i >= 15; i-- {
		newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
		m = newM.(Model)
		if m.locateSearchCursor != i {
			t.Fatalf("Step %d up: expected cursor %d, got %d", i, i, m.locateSearchCursor)
		}
		if m.locateViewportOffset != 15 {
			t.Fatalf("Step %d up: expected offset 15, got %d", i, m.locateViewportOffset)
		}
	}

	// 7. Move up to 14 (moves before offset 15): offset decrements to 14
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = newM.(Model)
	if m.locateSearchCursor != 14 {
		t.Fatalf("Expected cursor 14, got %d", m.locateSearchCursor)
	}
	if m.locateViewportOffset != 14 {
		t.Fatalf("Expected offset 14 when cursor moves before offset, got %d", m.locateViewportOffset)
	}

	// 8. Move up all the way to 0 using 'k'
	for i := 13; i >= 0; i-- {
		newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
		m = newM.(Model)
	}
	if m.locateSearchCursor != 0 {
		t.Fatalf("Expected cursor 0 at top, got %d", m.locateSearchCursor)
	}
	if m.locateViewportOffset != 0 {
		t.Fatalf("Expected offset 0 clamped at top, got %d", m.locateViewportOffset)
	}

	// 9. Up at top is clamped
	newM, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = newM.(Model)
	if m.locateSearchCursor != 0 {
		t.Fatalf("Expected cursor clamped to 0, got %d", m.locateSearchCursor)
	}
	if m.locateViewportOffset != 0 {
		t.Fatalf("Expected offset clamped to 0, got %d", m.locateViewportOffset)
	}
}

func TestLocateSearch_RenderViews(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)

	// --- 1. Empty State Rendering ---
	m.state = StateLocateSearch
	m.filteredReleases = []*releaseEntry{}
	emptyView := m.View()

	if !strings.Contains(emptyView, "No matching records found.") {
		t.Errorf("Expected empty state to contain 'No matching records found.', got:\n%s", emptyView)
	}
	if !strings.Contains(emptyView, "↑/↓: Navigate • Enter: Locate • Esc: Cancel") {
		t.Errorf("Expected empty state footer, got:\n%s", emptyView)
	}

	// --- 2. Primary Search Viewport (10-row window & indicator) ---
	releases := make([]*releaseEntry, 25)
	for i := 0; i < 25; i++ {
		releases[i] = &releaseEntry{
			releaseID: int64(1000 + i),
			artist:    fmt.Sprintf("Artist %02d", i),
			title:     fmt.Sprintf("Album %02d", i),
			records: []*pb.Record{
				{Release: &pbd.Release{Id: int64(1000 + i), InstanceId: int64(2000 + i)}},
			},
		}
	}
	m.filteredReleases = releases
	m.locateSearchCursor = 0
	m.locateViewportOffset = 0

	viewTop := m.View()
	// Active cursor row
	if !strings.Contains(viewTop, "> Artist 00 - Album 00") {
		t.Errorf("Expected active cursor row '> Artist 00 - Album 00', got:\n%s", viewTop)
	}
	// Inactive row within the 10-row window
	if !strings.Contains(viewTop, "  Artist 01 - Album 01") {
		t.Errorf("Expected inactive row '  Artist 01 - Album 01', got:\n%s", viewTop)
	}
	if !strings.Contains(viewTop, "  Artist 09 - Album 09") {
		t.Errorf("Expected 10th row '  Artist 09 - Album 09' in viewport, got:\n%s", viewTop)
	}
	// 11th row should be hidden outside the 10-row viewport
	if strings.Contains(viewTop, "Artist 10 - Album 10") {
		t.Errorf("Did not expect 'Artist 10 - Album 10' in top 10 viewport, got:\n%s", viewTop)
	}
	// Indicator
	if !strings.Contains(viewTop, "[Showing 1-10 of 25 records]") {
		t.Errorf("Expected indicator '[Showing 1-10 of 25 records]', got:\n%s", viewTop)
	}

	// Test scrolled viewport (offset 5, cursor 7)
	m.locateViewportOffset = 5
	m.locateSearchCursor = 7
	viewScrolled := m.View()
	if strings.Contains(viewScrolled, "Artist 04 - Album 04") {
		t.Errorf("Did not expect 'Artist 04 - Album 04' in scrolled viewport, got:\n%s", viewScrolled)
	}
	if !strings.Contains(viewScrolled, "  Artist 05 - Album 05") {
		t.Errorf("Expected '  Artist 05 - Album 05' at top of scrolled viewport, got:\n%s", viewScrolled)
	}
	if !strings.Contains(viewScrolled, "> Artist 07 - Album 07") {
		t.Errorf("Expected active cursor '> Artist 07 - Album 07', got:\n%s", viewScrolled)
	}
	if !strings.Contains(viewScrolled, "  Artist 14 - Album 14") {
		t.Errorf("Expected '  Artist 14 - Album 14' at bottom of scrolled viewport, got:\n%s", viewScrolled)
	}
	if strings.Contains(viewScrolled, "Artist 15 - Album 15") {
		t.Errorf("Did not expect 'Artist 15 - Album 15' in scrolled viewport, got:\n%s", viewScrolled)
	}
	if !strings.Contains(viewScrolled, "[Showing 6-15 of 25 records]") {
		t.Errorf("Expected indicator '[Showing 6-15 of 25 records]', got:\n%s", viewScrolled)
	}

	// --- 3. Collection Loading Indicator/Spinner in Header ---
	m.collectionLoading = true
	viewLoading := m.View()
	if !strings.Contains(viewLoading, m.getOrgSpinnerView()) && !strings.Contains(viewLoading, "Loading") {
		t.Errorf("Expected loading spinner or indicator in header when collectionLoading=true, got:\n%s", viewLoading)
	}
	m.collectionLoading = false

	// --- 4. StateLocateVersionSelect Disambiguation Rendering ---
	multiChoice := &releaseEntry{
		releaseID: 202,
		artist:    "Miles Davis",
		title:     "Kind of Blue",
		records: []*pb.Record{
			{
				Release: &pbd.Release{
					Id:         202,
					InstanceId: 2001,
					Formats: []*pbd.Format{
						{Name: "Vinyl", Descriptions: []string{"LP"}},
					},
					FolderId: 10,
				},
			},
			{
				Release: &pbd.Release{
					Id:         202,
					InstanceId: 2002,
					Formats: []*pbd.Format{
						{Name: "Vinyl"},
					},
					FolderId: 99,
				},
			},
		},
	}
	m.user = &pb.StoredUser{
		Folders: []*pbd.Folder{
			{Id: 10, Name: "Main Shelf"},
		},
	}
	m.state = StateLocateVersionSelect
	m.activeReleaseChoice = multiChoice
	m.versionSelectCursor = 0

	viewVersion := m.View()
	// Header
	expectedVersionHeader := "Select copy for: Miles Davis - Kind of Blue"
	if !strings.Contains(viewVersion, expectedVersionHeader) {
		t.Errorf("Expected version select header %q, got:\n%s", expectedVersionHeader, viewVersion)
	}
	// Active row 0, Inactive row 1
	expectedRow0Active := "> 2001 - Vinyl, LP - Main Shelf"
	expectedRow1Inactive := "  2002 - Vinyl - Unassigned Shelf"
	if !strings.Contains(viewVersion, expectedRow0Active) {
		t.Errorf("Expected active row %q, got:\n%s", expectedRow0Active, viewVersion)
	}
	if !strings.Contains(viewVersion, expectedRow1Inactive) {
		t.Errorf("Expected inactive row %q, got:\n%s", expectedRow1Inactive, viewVersion)
	}
	// Footer
	expectedVersionFooter := "↑/↓: Navigate • Enter: Locate Copy • Esc: Back to Search"
	if !strings.Contains(viewVersion, expectedVersionFooter) {
		t.Errorf("Expected version select footer %q, got:\n%s", expectedVersionFooter, viewVersion)
	}

	// Switch versionSelectCursor to 1
	m.versionSelectCursor = 1
	viewVersion1 := m.View()
	expectedRow0Inactive := "  2001 - Vinyl, LP - Main Shelf"
	expectedRow1Active := "> 2002 - Vinyl - Unassigned Shelf"
	if !strings.Contains(viewVersion1, expectedRow0Inactive) {
		t.Errorf("Expected inactive row %q, got:\n%s", expectedRow0Inactive, viewVersion1)
	}
	if !strings.Contains(viewVersion1, expectedRow1Active) {
		t.Errorf("Expected active row %q, got:\n%s", expectedRow1Active, viewVersion1)
	}
}

func TestFooterStatusRendering(t *testing.T) {
	mock := &mockClient{}

	tests := []struct {
		name          string
		version       string
		status        CacheStatus
		expectedBadge string
		expectedText  string
	}{
		{
			name:          "Ready Status",
			version:       "v0.1584.0",
			status:        CacheStatusReady,
			expectedBadge: "[Cache: Ready]",
			expectedText:  "Gramophile v0.1584.0 | [Cache: Ready]",
		},
		{
			name:          "Syncing Status",
			version:       "v0.1584.0",
			status:        CacheStatusSyncing,
			expectedBadge: "[Cache: Syncing]",
			expectedText:  "Gramophile v0.1584.0 | [Cache: Syncing]",
		},
		{
			name:          "Stale Status",
			version:       "v0.1584.0",
			status:        CacheStatusStale,
			expectedBadge: "[Cache: Stale (Offline)]",
			expectedText:  "Gramophile v0.1584.0 | [Cache: Stale (Offline)]",
		},
		{
			name:          "Rebuilding Status",
			version:       "v0.1584.0",
			status:        CacheStatusRebuilding,
			expectedBadge: "[Cache: Rebuilding]",
			expectedText:  "Gramophile v0.1584.0 | [Cache: Rebuilding]",
		},
		{
			name:          "Uninitialized Fallback",
			version:       "v0.1584.0",
			status:        CacheStatusUninitialized,
			expectedBadge: "",
			expectedText:  "Gramophile v0.1584.0",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := InitialModel(mock, mock, mock)
			m.version = tc.version
			m.cacheStatus = tc.status

			footer := renderFooter(m)

			if tc.expectedBadge != "" {
				if !strings.Contains(footer, tc.expectedBadge) {
					t.Errorf("Expected footer to contain badge %q, got: %q", tc.expectedBadge, footer)
				}
			} else {
				if strings.Contains(footer, "[Cache:") {
					t.Errorf("Expected footer not to contain cache badge for uninitialized status, got: %q", footer)
				}
			}

			if !strings.Contains(footer, tc.expectedText) {
				t.Errorf("Expected footer to contain %q, got: %q", tc.expectedText, footer)
			}
		})
	}
}

func TestStateLogin_ManualTokenInputAndSubmission(t *testing.T) {
	var capturedAuthToken string
	mock := &mockClient{
		getUserCtxFunc: func(ctx context.Context) (*pb.GetUserResponse, error) {
			md, ok := metadata.FromOutgoingContext(ctx)
			if ok && len(md.Get("auth-token")) > 0 {
				capturedAuthToken = md.Get("auth-token")[0]
			}
			return &pb.GetUserResponse{User: &pb.StoredUser{ExpectedCollectionSize: 100, State: pb.StoredUser_USER_STATE_REFRESHING}}, nil
		},
	}

	m := InitialModel(mock, mock, mock)
	m.state = StateLogin
	m.loginURL = "https://discogs.com/oauth/authorize"

	var savedToken string
	m.tokenSaver = func(token string) error {
		savedToken = token
		return nil
	}

	view := m.View()
	if !strings.Contains(view, "Token:") {
		t.Errorf("Expected StateLogin view to display manual token input prompt, got:\n%s", view)
	}

	// Type a token containing 'q' to verify 'q' does not trigger global quit
	tokenToType := "manual-q-token-123"
	for _, r := range tokenToType {
		newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
		if cmd != nil && r == 'q' {
			msg := cmd()
			if _, isQuit := msg.(tea.QuitMsg); isQuit {
				t.Fatalf("Pressing 'q' in StateLogin unexpectedly triggered tea.Quit")
			}
		}
	}

	// Submit with Enter
	newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateLoadingSync {
		t.Errorf("Expected state to transition to StateLoadingSync on manual token submit, got %v", m.state)
	}
	if savedToken != tokenToType {
		t.Errorf("Expected tokenSaver to be called with %q, got %q", tokenToType, savedToken)
	}
	if m.authToken != tokenToType {
		t.Errorf("Expected m.authToken to be %q, got %q", tokenToType, m.authToken)
	}
	if cmd == nil {
		t.Fatalf("Expected pollSync command to be returned on manual token submit")
	}

	// Execute pollSync command to verify authToken is attached to context
	_ = cmd()
	if capturedAuthToken != tokenToType {
		t.Errorf("Expected pollSync RPC to include auth-token %q in metadata, got %q", tokenToType, capturedAuthToken)
	}
}

func TestStateLogin_ManualTokenValidationAndPersistenceError(t *testing.T) {
	mock := &mockClient{}
	m := InitialModel(mock, mock, mock)
	m.state = StateLogin

	saverCalled := false
	m.tokenSaver = func(token string) error {
		saverCalled = true
		return nil
	}

	// 1. Submit empty / whitespace token
	for _, r := range "   " {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}
	newModel, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateLogin {
		t.Errorf("Expected state to remain StateLogin on empty token submit, got %v", m.state)
	}
	if saverCalled {
		t.Errorf("Expected tokenSaver not to be called for empty token")
	}
	if cmd != nil {
		t.Errorf("Expected no command on empty token submit")
	}
	if !strings.Contains(m.View(), "cannot be empty") {
		t.Errorf("Expected view to contain empty token validation error, got:\n%s", m.View())
	}

	// 2. Submit valid token when tokenSaver fails
	m.tokenSaver = func(token string) error {
		return fmt.Errorf("disk write error")
	}
	for _, r := range "valid-token" {
		newModel, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = newModel.(Model)
	}
	newModel, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = newModel.(Model)

	if m.state != StateLogin {
		t.Errorf("Expected state to remain StateLogin when tokenSaver fails, got %v", m.state)
	}
	if cmd != nil {
		t.Errorf("Expected no command when tokenSaver fails")
	}
	if !strings.Contains(m.View(), "disk write error") {
		t.Errorf("Expected view to display tokenSaver error, got:\n%s", m.View())
	}
}

func TestTUI_TLSErrorRendering(t *testing.T) {
	const testHost = "gramophile-grpc.brotherlogic-backend.com:443"
	const wantPrefix = "TLS handshake with " + testHost + " failed:"

	t.Run("StateLogin_PlaintextServerError", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.host = testHost
		m.state = StateLogin
		m.err = status.Error(codes.Unavailable, `connection error: desc = "transport: authentication handshake failed: tls: first record does not look like a TLS handshake"`)
		view := m.View()
		if !strings.Contains(view, wantPrefix) {
			t.Errorf("Expected view to contain %q, got:\n%s", wantPrefix, view)
		}
	})

	t.Run("StateLogin_CertificateError", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.host = testHost
		m.state = StateLogin
		m.err = status.Error(codes.Unavailable, `connection error: desc = "transport: authentication handshake failed: x509: certificate signed by unknown authority"`)
		view := m.View()
		if !strings.Contains(view, wantPrefix) {
			t.Errorf("Expected view to contain %q, got:\n%s", wantPrefix, view)
		}
	})

	t.Run("StateLogin_NonTLSErrorPassthrough", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.host = testHost
		m.state = StateLogin
		m.err = status.Error(codes.PermissionDenied, "access denied")
		view := m.View()
		if !strings.Contains(view, "access denied") {
			t.Errorf("Expected view to contain original error, got:\n%s", view)
		}
		if strings.Contains(view, "TLS handshake with") {
			t.Errorf("Expected view not to wrap non-TLS error, got:\n%s", view)
		}
	})

	t.Run("StateLoadingSync_TLSError", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.host = testHost
		m.state = StateLoadingSync
		m.err = status.Error(codes.Unavailable, `connection error: desc = "transport: authentication handshake failed: x509: certificate has expired"`)
		view := m.View()
		if !strings.Contains(view, wantPrefix) {
			t.Errorf("Expected view to contain %q, got:\n%s", wantPrefix, view)
		}
	})

	t.Run("StateWaitlist_TLSError", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.host = testHost
		m.state = StateWaitlist
		m.err = status.Error(codes.Unavailable, `connection error: desc = "transport: authentication handshake failed: tls: bad record MAC"`)
		view := m.View()
		if !strings.Contains(view, wantPrefix) {
			t.Errorf("Expected view to contain %q, got:\n%s", wantPrefix, view)
		}
	})

	t.Run("StateOrgView_TLSError", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.host = testHost
		m.state = StateOrgView
		newModel, _ := m.Update(orgFetchedMsg{
			err: status.Error(codes.Unavailable, `connection error: desc = "transport: authentication handshake failed: tls: first record does not look like a TLS handshake"`),
		})
		m = newModel.(Model)
		view := m.View()
		if !strings.Contains(view, wantPrefix) {
			t.Errorf("Expected view to contain %q, got:\n%s", wantPrefix, view)
		}
	})

	t.Run("StateLocateView_TLSError", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.host = testHost
		m.state = StateLocateView
		newModel, _ := m.Update(locateFetchedMsg{
			err: status.Error(codes.Unavailable, `connection error: desc = "transport: authentication handshake failed: x509: certificate signed by unknown authority"`),
		})
		m = newModel.(Model)
		view := m.View()
		if !strings.Contains(view, wantPrefix) {
			t.Errorf("Expected view to contain %q, got:\n%s", wantPrefix, view)
		}
	})

	t.Run("StateOrgConfig_TLSError", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.host = testHost
		m.state = StateOrgConfig
		m.err = status.Error(codes.Unavailable, `connection error: desc = "transport: authentication handshake failed: x509: certificate signed by unknown authority"`)
		view := m.View()
		if !strings.Contains(view, wantPrefix) {
			t.Errorf("Expected view to contain %q, got:\n%s", wantPrefix, view)
		}
	})
}

func TestTUI_CLIPopulatedPreSyncTriggersFullSync(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "cli_presync_cache")
	store := localcache.NewStore(cachePath)
	store.UpsertCLIInstance(2001, &pbd.Release{
		Id:      1001,
		Title:   "CLI Only Release",
		Artists: []*pbd.Artist{{Name: "CLI Artist"}},
	})
	if err := store.Save(); err != nil {
		t.Fatalf("Failed to save CLI pre-sync cache: %v", err)
	}

	syncedRecords := []*pb.Record{
		{
			Release: &pbd.Release{
				Id:         3001,
				InstanceId: 4001,
				Title:      "Synced Album",
				Artists:    []*pbd.Artist{{Name: "Synced Artist"}},
			},
			LastUpdateTime: time.Now().Unix(),
		},
	}

	getAllCalls := 0
	mock := &mockClient{
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			if req.GetGetAllRecords() {
				getAllCalls++
				return &pb.GetRecordResponse{
					Records: []*pb.RecordResponse{{Record: syncedRecords[0]}},
				}, nil
			}
			return &pb.GetRecordResponse{}, nil
		},
	}

	// 1. Verify handleStartup triggers full sync on CLI-populated pre-sync cache
	m := InitialModel(mock, mock, mock)
	m.tokenLoader = func() (string, error) { return "valid-token", nil }
	m.cacheManager = NewCacheManager(cachePath)

	next, cmd := m.Update(m.Init()())
	m = next.(Model)
	if m.cacheManager.HasCompletedFullSync() {
		t.Errorf("Expected HasCompletedFullSync() to be false before full TUI sync")
	}
	if m.cacheStatus != CacheStatusSyncing {
		t.Errorf("Expected CacheStatusSyncing for CLI-only pre-sync cache, got %v", m.cacheStatus)
	}
	if cmd == nil {
		t.Fatalf("Expected sync command on startup with CLI-only pre-sync cache")
	}

	next, _ = m.Update(cmd())
	m = next.(Model)
	if getAllCalls != 1 {
		t.Errorf("Expected 1 GetAllRecords call, got %d", getAllCalls)
	}
	if m.cacheStatus != CacheStatusReady {
		t.Errorf("Expected CacheStatusReady after sync, got %v", m.cacheStatus)
	}
	if !m.cacheManager.HasCompletedFullSync() {
		t.Errorf("Expected HasCompletedFullSync() to be true after sync")
	}
	if len(m.collectionIndex) != 1 {
		t.Errorf("Expected 1 synced record in collectionIndex, got %d", len(m.collectionIndex))
	}

	// 2. Verify loadDiskCacheCmd path also triggers full sync when LastFullSyncTime == 0
	cliOnlyPath2 := filepath.Join(t.TempDir(), "cli_presync_cache2")
	store2 := localcache.NewStore(cliOnlyPath2)
	store2.UpsertCLIInstance(2002, &pbd.Release{Id: 1002, Title: "CLI Two", Artists: []*pbd.Artist{{Name: "Artist Two"}}})
	if err := store2.Save(); err != nil {
		t.Fatalf("Failed to save second CLI pre-sync cache: %v", err)
	}

	m2 := InitialModel(mock, mock, mock)
	m2.cacheManager = NewCacheManager(cliOnlyPath2)
	loadedMsg := m2.loadDiskCacheCmd()()
	next2, syncCmd := m2.Update(loadedMsg)
	m2 = next2.(Model)
	if m2.cacheStatus != CacheStatusSyncing {
		t.Errorf("Expected CacheStatusSyncing from cacheLoadedMsg on CLI-only cache, got %v", m2.cacheStatus)
	}
	if syncCmd == nil {
		t.Fatalf("Expected sync command from cacheLoadedMsg on CLI-only cache")
	}
}

func TestTUI_EmptyCollectionNoResyncLoop(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "empty_collection_cache")
	getAllCalls := 0
	mock := &mockClient{
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			if req.GetGetAllRecords() {
				getAllCalls++
				return &pb.GetRecordResponse{Records: nil}, nil
			}
			return &pb.GetRecordResponse{}, nil
		},
	}

	// Initial startup with no cache runs sync once and persists empty completed sync
	m1 := InitialModel(mock, mock, mock)
	m1.tokenLoader = func() (string, error) { return "valid-token", nil }
	m1.cacheManager = NewCacheManager(cachePath)

	next, cmd := m1.Update(m1.Init()())
	m1 = next.(Model)
	if cmd == nil {
		t.Fatalf("Expected initial sync command when no cache exists")
	}
	next, _ = m1.Update(cmd())
	m1 = next.(Model)

	if getAllCalls != 1 {
		t.Fatalf("Expected 1 GetAllRecords call on initial sync, got %d", getAllCalls)
	}
	if m1.cacheStatus != CacheStatusReady {
		t.Errorf("Expected CacheStatusReady after 0-record sync, got %v", m1.cacheStatus)
	}
	if !m1.cacheManager.HasCompletedFullSync() {
		t.Errorf("Expected HasCompletedFullSync() to be true after 0-record sync")
	}
	if len(m1.collectionIndex) != 0 {
		t.Errorf("Expected 0 records in collectionIndex, got %d", len(m1.collectionIndex))
	}

	// Reload on startup: should NOT re-sync
	m2 := InitialModel(mock, mock, mock)
	m2.tokenLoader = func() (string, error) { return "valid-token", nil }
	m2.cacheManager = NewCacheManager(cachePath)

	next2, cmd2 := m2.Update(m2.Init()())
	m2 = next2.(Model)
	if m2.cacheStatus != CacheStatusReady {
		t.Errorf("Expected CacheStatusReady on reload of 0-record cache, got %v", m2.cacheStatus)
	}
	if cmd2 != nil {
		_, _ = m2.Update(cmd2())
	}
	if getAllCalls != 1 {
		t.Errorf("Expected NO second GetAllRecords call on 0-record cache reload, got %d", getAllCalls)
	}

	// Load via loadDiskCacheCmd: should NOT re-sync
	m3 := InitialModel(mock, mock, mock)
	m3.cacheManager = NewCacheManager(cachePath)
	next3, cmd3 := m3.Update(m3.loadDiskCacheCmd()())
	m3 = next3.(Model)
	if m3.cacheStatus != CacheStatusReady {
		t.Errorf("Expected CacheStatusReady on cacheLoadedMsg of 0-record cache, got %v", m3.cacheStatus)
	}
	if cmd3 != nil {
		t.Errorf("Expected nil sync cmd on cacheLoadedMsg of freshly synced 0-record cache")
	}
}

func TestTUI_LegacyAndCorruptCacheRebuilding(t *testing.T) {
	legacyCollection := buildLegacyCollectionCacheBytes()
	legacyRecord := buildLegacyRecordCacheBytes()

	tests := []struct {
		name string
		raw  []byte
	}{
		{name: "legacy CollectionCache", raw: legacyCollection},
		{name: "legacy RecordCache", raw: legacyRecord},
		{name: "corrupt bytes", raw: []byte("corrupt-not-grmc")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cachePath := filepath.Join(t.TempDir(), "bad_cache")
			if err := os.WriteFile(cachePath, tc.raw, 0600); err != nil {
				t.Fatalf("Failed to write bad cache file: %v", err)
			}

			getAllCalls := 0
			mock := &mockClient{
				getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
					if req.GetGetAllRecords() {
						getAllCalls++
						return &pb.GetRecordResponse{
							Records: []*pb.RecordResponse{
								{
									Record: &pb.Record{
										Release: &pbd.Release{
											Id:         501,
											InstanceId: 601,
											Title:      "Rebuilt Album",
											Artists:    []*pbd.Artist{{Name: "Rebuilt Artist"}},
										},
									},
								},
							},
						}, nil
					}
					return &pb.GetRecordResponse{}, nil
				},
			}

			m := InitialModel(mock, mock, mock)
			m.tokenLoader = func() (string, error) { return "valid-token", nil }
			m.cacheManager = NewCacheManager(cachePath)

			next, cmd := m.Update(m.Init()())
			m = next.(Model)

			if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
				t.Errorf("Expected bad cache file to be deleted before rebuild, stat err=%v", err)
			}
			if m.cacheStatus != CacheStatusRebuilding {
				t.Errorf("Expected cacheStatus CacheStatusRebuilding, got %v", m.cacheStatus)
			}
			if m.cacheManager.GetStatus() != CacheStatusRebuilding {
				t.Errorf("Expected CacheManager status CacheStatusRebuilding, got %v", m.cacheManager.GetStatus())
			}
			if cmd == nil {
				t.Fatalf("Expected rebuild sync command")
			}

			next, _ = m.Update(cmd())
			m = next.(Model)
			if getAllCalls != 1 {
				t.Errorf("Expected 1 GetAllRecords rebuild call, got %d", getAllCalls)
			}
			if m.cacheStatus != CacheStatusReady {
				t.Errorf("Expected CacheStatusReady after rebuild, got %v", m.cacheStatus)
			}
			if !m.cacheManager.HasCompletedFullSync() {
				t.Errorf("Expected HasCompletedFullSync() to be true after rebuild")
			}

			// Verify rewritten file reloads cleanly
			cmReload := NewCacheManager(cachePath)
			if err := cmReload.LoadFromDisk(); err != nil {
				t.Fatalf("Expected rebuilt cache to reload cleanly, got %v", err)
			}
			if cmReload.GetStatus() != CacheStatusReady {
				t.Errorf("Expected reloaded rebuilt cache status Ready, got %v", cmReload.GetStatus())
			}

			// Verify loadDiskCacheCmd path transitions to CacheStatusRebuilding
			badPath2 := filepath.Join(t.TempDir(), "bad_cache_cmd")
			if err := os.WriteFile(badPath2, tc.raw, 0600); err != nil {
				t.Fatalf("Failed to write bad cache file: %v", err)
			}
			m2 := InitialModel(mock, mock, mock)
			m2.cacheManager = NewCacheManager(badPath2)
			next2, cmd2 := m2.Update(m2.loadDiskCacheCmd()())
			m2 = next2.(Model)
			if m2.cacheStatus != CacheStatusRebuilding {
				t.Errorf("Expected CacheStatusRebuilding from cacheLoadedMsg, got %v", m2.cacheStatus)
			}
			if cmd2 == nil {
				t.Errorf("Expected rebuild sync command from cacheLoadedMsg")
			}
		})
	}
}

func makeOrgTestRecord(iid, releaseID int64, artist, title string) *pb.Record {
	return &pb.Record{
		Release: &pbd.Release{
			Id:         releaseID,
			InstanceId: iid,
			Title:      title,
			Artists:    []*pbd.Artist{{Name: artist}},
		},
	}
}

func TestStateOrgView_CacheFirstResolution(t *testing.T) {
	t.Run("100PercentCacheHit", func(t *testing.T) {
		getRecordCalls := 0
		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{
						Hash: "hash-all-cached",
						Placements: []*pb.Placement{
							{Iid: 101, Space: "ShelfA", Unit: 1, Index: 1},
							{Iid: 102, Space: "ShelfA", Unit: 1, Index: 2},
						},
					},
				}, nil
			},
			getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
				getRecordCalls++
				return &pb.GetRecordResponse{}, nil
			},
		}

		m := InitialModel(mock, mock, mock)
		m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
		m.cacheManager.Populate([]*pb.Record{
			makeOrgTestRecord(101, 1001, "Miles Davis", "Kind of Blue"),
			makeOrgTestRecord(102, 1002, "John Coltrane", "A Love Supreme"),
		}, time.Now())
		m.state = StateMainApp

		next, orgCmd := m.handleCommandInput("org TestOrg")
		m = next.(Model)
		if orgCmd == nil {
			t.Fatalf("Expected fetchOrgCmd")
		}
		next, batchCmd := m.Update(orgCmd())
		m = next.(Model)

		if batchCmd != nil {
			if bMsg, ok := batchCmd().(tea.BatchMsg); ok {
				for _, c := range bMsg {
					if c != nil {
						_ = c()
					}
				}
			}
			t.Errorf("Expected nil cmd (no fetches and no spinner) on 100%% cache hit, got non-nil cmd")
		}
		if getRecordCalls != 0 {
			t.Errorf("Expected 0 GetRecord RPCs on 100%% cache hit, got %d", getRecordCalls)
		}
		vp := m.orgViewport.View()
		if !strings.Contains(vp, "Miles Davis - Kind of Blue") {
			t.Errorf("Expected 'Miles Davis - Kind of Blue' in viewport, got:\n%s", vp)
		}
		if !strings.Contains(vp, "John Coltrane - A Love Supreme") {
			t.Errorf("Expected 'John Coltrane - A Love Supreme' in viewport, got:\n%s", vp)
		}
	})

	t.Run("CollectionIndexFallback", func(t *testing.T) {
		getRecordCalls := 0
		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{
						Hash: "hash-coll-index",
						Placements: []*pb.Placement{
							{Iid: 201, Space: "ShelfA", Unit: 1, Index: 1},
							{Iid: 202, Space: "ShelfA", Unit: 1, Index: 2},
						},
					},
				}, nil
			},
			getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
				getRecordCalls++
				return &pb.GetRecordResponse{}, nil
			},
		}

		m := InitialModel(mock, mock, mock)
		m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
		m.collectionIndex = []*pb.Record{
			makeOrgTestRecord(201, 2001, "Bjork", "Homogenic"),
			makeOrgTestRecord(202, 2002, "Portishead", "Dummy"),
		}
		m.state = StateMainApp

		next, orgCmd := m.handleCommandInput("org TestOrg")
		m = next.(Model)
		next, batchCmd := m.Update(orgCmd())
		m = next.(Model)

		if batchCmd != nil {
			t.Errorf("Expected nil cmd on 100%% collectionIndex hit, got non-nil cmd")
		}
		if getRecordCalls != 0 {
			t.Errorf("Expected 0 GetRecord RPCs on collectionIndex hit, got %d", getRecordCalls)
		}
		vp := m.orgViewport.View()
		if !strings.Contains(vp, "Bjork - Homogenic") || !strings.Contains(vp, "Portishead - Dummy") {
			t.Errorf("Expected collectionIndex records in viewport, got:\n%s", vp)
		}
	})

	t.Run("PartialHitAndDeduplication", func(t *testing.T) {
		var requestedIIDs []int64
		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{
						Hash: "hash-partial",
						Placements: []*pb.Placement{
							{Iid: 301, Space: "ShelfA", Unit: 1, Index: 1}, // CacheManager hit
							{Iid: 302, Space: "ShelfA", Unit: 1, Index: 2}, // collectionIndex hit
							{Iid: 501, Space: "ShelfA", Unit: 1, Index: 3}, // miss
							{Iid: 501, Space: "ShelfA", Unit: 1, Index: 4}, // duplicate miss
							{Iid: 502, Space: "ShelfA", Unit: 1, Index: 5}, // miss
						},
					},
				}, nil
			},
			getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
				iid := req.GetGetRecordWithId().GetInstanceId()
				requestedIIDs = append(requestedIIDs, iid)
				return &pb.GetRecordResponse{
					Records: []*pb.RecordResponse{
						{Record: makeOrgTestRecord(iid, iid+1000, fmt.Sprintf("Artist%d", iid), fmt.Sprintf("Title%d", iid))},
					},
				}, nil
			},
		}

		m := InitialModel(mock, mock, mock)
		m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
		m.cacheManager.Populate([]*pb.Record{
			makeOrgTestRecord(301, 3001, "CachedArtist", "CachedTitle"),
		}, time.Now())
		m.collectionIndex = []*pb.Record{
			makeOrgTestRecord(302, 3002, "IndexArtist", "IndexTitle"),
		}
		m.state = StateMainApp

		next, orgCmd := m.handleCommandInput("org TestOrg")
		m = next.(Model)
		next, batchCmd := m.Update(orgCmd())
		m = next.(Model)

		if batchCmd == nil {
			t.Fatalf("Expected batchCmd for uncached misses")
		}
		bMsg, ok := batchCmd().(tea.BatchMsg)
		if !ok {
			t.Fatalf("Expected tea.BatchMsg, got %T", batchCmd())
		}
		var recMsgs []recordFetchedMsg
		for _, c := range bMsg {
			if c == nil {
				continue
			}
			if rm, ok := c().(recordFetchedMsg); ok {
				recMsgs = append(recMsgs, rm)
			}
		}
		for _, rm := range recMsgs {
			next, followCmd := m.Update(rm)
			m = next.(Model)
			if followCmd != nil {
				if nextRM, ok := followCmd().(recordFetchedMsg); ok {
					recMsgs = append(recMsgs, nextRM)
				}
			}
		}

		if len(requestedIIDs) != 2 {
			t.Fatalf("Expected exactly 2 deduplicated GetRecord RPCs (501, 502), got %d: %v", len(requestedIIDs), requestedIIDs)
		}
		seen := make(map[int64]bool)
		for _, id := range requestedIIDs {
			seen[id] = true
		}
		if !seen[501] || !seen[502] {
			t.Errorf("Expected requested IIDs to be {501, 502}, got %v", requestedIIDs)
		}
		vp := m.orgViewport.View()
		for _, want := range []string{"CachedArtist - CachedTitle", "IndexArtist - IndexTitle", "Artist501 - Title501", "Artist502 - Title502"} {
			if !strings.Contains(vp, want) {
				t.Errorf("Expected viewport to contain %q, got:\n%s", want, vp)
			}
		}
	})
}

func TestStateOrgView_BoundedConcurrencyAndDrainPersist(t *testing.T) {
	t.Run("BoundedConcurrencyFive_NilCache", func(t *testing.T) {
		var placements []*pb.Placement
		for i := 1; i <= 12; i++ {
			placements = append(placements, &pb.Placement{
				Iid:   int64(i),
				Space: "ShelfA",
				Unit:  1,
				Index: int32(i),
			})
		}

		getRecordCalls := 0
		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{
						Hash:       "hash-12",
						Placements: placements,
					},
				}, nil
			},
			getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
				getRecordCalls++
				iid := req.GetGetRecordWithId().GetInstanceId()
				return &pb.GetRecordResponse{
					Records: []*pb.RecordResponse{
						{Record: makeOrgTestRecord(iid, iid+1000, fmt.Sprintf("Art%d", iid), fmt.Sprintf("Ttl%d", iid))},
					},
				}, nil
			},
		}

		m := InitialModel(mock, mock, mock)
		m.cacheManager = nil
		m.state = StateMainApp

		next, orgCmd := m.handleCommandInput("org TestOrg")
		m = next.(Model)
		next, batchCmd := m.Update(orgCmd())
		m = next.(Model)

		if batchCmd == nil {
			t.Fatalf("Expected batchCmd for 12 uncached placements")
		}
		bMsg, ok := batchCmd().(tea.BatchMsg)
		if !ok {
			t.Fatalf("Expected tea.BatchMsg")
		}
		var queue []recordFetchedMsg
		for _, c := range bMsg {
			if c == nil {
				continue
			}
			if rm, ok := c().(recordFetchedMsg); ok {
				queue = append(queue, rm)
			}
		}

		if len(queue) != 5 {
			t.Fatalf("Expected wave 1 to dispatch exactly 5 GetRecord RPCs, got %d (total calls=%d)", len(queue), getRecordCalls)
		}
		if getRecordCalls != 5 {
			t.Fatalf("Expected 5 GetRecord RPCs in wave 1, got %d", getRecordCalls)
		}

		inFlight := len(queue)
		maxInFlight := inFlight
		for len(queue) > 0 {
			rm := queue[0]
			queue = queue[1:]
			inFlight--

			next, followCmd := m.Update(rm)
			m = next.(Model)
			if followCmd != nil {
				if nextRM, ok := followCmd().(recordFetchedMsg); ok {
					queue = append(queue, nextRM)
					inFlight++
					if inFlight > maxInFlight {
						maxInFlight = inFlight
					}
				}
			}
		}

		if maxInFlight > 5 {
			t.Errorf("Expected peak concurrency <= 5, got %d", maxInFlight)
		}
		if getRecordCalls != 12 {
			t.Errorf("Expected 12 total GetRecord RPCs, got %d", getRecordCalls)
		}
		vp := m.orgViewport.View()
		for i := 1; i <= 12; i++ {
			want := fmt.Sprintf("Art%d - Ttl%d", i, i)
			if !strings.Contains(vp, want) {
				t.Errorf("Expected viewport to contain %q, got:\n%s", want, vp)
			}
		}
	})

	t.Run("UpsertAndSingleDrainSaveToDisk", func(t *testing.T) {
		cachePath := filepath.Join(t.TempDir(), "org_cache.pb")
		var placements []*pb.Placement
		for i := 1; i <= 7; i++ {
			placements = append(placements, &pb.Placement{
				Iid:   int64(400 + i),
				Space: "ShelfA",
				Unit:  1,
				Index: int32(i),
			})
		}

		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{
						Hash:       "hash-7",
						Placements: placements,
					},
				}, nil
			},
			getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
				iid := req.GetGetRecordWithId().GetInstanceId()
				return &pb.GetRecordResponse{
					Records: []*pb.RecordResponse{
						{Record: makeOrgTestRecord(iid, iid+1000, fmt.Sprintf("Artist%d", iid), fmt.Sprintf("Title%d", iid))},
					},
				}, nil
			},
		}

		m := InitialModel(mock, mock, mock)
		m.cacheManager = NewCacheManager(cachePath)
		m.state = StateMainApp

		next, orgCmd := m.handleCommandInput("org TestOrg")
		m = next.(Model)
		next, batchCmd := m.Update(orgCmd())
		m = next.(Model)

		if batchCmd == nil {
			t.Fatalf("Expected batchCmd for 7 misses")
		}
		bMsg, ok := batchCmd().(tea.BatchMsg)
		if !ok {
			t.Fatalf("Expected tea.BatchMsg")
		}
		var queue []recordFetchedMsg
		for _, c := range bMsg {
			if c == nil {
				continue
			}
			if rm, ok := c().(recordFetchedMsg); ok {
				queue = append(queue, rm)
			}
		}

		processed := 0
		for len(queue) > 0 {
			rm := queue[0]
			queue = queue[1:]

			next, followCmd := m.Update(rm)
			m = next.(Model)
			processed++
			if followCmd != nil {
				if nextRM, ok := followCmd().(recordFetchedMsg); ok {
					queue = append(queue, nextRM)
				}
			}

			if processed < 7 {
				if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
					t.Errorf("Expected cache file not to be saved before queue drain (processed=%d), stat err=%v", processed, err)
				}
			}
		}

		if processed != 7 {
			t.Fatalf("Expected 7 processed records, got %d", processed)
		}
		if _, err := os.Stat(cachePath); err != nil {
			t.Fatalf("Expected cache file to exist after queue drain, got stat err=%v", err)
		}

		reloaded := NewCacheManager(cachePath)
		if err := reloaded.LoadFromDisk(); err != nil {
			t.Fatalf("Failed to reload persisted cache: %v", err)
		}
		for i := 1; i <= 7; i++ {
			iid := int64(400 + i)
			cr, ok := reloaded.GetByInstanceID(iid)
			if !ok || cr == nil {
				t.Errorf("Expected IID %d to be persisted in cache", iid)
				continue
			}
			if cr.GetArtist() != fmt.Sprintf("Artist%d", iid) || cr.GetTitle() != fmt.Sprintf("Title%d", iid) {
				t.Errorf("Unexpected cached record for IID %d: %s - %s", iid, cr.GetArtist(), cr.GetTitle())
			}
		}
	})
}

func TestStateOrgView_PartialFetchErrorFallbackAndSpinnerStop(t *testing.T) {
	mock := &mockClient{
		getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
			return &pb.GetOrgResponse{
				Snapshot: &pb.OrganisationSnapshot{
					Hash: "hash-partial-err",
					Placements: []*pb.Placement{
						{Iid: 701, Space: "ShelfA", Unit: 1, Index: 1},
						{Iid: 702, Space: "ShelfA", Unit: 1, Index: 2},
					},
				},
			}, nil
		},
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			iid := req.GetGetRecordWithId().GetInstanceId()
			if iid == 702 {
				return nil, fmt.Errorf("rpc failure for 702")
			}
			return &pb.GetRecordResponse{
				Records: []*pb.RecordResponse{
					{Record: makeOrgTestRecord(701, 7001, "Aphex Twin", "SAW 85-92")},
				},
			}, nil
		},
	}

	m := InitialModel(mock, mock, mock)
	m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
	m.state = StateMainApp

	next, orgCmd := m.handleCommandInput("org TestOrg")
	m = next.(Model)
	next, batchCmd := m.Update(orgCmd())
	m = next.(Model)

	if batchCmd == nil {
		t.Fatalf("Expected batchCmd for uncached placements")
	}
	bMsg, ok := batchCmd().(tea.BatchMsg)
	if !ok {
		t.Fatalf("Expected tea.BatchMsg")
	}
	for _, c := range bMsg {
		if c == nil {
			continue
		}
		if rm, ok := c().(recordFetchedMsg); ok {
			next, _ = m.Update(rm)
			m = next.(Model)
		}
	}

	vp := m.orgViewport.View()
	if !strings.Contains(vp, "Aphex Twin - SAW 85-92") {
		t.Errorf("Expected resolved record 701 in viewport, got:\n%s", vp)
	}
	if !strings.Contains(vp, "Release #702") {
		t.Errorf("Expected fallback 'Release #702' in viewport, got:\n%s", vp)
	}

	_, tickCmd := m.Update(m.orgSpinner.Tick())
	if tickCmd != nil {
		t.Errorf("Expected spinner to stop (nil cmd) after all fetches settle, got non-nil cmd")
	}
}

func TestStateOrgView_EarlyExitStaleResponseGuard(t *testing.T) {
	currentOrg := ""
	mock := &mockClient{
		getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
			if req.GetOrgName() == "Org1" {
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{
						Hash:       "hash-org1",
						Placements: []*pb.Placement{{Iid: 801, Space: "S1", Unit: 1, Index: 1}},
					},
				}, nil
			}
			if req.GetOrgName() == "Org2" {
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{
						Hash:       "hash-org2",
						Placements: []*pb.Placement{{Iid: 802, Space: "S2", Unit: 1, Index: 1}},
					},
				}, nil
			}
			return &pb.GetOrgResponse{
				Snapshot: &pb.OrganisationSnapshot{
					Hash:       "hash-org3",
					Placements: []*pb.Placement{{Iid: 803, Space: "S3", Unit: 1, Index: 1}},
				},
			}, nil
		},
		getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
			iid := req.GetGetRecordWithId().GetInstanceId()
			_ = currentOrg
			return &pb.GetRecordResponse{
				Records: []*pb.RecordResponse{
					{Record: makeOrgTestRecord(iid, iid+1000, fmt.Sprintf("StaleArtist%d", iid), fmt.Sprintf("StaleTitle%d", iid))},
				},
			}, nil
		},
	}

	cachePath := filepath.Join(t.TempDir(), "stale_cache.pb")
	m := InitialModel(mock, mock, mock)
	m.cacheManager = NewCacheManager(cachePath)
	m.state = StateMainApp

	// Enter Org1, capture cmd, exit, enter Org2
	next, orgCmd1 := m.handleCommandInput("org Org1")
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	next, orgCmd2 := m.handleCommandInput("org Org2")
	m = next.(Model)

	// Stale orgFetchedMsg from Org1 should be ignored
	staleOrgMsg := orgCmd1()
	next, staleCmd := m.Update(staleOrgMsg)
	m = next.(Model)
	if m.orgSnapshot != nil {
		t.Errorf("Expected stale Org1 snapshot to be ignored, got hash %q", m.orgSnapshot.GetHash())
	}
	if staleCmd != nil {
		t.Errorf("Expected nil cmd when ignoring stale Org1 orgFetchedMsg")
	}

	// Stale error orgFetchedMsg from Org1 should also be ignored
	next, _ = m.Update(orgFetchedMsg{err: fmt.Errorf("stale org1 error")})
	m = next.(Model)
	if m.inlineErrMsg != "" {
		t.Errorf("Expected stale Org1 error to be ignored, got inlineErrMsg=%q", m.inlineErrMsg)
	}

	// Process Org2 orgFetchedMsg to obtain Org2's recordFetchCmd
	next, batchCmd2 := m.Update(orgCmd2())
	m = next.(Model)
	if m.orgSnapshot == nil || m.orgSnapshot.GetHash() != "hash-org2" {
		t.Fatalf("Expected Org2 snapshot to be applied, got %+v", m.orgSnapshot)
	}
	bMsg2, ok := batchCmd2().(tea.BatchMsg)
	if !ok {
		t.Fatalf("Expected tea.BatchMsg for Org2")
	}
	var staleRecMsg recordFetchedMsg
	foundRec := false
	for _, c := range bMsg2 {
		if c == nil {
			continue
		}
		if rm, ok := c().(recordFetchedMsg); ok {
			staleRecMsg = rm
			foundRec = true
			break
		}
	}
	if !foundRec {
		t.Fatalf("Expected recordFetchedMsg in Org2 batch")
	}

	// Exit Org2 and enter Org3
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	next, orgCmd3 := m.handleCommandInput("org Org3")
	m = next.(Model)
	next, _ = m.Update(orgCmd3())
	m = next.(Model)

	// Feed stale recordFetchedMsg from Org2 into Org3
	next, _ = m.Update(staleRecMsg)
	m = next.(Model)

	if _, exists := m.resolvedRecords[802]; exists {
		t.Errorf("Expected stale record 802 from Org2 to be ignored in Org3")
	}
	if _, ok := m.cacheManager.GetByInstanceID(802); ok {
		t.Errorf("Expected stale record 802 from Org2 not to be upserted into cacheManager")
	}
}

func TestStateOrgView_HashSlotDebugFlags(t *testing.T) {
	t.Run("HashFlagPassedToGetOrg", func(t *testing.T) {
		var gotOrgName, gotHash string
		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				gotOrgName = req.GetOrgName()
				gotHash = req.GetHash()
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{Hash: req.GetHash()},
				}, nil
			},
		}

		m := InitialModel(mock, mock, mock)
		m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
		m.state = StateMainApp

		next, cmd := m.handleCommandInput("org --org MyOrg --hash snap-hash-42")
		m = next.(Model)
		_ = cmd()

		if gotOrgName != "MyOrg" {
			t.Errorf("Expected OrgName 'MyOrg', got %q", gotOrgName)
		}
		if gotHash != "snap-hash-42" {
			t.Errorf("Expected Hash 'snap-hash-42', got %q", gotHash)
		}
	})

	multiSlotSnapshot := func() *pb.OrganisationSnapshot {
		return &pb.OrganisationSnapshot{
			Hash: "hash-slots",
			Placements: []*pb.Placement{
				{Iid: 901, Space: "ShelfA", Unit: 1, Index: 1}, // slot 1
				{Iid: 902, Space: "ShelfA", Unit: 1, Index: 2}, // slot 1
				{Iid: 903, Space: "ShelfA", Unit: 2, Index: 3}, // slot 2
				{Iid: 904, Space: "ShelfB", Unit: 1, Index: 4}, // slot 3
				{Iid: 905, Space: "ShelfB", Unit: 1, Index: 5}, // slot 3
			},
		}
	}

	t.Run("SlotFlagSequentialSpaceUnitFiltering", func(t *testing.T) {
		var requestedIIDs []int64
		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				return &pb.GetOrgResponse{Snapshot: multiSlotSnapshot()}, nil
			},
			getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
				iid := req.GetGetRecordWithId().GetInstanceId()
				requestedIIDs = append(requestedIIDs, iid)
				return &pb.GetRecordResponse{
					Records: []*pb.RecordResponse{
						{Record: makeOrgTestRecord(iid, iid+1000, fmt.Sprintf("SlotArt%d", iid), fmt.Sprintf("SlotTtl%d", iid))},
					},
				}, nil
			},
		}

		m := InitialModel(mock, mock, mock)
		m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
		m.state = StateMainApp

		next, orgCmd := m.handleCommandInput("org MyOrg --slot 3")
		m = next.(Model)
		next, batchCmd := m.Update(orgCmd())
		m = next.(Model)

		if len(m.orgPlacements) != 2 {
			t.Fatalf("Expected 2 placements in slot 3 (ShelfB/1), got %d", len(m.orgPlacements))
		}
		if batchCmd != nil {
			bMsg, ok := batchCmd().(tea.BatchMsg)
			if ok {
				for _, c := range bMsg {
					if c == nil {
						continue
					}
					if rm, ok := c().(recordFetchedMsg); ok {
						next, _ = m.Update(rm)
						m = next.(Model)
					}
				}
			}
		}

		if len(requestedIIDs) != 2 {
			t.Fatalf("Expected GetRecord called only for slot 3 IIDs (904, 905), got %v", requestedIIDs)
		}
		vp := m.orgViewport.View()
		if !strings.Contains(vp, "SlotArt904 - SlotTtl904") || !strings.Contains(vp, "SlotArt905 - SlotTtl905") {
			t.Errorf("Expected slot 3 records in viewport, got:\n%s", vp)
		}
		if strings.Contains(vp, "ShelfA") {
			t.Errorf("Expected ShelfA placements to be filtered out, got:\n%s", vp)
		}
	})

	t.Run("SlotFlagOutOfRangeEmptyMessage", func(t *testing.T) {
		getRecordCalls := 0
		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				return &pb.GetOrgResponse{Snapshot: multiSlotSnapshot()}, nil
			},
			getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
				getRecordCalls++
				return &pb.GetRecordResponse{}, nil
			},
		}

		m := InitialModel(mock, mock, mock)
		m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
		m.state = StateMainApp

		next, orgCmd := m.handleCommandInput("org MyOrg --slot 99")
		m = next.(Model)
		next, batchCmd := m.Update(orgCmd())
		m = next.(Model)

		if batchCmd != nil {
			t.Errorf("Expected nil cmd (no spinner) for empty slot filter")
		}
		if getRecordCalls != 0 {
			t.Errorf("Expected 0 GetRecord RPCs for empty slot filter, got %d", getRecordCalls)
		}
		vp := m.orgViewport.View()
		if !strings.Contains(vp, "No records found in slot 99.") {
			t.Errorf("Expected 'No records found in slot 99.' in viewport, got:\n%s", vp)
		}
	})

	t.Run("EmptySnapshotMessage", func(t *testing.T) {
		for _, cmdStr := range []string{"org MyOrg", "org MyOrg --slot 1"} {
			getRecordCalls := 0
			mock := &mockClient{
				getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
					return &pb.GetOrgResponse{
						Snapshot: &pb.OrganisationSnapshot{Hash: "empty"},
					}, nil
				},
				getRecordFunc: func(req *pb.GetRecordRequest) (*pb.GetRecordResponse, error) {
					getRecordCalls++
					return &pb.GetRecordResponse{}, nil
				},
			}

			m := InitialModel(mock, mock, mock)
			m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
			m.state = StateMainApp

			next, orgCmd := m.handleCommandInput(cmdStr)
			m = next.(Model)
			next, batchCmd := m.Update(orgCmd())
			m = next.(Model)

			if batchCmd != nil {
				t.Errorf("[%s] Expected nil cmd (no spinner) for empty snapshot", cmdStr)
			}
			if getRecordCalls != 0 {
				t.Errorf("[%s] Expected 0 GetRecord RPCs for empty snapshot, got %d", cmdStr, getRecordCalls)
			}
			vp := m.orgViewport.View()
			if !strings.Contains(vp, "No placements found in snapshot.") {
				t.Errorf("[%s] Expected 'No placements found in snapshot.' in viewport, got:\n%s", cmdStr, vp)
			}
		}
	})

	t.Run("DebugFlagSuffix", func(t *testing.T) {
		mock := &mockClient{
			getOrgFunc: func(req *pb.GetOrgRequest) (*pb.GetOrgResponse, error) {
				return &pb.GetOrgResponse{
					Snapshot: &pb.OrganisationSnapshot{
						Hash: "hash-debug",
						Placements: []*pb.Placement{
							{Iid: 10, Space: "ShelfA", Unit: 1, Index: 1, OriginalIndex: 7, Observations: "tight fit", Width: 12.5},
						},
					},
				}, nil
			},
		}

		// With --debug
		m := InitialModel(mock, mock, mock)
		m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
		m.cacheManager.Populate([]*pb.Record{makeOrgTestRecord(10, 100, "Radiohead", "OK Computer")}, time.Now())
		m.state = StateMainApp

		next, orgCmd := m.handleCommandInput("org MyOrg --debug")
		m = next.(Model)
		next, _ = m.Update(orgCmd())
		m = next.(Model)
		m.orgViewport.Width = 140

		wantSuffix := " {orig:7 | tight fit | space:ShelfA | width:12.50}"
		vp := m.orgViewport.View()
		if !strings.Contains(vp, wantSuffix) {
			t.Errorf("Expected debug suffix %q in viewport, got:\n%s", wantSuffix, vp)
		}

		// Without --debug
		m2 := InitialModel(mock, mock, mock)
		m2.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
		m2.cacheManager.Populate([]*pb.Record{makeOrgTestRecord(10, 100, "Radiohead", "OK Computer")}, time.Now())
		m2.state = StateMainApp

		next, orgCmd = m2.handleCommandInput("org MyOrg")
		m2 = next.(Model)
		next, _ = m2.Update(orgCmd())
		m2 = next.(Model)

		vp2 := m2.orgViewport.View()
		if strings.Contains(vp2, "{orig:") {
			t.Errorf("Expected no debug suffix without --debug, got:\n%s", vp2)
		}
	})
}

func TestStateOrgView_AnyKeyErrorDismissal(t *testing.T) {
	keys := []struct {
		name string
		msg  tea.KeyMsg
	}{
		{"enter", tea.KeyMsg{Type: tea.KeyEnter}},
		{"space", tea.KeyMsg{Type: tea.KeySpace}},
		{"a", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")}},
		{"q", tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}},
		{"esc", tea.KeyMsg{Type: tea.KeyEsc}},
	}

	for _, tc := range keys {
		t.Run(tc.name, func(t *testing.T) {
			m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
			m.state = StateOrgView
			m.inlineErrMsg = "org lookup failed"

			next, cmd := m.Update(tc.msg)
			m = next.(Model)

			if m.state != StateMainApp {
				t.Errorf("Expected key %q to dismiss error and return to StateMainApp, got %v", tc.name, m.state)
			}
			if m.inlineErrMsg != "" {
				t.Errorf("Expected inlineErrMsg to be cleared, got %q", m.inlineErrMsg)
			}
			if cmd != nil {
				t.Errorf("Expected nil cmd on error dismissal, got non-nil cmd")
			}
		})
	}

	t.Run("ctrl+c_quits", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.state = StateOrgView
		m.inlineErrMsg = "org lookup failed"

		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		if cmd == nil {
			t.Fatalf("Expected quit cmd on ctrl+c")
		}
		if _, isQuit := cmd().(tea.QuitMsg); !isQuit {
			t.Errorf("Expected tea.QuitMsg on ctrl+c, got %T", cmd())
		}
	})
}

func TestLocateVersionSelect_SendsSelectedInstanceID(t *testing.T) {
	var capturedReqs []*pb.LocateRecordRequest
	mock := &mockClient{
		locateRecordFunc: func(req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
			capturedReqs = append(capturedReqs, req)
			return &pb.LocateRecordResponse{}, nil
		},
	}

	multiRelease := &releaseEntry{
		releaseID: 500,
		artist:    "Miles Davis",
		title:     "Kind of Blue",
		records: []*pb.Record{
			{Release: &pbd.Release{Id: 500, InstanceId: 1001, Title: "Kind of Blue"}},
			{Release: &pbd.Release{Id: 500, InstanceId: 1002, Title: "Kind of Blue"}},
		},
	}

	t.Run("select_second_copy", func(t *testing.T) {
		capturedReqs = nil
		m := InitialModel(mock, mock, mock)
		m.state = StateLocateVersionSelect
		m.activeReleaseChoice = multiRelease
		m.versionSelectCursor = 0

		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = next.(Model)
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = next.(Model)

		if m.state != StateLocateView {
			t.Fatalf("Expected transition to StateLocateView, got %v", m.state)
		}
		if cmd == nil {
			t.Fatalf("Expected non-nil fetchLocateCmd")
		}
		_ = cmd()
		if len(capturedReqs) != 1 {
			t.Fatalf("Expected 1 LocateRecord call, got %d", len(capturedReqs))
		}
		if capturedReqs[0].GetReleaseId() != 500 {
			t.Errorf("Expected ReleaseId 500, got %d", capturedReqs[0].GetReleaseId())
		}
		if capturedReqs[0].GetInstanceId() != 1002 {
			t.Errorf("Expected InstanceId 1002, got %d", capturedReqs[0].GetInstanceId())
		}
	})

	t.Run("select_first_copy", func(t *testing.T) {
		capturedReqs = nil
		m := InitialModel(mock, mock, mock)
		m.state = StateLocateVersionSelect
		m.activeReleaseChoice = multiRelease
		m.versionSelectCursor = 0

		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = next.(Model)

		if m.state != StateLocateView {
			t.Fatalf("Expected transition to StateLocateView, got %v", m.state)
		}
		if cmd == nil {
			t.Fatalf("Expected non-nil fetchLocateCmd")
		}
		_ = cmd()
		if len(capturedReqs) != 1 {
			t.Fatalf("Expected 1 LocateRecord call, got %d", len(capturedReqs))
		}
		if capturedReqs[0].GetReleaseId() != 500 {
			t.Errorf("Expected ReleaseId 500, got %d", capturedReqs[0].GetReleaseId())
		}
		if capturedReqs[0].GetInstanceId() != 1001 {
			t.Errorf("Expected InstanceId 1001, got %d", capturedReqs[0].GetInstanceId())
		}
	})
}

func TestLocateSearch_AndDirectLocate_InstanceID(t *testing.T) {
	var capturedReqs []*pb.LocateRecordRequest
	mock := &mockClient{
		locateRecordFunc: func(req *pb.LocateRecordRequest) (*pb.LocateRecordResponse, error) {
			capturedReqs = append(capturedReqs, req)
			return &pb.LocateRecordResponse{}, nil
		},
	}

	t.Run("single_copy_filteredReleases", func(t *testing.T) {
		capturedReqs = nil
		m := InitialModel(mock, mock, mock)
		m.state = StateLocateSearch
		m.filteredReleases = []*releaseEntry{
			{
				releaseID: 601,
				records: []*pb.Record{
					{Release: &pbd.Release{Id: 601, InstanceId: 6001, Title: "Single Copy"}},
				},
			},
		}
		m.locateSearchCursor = 0

		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = next.(Model)
		if m.state != StateLocateView {
			t.Fatalf("Expected StateLocateView, got %v", m.state)
		}
		if cmd == nil {
			t.Fatalf("Expected non-nil cmd")
		}
		_ = cmd()
		if len(capturedReqs) != 1 {
			t.Fatalf("Expected 1 LocateRecord call, got %d", len(capturedReqs))
		}
		if capturedReqs[0].GetReleaseId() != 601 || capturedReqs[0].GetInstanceId() != 6001 {
			t.Errorf("Expected (release=601, instance=6001), got (release=%d, instance=%d)",
				capturedReqs[0].GetReleaseId(), capturedReqs[0].GetInstanceId())
		}
	})

	t.Run("fallback_filteredLocateRecords", func(t *testing.T) {
		capturedReqs = nil
		m := InitialModel(mock, mock, mock)
		m.state = StateLocateSearch
		m.filteredReleases = nil
		m.filteredLocateRecords = []*pb.Record{
			{Release: &pbd.Release{Id: 602, InstanceId: 6002, Title: "Fallback Copy"}},
		}
		m.locateSearchCursor = 0

		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = next.(Model)
		if m.state != StateLocateView {
			t.Fatalf("Expected StateLocateView, got %v", m.state)
		}
		if cmd == nil {
			t.Fatalf("Expected non-nil cmd")
		}
		_ = cmd()
		if len(capturedReqs) != 1 {
			t.Fatalf("Expected 1 LocateRecord call, got %d", len(capturedReqs))
		}
		if capturedReqs[0].GetReleaseId() != 602 || capturedReqs[0].GetInstanceId() != 6002 {
			t.Errorf("Expected (release=602, instance=6002), got (release=%d, instance=%d)",
				capturedReqs[0].GetReleaseId(), capturedReqs[0].GetInstanceId())
		}
	})

	t.Run("direct_locate_sends_zero_instance_id", func(t *testing.T) {
		capturedReqs = nil
		m := InitialModel(mock, mock, mock)
		m.state = StateMainApp

		next, cmd := m.handleCommandInput("locate 12345")
		m = next.(Model)
		if m.state != StateLocateView {
			t.Fatalf("Expected StateLocateView, got %v", m.state)
		}
		if cmd == nil {
			t.Fatalf("Expected non-nil cmd")
		}
		_ = cmd()
		if len(capturedReqs) != 1 {
			t.Fatalf("Expected 1 LocateRecord call, got %d", len(capturedReqs))
		}
		if capturedReqs[0].GetReleaseId() != 12345 || capturedReqs[0].GetInstanceId() != 0 {
			t.Errorf("Expected (release=12345, instance=0), got (release=%d, instance=%d)",
				capturedReqs[0].GetReleaseId(), capturedReqs[0].GetInstanceId())
		}
	})
}

func TestFormatLocateOutput_SpacePercentageAndEdgeCases(t *testing.T) {
	t.Run("uses_slot_index_and_total_with_shelf", func(t *testing.T) {
		resp := &pb.LocateRecordResponse{
			Locations: []*pb.Location{
				{
					LocationName: "Main",
					Shelf:        "Kallax Top",
					Slot:         2,
					SlotIndex:    2,
					SlotTotal:    10,
					Record:       "Target Album",
					Before: []*pb.Context{
						{Record: "Before 1"},
						{Record: "Before 2"},
					},
					After: []*pb.Context{
						{Record: "After 1"},
						{Record: "After 2"},
					},
				},
			},
		}
		out := formatLocateOutput(resp)
		wantHeader := "Target Album is in Main / Kallax Top, Slot 2 (20%):\n\n"
		if !strings.HasPrefix(out, wantHeader) {
			t.Errorf("Expected output starting with %q, got:\n%q", wantHeader, out)
		}
	})

	t.Run("legacy_fallback_when_slot_total_zero", func(t *testing.T) {
		resp := &pb.LocateRecordResponse{
			Locations: []*pb.Location{
				{
					LocationName: "Main",
					Shelf:        "Kallax Top",
					Slot:         3,
					SlotIndex:    0,
					SlotTotal:    0,
					Record:       "Target Album",
					Before: []*pb.Context{
						{Record: "Before 1"},
						{Record: "Before 2"},
					},
					After: []*pb.Context{
						{Record: "After 1"},
					},
				},
			},
		}
		out := formatLocateOutput(resp)
		wantHeader := "Target Album is in Main / Kallax Top, Slot 3 (75%):\n\n"
		if !strings.HasPrefix(out, wantHeader) {
			t.Errorf("Expected output starting with %q, got:\n%q", wantHeader, out)
		}
	})

	t.Run("empty_and_whitespace_shelf_omits_slash", func(t *testing.T) {
		for _, shelf := range []string{"", "   "} {
			resp := &pb.LocateRecordResponse{
				Locations: []*pb.Location{
					{
						LocationName: "Main",
						Shelf:        shelf,
						Slot:         4,
						SlotIndex:    1,
						SlotTotal:    4,
						Record:       "Target Album",
					},
				},
			}
			out := formatLocateOutput(resp)
			wantHeader := "Target Album is in Main, Slot 4 (25%):\n\n"
			if !strings.HasPrefix(out, wantHeader) {
				t.Errorf("shelf=%q: expected output starting with %q, got:\n%q", shelf, wantHeader, out)
			}
			if strings.Contains(out, " / ") || strings.Contains(out, ", ,") {
				t.Errorf("shelf=%q: unexpected dangling punctuation in %q", shelf, out)
			}
		}
	})

	t.Run("one_of_one_no_context", func(t *testing.T) {
		resp := &pb.LocateRecordResponse{
			Locations: []*pb.Location{
				{
					LocationName: "Studio",
					Shelf:        "Shelf B",
					Slot:         1,
					SlotIndex:    1,
					SlotTotal:    1,
					Record:       "Solo LP",
				},
			},
		}
		out := formatLocateOutput(resp)
		wantHeader := "Solo LP is in Studio / Shelf B, Slot 1 (100%):\n\n"
		if !strings.HasPrefix(out, wantHeader) {
			t.Errorf("Expected output starting with %q, got:\n%q", wantHeader, out)
		}
		if strings.Contains(out, "NaN") {
			t.Errorf("Unexpected NaN in output: %q", out)
		}
	})

	t.Run("multiple_locations_separated_by_blank_line", func(t *testing.T) {
		resp := &pb.LocateRecordResponse{
			Locations: []*pb.Location{
				nil,
				{
					LocationName: "Org One",
					Shelf:        "Space A",
					Slot:         1,
					SlotIndex:    1,
					SlotTotal:    2,
					Record:       "Copy One",
					After:        []*pb.Context{{Record: "Next One"}},
				},
				{
					LocationName: "Org Two",
					Shelf:        "",
					Slot:         3,
					SlotIndex:    3,
					SlotTotal:    4,
					Record:       "Copy Two",
					Before:       []*pb.Context{{Record: "Prev Two"}},
				},
			},
		}
		out := formatLocateOutput(resp)
		wantFirst := "Copy One is in Org One / Space A, Slot 1 (50%):\n\n"
		if !strings.HasPrefix(out, wantFirst) {
			t.Errorf("Expected output starting with %q (no leading blank line for nil entry), got:\n%q", wantFirst, out)
		}
		wantSep := "Next One\n\nCopy Two is in Org Two, Slot 3 (75%):\n\n"
		if !strings.Contains(out, wantSep) {
			t.Errorf("Expected blank line separating locations (%q), got:\n%q", wantSep, out)
		}
	})
}

func TestStateLocateView_ErrorAnyKeyDismissal(t *testing.T) {
	keys := []struct {
		name string
		msg  tea.KeyMsg
	}{
		{name: "enter", msg: tea.KeyMsg{Type: tea.KeyEnter}},
		{name: "space", msg: tea.KeyMsg{Type: tea.KeySpace}},
		{name: "a", msg: tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}}},
	}

	for _, tc := range keys {
		t.Run(tc.name, func(t *testing.T) {
			m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
			m.state = StateLocateView
			m.inlineErrMsg = "record not in any organization"

			next, cmd := m.Update(tc.msg)
			m = next.(Model)

			if m.state != StateMainApp {
				t.Errorf("Expected key %q to dismiss error and return to StateMainApp, got %v", tc.name, m.state)
			}
			if m.inlineErrMsg != "" {
				t.Errorf("Expected inlineErrMsg to be cleared, got %q", m.inlineErrMsg)
			}
			if cmd != nil {
				t.Errorf("Expected nil cmd on error dismissal, got non-nil cmd")
			}
		})
	}

	t.Run("ctrl+c_quits", func(t *testing.T) {
		m := InitialModel(&mockClient{}, &mockClient{}, &mockClient{})
		m.state = StateLocateView
		m.inlineErrMsg = "record not in any organization"

		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		if cmd == nil {
			t.Fatalf("Expected quit cmd on ctrl+c")
		}
		if _, isQuit := cmd().(tea.QuitMsg); !isQuit {
			t.Errorf("Expected tea.QuitMsg on ctrl+c, got %T", cmd())
		}
	})
}

