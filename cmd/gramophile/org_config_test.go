package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	pbd "github.com/brotherlogic/discogs/proto"
	pb "github.com/brotherlogic/gramophile/proto"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
)

type mockOrgClient struct {
	mockClient
	setConfigFunc func(*pb.SetConfigRequest) (*pb.SetConfigResponse, error)
}

func (m *mockOrgClient) SetConfig(ctx context.Context, in *pb.SetConfigRequest, opts ...grpc.CallOption) (*pb.SetConfigResponse, error) {
	if m.setConfigFunc != nil {
		return m.setConfigFunc(in)
	}
	return &pb.SetConfigResponse{}, nil
}

func pressKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	nm, cmd := m.Update(k)
	return nm.(Model), cmd
}

func pressEnter(m Model) (Model, tea.Cmd) {
	return pressKey(m, tea.KeyMsg{Type: tea.KeyEnter})
}

func pressEsc(m Model) (Model, tea.Cmd) {
	return pressKey(m, tea.KeyMsg{Type: tea.KeyEsc})
}

func pressRunes(m Model, s string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, r := range s {
		m, cmd = pressKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return m, cmd
}

func openOrgEditor(m Model, name string) (Model, tea.Cmd) {
	nm, cmd := m.enterOrgConfig(name)
	return nm.(Model), cmd
}

func selectHubItem(m Model, target string) (Model, tea.Cmd) {
	items := m.hubItems()
	for i, it := range items {
		if it.label == target || strings.Contains(it.label, target) {
			m.orgEditorCursor = i
			return pressEnter(m)
		}
	}
	panic(fmt.Sprintf("hub item %q not found in %+v", target, items))
}

func richTestUser() *pb.StoredUser {
	return &pb.StoredUser{
		Folders: []*pbd.Folder{
			{Name: "12 Inches", Id: 10},
			{Name: "Box Sets", Id: 30},
			{Name: "7 Inches", Id: 20},
			{Name: "CDs", Id: 40},
		},
		Config: &pb.GramophileConfig{
			Basis:       pb.Basis_GRAMOPHILE,
			WidthConfig: &pb.WidthConfig{Enabled: pb.Enabled_ENABLED_ENABLED},
			OrganisationConfig: &pb.OrganisationConfig{
				ArtistTranslation: []*pb.ArtistTranslation{
					{ArtistPrefix: "The ", OrderedArtist: ""},
				},
				LabelRanking: []*pb.LabelWeight{
					{LabelId: 999, Weight: 0.75},
				},
				Organisations: []*pb.Organisation{
					{
						Name:                 "Main Kallax",
						Use:                  pb.OrganisationUse_ORG_USE_LISTENING,
						AutoArtistTranslate:  true,
						Density:              pb.Density_WIDTH,
						MissingWidthHandling: pb.MissingWidthHandling_MISSING_WIDTH_AVERAGE,
						Grouping: &pb.Grouping{
							Type: pb.GroupingType_GROUPING_GROUP,
							ArtistWeights: []*pb.ArtistWeight{
								{ArtistId: 42, Weight: 1.5},
								{ArtistId: 77, Weight: 0.25},
							},
						},
						Spill: &pb.Spill{
							Type:      pb.GroupSpill_SPILL_BREAK_ORDERING,
							LookAhead: -1,
						},
						Spaces: []*pb.Space{
							{Name: "Shelf A", Index: 0, Units: 8, Width: 13.25, Layout: pb.Layout_TIGHT},
							{Name: "Shelf B", Index: 1, Units: 4, Width: 12.5, Layout: pb.Layout_LOOSE},
							{Name: "Shelf C", Index: 2, Units: 2, Width: 14.0, Layout: pb.Layout_TIGHT},
						},
						Foldersets: []*pb.FolderSet{
							{Name: "12 Inches", Index: 0, Folder: 10, Sort: pb.Sort_ARTIST_YEAR},
							{Name: "Box Sets", Index: 1, Folder: 30, Sort: pb.Sort_EARLIEST_RELEASE_YEAR},
						},
					},
					{
						Name: "Singles Box",
						Spaces: []*pb.Space{
							{Name: "Crate", Index: 0, Units: 2, Width: 7.5, Layout: pb.Layout_TIGHT},
						},
						Foldersets: []*pb.FolderSet{
							{Name: "7 Inches", Index: 0, Folder: 20, Sort: pb.Sort_LABEL_CATNO},
						},
					},
				},
			},
		},
	}
}

func TestTransitionToOrgConfig_OpensHub(t *testing.T) {
	m := InitialModel(&mockOrgClient{}, &mockOrgClient{}, &mockOrgClient{})
	m.state = StateMainApp
	m.user = &pb.StoredUser{
		Folders: []*pbd.Folder{
			{Name: "Inbox", Id: 1},
			{Name: "Uncategorized", Id: 2},
		},
		Config: &pb.GramophileConfig{},
	}

	m, cmd := sendCommandString(m, "configure org")
	if m.state != StateOrgConfig {
		t.Fatalf("Expected state to be StateOrgConfig, got %v", m.state)
	}
	if cmd != nil {
		t.Fatalf("Expected cmd to be nil, got %v", cmd)
	}
	if m.draftOrg == nil {
		t.Fatalf("Expected draftOrg to be initialized")
	}
	if m.orgEditorMode != orgEditorModeHub {
		t.Fatalf("Expected orgEditorModeHub, got %v", m.orgEditorMode)
	}
	if m.draftOrg.GetDensity() != pb.Density_COUNT {
		t.Errorf("Expected default Density_COUNT, got %v", m.draftOrg.GetDensity())
	}
	if m.draftOrg.GetMissingWidthHandling() != pb.MissingWidthHandling_MISSING_WIDTH_IGNORE {
		t.Errorf("Expected default MISSING_WIDTH_IGNORE, got %v", m.draftOrg.GetMissingWidthHandling())
	}

	view := m.View()
	if !strings.Contains(view, "Save Organisation") || !strings.Contains(view, "Cancel") {
		t.Errorf("Expected hub view to contain Save and Cancel, got:\n%s", view)
	}
	if strings.Contains(view, "Delete Organisation") {
		t.Errorf("Expected Delete Organisation to be hidden when creating a new org, got:\n%s", view)
	}
}

func TestConfigSelectListsExistingOrganisationsAndOpensHub(t *testing.T) {
	client := &mockOrgClient{}
	m := InitialModel(client, client, client)
	m.state = StateMainApp
	m.user = richTestUser()

	m, _ = sendCommandString(m, "configure")
	if m.state != StateConfigSelect {
		t.Fatalf("Expected StateConfigSelect, got %v", m.state)
	}
	view := m.View()
	if !strings.Contains(view, "Main Kallax") || !strings.Contains(view, "Singles Box") {
		t.Errorf("Expected StateConfigSelect view to list existing orgs, got:\n%s", view)
	}

	m.configTarget = "Main Kallax"
	m.form.State = huh.StateCompleted
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)

	if m.state != StateOrgConfig {
		t.Fatalf("Expected StateOrgConfig, got %v", m.state)
	}
	if m.orgEditorMode != orgEditorModeHub {
		t.Fatalf("Expected orgEditorModeHub, got %v", m.orgEditorMode)
	}
	if m.editingOrgName != "Main Kallax" {
		t.Fatalf("Expected editingOrgName='Main Kallax', got %q", m.editingOrgName)
	}

	hubView := m.View()
	for _, want := range []string{"Main Kallax", "3 spaces", "2 folders", "WIDTH", "GROUPING_GROUP", "SPILL_BREAK_ORDERING", "Delete Organisation", "Save Organisation", "Cancel"} {
		if !strings.Contains(hubView, want) {
			t.Errorf("Expected hub view to contain %q, got:\n%s", want, hubView)
		}
	}
}

