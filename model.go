package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/filepicker"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type statusClearMsg struct{ version int }

func statusClearCmd(version int) tea.Cmd {
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg {
		return statusClearMsg{version: version}
	})
}

// --- Main Model ---

type state int

const (
	stateList state = iota
	stateForm
	stateFilePicker
	stateGroupPrompt
	stateHistory
	stateKeyInstall
	stateRotation
)

// Form field indices (must match newFormInputs order).
const (
	fieldAlias        = 0
	fieldHostname     = 1
	fieldUser         = 2
	fieldPort         = 3
	fieldKeyFile      = 4
	fieldPassword     = 5
	fieldForwardAgent = 6
	fieldProxyJump    = 7
	fieldLocalForward = 8
	fieldGroup        = 9
	fieldNotes        = 10
	fieldCount        = 11
)

// formControl describes the keyboard focus order independently from the
// underlying data fields. Controls such as the key picker and delete action
// participate in navigation without pretending to be text inputs.
type formControl int

const (
	controlAlias formControl = iota
	controlHostname
	controlUser
	controlPort
	controlKeyFile
	controlKeyPicker
	controlPassword
	controlForwardAgent
	controlProxyJump
	controlLocalForward
	controlGroup
	controlNotes
	controlDelete
)

type model struct {
	list         list.Model
	rawGroups    []Group
	rawHosts     []Host // Source of truth for tree structure
	form         formState
	groupPrompt  groupPromptState
	filepicker   filepicker.Model
	spinner      spinner.Model
	state        state
	err          error
	quitting     bool
	sshToRun     *Host // If set, will exec ssh on quit
	firstLaunch  bool
	checkingHost string
	scanPending  map[string]bool
	scanning     bool // true while Docker scan in progress
	width        int  // terminal width
	height       int  // terminal height
	listDelete   listDeleteState
	status       statusState
	history      []HistoryEntry
	historyList  list.Model
	about        aboutState
	helpOpen     bool
	headerFrame  int
	pickerUse    filePickerPurpose
	keyInstall   keyInstallState
	rotation     rotationState
	hostTrust    hostTrustState
}

type formState struct {
	initialValues []string
	returnState   state
	discardArmed  bool
	inputs        []textinput.Model
	focus         formControl
	viewport      viewport.Model
	selectedHost  *Host  // For editing
	formError     string // inline form validation/action error
	deleteArmed   bool   // true when delete confirmation is armed
	testStatus    string // Status message for connection test
	testResult    bool   // true = success, false = failure
	testing       bool   // true while connection test in progress
	groupOptions  []string
	groupIndex    int
	groupCustom   bool
}

type groupPromptState struct {
	input  textinput.Model
	action string // create|rename
	target string // group id for rename
}

type aboutState struct {
	open  bool
	frame int
}

type statusState struct {
	message string
	isError bool
	version int
}

type listDeleteState struct {
	armed bool
	id    string
	kind  string // host|group
	label string
}

type modelSnapshot struct {
	rawGroups []Group
	rawHosts  []Host
	history   []HistoryEntry
}

func cloneGroups(groups []Group) []Group {
	if len(groups) == 0 {
		return nil
	}
	cloned := make([]Group, len(groups))
	copy(cloned, groups)
	return cloned
}

func cloneHosts(hosts []Host) []Host {
	if len(hosts) == 0 {
		return nil
	}
	cloned := make([]Host, len(hosts))
	for i := range hosts {
		cloned[i] = hosts[i]
		if len(hosts[i].Containers) > 0 {
			cloned[i].Containers = cloneHosts(hosts[i].Containers)
		}
	}
	return cloned
}

func cloneHistory(history []HistoryEntry) []HistoryEntry {
	if len(history) == 0 {
		return nil
	}
	cloned := make([]HistoryEntry, len(history))
	copy(cloned, history)
	return cloned
}

