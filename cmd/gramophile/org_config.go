package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/brotherlogic/gramophile/gramclient"
	pb "github.com/brotherlogic/gramophile/proto"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"google.golang.org/protobuf/proto"
)

type orgEditorMode int

const (
	orgEditorModeHub orgEditorMode = iota
	orgEditorModeGeneral
	orgEditorModeSpacesList
	orgEditorModeSpaceEdit
	orgEditorModeFoldersList
	orgEditorModeFolderEdit
	orgEditorModeRules
	orgEditorModeArtistWeightsList
	orgEditorModeArtistWeightEdit
	orgEditorModeDeleteConfirm
)

type hubItemID int

const (
	hubItemGeneral hubItemID = iota
	hubItemSpaces
	hubItemFolders
	hubItemRules
	hubItemArtistWeights
	hubItemSave
	hubItemDelete
	hubItemCancel
)

type hubMenuItem struct {
	id      hubItemID
	label   string
	summary string
}

func (m *Model) isEditingExistingOrg() bool {
	return m.editingOrgName != "" && m.findExistingOrg(m.editingOrgName) != nil
}

func (m *Model) initOrgEditor() {
	if m.editingOrgName != "" {
		if existing := m.findExistingOrg(m.editingOrgName); existing != nil {
			m.draftOrg = proto.Clone(existing).(*pb.Organisation)
		} else {
			m.draftOrg = &pb.Organisation{
				Name:                 m.editingOrgName,
				Density:              pb.Density_COUNT,
				MissingWidthHandling: pb.MissingWidthHandling_MISSING_WIDTH_IGNORE,
			}
			m.editingOrgName = ""
		}
	} else {
		m.draftOrg = &pb.Organisation{
			Density:              pb.Density_COUNT,
			MissingWidthHandling: pb.MissingWidthHandling_MISSING_WIDTH_IGNORE,
		}
	}

	di := textinput.New()
	di.Placeholder = "Type exact organisation name to confirm"
	di.CharLimit = 256
	di.Width = 50
	m.orgDeleteInput = di

	m.orgEditorMode = orgEditorModeHub
	m.orgEditorCursor = 0
	m.orgEditorListOffset = 0
	m.orgEditorEditIndex = -1
	m.form = nil
	m.pendingConfig = nil
	m.orgEditorSaving = false
	m.orgErr = ""
}

func (m Model) hubItems() []hubMenuItem {
	name := "(unnamed)"
	if m.draftOrg != nil && strings.TrimSpace(m.draftOrg.GetName()) != "" {
		name = m.draftOrg.GetName()
	}
	useStr := pb.OrganisationUse_ORG_USE_UNKNOWN.String()
	autoTrans := false
	spaceCount := 0
	folderCount := 0
	densityStr := pb.Density_COUNT.String()
	missingStr := pb.MissingWidthHandling_MISSING_WIDTH_IGNORE.String()
	groupStr := pb.GroupingType_GROUPING_NO_GROUPING.String()
	spillStr := pb.GroupSpill_SPILL_NO_SPILL.String()
	weightCount := 0

	if m.draftOrg != nil {
		useStr = m.draftOrg.GetUse().String()
		autoTrans = m.draftOrg.GetAutoArtistTranslate()
		spaceCount = len(m.draftOrg.GetSpaces())
		folderCount = len(m.draftOrg.GetFoldersets())
		densityStr = m.draftOrg.GetDensity().String()
		missingStr = m.draftOrg.GetMissingWidthHandling().String()
		if m.draftOrg.GetGrouping() != nil {
			groupStr = m.draftOrg.GetGrouping().GetType().String()
			weightCount = len(m.draftOrg.GetGrouping().GetArtistWeights())
		}
		if m.draftOrg.GetSpill() != nil {
			spillStr = m.draftOrg.GetSpill().GetType().String()
			if m.draftOrg.GetSpill().GetType() == pb.GroupSpill_SPILL_BREAK_ORDERING {
				spillStr = fmt.Sprintf("%s (look-ahead: %d)", spillStr, m.draftOrg.GetSpill().GetLookAhead())
			}
		}
	}

	items := []hubMenuItem{
		{id: hubItemGeneral, label: "General Settings", summary: fmt.Sprintf("name: %s | use: %s | auto-translate: %t", name, useStr, autoTrans)},
		{id: hubItemSpaces, label: "Spaces", summary: fmt.Sprintf("%d spaces", spaceCount)},
		{id: hubItemFolders, label: "Folders", summary: fmt.Sprintf("%d folders", folderCount)},
		{id: hubItemRules, label: "Rules & Spill", summary: fmt.Sprintf("%s | %s | %s | %s", densityStr, missingStr, groupStr, spillStr)},
		{id: hubItemArtistWeights, label: "Artist Weights", summary: fmt.Sprintf("%d weights", weightCount)},
		{id: hubItemSave, label: "Save Organisation", summary: "Validate and persist changes"},
	}
	if m.isEditingExistingOrg() {
		items = append(items, hubMenuItem{id: hubItemDelete, label: "Delete Organisation", summary: fmt.Sprintf("Remove %s", m.editingOrgName)})
	}
	items = append(items, hubMenuItem{id: hubItemCancel, label: "Cancel", summary: "Discard unsaved changes"})
	return items
}

func (m *Model) returnToHub() {
	m.orgEditorMode = orgEditorModeHub
	m.orgEditorCursor = 0
	m.orgEditorListOffset = 0
	m.orgEditorEditIndex = -1
	m.form = nil
	m.orgErr = ""
}

func (m *Model) reindexSpaces() {
	if m.draftOrg == nil {
		return
	}
	for i, sp := range m.draftOrg.Spaces {
		if sp != nil {
			sp.Index = int32(i)
		}
	}
}

func (m *Model) reindexFolders() {
	if m.draftOrg == nil {
		return
	}
	for i, fs := range m.draftOrg.Foldersets {
		if fs != nil {
			fs.Index = int32(i)
		}
	}
}

func (m *Model) orgEditorContentWidth() int {
	w := m.orgEditorWidth
	if w <= 0 {
		w = 80
	}
	cw := w - 4
	if cw < 20 {
		cw = 20
	}
	return cw
}

func (m *Model) orgEditorPageSize() int {
	h := m.orgEditorHeight
	if h <= 0 {
		h = 24
	}
	ps := h - 10
	if ps < 3 {
		ps = 3
	}
	if ps > 15 {
		ps = 15
	}
	return ps
}