func TestOrgConfig_NonDestructiveEditPreservesAllFieldsAndSiblings(t *testing.T) {
	var calledConfig *pb.GramophileConfig
	client := &mockOrgClient{
		setConfigFunc: func(req *pb.SetConfigRequest) (*pb.SetConfigResponse, error) {
			calledConfig = req.GetConfig()
			return &pb.SetConfigResponse{}, nil
		},
	}

	m := InitialModel(client, client, client)
	m.user = richTestUser()
	originalConfigSnapshot := proto.Clone(m.user.GetConfig()).(*pb.GramophileConfig)

	m, _ = openOrgEditor(m, "Main Kallax")
	if m.draftOrg == nil || m.orgEditorMode != orgEditorModeHub {
		t.Fatalf("Expected initialized hub editor")
	}

	// Edit only General -> AutoArtistTranslate = false
	m, _ = selectHubItem(m, "General")
	if m.orgEditorMode != orgEditorModeGeneral {
		t.Fatalf("Expected orgEditorModeGeneral, got %v", m.orgEditorMode)
	}
	m.orgGeneralAutoTranslate = false
	m.form.State = huh.StateCompleted
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if m.orgEditorMode != orgEditorModeHub {
		t.Fatalf("Expected return to hub after general form complete, got %v (err=%q)", m.orgEditorMode, m.orgErr)
	}

	// Ensure original m.user.Config has NOT been mutated before SetConfig succeeds
	if !proto.Equal(m.user.GetConfig(), originalConfigSnapshot) {
		t.Fatalf("m.user.Config was mutated before SetConfig succeeded")
	}

	// Save Organisation
	m, cmd := selectHubItem(m, "Save Organisation")
	if cmd == nil {
		t.Fatalf("Expected pollSetConfig command, got nil (orgErr=%q)", m.orgErr)
	}
	nm, _ = m.Update(cmd())
	m = nm.(Model)
	if m.state != StateMainApp {
		t.Fatalf("Expected transition to StateMainApp on save success, got %v (orgErr=%q)", m.state, m.orgErr)
	}

	if calledConfig == nil {
		t.Fatalf("SetConfig was not called")
	}
	if calledConfig.GetBasis() != pb.Basis_GRAMOPHILE {
		t.Errorf("Expected Basis_GRAMOPHILE preserved, got %v", calledConfig.GetBasis())
	}
	if calledConfig.GetWidthConfig().GetEnabled() != pb.Enabled_ENABLED_ENABLED {
		t.Errorf("Expected WidthConfig preserved, got %v", calledConfig.GetWidthConfig())
	}
	oc := calledConfig.GetOrganisationConfig()
	if len(oc.GetArtistTranslation()) != 1 || oc.GetArtistTranslation()[0].GetArtistPrefix() != "The " {
		t.Errorf("Expected global artist_translation preserved, got %+v", oc.GetArtistTranslation())
	}
	if len(oc.GetLabelRanking()) != 1 || oc.GetLabelRanking()[0].GetLabelId() != 999 || oc.GetLabelRanking()[0].GetWeight() != 0.75 {
		t.Errorf("Expected global label_ranking preserved, got %+v", oc.GetLabelRanking())
	}
	if len(oc.GetOrganisations()) != 2 {
		t.Fatalf("Expected 2 organisations, got %d", len(oc.GetOrganisations()))
	}

	edited := oc.GetOrganisations()[0]
	if edited.GetName() != "Main Kallax" {
		t.Errorf("Expected name 'Main Kallax', got %q", edited.GetName())
	}
	if edited.GetAutoArtistTranslate() {
		t.Errorf("Expected AutoArtistTranslate=false after edit")
	}
	if edited.GetUse() != pb.OrganisationUse_ORG_USE_LISTENING {
		t.Errorf("Expected ORG_USE_LISTENING preserved, got %v", edited.GetUse())
	}
	if edited.GetDensity() != pb.Density_WIDTH {
		t.Errorf("Expected Density_WIDTH preserved, got %v", edited.GetDensity())
	}
	if edited.GetMissingWidthHandling() != pb.MissingWidthHandling_MISSING_WIDTH_AVERAGE {
		t.Errorf("Expected MISSING_WIDTH_AVERAGE preserved, got %v", edited.GetMissingWidthHandling())
	}
	if edited.GetGrouping().GetType() != pb.GroupingType_GROUPING_GROUP || len(edited.GetGrouping().GetArtistWeights()) != 2 {
		t.Errorf("Expected Grouping & ArtistWeights preserved, got %+v", edited.GetGrouping())
	}
	if edited.GetSpill().GetType() != pb.GroupSpill_SPILL_BREAK_ORDERING || edited.GetSpill().GetLookAhead() != -1 {
		t.Errorf("Expected Spill preserved, got %+v", edited.GetSpill())
	}
	if len(edited.GetSpaces()) != 3 {
		t.Fatalf("Expected all 3 spaces preserved, got %d", len(edited.GetSpaces()))
	}
	if edited.GetSpaces()[1].GetName() != "Shelf B" || edited.GetSpaces()[1].GetLayout() != pb.Layout_LOOSE {
		t.Errorf("Expected Spaces[1] with Layout_LOOSE preserved, got %+v", edited.GetSpaces()[1])
	}
	if edited.GetSpaces()[2].GetName() != "Shelf C" || edited.GetSpaces()[2].GetUnits() != 2 {
		t.Errorf("Expected Spaces[2] preserved, got %+v", edited.GetSpaces()[2])
	}
	if len(edited.GetFoldersets()) != 2 || edited.GetFoldersets()[0].GetSort() != pb.Sort_ARTIST_YEAR || edited.GetFoldersets()[1].GetSort() != pb.Sort_EARLIEST_RELEASE_YEAR {
		t.Errorf("Expected per-folder sorts preserved, got %+v", edited.GetFoldersets())
	}

	sibling := oc.GetOrganisations()[1]
	if !proto.Equal(sibling, originalConfigSnapshot.GetOrganisationConfig().GetOrganisations()[1]) {
		t.Errorf("Expected sibling org untouched, got %+v", sibling)
	}
}