// flattenHostsImpl builds the flat list.Item slice from the host tree.
// When respectExpand is true, collapsed groups and unexpanded hosts hide their
// children (normal list view). When false, all children are always included
// (used before filter mode so collapsed items remain searchable).
func flattenHostsImpl(groups []Group, hosts []Host, respectExpand bool) []list.Item {
	var items []list.Item

	// Pinned hosts first under a synthetic group header.
	var pinnedIdx []int
	for i := range hosts {
		if hosts[i].Pinned && !hosts[i].IsContainer {
			pinnedIdx = append(pinnedIdx, i)
		}
	}
	if len(pinnedIdx) > 0 {
		items = append(items, groupItem{
			Group:     Group{ID: "__pinned__", Name: "★ Pinned", Expanded: true},
			HostCount: len(pinnedIdx),
		})
		for _, i := range pinnedIdx {
			h := hosts[i]
			h.ListIndent = 1
			items = append(items, h)
			if !respectExpand || h.Expanded {
				for j := range h.Containers {
					c := h.Containers[j]
					c.ParentID = h.ID
					c.ParentAlias, c.ParentHostname = h.Alias, h.Hostname
					c.ListIndent = 2
					items = append(items, c)
				}
			}
		}
	}

	// Ungrouped hosts.
	for i := range hosts {
		if hosts[i].GroupID != "" || (!respectExpand && hosts[i].Pinned) {
			continue
		}
		h := hosts[i]
		h.ListIndent = 0
		items = append(items, h)
		if !respectExpand || h.Expanded {
			for j := range h.Containers {
				c := h.Containers[j]
				c.ParentID = h.ID
				c.ParentAlias, c.ParentHostname = h.Alias, h.Hostname
				c.ListIndent = 1
				items = append(items, c)
			}
		}
	}

	// Then grouped hosts under each group row.
	for i := range groups {
		g := groups[i]
		hostCount := 0
		for j := range hosts {
			if hosts[j].GroupID == g.ID {
				hostCount++
			}
		}
		items = append(items, groupItem{Group: g, HostCount: hostCount})
		if respectExpand && !g.Expanded {
			continue
		}
		for j := range hosts {
			if hosts[j].GroupID != g.ID || (!respectExpand && hosts[j].Pinned) {
				continue
			}
			h := hosts[j]
			h.ListIndent = 1
			items = append(items, h)
			if !respectExpand || h.Expanded {
				for k := range h.Containers {
					c := h.Containers[k]
					c.ParentID = h.ID
					c.ParentAlias, c.ParentHostname = h.Alias, h.Hostname
					c.ListIndent = 2
					items = append(items, c)
				}
			}
		}
	}
	return items
}

func flattenHosts(groups []Group, hosts []Host) []list.Item {
	return flattenHostsImpl(groups, hosts, true)
}

// flattenAll includes every host and container regardless of expansion state.
// Used to populate the list before filter mode so collapsed items are searchable.
func flattenAll(groups []Group, hosts []Host) []list.Item {
	return flattenHostsImpl(groups, hosts, false)
}

// buildLastConnected returns a map of hostID → most-recent connection timestamp
// built from history (which is ordered newest-first).
func buildLastConnected(history []HistoryEntry) map[string]int64 {
	m := make(map[string]int64, len(history))
	for _, e := range history {
		if _, exists := m[e.HostID]; !exists {
			m[e.HostID] = e.Timestamp
		}
	}
	return m
}

func countContainers(hosts []Host) int {
	count := 0
	for _, h := range hosts {
		count += len(h.Containers)
	}
	return count
}

func newFormInputs() []textinput.Model {
	inputs := make([]textinput.Model, fieldCount)
	placeholders := []string{"my-server", "192.168.1.100", "root", "22", "optional key path", "", "yes to enable (-A)", "user@bastion:port", "5432:localhost:5432", "optional group name", "optional note"}
	for i := range inputs {
		t := textinput.New()
		t.Cursor.Style = lipgloss.NewStyle().Foreground(colorSecondary)
		t.Prompt = ""
		t.PromptStyle = lipgloss.NewStyle().Foreground(colorHighlight).Bold(true)
		t.TextStyle = lipgloss.NewStyle().Foreground(colorText)
		t.Placeholder = placeholders[i]
		t.PlaceholderStyle = lipgloss.NewStyle().Foreground(colorDimText)
		if i == fieldPassword {
			t.EchoMode = textinput.EchoPassword
			t.EchoCharacter = '•'
			t.Placeholder = "••••••••"
		}
		inputs[i] = t
	}
	return inputs
}

func newFormState(inputs []textinput.Model) formState {
	return formState{
		inputs:   inputs,
		focus:    controlAlias,
		viewport: viewport.New(0, 0),
	}
}