func (m *Model) clampListCursorAndOffset(total int) {
	if total <= 0 {
		m.orgEditorCursor = 0
		m.orgEditorListOffset = 0
		return
	}
	if m.orgEditorCursor < 0 {
		m.orgEditorCursor = 0
	}
	if m.orgEditorCursor >= total {
		m.orgEditorCursor = total - 1
	}
	pageSize := m.orgEditorPageSize()
	if m.orgEditorCursor < m.orgEditorListOffset {
		m.orgEditorListOffset = m.orgEditorCursor
	}
	if m.orgEditorCursor >= m.orgEditorListOffset+pageSize {
		m.orgEditorListOffset = m.orgEditorCursor - pageSize + 1
	}
	maxOffset := total - pageSize
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.orgEditorListOffset > maxOffset {
		m.orgEditorListOffset = maxOffset
	}
	if m.orgEditorListOffset < 0 {
		m.orgEditorListOffset = 0
	}
}

func (m *Model) initOrgGeneralForm() {
	m.orgGeneralName = m.draftOrg.GetName()
	m.orgGeneralUse = m.draftOrg.GetUse().String()
	m.orgGeneralAutoTranslate = m.draftOrg.GetAutoArtistTranslate()
	m.orgErr = ""

	useOptions := []huh.Option[string]{
		huh.NewOption("Unknown / Default", pb.OrganisationUse_ORG_USE_UNKNOWN.String()),
		huh.NewOption("Listening", pb.OrganisationUse_ORG_USE_LISTENING.String()),
	}

	m.form = huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Organisation Name").
				Value(&m.orgGeneralName),
			huh.NewSelect[string]().
				Title("Organisation Use").
				Options(useOptions...).
				Value(&m.orgGeneralUse),
			huh.NewConfirm().
				Title("Auto Artist Translate").
				Affirmative("Yes").
				Negative("No").
				Value(&m.orgGeneralAutoTranslate),
		),
	)
	m.form.Init()
	m.orgEditorMode = orgEditorModeGeneral
}

func (m *Model) initOrgSpaceEditForm(idx int) {
	m.orgEditorEditIndex = idx
	m.orgErr = ""
	m.orgSpaceName = ""
	m.orgSpaceUnits = ""
	m.orgSpaceWidth = ""
	m.orgSpaceLayout = pb.Layout_TIGHT.String()
	m.orgSpaceInitialLayout = pb.Layout_TIGHT

	if idx >= 0 && idx < len(m.draftOrg.GetSpaces()) && m.draftOrg.GetSpaces()[idx] != nil {
		sp := m.draftOrg.GetSpaces()[idx]
		m.orgSpaceName = sp.GetName()
		if sp.GetUnits() > 0 {
			m.orgSpaceUnits = strconv.Itoa(int(sp.GetUnits()))
		}
		if sp.GetWidth() > 0 {
			m.orgSpaceWidth = strconv.FormatFloat(float64(sp.GetWidth()), 'f', -1, 32)
		}
		m.orgSpaceInitialLayout = sp.GetLayout()
		m.orgSpaceLayout = sp.GetLayout().String()
	}

	layoutOptions := []huh.Option[string]{
		huh.NewOption("Tight", pb.Layout_TIGHT.String()),
	}
	if m.orgSpaceInitialLayout == pb.Layout_LOOSE {
		layoutOptions = append(layoutOptions, huh.NewOption("LOOSE (existing, unsupported)", pb.Layout_LOOSE.String()))
	}

	m.form = huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Space / Shelf Name").
				Value(&m.orgSpaceName),
			huh.NewInput().
				Title("Number of Units").
				Value(&m.orgSpaceUnits),
			huh.NewInput().
				Title("Unit Width").
				Value(&m.orgSpaceWidth),
			huh.NewSelect[string]().
				Title("Layout").
				Options(layoutOptions...).
				Value(&m.orgSpaceLayout),
		),
	)
	m.form.Init()
	m.orgEditorMode = orgEditorModeSpaceEdit
}

func (m *Model) initOrgFolderEditForm(idx int) error {
	folders := m.user.GetFolders()
	existingFS := (*pb.FolderSet)(nil)
	if idx >= 0 && idx < len(m.draftOrg.GetFoldersets()) {
		existingFS = m.draftOrg.GetFoldersets()[idx]
	}

	if len(folders) == 0 && existingFS == nil {
		return fmt.Errorf("no Discogs folders available to map")
	}

	m.orgEditorEditIndex = idx
	m.orgErr = ""
	m.orgFolderSort = pb.Sort_ARTIST_YEAR.String()

	var folderOptions []huh.Option[string]
	foundExisting := false
	for _, f := range folders {
		idStr := fmt.Sprintf("%d", f.GetId())
		if existingFS != nil && f.GetId() == existingFS.GetFolder() {
			foundExisting = true
		}
		folderOptions = append(folderOptions, huh.NewOption(fmt.Sprintf("%s (%d)", f.GetName(), f.GetId()), idStr))
	}
	if existingFS != nil && !foundExisting {
		idStr := fmt.Sprintf("%d", existingFS.GetFolder())
		label := fmt.Sprintf("Folder #%d (missing)", existingFS.GetFolder())
		if existingFS.GetName() != "" {
			label = fmt.Sprintf("%s (%d, missing)", existingFS.GetName(), existingFS.GetFolder())
		}
		folderOptions = append(folderOptions, huh.NewOption(label, idStr))
	}

	if existingFS != nil {
		m.orgFolderID = fmt.Sprintf("%d", existingFS.GetFolder())
		m.orgFolderSort = existingFS.GetSort().String()
	} else {
		m.orgFolderID = fmt.Sprintf("%d", folders[0].GetId())
	}

	sortOptions := []huh.Option[string]{
		huh.NewOption("Artist, Year", pb.Sort_ARTIST_YEAR.String()),
		huh.NewOption("Label, Catalog Number", pb.Sort_LABEL_CATNO.String()),
		huh.NewOption("Release Year", pb.Sort_RELEASE_YEAR.String()),
		huh.NewOption("Earliest Release Year", pb.Sort_EARLIEST_RELEASE_YEAR.String()),
		huh.NewOption("Addition Date", pb.Sort_ADDITION_DATE.String()),
	}

	m.form = huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Discogs Folder").
				Options(folderOptions...).
				Value(&m.orgFolderID),
			huh.NewSelect[string]().
				Title("Sort Strategy").
				Options(sortOptions...).
				Value(&m.orgFolderSort),
		),
	)
	m.form.Init()
	m.orgEditorMode = orgEditorModeFolderEdit
	return nil
}