func TestOrgConfig_SpacesAddEditReorderRemoveAndLayoutPreservation(t *testing.T) {
	m := InitialModel(&mockOrgClient{}, &mockOrgClient{}, &mockOrgClient{})
	m.user = richTestUser()
	m, _ = openOrgEditor(m, "Main Kallax")

	m, _ = selectHubItem(m, "Spaces")
	if m.orgEditorMode != orgEditorModeSpacesList {
		t.Fatalf("Expected orgEditorModeSpacesList, got %v", m.orgEditorMode)
	}

	// Edit existing LOOSE space (Shelf B, index 1) -> should preserve LOOSE option and keep it unless changed
	m.orgEditorCursor = 1
	m, _ = pressEnter(m)
	if m.orgEditorMode != orgEditorModeSpaceEdit {
		t.Fatalf("Expected orgEditorModeSpaceEdit, got %v", m.orgEditorMode)
	}
	if m.orgSpaceLayout != "LOOSE" {
		t.Errorf("Expected pre-existing LOOSE layout to be selected, got %q", m.orgSpaceLayout)
	}
	if !strings.Contains(m.View(), "LOOSE") {
		t.Errorf("Expected LOOSE option shown when editing pre-existing LOOSE space, got:\n%s", m.View())
	}
	m.orgSpaceUnits = "5"
	m.form.State = huh.StateCompleted
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if m.orgEditorMode != orgEditorModeSpacesList {
		t.Fatalf("Expected return to spaces list, got %v (err=%q)", m.orgEditorMode, m.orgErr)
	}
	if m.draftOrg.Spaces[1].GetLayout() != pb.Layout_LOOSE || m.draftOrg.Spaces[1].GetUnits() != 5 {
		t.Errorf("Expected Shelf B units=5 and layout=LOOSE preserved, got %+v", m.draftOrg.Spaces[1])
	}

	// Add a new space -> LOOSE must NOT be offered for new spaces
	m, _ = pressRunes(m, "a")
	if m.orgEditorMode != orgEditorModeSpaceEdit {
		t.Fatalf("Expected orgEditorModeSpaceEdit on 'a', got %v", m.orgEditorMode)
	}
	if strings.Contains(m.View(), "LOOSE") {
		t.Errorf("Expected LOOSE NOT offered for new space, got:\n%s", m.View())
	}
	m.orgSpaceName = "Shelf D"
	m.orgSpaceUnits = "3"
	m.orgSpaceWidth = "11.5"
	m.orgSpaceLayout = "TIGHT"
	m.form.State = huh.StateCompleted
	nm, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if len(m.draftOrg.Spaces) != 4 {
		t.Fatalf("Expected 4 spaces after add, got %d", len(m.draftOrg.Spaces))
	}

	// Reorder with 'u' (move Shelf D up to index 2) and shift+up (to index 1)
	m.orgEditorCursor = 3
	m, _ = pressRunes(m, "u")
	if m.draftOrg.Spaces[2].GetName() != "Shelf D" || m.orgEditorCursor != 2 {
		t.Errorf("Expected Shelf D moved to index 2, got %q (cursor=%d)", m.draftOrg.Spaces[2].GetName(), m.orgEditorCursor)
	}
	m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyShiftUp})
	if m.draftOrg.Spaces[1].GetName() != "Shelf D" || m.orgEditorCursor != 1 {
		t.Errorf("Expected Shelf D moved to index 1 via Shift+Up, got %q (cursor=%d)", m.draftOrg.Spaces[1].GetName(), m.orgEditorCursor)
	}

	// Reorder down with 'd' and shift+down
	m, _ = pressRunes(m, "d")
	if m.draftOrg.Spaces[2].GetName() != "Shelf D" || m.orgEditorCursor != 2 {
		t.Errorf("Expected Shelf D moved to index 2 via 'd', got %q", m.draftOrg.Spaces[2].GetName())
	}
	m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyShiftDown})
	if m.draftOrg.Spaces[3].GetName() != "Shelf D" || m.orgEditorCursor != 3 {
		t.Errorf("Expected Shelf D moved to index 3 via Shift+Down, got %q", m.draftOrg.Spaces[3].GetName())
	}

	// Verify sequential Space.Index values (0..3)
	for i, sp := range m.draftOrg.Spaces {
		if sp.GetIndex() != int32(i) {
			t.Errorf("Expected space[%d].Index=%d, got %d", i, i, sp.GetIndex())
		}
	}

	// Remove Shelf D with 'x'
	m, _ = pressRunes(m, "x")
	if len(m.draftOrg.Spaces) != 3 {
		t.Fatalf("Expected 3 spaces after remove, got %d", len(m.draftOrg.Spaces))
	}
	for i, sp := range m.draftOrg.Spaces {
		if sp.GetIndex() != int32(i) {
			t.Errorf("Expected re-indexed space[%d].Index=%d, got %d", i, i, sp.GetIndex())
		}
	}
}