func initialModel() model {
	_, statErr := os.Stat(getConfigPath())
	groups, hosts, history, loadErr := loadConfig()
	var hostsUpdated bool
	hosts, hostsUpdated = ensureHostIDs(hosts)
	var groupsUpdated bool
	groups, groupsUpdated = ensureGroupIDs(groups)
	if hostsUpdated || groupsUpdated {
		if err := saveConfig(groups, hosts, history); err != nil {
			if loadErr != nil {
				loadErr = errors.Join(loadErr, err)
			} else {
				loadErr = err
			}
		}
	}

	// Separate keychain lookup warnings (non-fatal, shown as a timed status
	// message) from real config errors (shown as a permanent banner).
	var keychainWarning string
	if isKeychainLookupError(loadErr) {
		keychainWarning = loadErr.Error()
		loadErr = nil
	}
	items := flattenHosts(groups, hosts)

	delegate := hostDelegate{lastConnected: buildLastConnected(history)}
	l := list.New(items, delegate, 0, 0)
	l.Title = ""
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(true)
	l.SetShowTitle(false)
	l.SetShowHelp(false)
	l.Styles.Title = titleStyle

	inputs := newFormInputs()
	groupInput := textinput.New()
	groupInput.Prompt = "  Group Name  "
	groupInput.Placeholder = "e.g. prod"
	groupInput.PromptStyle = lipgloss.NewStyle().Foreground(colorHighlight).Bold(true)
	groupInput.TextStyle = lipgloss.NewStyle().Foreground(colorText)
	groupInput.PlaceholderStyle = lipgloss.NewStyle().Foreground(colorSubtle)
	groupInput.Cursor.Style = lipgloss.NewStyle().Foreground(colorSecondary)

	fp := filepicker.New()
	fp.AllowedTypes = []string{} // All files
	fp.CurrentDirectory, _ = os.UserHomeDir()
	fp.ShowHidden = true
	fp.Styles.Directory = fpDirStyle
	fp.Styles.File = fpFileStyle
	fp.Styles.Selected = fpSelectedStyle

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = spinnerStyle

	hl := list.New([]list.Item{}, delegate, 0, 0)
	hl.Title = ""
	hl.SetShowStatusBar(false)
	hl.SetFilteringEnabled(false)
	hl.SetShowTitle(false)
	hl.SetShowHelp(false)

	m := model{
		list:        l,
		firstLaunch: os.IsNotExist(statErr),
		rawGroups:   groups,
		rawHosts:    hosts,
		form:        newFormState(inputs),
		groupPrompt: groupPromptState{input: groupInput},
		filepicker:  fp,
		spinner:     sp,
		state:       stateList,
		err:         loadErr,
		history:     history,
		historyList: hl,
	}
	if keychainWarning != "" {
		m.status.message = keychainWarning
		m.status.isError = true
		m.status.version++
	}
	return m
}

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spinner.Tick, headerTick(), dockerRefreshTick()}
	if m.status.message != "" {
		cmds = append(cmds, statusClearCmd(m.status.version))
	}
	return tea.Batch(cmds...)
}

// --- Finder Helpers ---

func findHostIndexByID(hosts []Host, id string) int {
	for i := range hosts {
		if hosts[i].ID == id {
			return i
		}
	}
	return -1
}

func findGroupIndexByID(groups []Group, id string) int {
	for i := range groups {
		if groups[i].ID == id {
			return i
		}
	}
	return -1
}

func findGroupByName(groups []Group, name string) int {
	target := strings.ToLower(strings.TrimSpace(name))
	if target == "" {
		return -1
	}
	for i := range groups {
		if strings.ToLower(strings.TrimSpace(groups[i].Name)) == target {
			return i
		}
	}
	return -1
}

// --- Model Methods ---

func (m *model) focusInputs() tea.Cmd {
	cmds := make([]tea.Cmd, len(m.form.inputs))
	focusedField, hasField := fieldForFormControl(m.form.focus)
	for i := 0; i < len(m.form.inputs); i++ {
		editable := hasField && i == focusedField && m.formControlAcceptsText(m.form.focus)
		if editable {
			cmds[i] = m.form.inputs[i].Focus()
			// Put cursor at end so editing existing values behaves naturally.
			m.form.inputs[i].CursorEnd()
			m.form.inputs[i].PromptStyle = lipgloss.NewStyle().Foreground(colorPrimary).Bold(true)
			m.form.inputs[i].TextStyle = lipgloss.NewStyle().Foreground(colorText)
		} else {
			m.form.inputs[i].Blur()
			m.form.inputs[i].PromptStyle = lipgloss.NewStyle().Foreground(colorMuted)
			m.form.inputs[i].TextStyle = lipgloss.NewStyle().Foreground(colorText)
		}
	}
	return tea.Batch(cmds...)
}