func (m *Model) initOrgRulesForm() {
	m.orgErr = ""
	m.orgRulesDensity = m.draftOrg.GetDensity().String()
	m.orgRulesMissingWidth = m.draftOrg.GetMissingWidthHandling().String()
	m.orgRulesGroupingType = m.draftOrg.GetGrouping().GetType().String()
	if m.draftOrg.GetSpill() != nil {
		m.orgRulesSpillType = m.draftOrg.GetSpill().GetType().String()
		if m.draftOrg.GetSpill().GetType() == pb.GroupSpill_SPILL_BREAK_ORDERING || m.draftOrg.GetSpill().GetLookAhead() != 0 {
			m.orgRulesSpillLookAhead = strconv.Itoa(int(m.draftOrg.GetSpill().GetLookAhead()))
		} else {
			m.orgRulesSpillLookAhead = ""
		}
	} else {
		m.orgRulesSpillType = pb.GroupSpill_SPILL_NO_SPILL.String()
		m.orgRulesSpillLookAhead = ""
	}

	densityOptions := []huh.Option[string]{
		huh.NewOption("Count", pb.Density_COUNT.String()),
		huh.NewOption("Disks", pb.Density_DISKS.String()),
		huh.NewOption("Physical Width", pb.Density_WIDTH.String()),
	}
	missingOptions := []huh.Option[string]{
		huh.NewOption("Ignore Missing Width", pb.MissingWidthHandling_MISSING_WIDTH_IGNORE.String()),
		huh.NewOption("Use Average Width", pb.MissingWidthHandling_MISSING_WIDTH_AVERAGE.String()),
	}
	groupingOptions := []huh.Option[string]{
		huh.NewOption("No Grouping", pb.GroupingType_GROUPING_NO_GROUPING.String()),
		huh.NewOption("Group by Artist", pb.GroupingType_GROUPING_GROUP.String()),
	}
	spillOptions := []huh.Option[string]{
		huh.NewOption("Strict / No Spill", pb.GroupSpill_SPILL_NO_SPILL.String()),
		huh.NewOption("Break Ordering", pb.GroupSpill_SPILL_BREAK_ORDERING.String()),
	}

	m.form = huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Density / Capacity Mode").
				Options(densityOptions...).
				Value(&m.orgRulesDensity),
			huh.NewSelect[string]().
				Title("Missing Width Handling").
				Options(missingOptions...).
				Value(&m.orgRulesMissingWidth),
			huh.NewSelect[string]().
				Title("Artist Grouping").
				Options(groupingOptions...).
				Value(&m.orgRulesGroupingType),
			huh.NewSelect[string]().
				Title("Overflow / Spill Policy").
				Options(spillOptions...).
				Value(&m.orgRulesSpillType),
			huh.NewInput().
				Title("Spill Look-Ahead (-1 for infinite, or positive integer)").
				Value(&m.orgRulesSpillLookAhead),
		),
	)
	m.form.Init()
	m.orgEditorMode = orgEditorModeRules
}

func (m *Model) initOrgArtistWeightEditForm(idx int) {
	m.orgEditorEditIndex = idx
	m.orgErr = ""
	m.orgWeightArtistID = ""
	m.orgWeightValue = ""

	weights := m.draftOrg.GetGrouping().GetArtistWeights()
	if idx >= 0 && idx < len(weights) && weights[idx] != nil {
		m.orgWeightArtistID = strconv.Itoa(int(weights[idx].GetArtistId()))
		m.orgWeightValue = strconv.FormatFloat(float64(weights[idx].GetWeight()), 'f', -1, 32)
	}

	m.form = huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Artist ID (positive integer)").
				Value(&m.orgWeightArtistID),
			huh.NewInput().
				Title("Weight (>= 0)").
				Value(&m.orgWeightValue),
		),
	)
	m.form.Init()
	m.orgEditorMode = orgEditorModeArtistWeightEdit
}

func (m *Model) folderMappedToSiblingOrg(folderID int32) (string, bool) {
	if m.user == nil {
		return "", false
	}
	for _, org := range m.user.GetConfig().GetOrganisationConfig().GetOrganisations() {
		if org == nil {
			continue
		}
		if m.editingOrgName != "" && org.GetName() == m.editingOrgName {
			continue
		}
		for _, fs := range org.GetFoldersets() {
			if fs != nil && fs.GetFolder() == folderID {
				return org.GetName(), true
			}
		}
	}
	return "", false
}