func TestOrgConfig_FoldersAddEditReorderRemoveAndSequentialIndex(t *testing.T) {
	var calledConfig *pb.GramophileConfig
	client := &mockOrgClient{
		setConfigFunc: func(req *pb.SetConfigRequest) (*pb.SetConfigResponse, error) {
			calledConfig = req.GetConfig()
			return &pb.SetConfigResponse{}, nil
		},
	}
	m := InitialModel(client, client, client)
	m.user = richTestUser()
	m, _ = openOrgEditor(m, "Main Kallax")

	m, _ = selectHubItem(m, "Folders")
	if m.orgEditorMode != orgEditorModeFoldersList {
		t.Fatalf("Expected orgEditorModeFoldersList, got %v", m.orgEditorMode)
	}

	// Add CDs folder (id 40) with ADDITION_DATE sort
	m, _ = pressRunes(m, "a")
	if m.orgEditorMode != orgEditorModeFolderEdit {
		t.Fatalf("Expected orgEditorModeFolderEdit, got %v (err=%q)", m.orgEditorMode, m.orgErr)
	}
	m.orgFolderID = "40"
	m.orgFolderSort = "ADDITION_DATE"
	m.form.State = huh.StateCompleted
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if len(m.draftOrg.Foldersets) != 3 {
		t.Fatalf("Expected 3 foldersets, got %d (err=%q)", len(m.draftOrg.Foldersets), m.orgErr)
	}

	// Edit Box Sets (index 1) sort to LABEL_CATNO
	m.orgEditorCursor = 1
	m, _ = pressEnter(m)
	m.orgFolderSort = "LABEL_CATNO"
	m.form.State = huh.StateCompleted
	nm, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if m.draftOrg.Foldersets[1].GetSort() != pb.Sort_LABEL_CATNO {
		t.Errorf("Expected LABEL_CATNO, got %v", m.draftOrg.Foldersets[1].GetSort())
	}

	// Move CDs (index 2) to index 0
	m.orgEditorCursor = 2
	m, _ = pressRunes(m, "u")
	m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyShiftUp})
	if m.draftOrg.Foldersets[0].GetFolder() != 40 {
		t.Fatalf("Expected CDs (40) moved to index 0, got %+v", m.draftOrg.Foldersets)
	}

	// Remove Box Sets (now index 2)
	m.orgEditorCursor = 2
	m, _ = pressRunes(m, "x")
	if len(m.draftOrg.Foldersets) != 2 {
		t.Fatalf("Expected 2 foldersets after remove, got %d", len(m.draftOrg.Foldersets))
	}

	// Back to hub & save -> verify sequential Index 0..N-1
	m, _ = pressEsc(m)
	if m.orgEditorMode != orgEditorModeHub {
		t.Fatalf("Expected hub after Esc from folders list, got %v", m.orgEditorMode)
	}
	m, cmd := selectHubItem(m, "Save Organisation")
	if cmd == nil {
		t.Fatalf("Expected save command, got nil (err=%q)", m.orgErr)
	}
	nm, _ = m.Update(cmd())
	m = nm.(Model)

	saved := calledConfig.GetOrganisationConfig().GetOrganisations()[0]
	if len(saved.GetFoldersets()) != 2 {
		t.Fatalf("Expected 2 saved foldersets, got %d", len(saved.GetFoldersets()))
	}
	if saved.GetFoldersets()[0].GetFolder() != 40 || saved.GetFoldersets()[0].GetIndex() != 0 || saved.GetFoldersets()[0].GetSort() != pb.Sort_ADDITION_DATE {
		t.Errorf("Unexpected folderset[0]: %+v", saved.GetFoldersets()[0])
	}
	if saved.GetFoldersets()[1].GetFolder() != 10 || saved.GetFoldersets()[1].GetIndex() != 1 || saved.GetFoldersets()[1].GetSort() != pb.Sort_ARTIST_YEAR {
		t.Errorf("Unexpected folderset[1]: %+v", saved.GetFoldersets()[1])
	}
}

func TestOrgConfig_FoldersAddWithEmptyDiscogsFoldersShowsInlineError(t *testing.T) {
	m := InitialModel(&mockOrgClient{}, &mockOrgClient{}, &mockOrgClient{})
	m.user = &pb.StoredUser{Folders: nil, Config: &pb.GramophileConfig{}}
	m, _ = openOrgEditor(m, "")
	m, _ = selectHubItem(m, "Folders")
	m, _ = pressRunes(m, "a")
	if m.orgEditorMode != orgEditorModeFoldersList {
		t.Errorf("Expected to remain in orgEditorModeFoldersList when no Discogs folders exist, got %v", m.orgEditorMode)
	}
	if m.orgErr == "" {
		t.Errorf("Expected inline error when no Discogs folders exist")
	}
}

func TestOrgConfig_RulesAndArtistWeights(t *testing.T) {
	m := InitialModel(&mockOrgClient{}, &mockOrgClient{}, &mockOrgClient{})
	m.user = richTestUser()
	m, _ = openOrgEditor(m, "Main Kallax")

	// Edit Rules: change Density to DISKS, MissingWidth to IGNORE, keep Grouping_GROUP, change Spill LookAhead to 5
	m, _ = selectHubItem(m, "Rules")
	if m.orgEditorMode != orgEditorModeRules {
		t.Fatalf("Expected orgEditorModeRules, got %v", m.orgEditorMode)
	}
	m.orgRulesDensity = "DISKS"
	m.orgRulesMissingWidth = "MISSING_WIDTH_IGNORE"
	m.orgRulesGroupingType = "GROUPING_GROUP"
	m.orgRulesSpillType = "SPILL_BREAK_ORDERING"
	m.orgRulesSpillLookAhead = "5"
	m.form.State = huh.StateCompleted
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if m.orgEditorMode != orgEditorModeHub {
		t.Fatalf("Expected hub, got %v (err=%q)", m.orgEditorMode, m.orgErr)
	}
	if m.draftOrg.GetDensity() != pb.Density_DISKS || m.draftOrg.GetSpill().GetLookAhead() != 5 {
		t.Errorf("Unexpected rules after update: density=%v spill=%+v", m.draftOrg.GetDensity(), m.draftOrg.GetSpill())
	}
	// ArtistWeights MUST be preserved when updating Grouping.Type
	if len(m.draftOrg.GetGrouping().GetArtistWeights()) != 2 {
		t.Fatalf("Expected existing 2 artist weights preserved, got %+v", m.draftOrg.GetGrouping())
	}

	// Setting SPILL_NO_SPILL with blank LookAhead clears Spill to nil
	m, _ = selectHubItem(m, "Rules")
	m.orgRulesSpillType = "SPILL_NO_SPILL"
	m.orgRulesSpillLookAhead = ""
	m.form.State = huh.StateCompleted
	nm, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if m.draftOrg.GetSpill() != nil {
		t.Errorf("Expected Spill=nil when SPILL_NO_SPILL and blank lookahead, got %+v", m.draftOrg.GetSpill())
	}

	// Artist Weights: add, edit, remove
	m, _ = selectHubItem(m, "Artist Weights")
	if m.orgEditorMode != orgEditorModeArtistWeightsList {
		t.Fatalf("Expected orgEditorModeArtistWeightsList, got %v", m.orgEditorMode)
	}
	m, _ = pressRunes(m, "a")
	m.orgWeightArtistID = "123"
	m.orgWeightValue = "2.5"
	m.form.State = huh.StateCompleted
	nm, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if len(m.draftOrg.GetGrouping().GetArtistWeights()) != 3 {
		t.Fatalf("Expected 3 artist weights after add, got %d (err=%q)", len(m.draftOrg.GetGrouping().GetArtistWeights()), m.orgErr)
	}

	// Edit newly added weight (index 2)
	m.orgEditorCursor = 2
	m, _ = pressEnter(m)
	m.orgWeightValue = "0"
	m.form.State = huh.StateCompleted
	nm, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)
	if m.draftOrg.GetGrouping().GetArtistWeights()[2].GetWeight() != 0 {
		t.Errorf("Expected weight=0 allowed, got %+v", m.draftOrg.GetGrouping().GetArtistWeights()[2])
	}

	// Remove index 2
	m.orgEditorCursor = 2
	m, _ = pressRunes(m, "x")
	if len(m.draftOrg.GetGrouping().GetArtistWeights()) != 2 {
		t.Fatalf("Expected 2 artist weights after remove, got %d", len(m.draftOrg.GetGrouping().GetArtistWeights()))
	}
}