func (m *model) resetForm() {
	m.form.testStatus = ""
	m.form.testing = false
	m.form.returnState = stateList
	m.form.discardArmed = false
	m.form.focus = controlAlias
	m.form.formError = ""
	m.form.deleteArmed = false
	for i := range m.form.inputs {
		m.form.inputs[i].Reset()
		m.form.inputs[i].Blur()
	}
	// New host defaults.
	m.form.inputs[fieldPort].SetValue("22")
	m.form.inputs[fieldPort].CursorEnd()
	m.form.inputs[fieldAlias].Focus()
	m.captureFormValues()
}

func (m *model) captureFormValues() {
	m.form.initialValues = make([]string, len(m.form.inputs))
	for i := range m.form.inputs {
		m.form.initialValues[i] = m.form.inputs[i].Value()
	}
}

func (m model) formDirty() bool {
	for i, value := range m.form.initialValues {
		if m.form.inputs[i].Value() != value {
			return true
		}
	}
	return false
}

func (m *model) leaveForm() {
	m.state = m.form.returnState
	if m.state == stateHistory {
		m.rebuildHistoryList()
	}
}

func fieldForFormControl(control formControl) (int, bool) {
	switch control {
	case controlAlias:
		return fieldAlias, true
	case controlHostname:
		return fieldHostname, true
	case controlUser:
		return fieldUser, true
	case controlPort:
		return fieldPort, true
	case controlKeyFile, controlKeyPicker:
		return fieldKeyFile, true
	case controlPassword:
		return fieldPassword, true
	case controlForwardAgent:
		return fieldForwardAgent, true
	case controlProxyJump:
		return fieldProxyJump, true
	case controlLocalForward:
		return fieldLocalForward, true
	case controlGroup:
		return fieldGroup, true
	case controlNotes:
		return fieldNotes, true
	default:
		return 0, false
	}
}

func (m model) formControlAcceptsText(control formControl) bool {
	if control == controlForwardAgent || control == controlKeyPicker || control == controlDelete {
		return false
	}
	if control == controlGroup && !m.form.groupCustom {
		return false
	}
	_, ok := fieldForFormControl(control)
	return ok
}

func (m *model) populateForm(h Host) {
	m.resetForm()
	m.form.inputs[fieldAlias].SetValue(h.Alias)
	m.form.inputs[fieldAlias].CursorEnd()
	m.form.inputs[fieldHostname].SetValue(h.Hostname)
	m.form.inputs[fieldHostname].CursorEnd()
	m.form.inputs[fieldUser].SetValue(h.User)
	m.form.inputs[fieldUser].CursorEnd()
	m.form.inputs[fieldPort].SetValue(h.Port)
	m.form.inputs[fieldPort].CursorEnd()
	m.form.inputs[fieldKeyFile].SetValue(h.IdentityFile)
	m.form.inputs[fieldKeyFile].CursorEnd()
	m.form.inputs[fieldPassword].SetValue(h.Password)
	m.form.inputs[fieldPassword].CursorEnd()
	if h.ForwardAgent {
		m.form.inputs[fieldForwardAgent].SetValue("yes")
	} else {
		m.form.inputs[fieldForwardAgent].SetValue("")
	}
	m.form.inputs[fieldForwardAgent].CursorEnd()
	m.form.inputs[fieldProxyJump].SetValue(h.ProxyJump)
	m.form.inputs[fieldProxyJump].CursorEnd()
	m.form.inputs[fieldLocalForward].SetValue(h.LocalForward)
	m.form.inputs[fieldLocalForward].CursorEnd()
	groupName := ""
	if h.GroupID != "" {
		if idx := findGroupIndexByID(m.rawGroups, h.GroupID); idx != -1 {
			groupName = m.rawGroups[idx].Name
		}
	}
	m.buildGroupOptions(groupName)
	m.form.inputs[fieldGroup].CursorEnd()
	m.form.inputs[fieldNotes].SetValue(h.Notes)
	m.form.inputs[fieldNotes].CursorEnd()
	m.captureFormValues()
}