func (m *Model) validateDraftOrg() error {
	if m.user == nil {
		return fmt.Errorf("user profile not loaded; cannot save configuration")
	}
	if m.draftOrg == nil {
		return fmt.Errorf("no organisation draft initialized")
	}

	trimmedName := strings.TrimSpace(m.draftOrg.GetName())
	if trimmedName == "" {
		return fmt.Errorf("organisation name cannot be empty")
	}

	for _, existing := range m.user.GetConfig().GetOrganisationConfig().GetOrganisations() {
		if existing == nil {
			continue
		}
		if m.editingOrgName != "" && existing.GetName() == m.editingOrgName {
			continue
		}
		if existing.GetName() == trimmedName {
			return fmt.Errorf("organisation name %q already exists", trimmedName)
		}
	}

	if len(m.draftOrg.GetSpaces()) == 0 {
		return fmt.Errorf("at least one space must be configured")
	}
	spaceNames := make(map[string]bool)
	for i, sp := range m.draftOrg.GetSpaces() {
		if sp == nil {
			return fmt.Errorf("space #%d is invalid", i+1)
		}
		spName := strings.TrimSpace(sp.GetName())
		if spName == "" {
			return fmt.Errorf("space name cannot be blank")
		}
		if spaceNames[spName] {
			return fmt.Errorf("duplicate space name %q", spName)
		}
		spaceNames[spName] = true
		if sp.GetUnits() <= 0 {
			return fmt.Errorf("space %q units must be a positive integer", spName)
		}
		w := float64(sp.GetWidth())
		if math.IsNaN(w) || math.IsInf(w, 0) || w <= 0 {
			return fmt.Errorf("space %q width must be a positive finite number", spName)
		}
	}

	if len(m.draftOrg.GetFoldersets()) == 0 {
		return fmt.Errorf("at least one folder mapping must be configured")
	}
	seenFolders := make(map[int32]bool)
	for i, fs := range m.draftOrg.GetFoldersets() {
		if fs == nil {
			return fmt.Errorf("folder mapping #%d is invalid", i+1)
		}
		fid := fs.GetFolder()
		if seenFolders[fid] {
			return fmt.Errorf("duplicate folder mapping for folder %d", fid)
		}
		seenFolders[fid] = true

		found := false
		for _, f := range m.user.GetFolders() {
			if f.GetId() == fid {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("folder %d does not exist in Discogs profile", fid)
		}
		if otherOrg, conflict := m.folderMappedToSiblingOrg(fid); conflict {
			return fmt.Errorf("folder %d is already mapped to organisation %q", fid, otherOrg)
		}
	}

	if m.draftOrg.GetSpill() != nil {
		la := m.draftOrg.GetSpill().GetLookAhead()
		if la != -1 && la <= 0 {
			return fmt.Errorf("spill look-ahead must be -1 (infinite) or a positive integer")
		}
	}

	for _, aw := range m.draftOrg.GetGrouping().GetArtistWeights() {
		if aw == nil {
			continue
		}
		if aw.GetArtistId() <= 0 {
			return fmt.Errorf("artist weight artist_id must be a positive integer")
		}
		w := float64(aw.GetWeight())
		if math.IsNaN(w) || math.IsInf(w, 0) || w < 0 {
			return fmt.Errorf("artist weight must be a finite number >= 0")
		}
	}

	if m.draftOrg.GetDensity() == pb.Density_WIDTH &&
		m.user.GetConfig().GetWidthConfig().GetEnabled() != pb.Enabled_ENABLED_ENABLED {
		return fmt.Errorf("WIDTH density requires the width mandate to be enabled in user config")
	}

	return nil
}

func (m Model) cloneUserConfig() *pb.GramophileConfig {
	var pending *pb.GramophileConfig
	if m.user != nil && m.user.GetConfig() != nil {
		pending = proto.Clone(m.user.GetConfig()).(*pb.GramophileConfig)
	} else {
		pending = &pb.GramophileConfig{}
	}
	if pending.OrganisationConfig == nil {
		pending.OrganisationConfig = &pb.OrganisationConfig{}
	}
	return pending
}

func (m Model) saveDraftOrg() (tea.Model, tea.Cmd) {
	if err := m.validateDraftOrg(); err != nil {
		m.orgErr = fmt.Sprintf("Error: %v", err)
		return m, nil
	}

	toSave := proto.Clone(m.draftOrg).(*pb.Organisation)
	toSave.Name = strings.TrimSpace(toSave.GetName())
	for i, sp := range toSave.Spaces {
		if sp != nil {
			sp.Name = strings.TrimSpace(sp.GetName())
			sp.Index = int32(i)
		}
	}
	for i, fs := range toSave.Foldersets {
		if fs != nil {
			fs.Index = int32(i)
		}
	}

	pending := m.cloneUserConfig()
	updated := false
	if m.editingOrgName != "" {
		for i, existing := range pending.OrganisationConfig.Organisations {
			if existing != nil && existing.GetName() == m.editingOrgName {
				pending.OrganisationConfig.Organisations[i] = toSave
				updated = true
				break
			}
		}
	}
	if !updated {
		pending.OrganisationConfig.Organisations = append(
			pending.OrganisationConfig.Organisations,
			toSave,
		)
	}

	m.pendingConfig = pending
	m.orgEditorSaving = true
	m.orgErr = ""
	return m, m.pollSetConfig(pending)
}

func (m Model) deleteDraftOrg() (tea.Model, tea.Cmd) {
	if m.user == nil {
		m.orgErr = "Error: user profile not loaded; cannot delete organisation"
		return m, nil
	}
	if !m.isEditingExistingOrg() {
		m.orgErr = "Error: no existing organisation selected for deletion"
		return m, nil
	}
	if m.orgDeleteInput.Value() != m.editingOrgName {
		m.orgErr = fmt.Sprintf("Confirmation mismatch: type exact name %q to delete", m.editingOrgName)
		return m, nil
	}

	pending := m.cloneUserConfig()
	var remaining []*pb.Organisation
	for _, existing := range pending.OrganisationConfig.Organisations {
		if existing != nil && existing.GetName() == m.editingOrgName {
			continue
		}
		remaining = append(remaining, existing)
	}
	pending.OrganisationConfig.Organisations = remaining

	m.pendingConfig = pending
	m.orgEditorSaving = true
	m.orgErr = ""
	return m, m.pollSetConfig(pending)
}

func (m Model) updateOrgConfig(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		m.orgEditorWidth = ws.Width
		m.orgEditorHeight = ws.Height
	}

	if sc, ok := msg.(setConfigMsg); ok {
		m.orgEditorSaving = false
		if sc.err != nil {
			m.pendingConfig = nil
			m.orgErr = fmt.Sprintf("Failed to save configuration: %v", gramclient.DescribeError(m.host, sc.err))
			return m, nil
		}
		if m.user != nil && m.pendingConfig != nil {
			m.user.Config = m.pendingConfig
		}
		m.pendingConfig = nil
		m.draftOrg = nil
		m.editingOrgName = ""
		m.form = nil
		m.orgErr = ""
		m.orgEditorMode = orgEditorModeHub
		m.state = StateMainApp
		return m, nil
	}

	if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.String() == "ctrl+c" {
		return m, tea.Quit
	}

	if m.draftOrg == nil {
		if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.Type == tea.KeyEsc {
			m.state = StateMainApp
			m.orgErr = ""
			m.editingOrgName = ""
			return m, nil
		}
		return m, nil
	}

	switch m.orgEditorMode {
	case orgEditorModeHub:
		return m.updateOrgHub(msg)
	case orgEditorModeGeneral:
		return m.updateOrgGeneral(msg)
	case orgEditorModeSpacesList:
		return m.updateOrgSpacesList(msg)
	case orgEditorModeSpaceEdit:
		return m.updateOrgSpaceEdit(msg)
	case orgEditorModeFoldersList:
		return m.updateOrgFoldersList(msg)
	case orgEditorModeFolderEdit:
		return m.updateOrgFolderEdit(msg)
	case orgEditorModeRules:
		return m.updateOrgRules(msg)
	case orgEditorModeArtistWeightsList:
		return m.updateOrgArtistWeightsList(msg)
	case orgEditorModeArtistWeightEdit:
		return m.updateOrgArtistWeightEdit(msg)
	case orgEditorModeDeleteConfirm:
		return m.updateOrgDeleteConfirm(msg)
	}
	return m, nil
}