func TestOrgConfig_RenameInPlaceWithoutDuplicate(t *testing.T) {
	var calledConfig *pb.GramophileConfig
	client := &mockOrgClient{
		setConfigFunc: func(req *pb.SetConfigRequest) (*pb.SetConfigResponse, error) {
			calledConfig = req.GetConfig()
			return &pb.SetConfigResponse{}, nil
		},
	}

	m := InitialModel(client, client, client)
	m.user = richTestUser()
	m, _ = openOrgEditor(m, "Main Kallax")

	m, _ = selectHubItem(m, "General")
	m.orgGeneralName = "Renamed Kallax"
	m.form.State = huh.StateCompleted
	nm, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = nm.(Model)

	m, cmd := selectHubItem(m, "Save Organisation")
	if cmd == nil {
		t.Fatalf("Expected save command, got nil (err=%q)", m.orgErr)
	}
	nm, _ = m.Update(cmd())
	m = nm.(Model)

	orgs := calledConfig.GetOrganisationConfig().GetOrganisations()
	if len(orgs) != 2 {
		t.Fatalf("Expected 2 orgs (no duplicate on rename), got %d", len(orgs))
	}
	if orgs[0].GetName() != "Renamed Kallax" || orgs[1].GetName() != "Singles Box" {
		t.Errorf("Expected in-place rename at index 0, got [%q, %q]", orgs[0].GetName(), orgs[1].GetName())
	}
}

func TestOrgConfig_ValidationRejectionsPreserveDraft(t *testing.T) {
	baseValidDraft := func() *pb.Organisation {
		return &pb.Organisation{
			Name:                 "New Org",
			Density:              pb.Density_COUNT,
			MissingWidthHandling: pb.MissingWidthHandling_MISSING_WIDTH_IGNORE,
			Spaces:               []*pb.Space{{Name: "Shelf 1", Index: 0, Units: 2, Width: 12.0, Layout: pb.Layout_TIGHT}},
			Foldersets:           []*pb.FolderSet{{Name: "CDs", Index: 0, Folder: 40, Sort: pb.Sort_ARTIST_YEAR}},
		}
	}

	cases := []struct {
		name     string
		setup    func(*Model)
		wantErr  string
	}{
		{
			name: "user nil",
			setup: func(m *Model) {
				m.user = nil
			},
			wantErr: "profile",
		},
		{
			name: "empty org name",
			setup: func(m *Model) {
				m.draftOrg.Name = "   "
			},
			wantErr: "name",
		},
		{
			name: "duplicate org name on create",
			setup: func(m *Model) {
				m.draftOrg.Name = "Main Kallax"
			},
			wantErr: "already exists",
		},
		{
			name: "duplicate org name on rename",
			setup: func(m *Model) {
				m.editingOrgName = "Main Kallax"
				m.draftOrg.Name = "Singles Box"
			},
			wantErr: "already exists",
		},
		{
			name: "zero spaces",
			setup: func(m *Model) {
				m.draftOrg.Spaces = nil
			},
			wantErr: "space",
		},
		{
			name: "blank space name",
			setup: func(m *Model) {
				m.draftOrg.Spaces[0].Name = "  "
			},
			wantErr: "space name",
		},
		{
			name: "duplicate space name",
			setup: func(m *Model) {
				m.draftOrg.Spaces = append(m.draftOrg.Spaces, &pb.Space{Name: "Shelf 1", Units: 1, Width: 10})
			},
			wantErr: "duplicate space",
		},
		{
			name: "invalid units",
			setup: func(m *Model) {
				m.draftOrg.Spaces[0].Units = 0
			},
			wantErr: "units",
		},
		{
			name: "invalid width",
			setup: func(m *Model) {
				m.draftOrg.Spaces[0].Width = -5
			},
			wantErr: "width",
		},
		{
			name: "zero folders",
			setup: func(m *Model) {
				m.draftOrg.Foldersets = nil
			},
			wantErr: "folder",
		},
		{
			name: "duplicate folder within org",
			setup: func(m *Model) {
				m.draftOrg.Foldersets = append(m.draftOrg.Foldersets, &pb.FolderSet{Name: "CDs", Folder: 40})
			},
			wantErr: "duplicate folder",
		},
		{
			name: "folder mapped to sibling org",
			setup: func(m *Model) {
				m.draftOrg.Foldersets[0].Folder = 20 // Singles Box
			},
			wantErr: "Singles Box",
		},
		{
			name: "nonexistent Discogs folder",
			setup: func(m *Model) {
				m.draftOrg.Foldersets[0].Folder = 9999
			},
			wantErr: "does not exist",
		},
		{
			name: "invalid spill lookahead 0",
			setup: func(m *Model) {
				m.draftOrg.Spill = &pb.Spill{Type: pb.GroupSpill_SPILL_BREAK_ORDERING, LookAhead: 0}
			},
			wantErr: "look-ahead",
		},
		{
			name: "invalid spill lookahead -2",
			setup: func(m *Model) {
				m.draftOrg.Spill = &pb.Spill{Type: pb.GroupSpill_SPILL_BREAK_ORDERING, LookAhead: -2}
			},
			wantErr: "look-ahead",
		},
		{
			name: "invalid artist weight id",
			setup: func(m *Model) {
				m.draftOrg.Grouping = &pb.Grouping{
					Type:          pb.GroupingType_GROUPING_GROUP,
					ArtistWeights: []*pb.ArtistWeight{{ArtistId: 0, Weight: 1}},
				}
			},
			wantErr: "artist",
		},
		{
			name: "invalid artist weight negative",
			setup: func(m *Model) {
				m.draftOrg.Grouping = &pb.Grouping{
					Type:          pb.GroupingType_GROUPING_GROUP,
					ArtistWeights: []*pb.ArtistWeight{{ArtistId: 12, Weight: -0.5}},
				}
			},
			wantErr: "weight",
		},
		{
			name: "WIDTH density without width mandate",
			setup: func(m *Model) {
				m.user.Config.WidthConfig = &pb.WidthConfig{Enabled: pb.Enabled_ENABLED_DISABLED}
				m.draftOrg.Density = pb.Density_WIDTH
			},
			wantErr: "width mandate",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			client := &mockOrgClient{
				setConfigFunc: func(req *pb.SetConfigRequest) (*pb.SetConfigResponse, error) {
					called = true
					return &pb.SetConfigResponse{}, nil
				},
			}
			m := InitialModel(client, client, client)
			m.state = StateOrgConfig
			m.user = richTestUser()
			m.draftOrg = baseValidDraft()
			m.orgEditorMode = orgEditorModeHub
			tc.setup(&m)

			draftBefore := proto.Clone(m.draftOrg).(*pb.Organisation)
			m, cmd := selectHubItem(m, "Save Organisation")
			if called || cmd != nil {
				t.Fatalf("Expected SetConfig NOT called, called=%v cmd=%v", called, cmd)
			}
			if m.state != StateOrgConfig {
				t.Errorf("Expected to remain in StateOrgConfig, got %v", m.state)
			}
			if !strings.Contains(strings.ToLower(m.orgErr), strings.ToLower(tc.wantErr)) {
				t.Errorf("Expected inline error containing %q, got %q", tc.wantErr, m.orgErr)
			}
			if !proto.Equal(m.draftOrg, draftBefore) {
				t.Errorf("Expected draftOrg intact after validation error")
			}
			if !strings.Contains(m.View(), m.orgErr) {
				t.Errorf("Expected error rendered in View")
			}
		})
	}
}