func (m *model) saveFromForm() error {
	snapshot := m.snapshot()

	alias := strings.TrimSpace(m.form.inputs[fieldAlias].Value())
	if alias == "" {
		return fmt.Errorf("alias is required")
	}
	hostname := strings.TrimSpace(m.form.inputs[fieldHostname].Value())
	if hostname == "" {
		return fmt.Errorf("hostname is required")
	}
	if portStr := strings.TrimSpace(m.form.inputs[fieldPort].Value()); portStr != "" {
		n, err := strconv.Atoi(portStr)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("port must be a number between 1 and 65535")
		}
	}
	for i := range m.rawHosts {
		if strings.EqualFold(strings.TrimSpace(m.rawHosts[i].Alias), alias) {
			if m.form.selectedHost == nil || m.rawHosts[i].ID != m.form.selectedHost.ID {
				return fmt.Errorf("alias already exists: %s", alias)
			}
		}
	}

	fwdAgent := strings.ToLower(strings.TrimSpace(m.form.inputs[fieldForwardAgent].Value()))
	newHost := Host{
		ID:           "",
		Alias:        alias,
		Hostname:     hostname,
		User:         m.form.inputs[fieldUser].Value(),
		Port:         m.form.inputs[fieldPort].Value(),
		ProxyJump:    m.form.inputs[fieldProxyJump].Value(),
		LocalForward: m.form.inputs[fieldLocalForward].Value(),
		IdentityFile: m.form.inputs[fieldKeyFile].Value(),
		Notes:        m.form.inputs[fieldNotes].Value(),
		Password:     m.form.inputs[fieldPassword].Value(),
		ForwardAgent: fwdAgent == "yes" || fwdAgent == "1" || fwdAgent == "true",
	}
	groupName := strings.TrimSpace(m.form.inputs[fieldGroup].Value())
	if !m.form.groupCustom {
		if len(m.form.groupOptions) > 0 {
			selected := m.form.groupOptions[m.form.groupIndex]
			switch selected {
			case "(none)":
				groupName = ""
			case "+ New group...":
				return fmt.Errorf("new group selected but name not provided")
			default:
				groupName = selected
			}
		} else {
			groupName = ""
		}
	}

	if groupName == "" {
		newHost.GroupID = ""
	} else {
		groupIdx := findGroupByName(m.rawGroups, groupName)
		if groupIdx == -1 {
			m.rawGroups = append(m.rawGroups, Group{
				ID:       newGroupID(),
				Name:     groupName,
				Expanded: true,
			})
			groupIdx = len(m.rawGroups) - 1
		}
		newHost.GroupID = m.rawGroups[groupIdx].ID
	}

	if m.form.selectedHost != nil {
		// Update existing
		for i, h := range m.rawHosts {
			if h.ID == m.form.selectedHost.ID {
				// Preserve containers/expanded/pinned state
				newHost.ID = h.ID
				// An unavailable keychain leaves the field blank. Keep its reference
				// unless the user actually cleared a previously loaded password.
				if h.Password == "" && newHost.Password == "" {
					newHost.PasswordRef = h.PasswordRef
				}
				newHost.Containers = h.Containers
				newHost.Expanded = h.Expanded
				newHost.Pinned = h.Pinned
				m.rawHosts[i] = newHost
				break
			}
		}
	} else {
		newHost.ID = newHostID()
		m.rawHosts = append(m.rawHosts, newHost)
	}

	m.revealHost(newHost)
	if err := m.save(); err != nil {
		m.restoreSnapshot(snapshot)
		return fmt.Errorf("failed to save changes: %w", err)
	}
	return nil
}

func (m *model) save() error {
	if m.err != nil {
		return fmt.Errorf("resolve the config error and reopen Assho before saving: %w", m.err)
	}
	err := saveConfig(m.rawGroups, m.rawHosts, m.history)
	if err == nil {
		m.firstLaunch = false
	}
	return err
}

func (m *model) refreshDelegate() {
	m.list.SetDelegate(hostDelegate{lastConnected: buildLastConnected(m.history)})
}

func (m *model) rebuildHistoryList() {
	hostByID := make(map[string]*Host, len(m.rawHosts))
	for i := range m.rawHosts {
		hostByID[m.rawHosts[i].ID] = &m.rawHosts[i]
		for j := range m.rawHosts[i].Containers {
			child := &m.rawHosts[i].Containers[j]
			child.ParentID = m.rawHosts[i].ID
			hostByID[child.ID] = child
		}
	}

	var items []list.Item
	seen := map[string]bool{}
	var pruned bool
	var kept []HistoryEntry
	for _, entry := range m.history {
		h, exists := hostByID[entry.HostID]
		if !exists {
			// Host was deleted — drop it from stored history.
			pruned = true
			continue
		}
		kept = append(kept, entry)
		if seen[entry.HostID] {
			continue
		}
		seen[entry.HostID] = true
		items = append(items, *h)
	}
	if pruned {
		m.history = kept
		_ = m.save()
	}
	m.historyList.SetItems(items)
	m.refreshDelegate()
}