func (m Model) updateOrgHub(msg tea.Msg) (tea.Model, tea.Cmd) {
	items := m.hubItems()
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch keyMsg.String() {
	case "esc":
		m.state = StateMainApp
		m.draftOrg = nil
		m.pendingConfig = nil
		m.orgEditorSaving = false
		m.editingOrgName = ""
		m.form = nil
		m.orgErr = ""
		return m, nil
	case "up", "k":
		if m.orgEditorCursor > 0 {
			m.orgEditorCursor--
		}
		return m, nil
	case "down", "j":
		if m.orgEditorCursor < len(items)-1 {
			m.orgEditorCursor++
		}
		return m, nil
	case "enter":
		if m.orgEditorCursor < 0 || m.orgEditorCursor >= len(items) {
			return m, nil
		}
		switch items[m.orgEditorCursor].id {
		case hubItemGeneral:
			m.initOrgGeneralForm()
			return m, nil
		case hubItemSpaces:
			m.orgEditorMode = orgEditorModeSpacesList
			m.orgEditorCursor = 0
			m.orgEditorListOffset = 0
			m.orgErr = ""
			return m, nil
		case hubItemFolders:
			m.orgEditorMode = orgEditorModeFoldersList
			m.orgEditorCursor = 0
			m.orgEditorListOffset = 0
			m.orgErr = ""
			return m, nil
		case hubItemRules:
			m.initOrgRulesForm()
			return m, nil
		case hubItemArtistWeights:
			m.orgEditorMode = orgEditorModeArtistWeightsList
			m.orgEditorCursor = 0
			m.orgEditorListOffset = 0
			m.orgErr = ""
			return m, nil
		case hubItemSave:
			if m.orgEditorSaving {
				return m, nil
			}
			return m.saveDraftOrg()
		case hubItemDelete:
			if m.orgEditorSaving {
				return m, nil
			}
			m.orgDeleteInput.SetValue("")
			m.orgDeleteInput.Focus()
			m.orgErr = ""
			m.orgEditorMode = orgEditorModeDeleteConfirm
			return m, nil
		case hubItemCancel:
			m.state = StateMainApp
			m.draftOrg = nil
			m.pendingConfig = nil
			m.orgEditorSaving = false
			m.editingOrgName = ""
			m.form = nil
			m.orgErr = ""
			return m, nil
		}
	}
	return m, nil
}

func (m Model) updateOrgGeneral(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.Type == tea.KeyEsc {
		m.returnToHub()
		return m, nil
	}
	if m.form == nil {
		return m, nil
	}
	form, cmd := m.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		m.form = f
	}
	if m.form.State == huh.StateAborted {
		m.returnToHub()
		return m, nil
	}
	if m.form.State == huh.StateCompleted {
		name := strings.TrimSpace(m.orgGeneralName)
		if name == "" {
			m.orgErr = "Error: organisation name cannot be empty"
			m.form.State = huh.StateNormal
			return m, nil
		}
		m.draftOrg.Name = name
		if v, ok := pb.OrganisationUse_value[m.orgGeneralUse]; ok {
			m.draftOrg.Use = pb.OrganisationUse(v)
		}
		m.draftOrg.AutoArtistTranslate = m.orgGeneralAutoTranslate
		m.returnToHub()
		return m, nil
	}
	return m, cmd
}

func (m Model) updateOrgSpacesList(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	n := len(m.draftOrg.GetSpaces())
	totalRows := n + 1 // + Add Space row
	switch keyMsg.String() {
	case "esc", "b":
		m.returnToHub()
		return m, nil
	case "up", "k":
		if m.orgEditorCursor > 0 {
			m.orgEditorCursor--
		}
		m.clampListCursorAndOffset(totalRows)
		return m, nil
	case "down", "j":
		if m.orgEditorCursor < totalRows-1 {
			m.orgEditorCursor++
		}
		m.clampListCursorAndOffset(totalRows)
		return m, nil
	case "a":
		m.initOrgSpaceEditForm(-1)
		return m, nil
	case "enter":
		if m.orgEditorCursor == n {
			m.initOrgSpaceEditForm(-1)
			return m, nil
		}
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n {
			m.initOrgSpaceEditForm(m.orgEditorCursor)
		}
		return m, nil
	case "e":
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n {
			m.initOrgSpaceEditForm(m.orgEditorCursor)
		}
		return m, nil
	case "x", "delete":
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n {
			m.draftOrg.Spaces = append(m.draftOrg.Spaces[:m.orgEditorCursor], m.draftOrg.Spaces[m.orgEditorCursor+1:]...)
			m.reindexSpaces()
			m.clampListCursorAndOffset(len(m.draftOrg.Spaces) + 1)
			m.orgErr = ""
		}
		return m, nil
	case "shift+up", "u":
		if m.orgEditorCursor > 0 && m.orgEditorCursor < n {
			m.draftOrg.Spaces[m.orgEditorCursor-1], m.draftOrg.Spaces[m.orgEditorCursor] = m.draftOrg.Spaces[m.orgEditorCursor], m.draftOrg.Spaces[m.orgEditorCursor-1]
			m.orgEditorCursor--
			m.reindexSpaces()
			m.clampListCursorAndOffset(totalRows)
		}
		return m, nil
	case "shift+down", "d":
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n-1 {
			m.draftOrg.Spaces[m.orgEditorCursor], m.draftOrg.Spaces[m.orgEditorCursor+1] = m.draftOrg.Spaces[m.orgEditorCursor+1], m.draftOrg.Spaces[m.orgEditorCursor]
			m.orgEditorCursor++
			m.reindexSpaces()
			m.clampListCursorAndOffset(totalRows)
		}
		return m, nil
	}
	return m, nil
}

func (m Model) updateOrgSpaceEdit(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.Type == tea.KeyEsc {
		m.orgEditorMode = orgEditorModeSpacesList
		m.form = nil
		m.orgErr = ""
		return m, nil
	}
	if m.form == nil {
		return m, nil
	}
	form, cmd := m.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		m.form = f
	}
	if m.form.State == huh.StateAborted {
		m.orgEditorMode = orgEditorModeSpacesList
		m.form = nil
		m.orgErr = ""
		return m, nil
	}
	if m.form.State == huh.StateCompleted {
		name := strings.TrimSpace(m.orgSpaceName)
		if name == "" {
			m.orgErr = "Error: space name cannot be blank"
			m.form.State = huh.StateNormal
			return m, nil
		}
		for i, sp := range m.draftOrg.GetSpaces() {
			if i == m.orgEditorEditIndex || sp == nil {
				continue
			}
			if strings.TrimSpace(sp.GetName()) == name {
				m.orgErr = fmt.Sprintf("Error: duplicate space name %q", name)
				m.form.State = huh.StateNormal
				return m, nil
			}
		}
		units64, err := strconv.ParseInt(strings.TrimSpace(m.orgSpaceUnits), 10, 32)
		if err != nil || units64 <= 0 {
			m.orgErr = "Error: units must be a positive integer"
			m.form.State = huh.StateNormal
			return m, nil
		}
		width64, err := strconv.ParseFloat(strings.TrimSpace(m.orgSpaceWidth), 64)
		if err != nil || math.IsNaN(width64) || math.IsInf(width64, 0) || width64 <= 0 {
			m.orgErr = "Error: width must be a positive finite number"
			m.form.State = huh.StateNormal
			return m, nil
		}

		layout := pb.Layout_TIGHT
		if m.orgSpaceLayout == pb.Layout_LOOSE.String() && m.orgSpaceInitialLayout == pb.Layout_LOOSE {
			layout = pb.Layout_LOOSE
		}

		sp := &pb.Space{
			Name:   name,
			Units:  int32(units64),
			Width:  float32(width64),
			Layout: layout,
		}
		if m.orgEditorEditIndex >= 0 && m.orgEditorEditIndex < len(m.draftOrg.Spaces) {
			m.draftOrg.Spaces[m.orgEditorEditIndex] = sp
		} else {
			m.draftOrg.Spaces = append(m.draftOrg.Spaces, sp)
		}
		m.reindexSpaces()
		m.orgEditorMode = orgEditorModeSpacesList
		m.form = nil
		m.orgErr = ""
		m.clampListCursorAndOffset(len(m.draftOrg.Spaces) + 1)
		return m, nil
	}
	return m, cmd
}