func TestOrgConfig_SetConfigFailureDoesNotMutateUserConfig(t *testing.T) {
	client := &mockOrgClient{
		setConfigFunc: func(req *pb.SetConfigRequest) (*pb.SetConfigResponse, error) {
			return nil, fmt.Errorf("server unavailable")
		},
	}
	m := InitialModel(client, client, client)
	m.user = richTestUser()
	original := proto.Clone(m.user.GetConfig()).(*pb.GramophileConfig)

	m, _ = openOrgEditor(m, "Main Kallax")
	m.draftOrg.AutoArtistTranslate = false

	m, cmd := selectHubItem(m, "Save Organisation")
	if cmd == nil {
		t.Fatalf("Expected save command")
	}
	nm, _ := m.Update(cmd())
	m = nm.(Model)

	if m.state != StateOrgConfig {
		t.Errorf("Expected to remain in StateOrgConfig on error, got %v", m.state)
	}
	if m.pendingConfig != nil {
		t.Errorf("Expected pendingConfig cleared on error")
	}
	if m.draftOrg == nil || m.draftOrg.GetAutoArtistTranslate() {
		t.Errorf("Expected draftOrg edit preserved for retry")
	}
	if !proto.Equal(m.user.GetConfig(), original) {
		t.Errorf("Expected m.user.Config untouched on SetConfig failure")
	}
	if !strings.Contains(m.View(), "server unavailable") {
		t.Errorf("Expected inline error in View, got:\n%s", m.View())
	}
}

func TestOrgConfig_DeletionWorkflowAndLastOrgMessage(t *testing.T) {
	var calledConfig *pb.GramophileConfig
	client := &mockOrgClient{
		setConfigFunc: func(req *pb.SetConfigRequest) (*pb.SetConfigResponse, error) {
			calledConfig = req.GetConfig()
			return &pb.SetConfigResponse{}, nil
		},
	}

	m := InitialModel(client, client, client)
	m.user = richTestUser()
	m, _ = openOrgEditor(m, "Main Kallax")

	// Open delete confirmation
	m, _ = selectHubItem(m, "Delete Organisation")
	if m.orgEditorMode != orgEditorModeDeleteConfirm {
		t.Fatalf("Expected orgEditorModeDeleteConfirm, got %v", m.orgEditorMode)
	}

	// Empty confirmation blocked
	m, cmd := pressEnter(m)
	if cmd != nil || m.orgErr == "" || m.orgEditorMode != orgEditorModeDeleteConfirm {
		t.Errorf("Expected empty confirmation blocked, cmd=%v err=%q mode=%v", cmd, m.orgErr, m.orgEditorMode)
	}

	// Mismatched confirmation blocked
	m.orgDeleteInput.SetValue("main kallax") // wrong case
	m, cmd = pressEnter(m)
	if cmd != nil || m.orgErr == "" || m.orgEditorMode != orgEditorModeDeleteConfirm {
		t.Errorf("Expected case-mismatched confirmation blocked, cmd=%v err=%q mode=%v", cmd, m.orgErr, m.orgEditorMode)
	}

	// Esc cancels back to hub without modifying config
	m, _ = pressEsc(m)
	if m.orgEditorMode != orgEditorModeHub {
		t.Fatalf("Expected Esc to return to hub, got %v", m.orgEditorMode)
	}
	if len(m.user.GetConfig().GetOrganisationConfig().GetOrganisations()) != 2 {
		t.Fatalf("Expected orgs untouched after cancel")
	}

	// Re-open delete and confirm exact name
	m, _ = selectHubItem(m, "Delete Organisation")
	m.orgDeleteInput.SetValue("Main Kallax")
	m, cmd = pressEnter(m)
	if cmd == nil {
		t.Fatalf("Expected SetConfig command on exact name delete confirmation")
	}
	nm, _ := m.Update(cmd())
	m = nm.(Model)
	if m.state != StateMainApp {
		t.Fatalf("Expected StateMainApp after delete, got %v", m.state)
	}
	if len(calledConfig.GetOrganisationConfig().GetOrganisations()) != 1 || calledConfig.GetOrganisationConfig().GetOrganisations()[0].GetName() != "Singles Box" {
		t.Fatalf("Expected only Singles Box to remain, got %+v", calledConfig.GetOrganisationConfig().GetOrganisations())
	}
	if len(calledConfig.GetOrganisationConfig().GetArtistTranslation()) != 1 {
		t.Errorf("Expected global artist_translation preserved on delete")
	}

	// Delete last remaining org
	m, _ = openOrgEditor(m, "Singles Box")
	m, _ = selectHubItem(m, "Delete Organisation")
	m.orgDeleteInput.SetValue("Singles Box")
	m, cmd = pressEnter(m)
	if cmd == nil {
		t.Fatalf("Expected SetConfig command when deleting last org")
	}
	nm, _ = m.Update(cmd())
	m = nm.(Model)
	if len(m.user.GetConfig().GetOrganisationConfig().GetOrganisations()) != 0 {
		t.Fatalf("Expected 0 orgs after deleting last org")
	}

	// Subsequent 'org' command displays helpful empty-org message
	m, orgCmd := sendCommandString(m, "org")
	if orgCmd != nil || m.state != StateMainApp {
		t.Fatalf("Expected 'org' with 0 orgs to remain in StateMainApp")
	}
	wantMsg := "No organisations configured. Run 'configure' to create one."
	if m.inlineErrMsg != wantMsg {
		t.Errorf("Expected %q, got %q", wantMsg, m.inlineErrMsg)
	}
}