func (m *model) buildGroupOptions(selectedName string) {
	m.form.groupOptions = []string{"(none)"}
	for i := range m.rawGroups {
		m.form.groupOptions = append(m.form.groupOptions, m.rawGroups[i].Name)
	}
	m.form.groupOptions = append(m.form.groupOptions, "+ New group...")
	m.form.groupIndex = 0
	m.form.groupCustom = false

	target := strings.TrimSpace(selectedName)
	if target == "" {
		m.form.inputs[fieldGroup].SetValue("(none)")
		return
	}
	for i, opt := range m.form.groupOptions {
		if strings.EqualFold(opt, target) {
			m.form.groupIndex = i
			m.form.inputs[fieldGroup].SetValue(opt)
			return
		}
	}
	// Unknown group name: switch to custom mode with the provided name.
	m.form.groupCustom = true
	m.form.groupIndex = len(m.form.groupOptions) - 1
	m.form.inputs[fieldGroup].SetValue(target)
}

func (m *model) applyGroupSelectionToInput() {
	if m.form.groupCustom {
		return
	}
	if len(m.form.groupOptions) == 0 {
		m.form.inputs[fieldGroup].SetValue("(none)")
		return
	}
	if m.form.groupIndex < 0 {
		m.form.groupIndex = 0
	}
	if m.form.groupIndex >= len(m.form.groupOptions) {
		m.form.groupIndex = len(m.form.groupOptions) - 1
	}
	m.form.inputs[fieldGroup].SetValue(m.form.groupOptions[m.form.groupIndex])
}

func (m *model) deleteGroupByID(groupID string) error {
	snapshot := m.snapshot()

	for idx := range m.rawGroups {
		if m.rawGroups[idx].ID == groupID {
			m.rawGroups = append(m.rawGroups[:idx], m.rawGroups[idx+1:]...)
			break
		}
	}
	for i := range m.rawHosts {
		if m.rawHosts[i].GroupID == groupID {
			m.rawHosts[i].GroupID = ""
		}
	}
	m.refreshList()
	if err := m.save(); err != nil {
		m.restoreSnapshot(snapshot)
		return err
	}
	return nil
}

func (m *model) openGroupPrompt(action, targetID, initialName string) {
	m.state = stateGroupPrompt
	m.groupPrompt.action = action
	m.groupPrompt.target = targetID
	m.form.formError = ""
	m.groupPrompt.input.Reset()
	m.groupPrompt.input.SetValue(initialName)
	m.groupPrompt.input.CursorEnd()
	m.groupPrompt.input.Focus()
}

// moveItem reorders the selected item in the list by swapping it with its
// neighbor in the given direction (-1 = up, +1 = down). Groups swap with
// adjacent groups; hosts swap with the adjacent host in the same group.
// Returns a non-empty status message on error or no-op.
func (m *model) moveItem(direction int) string {
	sel := m.list.SelectedItem()
	if sel == nil {
		return ""
	}

	switch item := sel.(type) {
	case groupItem:
		idx := findGroupIndexByID(m.rawGroups, item.ID)
		if idx == -1 {
			return ""
		}
		newIdx := idx + direction
		if newIdx < 0 || newIdx >= len(m.rawGroups) {
			return ""
		}
		snapshot := m.snapshot()
		m.rawGroups[idx], m.rawGroups[newIdx] = m.rawGroups[newIdx], m.rawGroups[idx]
		m.refreshList()
		if err := m.save(); err != nil {
			m.restoreSnapshot(snapshot)
			return fmt.Sprintf("Failed to reorder: %v", err)
		}
		// Reselect the moved item.
		m.reselectItem(item.ID, true)
		return ""

	case Host:
		if item.IsContainer {
			return ""
		}
		idx := findHostIndexByID(m.rawHosts, item.ID)
		if idx == -1 {
			return ""
		}
		groupID := m.rawHosts[idx].GroupID

		// Find the neighbor in the same group.
		neighborIdx := -1
		if direction < 0 {
			for i := idx - 1; i >= 0; i-- {
				if m.rawHosts[i].GroupID == groupID {
					neighborIdx = i
					break
				}
			}
		} else {
			for i := idx + 1; i < len(m.rawHosts); i++ {
				if m.rawHosts[i].GroupID == groupID {
					neighborIdx = i
					break
				}
			}
		}
		if neighborIdx == -1 {
			return ""
		}

		snapshot := m.snapshot()
		m.rawHosts[idx], m.rawHosts[neighborIdx] = m.rawHosts[neighborIdx], m.rawHosts[idx]
		m.refreshList()
		if err := m.save(); err != nil {
			m.restoreSnapshot(snapshot)
			return fmt.Sprintf("Failed to reorder: %v", err)
		}
		// Reselect the moved item.
		m.reselectItem(item.ID, false)
		return ""
	}
	return ""
}