func (m Model) updateOrgFoldersList(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	n := len(m.draftOrg.GetFoldersets())
	totalRows := n + 1
	switch keyMsg.String() {
	case "esc", "b":
		m.returnToHub()
		return m, nil
	case "up", "k":
		if m.orgEditorCursor > 0 {
			m.orgEditorCursor--
		}
		m.clampListCursorAndOffset(totalRows)
		return m, nil
	case "down", "j":
		if m.orgEditorCursor < totalRows-1 {
			m.orgEditorCursor++
		}
		m.clampListCursorAndOffset(totalRows)
		return m, nil
	case "a":
		if err := m.initOrgFolderEditForm(-1); err != nil {
			m.orgErr = fmt.Sprintf("Error: %v", err)
		}
		return m, nil
	case "enter":
		if m.orgEditorCursor == n {
			if err := m.initOrgFolderEditForm(-1); err != nil {
				m.orgErr = fmt.Sprintf("Error: %v", err)
			}
			return m, nil
		}
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n {
			if err := m.initOrgFolderEditForm(m.orgEditorCursor); err != nil {
				m.orgErr = fmt.Sprintf("Error: %v", err)
			}
		}
		return m, nil
	case "e":
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n {
			if err := m.initOrgFolderEditForm(m.orgEditorCursor); err != nil {
				m.orgErr = fmt.Sprintf("Error: %v", err)
			}
		}
		return m, nil
	case "x", "delete":
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n {
			m.draftOrg.Foldersets = append(m.draftOrg.Foldersets[:m.orgEditorCursor], m.draftOrg.Foldersets[m.orgEditorCursor+1:]...)
			m.reindexFolders()
			m.clampListCursorAndOffset(len(m.draftOrg.Foldersets) + 1)
			m.orgErr = ""
		}
		return m, nil
	case "shift+up", "u":
		if m.orgEditorCursor > 0 && m.orgEditorCursor < n {
			m.draftOrg.Foldersets[m.orgEditorCursor-1], m.draftOrg.Foldersets[m.orgEditorCursor] = m.draftOrg.Foldersets[m.orgEditorCursor], m.draftOrg.Foldersets[m.orgEditorCursor-1]
			m.orgEditorCursor--
			m.reindexFolders()
			m.clampListCursorAndOffset(totalRows)
		}
		return m, nil
	case "shift+down", "d":
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n-1 {
			m.draftOrg.Foldersets[m.orgEditorCursor], m.draftOrg.Foldersets[m.orgEditorCursor+1] = m.draftOrg.Foldersets[m.orgEditorCursor+1], m.draftOrg.Foldersets[m.orgEditorCursor]
			m.orgEditorCursor++
			m.reindexFolders()
			m.clampListCursorAndOffset(totalRows)
		}
		return m, nil
	}
	return m, nil
}

func (m Model) updateOrgFolderEdit(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.Type == tea.KeyEsc {
		m.orgEditorMode = orgEditorModeFoldersList
		m.form = nil
		m.orgErr = ""
		return m, nil
	}
	if m.form == nil {
		return m, nil
	}
	form, cmd := m.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		m.form = f
	}
	if m.form.State == huh.StateAborted {
		m.orgEditorMode = orgEditorModeFoldersList
		m.form = nil
		m.orgErr = ""
		return m, nil
	}
	if m.form.State == huh.StateCompleted {
		fid64, err := strconv.ParseInt(strings.TrimSpace(m.orgFolderID), 10, 32)
		if err != nil {
			m.orgErr = "Error: invalid folder selection"
			m.form.State = huh.StateNormal
			return m, nil
		}
		fid := int32(fid64)
		for i, fs := range m.draftOrg.GetFoldersets() {
			if i == m.orgEditorEditIndex || fs == nil {
				continue
			}
			if fs.GetFolder() == fid {
				m.orgErr = fmt.Sprintf("Error: duplicate folder %d in this organisation", fid)
				m.form.State = huh.StateNormal
				return m, nil
			}
		}
		if otherOrg, conflict := m.folderMappedToSiblingOrg(fid); conflict {
			m.orgErr = fmt.Sprintf("Error: folder %d is already mapped to organisation %q", fid, otherOrg)
			m.form.State = huh.StateNormal
			return m, nil
		}

		var folderName string
		if m.user != nil {
			for _, f := range m.user.GetFolders() {
				if f.GetId() == fid {
					folderName = f.GetName()
					break
				}
			}
		}
		if folderName == "" && m.orgEditorEditIndex >= 0 && m.orgEditorEditIndex < len(m.draftOrg.Foldersets) {
			folderName = m.draftOrg.Foldersets[m.orgEditorEditIndex].GetName()
		}

		sortVal := pb.Sort_ARTIST_YEAR
		if v, ok := pb.Sort_value[m.orgFolderSort]; ok {
			sortVal = pb.Sort(v)
		}

		fs := &pb.FolderSet{
			Name:   folderName,
			Folder: fid,
			Sort:   sortVal,
		}
		if m.orgEditorEditIndex >= 0 && m.orgEditorEditIndex < len(m.draftOrg.Foldersets) {
			m.draftOrg.Foldersets[m.orgEditorEditIndex] = fs
		} else {
			m.draftOrg.Foldersets = append(m.draftOrg.Foldersets, fs)
		}
		m.reindexFolders()
		m.orgEditorMode = orgEditorModeFoldersList
		m.form = nil
		m.orgErr = ""
		m.clampListCursorAndOffset(len(m.draftOrg.Foldersets) + 1)
		return m, nil
	}
	return m, cmd
}