func TestOrgConfig_ViewportPaginationForLongLists(t *testing.T) {
	m := InitialModel(&mockOrgClient{}, &mockOrgClient{}, &mockOrgClient{})
	m.user = &pb.StoredUser{Config: &pb.GramophileConfig{}}
	m.state = StateOrgConfig
	m.orgEditorMode = orgEditorModeSpacesList
	m.orgEditorWidth = 50
	m.orgEditorHeight = 16
	longName := strings.Repeat("VeryLongShelfName", 6)
	var spaces []*pb.Space
	for i := 0; i < 20; i++ {
		spaces = append(spaces, &pb.Space{Name: fmt.Sprintf("%s-%02d", longName, i), Index: int32(i), Units: 1, Width: 10})
	}
	m.draftOrg = &pb.Organisation{Name: longName, Spaces: spaces}

	view := m.View()
	if !strings.Contains(view, "[Showing ") {
		t.Errorf("Expected pagination indicator for 20 spaces in short viewport, got:\n%s", view)
	}

	// Move cursor to bottom and verify scrolling reveals the last item
	for i := 0; i < 19; i++ {
		m, _ = pressKey(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	scrolledView := m.View()
	if !strings.Contains(scrolledView, "-19") {
		t.Errorf("Expected scrolled view to show last space '-19', got:\n%s", scrolledView)
	}
}

func TestReturningUserStartup_LoadsUserProfile(t *testing.T) {
	var seenAuthToken string
	client := &mockOrgClient{
		mockClient: mockClient{
			getUserCtxFunc: func(ctx context.Context) (*pb.GetUserResponse, error) {
				if md, ok := metadata.FromOutgoingContext(ctx); ok {
					vals := md.Get("auth-token")
					if len(vals) > 0 {
						seenAuthToken = vals[0]
					}
				}
				return &pb.GetUserResponse{
					User: &pb.StoredUser{
						User:  &pbd.User{Username: "returninguser"},
						State: pb.StoredUser_USER_STATE_LIVE,
						Folders: []*pbd.Folder{
							{Name: "12 Inches", Id: 10},
							{Name: "7 Inches", Id: 20},
						},
						Config: &pb.GramophileConfig{
							Basis: pb.Basis_GRAMOPHILE,
							OrganisationConfig: &pb.OrganisationConfig{
								Organisations: []*pb.Organisation{
									{Name: "Main Kallax"},
								},
							},
						},
					},
				}, nil
			},
		},
	}

	m := InitialModel(client, client, client)
	m.cacheManager = NewCacheManager(filepath.Join(t.TempDir(), "cache.pb"))
	m.tokenLoader = func() (string, error) {
		return "returning-auth-token", nil
	}

	newModel, cmd := m.Update(m.Init()())
	m = newModel.(Model)
	if m.state != StateMainApp {
		t.Fatalf("Expected StateMainApp on returning-user startup, got %v", m.state)
	}
	if cmd == nil {
		t.Fatalf("Expected startup command to fetch user profile")
	}

	newModel, _ = m.Update(cmd())
	m = newModel.(Model)

	if seenAuthToken != "returning-auth-token" {
		t.Errorf("Expected auth-token metadata 'returning-auth-token', got %q", seenAuthToken)
	}
	if m.user == nil {
		t.Fatalf("Expected m.user to be populated after startup GetUser")
	}
	if m.userLoading {
		t.Errorf("Expected m.userLoading to be false after user fetch completes")
	}

	// 1. configure -> StateConfigSelect should list Main Kallax
	m, _ = sendCommandString(m, "configure")
	if m.state != StateConfigSelect {
		t.Fatalf("Expected StateConfigSelect on 'configure', got %v", m.state)
	}
	if !strings.Contains(m.View(), "Main Kallax") {
		t.Errorf("Expected StateConfigSelect view to list 'Main Kallax', got:\n%s", m.View())
	}
	m, _ = pressEsc(m)

	// 2. configure org -> hub -> Folders -> Add shows Discogs folders
	m, _ = sendCommandString(m, "configure org")
	if m.state != StateOrgConfig || m.draftOrg == nil {
		t.Fatalf("Expected StateOrgConfig with draftOrg, got state=%v draftOrg=%v", m.state, m.draftOrg)
	}
	m, _ = selectHubItem(m, "Folders")
	m, _ = pressRunes(m, "a")
	view := m.View()
	if !strings.Contains(view, "12 Inches") || !strings.Contains(view, "7 Inches") {
		t.Errorf("Expected folder edit view to show Discogs folders '12 Inches' and '7 Inches', got:\n%s", view)
	}
	m, _ = pressEsc(m) // back to folders list
	m, _ = pressEsc(m) // back to hub
	m, _ = pressEsc(m) // back to main

	// 3. org (no args) -> defaults to Main Kallax
	m, orgCmd := sendCommandString(m, "org")
	if m.state != StateOrgView {
		t.Fatalf("Expected StateOrgView on 'org', got %v (inlineErr=%q)", m.state, m.inlineErrMsg)
	}
	if m.activeOrgName != "Main Kallax" {
		t.Errorf("Expected activeOrgName 'Main Kallax', got %q", m.activeOrgName)
	}
	if orgCmd == nil {
		t.Errorf("Expected fetchOrgCmd to be returned for 'org'")
	}
}

func TestConfigGuard_DeferredUntilUserLoaded(t *testing.T) {
	loadedUser := &pb.StoredUser{
		Folders: []*pbd.Folder{
			{Name: "12 Inches", Id: 10},
		},
		Config: &pb.GramophileConfig{
			OrganisationConfig: &pb.OrganisationConfig{
				Organisations: []*pb.Organisation{
					{Name: "Main Kallax"},
				},
			},
		},
	}

	t.Run("in-flight startup fetch", func(t *testing.T) {
		getUserCalls := 0
		client := &mockOrgClient{
			mockClient: mockClient{
				getUserFunc: func() (*pb.GetUserResponse, error) {
					getUserCalls++
					return &pb.GetUserResponse{User: loadedUser}, nil
				},
			},
		}
		m := InitialModel(client, client, client)
		m.state = StateMainApp
		m.user = nil
		m.userLoading = true

		m, cmd := sendCommandString(m, "configure")
		if m.state != StateConfigSelect {
			t.Fatalf("Expected StateConfigSelect, got %v", m.state)
		}
		if m.form != nil {
			t.Errorf("Expected m.form to be nil while user is still loading")
		}
		if cmd != nil {
			t.Errorf("Expected nil cmd to avoid duplicate GetUser RPC while fetch is in flight")
		}
		if getUserCalls != 0 {
			t.Errorf("Expected 0 duplicate GetUser calls, got %d", getUserCalls)
		}
		if !strings.Contains(m.View(), "Loading configuration options...") {
			t.Errorf("Expected loading message in View, got:\n%s", m.View())
		}

		newModel, _ := m.Update(userFetchedMsg{user: loadedUser})
		m = newModel.(Model)
		if m.user == nil {
			t.Fatalf("Expected m.user to be populated")
		}
		if m.form == nil {
			t.Fatalf("Expected m.form to be initialized after userFetchedMsg")
		}
		if !strings.Contains(m.View(), "Main Kallax") {
			t.Errorf("Expected StateConfigSelect view to list 'Main Kallax' after load, got:\n%s", m.View())
		}
	})

	t.Run("not yet loading triggers fresh GetUser fetch", func(t *testing.T) {
		client := &mockOrgClient{
			mockClient: mockClient{
				getUserFunc: func() (*pb.GetUserResponse, error) {
					return &pb.GetUserResponse{User: loadedUser}, nil
				},
			},
		}
		m := InitialModel(client, client, client)
		m.state = StateMainApp
		m.user = nil
		m.userLoading = false

		m, cmd := sendCommandString(m, "configure org")
		if m.state != StateOrgConfig {
			t.Fatalf("Expected StateOrgConfig, got %v", m.state)
		}
		if m.draftOrg != nil {
			t.Errorf("Expected m.draftOrg to be nil before user is loaded")
		}
		if cmd == nil {
			t.Fatalf("Expected fetchUserCmd when user is nil and not yet loading")
		}

		newModel, _ := m.Update(cmd())
		m = newModel.(Model)
		if m.user == nil {
			t.Fatalf("Expected m.user to be populated")
		}
		if m.draftOrg == nil || m.orgEditorMode != orgEditorModeHub {
			t.Fatalf("Expected draftOrg hub initialized once user loads")
		}
		m, _ = selectHubItem(m, "Folders")
		m, _ = pressRunes(m, "a")
		if !strings.Contains(m.View(), "12 Inches") {
			t.Errorf("Expected Discogs folder '12 Inches' in folder edit view, got:\n%s", m.View())
		}
	})

	t.Run("GetUser failure surfaces error and allows Esc", func(t *testing.T) {
		client := &mockOrgClient{}
		m := InitialModel(client, client, client)
		m.state = StateMainApp
		m.user = nil
		m.userLoading = true

		m, _ = sendCommandString(m, "configure")
		newModel, _ := m.Update(userFetchedMsg{err: fmt.Errorf("unavailable")})
		m = newModel.(Model)

		if m.form != nil {
			t.Errorf("Expected m.form to remain nil on user fetch error")
		}
		if m.orgErr == "" {
			t.Errorf("Expected m.orgErr to be populated on user fetch error")
		}
		if !strings.Contains(m.View(), "unavailable") {
			t.Errorf("Expected view to display error 'unavailable', got:\n%s", m.View())
		}

		m, _ = pressEsc(m)
		if m.state != StateMainApp {
			t.Errorf("Expected Esc to return cleanly to StateMainApp, got %v", m.state)
		}

		// Also verify Esc when m.draftOrg == nil in StateOrgConfig
		m.user = nil
		m.userLoading = true
		m, _ = sendCommandString(m, "configure org")
		newModel, _ = m.Update(userFetchedMsg{err: fmt.Errorf("unavailable")})
		m = newModel.(Model)
		if m.draftOrg != nil || !strings.Contains(m.View(), "unavailable") {
			t.Errorf("Expected error in StateOrgConfig with nil draftOrg, got orgErr=%q view=%s", m.orgErr, m.View())
		}
		m, _ = pressEsc(m)
		if m.state != StateMainApp {
			t.Errorf("Expected Esc in StateOrgConfig with nil draftOrg to return to StateMainApp, got %v", m.state)
		}
	})
}

func TestOrgConfigSubmissionBlockedWhenUserNil(t *testing.T) {
	setConfigCalled := false
	client := &mockOrgClient{
		setConfigFunc: func(req *pb.SetConfigRequest) (*pb.SetConfigResponse, error) {
			setConfigCalled = true
			return &pb.SetConfigResponse{}, nil
		},
	}

	m := InitialModel(client, client, client)
	m.user = &pb.StoredUser{
		Folders: []*pbd.Folder{{Name: "Inbox", Id: 123}},
	}
	m, _ = openOrgEditor(m, "")
	m.draftOrg.Name = "My Test Org"
	m.draftOrg.Spaces = []*pb.Space{{Name: "Main Shelf", Units: 2, Width: 12.5}}
	m.draftOrg.Foldersets = []*pb.FolderSet{{Name: "Inbox", Folder: 123, Sort: pb.Sort_RELEASE_YEAR}}
	m.user = nil

	m, cmd := selectHubItem(m, "Save Organisation")

	if setConfigCalled || cmd != nil {
		t.Errorf("Expected SetConfig NOT to be called when m.user is nil (setConfigCalled=%v, cmd=%v)", setConfigCalled, cmd)
	}
	if m.state != StateOrgConfig {
		t.Errorf("Expected state to remain StateOrgConfig, got %v", m.state)
	}
	if m.orgErr == "" {
		t.Errorf("Expected m.orgErr to be non-empty")
	}
	if !strings.Contains(m.View(), m.orgErr) {
		t.Errorf("Expected view to contain error %q, got:\n%s", m.orgErr, m.View())
	}
}