func (m *model) revealHost(h Host) {
	parent := h
	if h.IsContainer {
		if i := findHostIndexByID(m.rawHosts, h.ParentID); i >= 0 {
			m.rawHosts[i].Expanded = true
			parent = m.rawHosts[i]
		}
	}
	if i := findGroupIndexByID(m.rawGroups, parent.GroupID); i >= 0 && !parent.Pinned {
		m.rawGroups[i].Expanded = true
	}
	m.list.ResetFilter()
	m.refreshList()
	m.reselectItem(h.ID, false)
}

// Refresh against the current query before restoring the cursor. SetItems
// clears Bubbles' filtered rows until its returned command is applied.
func (m *model) refreshList() {
	selected := m.list.SelectedItem()
	index := m.list.Index()
	if m.list.FilterState() == list.Unfiltered {
		m.list.SetItems(flattenHosts(m.rawGroups, m.rawHosts))
	} else {
		cmd := m.list.SetItems(flattenAll(m.rawGroups, m.rawHosts))
		m.list, _ = m.list.Update(cmd())
		m.list.SetHeight(m.list.Height())
	}
	m.list.Select(max(0, min(index, len(m.list.VisibleItems())-1)))
	switch item := selected.(type) {
	case Host:
		if item.IsContainer {
			m.reselectItem(item.ParentID, false)
		}
		m.reselectItem(item.ID, false)
	case groupItem:
		m.reselectItem(item.ID, true)
	}
}

// reselectItem finds an item by ID in the flat list and selects it.
func (m *model) reselectItem(id string, isGroup bool) {
	for i, it := range m.list.VisibleItems() {
		if isGroup {
			if g, ok := it.(groupItem); ok && g.ID == id {
				m.list.Select(i)
				return
			}
		} else {
			if h, ok := it.(Host); ok && h.ID == id {
				m.list.Select(i)
				return
			}
		}
	}
}

func (m *model) clearListDeleteConfirm() {
	m.listDelete = listDeleteState{}
}

func (m model) connectToHost(h Host) (tea.Model, tea.Cmd) {
	trustHost := h
	if h.IsContainer && h.ParentID != "" {
		if parentIndex := findHostIndexByID(m.rawHosts, h.ParentID); parentIndex >= 0 {
			trustHost = m.rawHosts[parentIndex]
		}
	}
	return m, checkHostTrustCmd(pendingSSHAction{kind: sshActionConnect, host: h, trustHost: trustHost})
}

func (m model) connectToHostTrusted(h Host) (tea.Model, tea.Cmd) {
	m.clearListDeleteConfirm()
	snapshot := m.snapshot()
	m.history = recordHistory(h.ID, h.Alias, m.history)
	if err := m.save(); err != nil {
		m.restoreSnapshot(snapshot)
		m.status.message = fmt.Sprintf("Failed to save history: %v", err)
		m.status.isError = true
		m.status.version++
		return m, statusClearCmd(m.status.version)
	}
	m.refreshDelegate()
	m.sshToRun = &h
	return m, tea.Quit
}

func (m *model) snapshot() modelSnapshot {
	return modelSnapshot{
		rawGroups: cloneGroups(m.rawGroups),
		rawHosts:  cloneHosts(m.rawHosts),
		history:   cloneHistory(m.history),
	}
}

func (m *model) restoreSnapshot(snapshot modelSnapshot) {
	m.rawGroups = snapshot.rawGroups
	m.rawHosts = snapshot.rawHosts
	m.history = snapshot.history
	m.refreshList()
	m.rebuildHistoryList()
}