func (m Model) updateOrgRules(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.Type == tea.KeyEsc {
		m.returnToHub()
		return m, nil
	}
	if m.form == nil {
		return m, nil
	}
	form, cmd := m.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		m.form = f
	}
	if m.form.State == huh.StateAborted {
		m.returnToHub()
		return m, nil
	}
	if m.form.State == huh.StateCompleted {
		spillType := pb.GroupSpill_SPILL_NO_SPILL
		if v, ok := pb.GroupSpill_value[m.orgRulesSpillType]; ok {
			spillType = pb.GroupSpill(v)
		}
		laStr := strings.TrimSpace(m.orgRulesSpillLookAhead)
		var newSpill *pb.Spill
		if spillType == pb.GroupSpill_SPILL_BREAK_ORDERING || laStr != "" {
			la64, err := strconv.ParseInt(laStr, 10, 32)
			if err != nil || (la64 != -1 && la64 <= 0) {
				m.orgErr = "Error: spill look-ahead must be -1 (infinite) or a positive integer"
				m.form.State = huh.StateNormal
				return m, nil
			}
			newSpill = &pb.Spill{
				Type:      spillType,
				LookAhead: int32(la64),
			}
		}

		if v, ok := pb.Density_value[m.orgRulesDensity]; ok {
			m.draftOrg.Density = pb.Density(v)
		}
		if v, ok := pb.MissingWidthHandling_value[m.orgRulesMissingWidth]; ok {
			m.draftOrg.MissingWidthHandling = pb.MissingWidthHandling(v)
		}
		groupType := pb.GroupingType_GROUPING_NO_GROUPING
		if v, ok := pb.GroupingType_value[m.orgRulesGroupingType]; ok {
			groupType = pb.GroupingType(v)
		}
		if m.draftOrg.Grouping == nil {
			m.draftOrg.Grouping = &pb.Grouping{}
		}
		m.draftOrg.Grouping.Type = groupType
		m.draftOrg.Spill = newSpill

		m.returnToHub()
		return m, nil
	}
	return m, cmd
}

func (m Model) updateOrgArtistWeightsList(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	n := len(m.draftOrg.GetGrouping().GetArtistWeights())
	totalRows := n + 1
	switch keyMsg.String() {
	case "esc", "b":
		m.returnToHub()
		return m, nil
	case "up", "k":
		if m.orgEditorCursor > 0 {
			m.orgEditorCursor--
		}
		m.clampListCursorAndOffset(totalRows)
		return m, nil
	case "down", "j":
		if m.orgEditorCursor < totalRows-1 {
			m.orgEditorCursor++
		}
		m.clampListCursorAndOffset(totalRows)
		return m, nil
	case "a":
		m.initOrgArtistWeightEditForm(-1)
		return m, nil
	case "enter":
		if m.orgEditorCursor == n {
			m.initOrgArtistWeightEditForm(-1)
			return m, nil
		}
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n {
			m.initOrgArtistWeightEditForm(m.orgEditorCursor)
		}
		return m, nil
	case "e":
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n {
			m.initOrgArtistWeightEditForm(m.orgEditorCursor)
		}
		return m, nil
	case "x", "delete":
		if m.orgEditorCursor >= 0 && m.orgEditorCursor < n && m.draftOrg.Grouping != nil {
			ws := m.draftOrg.Grouping.ArtistWeights
			m.draftOrg.Grouping.ArtistWeights = append(ws[:m.orgEditorCursor], ws[m.orgEditorCursor+1:]...)
			m.clampListCursorAndOffset(len(m.draftOrg.Grouping.ArtistWeights) + 1)
			m.orgErr = ""
		}
		return m, nil
	}
	return m, nil
}

func (m Model) updateOrgArtistWeightEdit(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok && keyMsg.Type == tea.KeyEsc {
		m.orgEditorMode = orgEditorModeArtistWeightsList
		m.form = nil
		m.orgErr = ""
		return m, nil
	}
	if m.form == nil {
		return m, nil
	}
	form, cmd := m.form.Update(msg)
	if f, ok := form.(*huh.Form); ok {
		m.form = f
	}
	if m.form.State == huh.StateAborted {
		m.orgEditorMode = orgEditorModeArtistWeightsList
		m.form = nil
		m.orgErr = ""
		return m, nil
	}
	if m.form.State == huh.StateCompleted {
		aid64, err := strconv.ParseInt(strings.TrimSpace(m.orgWeightArtistID), 10, 32)
		if err != nil || aid64 <= 0 {
			m.orgErr = "Error: artist ID must be a positive integer"
			m.form.State = huh.StateNormal
			return m, nil
		}
		val64, err := strconv.ParseFloat(strings.TrimSpace(m.orgWeightValue), 64)
		if err != nil || math.IsNaN(val64) || math.IsInf(val64, 0) || val64 < 0 {
			m.orgErr = "Error: weight must be a finite number >= 0"
			m.form.State = huh.StateNormal
			return m, nil
		}

		if m.draftOrg.Grouping == nil {
			m.draftOrg.Grouping = &pb.Grouping{}
		}
		aw := &pb.ArtistWeight{
			ArtistId: int32(aid64),
			Weight:   float32(val64),
		}
		if m.orgEditorEditIndex >= 0 && m.orgEditorEditIndex < len(m.draftOrg.Grouping.ArtistWeights) {
			m.draftOrg.Grouping.ArtistWeights[m.orgEditorEditIndex] = aw
		} else {
			m.draftOrg.Grouping.ArtistWeights = append(m.draftOrg.Grouping.ArtistWeights, aw)
		}
		m.orgEditorMode = orgEditorModeArtistWeightsList
		m.form = nil
		m.orgErr = ""
		m.clampListCursorAndOffset(len(m.draftOrg.Grouping.ArtistWeights) + 1)
		return m, nil
	}
	return m, cmd
}

func (m Model) updateOrgDeleteConfirm(msg tea.Msg) (tea.Model, tea.Cmd) {
	if keyMsg, ok := msg.(tea.KeyMsg); ok {
		switch keyMsg.Type {
		case tea.KeyEsc:
			m.returnToHub()
			return m, nil
		case tea.KeyEnter:
			if m.orgEditorSaving {
				return m, nil
			}
			return m.deleteDraftOrg()
		}
	}
	var cmd tea.Cmd
	m.orgDeleteInput, cmd = m.orgDeleteInput.Update(msg)
	return m, cmd
}

func (m Model) viewOrgConfig() string {
	wrapStyle := lipgloss.NewStyle().Width(m.orgEditorContentWidth())
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#7D56F4"))
	selectedStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#7D56F4"))
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#FF0000")).Bold(true)

	var body string
	if m.draftOrg == nil {
		body = "Loading organisation editor..."
	} else {
		switch m.orgEditorMode {
		case orgEditorModeHub:
			var sb strings.Builder
			header := "Create New Organisation"
			if m.isEditingExistingOrg() {
				header = fmt.Sprintf("Edit Organisation: %s", m.editingOrgName)
			}
			sb.WriteString(titleStyle.Render(wrapStyle.Render(header)) + "\n\n")
			items := m.hubItems()
			for i, it := range items {
				line := fmt.Sprintf("%s  —  %s", it.label, it.summary)
				if i == m.orgEditorCursor {
					sb.WriteString(selectedStyle.Render(wrapStyle.Render("> "+line)) + "\n")
				} else {
					sb.WriteString(wrapStyle.Render("  "+line) + "\n")
				}
			}
			if m.orgEditorSaving {
				sb.WriteString("\n" + dimStyle.Render("Saving...") + "\n")
			}
			sb.WriteString("\n" + dimStyle.Render("↑/↓: Navigate • Enter: Select • Esc: Cancel"))
			body = sb.String()

		case orgEditorModeGeneral, orgEditorModeSpaceEdit, orgEditorModeFolderEdit, orgEditorModeRules, orgEditorModeArtistWeightEdit:
			if m.form != nil {
				body = m.form.View() + "\n" + dimStyle.Render("Esc: Back")
			} else {
				body = "Loading form..."
			}

		case orgEditorModeSpacesList:
			rows := make([]string, 0, len(m.draftOrg.GetSpaces())+1)
			for i, sp := range m.draftOrg.GetSpaces() {
				rows = append(rows, fmt.Sprintf("[%d] %s (%d units, width %.2f, %s)", i, sp.GetName(), sp.GetUnits(), sp.GetWidth(), sp.GetLayout().String()))
			}
			rows = append(rows, "[+ Add Space]")
			body = m.renderOrgList("Spaces", rows, "↑/↓: Move • Enter/e: Edit • a: Add • x: Remove • u/d or Shift+↑/↓: Reorder • Esc: Back", titleStyle, selectedStyle, dimStyle, wrapStyle)

		case orgEditorModeFoldersList:
			rows := make([]string, 0, len(m.draftOrg.GetFoldersets())+1)
			for i, fs := range m.draftOrg.GetFoldersets() {
				name := fs.GetName()
				if name == "" {
					name = fmt.Sprintf("Folder #%d", fs.GetFolder())
				}
				rows = append(rows, fmt.Sprintf("[%d] %s (ID %d) — %s", i, name, fs.GetFolder(), fs.GetSort().String()))
			}
			rows = append(rows, "[+ Add Folder]")
			body = m.renderOrgList("Folder Mappings", rows, "↑/↓: Move • Enter/e: Edit • a: Add • x: Remove • u/d or Shift+↑/↓: Reorder • Esc: Back", titleStyle, selectedStyle, dimStyle, wrapStyle)

		case orgEditorModeArtistWeightsList:
			rows := make([]string, 0, len(m.draftOrg.GetGrouping().GetArtistWeights())+1)
			for i, aw := range m.draftOrg.GetGrouping().GetArtistWeights() {
				rows = append(rows, fmt.Sprintf("[%d] Artist ID %d — weight %.2f", i, aw.GetArtistId(), aw.GetWeight()))
			}
			rows = append(rows, "[+ Add Artist Weight]")
			body = m.renderOrgList("Artist Weights", rows, "↑/↓: Move • Enter/e: Edit • a: Add • x: Remove • Esc: Back", titleStyle, selectedStyle, dimStyle, wrapStyle)

		case orgEditorModeDeleteConfirm:
			var sb strings.Builder
			sb.WriteString(titleStyle.Render(wrapStyle.Render(fmt.Sprintf("Delete Organisation: %s", m.editingOrgName))) + "\n\n")
			sb.WriteString(wrapStyle.Render(fmt.Sprintf("This will permanently remove %q from your configuration.", m.editingOrgName)) + "\n")
			sb.WriteString(wrapStyle.Render(fmt.Sprintf("Type %q to confirm deletion:", m.editingOrgName)) + "\n\n")
			sb.WriteString(m.orgDeleteInput.View() + "\n")
			if m.orgEditorSaving {
				sb.WriteString("\n" + dimStyle.Render("Deleting...") + "\n")
			}
			sb.WriteString("\n" + dimStyle.Render("Enter: Confirm Delete • Esc: Cancel"))
			body = sb.String()
		}
	}

	if m.orgErr != "" {
		errText := m.orgErr
		if m.orgEditorWidth > 0 {
			errText = wrapStyle.Render(errText)
		}
		body += "\n\n" + errStyle.Render(errText)
	} else if m.err != nil {
		errText := fmt.Sprintf("Error: %v", gramclient.DescribeError(m.host, m.err))
		if m.orgEditorWidth > 0 {
			errText = wrapStyle.Render(errText)
		}
		body += "\n\n" + errStyle.Render(errText)
	}
	return body
}

func (m Model) renderOrgList(title string, rows []string, footer string, titleStyle, selectedStyle, dimStyle, wrapStyle lipgloss.Style) string {
	var sb strings.Builder
	sb.WriteString(titleStyle.Render(title) + "\n\n")

	total := len(rows)
	pageSize := m.orgEditorPageSize()
	cursor := m.orgEditorCursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= total && total > 0 {
		cursor = total - 1
	}
	offset := m.orgEditorListOffset
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+pageSize {
		offset = cursor - pageSize + 1
	}
	maxOffset := total - pageSize
	if maxOffset < 0 {
		maxOffset = 0
	}
	if offset > maxOffset {
		offset = maxOffset
	}
	if offset < 0 {
		offset = 0
	}
	end := offset + pageSize
	if end > total {
		end = total
	}

	for i := offset; i < end; i++ {
		if i == cursor {
			sb.WriteString(selectedStyle.Render(wrapStyle.Render("> "+rows[i])) + "\n")
		} else {
			sb.WriteString(wrapStyle.Render("  "+rows[i]) + "\n")
		}
	}

	if total > pageSize {
		sb.WriteString("\n" + dimStyle.Render(fmt.Sprintf("[Showing %d-%d of %d]", offset+1, end, total)) + "\n")
	}
	sb.WriteString("\n" + dimStyle.Render(wrapStyle.Render(footer)))
	return sb.String()
}
