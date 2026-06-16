package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type screen int

const (
	screenList screen = iota
	screenForm
	screenResult
)

type formKind int

const (
	formAddEdit formKind = iota
	formConnect
	formPair
	formPairManual
)

// ---- messages & commands ----

type devicesMsg struct {
	devices map[string]connectedDevice
	err     error
}

type actionMsg struct{ res adbResult }

func refreshCmd() tea.Msg {
	devs, err := adbDevices()
	return devicesMsg{devices: devs, err: err}
}

func connectCmd(host string) tea.Cmd {
	return func() tea.Msg { return actionMsg{adbConnect(host)} }
}

func disconnectCmd(host string) tea.Cmd {
	return func() tea.Msg { return actionMsg{adbDisconnect(host)} }
}

func pairCmd(host, code string) tea.Cmd {
	return func() tea.Msg { return actionMsg{adbPair(host, code)} }
}

type scrcpyMsg struct {
	serial string
	err    error
}

func scrcpyCmd(serial string) tea.Cmd {
	return func() tea.Msg { return scrcpyMsg{serial: serial, err: startScrcpy(serial)} }
}

// ---- model ----

type model struct {
	cfg       *Config
	screen    screen
	cursor    int
	connected map[string]connectedDevice
	status    string

	// form
	formKind  formKind
	formTitle string
	inputs    []textinput.Model
	labels    []string
	focusIdx  int
	editIndex int
	formErr   string

	// after a successful manual pair, remember this IP
	pendingSaveIP string

	// result
	result adbResult

	width    int
	height   int
	quitting bool
}

func newModel(cfg *Config) model {
	return model{cfg: cfg, screen: screenList, connected: map[string]connectedDevice{}}
}

func (m model) Init() tea.Cmd {
	return refreshCmd
}

// ---- update ----

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case devicesMsg:
		if msg.err != nil {
			m.status = errStyle.Render("adb devices: " + msg.err.Error())
		} else {
			m.connected = msg.devices
		}
		return m, nil

	case scrcpyMsg:
		if msg.err != nil {
			m.status = errStyle.Render("scrcpy: " + msg.err.Error())
		} else {
			m.status = okStyle.Render("📱 scrcpy launched for " + msg.serial)
		}
		return m, nil

	case actionMsg:
		m.result = msg.res
		m.screen = screenResult
		// On a successful manual pair, persist the bare IP for later connects.
		if !msg.res.failed && m.pendingSaveIP != "" {
			if m.cfg.indexByIP(m.pendingSaveIP) < 0 {
				m.cfg.Upsert(Device{Name: m.pendingSaveIP, IP: m.pendingSaveIP, Port: "5555"})
				_ = m.cfg.Save()
				m.result.output += fmt.Sprintf("\n\nSaved %s to your devices.", m.pendingSaveIP)
			}
		}
		m.pendingSaveIP = ""
		return m, refreshCmd

	case tea.KeyMsg:
		switch m.screen {
		case screenList:
			return m.updateList(msg)
		case screenForm:
			return m.updateForm(msg)
		case screenResult:
			m.screen = screenList
			m.status = ""
			return m, refreshCmd
		}
	}
	return m, nil
}

func (m model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(m.cfg.Devices)
	switch msg.String() {
	case "q", "ctrl+c":
		m.quitting = true
		return m, tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < n-1 {
			m.cursor++
		}
	case "r":
		m.status = "Refreshing…"
		return m, refreshCmd
	case "a":
		m.startAddEditForm(-1)
		return m, m.focusFirst()
	case "m":
		m.startPairManualForm()
		return m, m.focusFirst()
	case "enter", "c":
		if n > 0 {
			m.startConnectForm(m.cursor)
			return m, m.focusFirst()
		}
	case "p":
		if n > 0 {
			m.startPairForm(m.cursor)
			return m, m.focusFirst()
		}
	case "s":
		if n > 0 {
			d := m.cfg.Devices[m.cursor]
			if serial, ok := serialForIP(m.connected, d.IP); ok {
				m.status = "⏳ Launching scrcpy…"
				return m, scrcpyCmd(serial)
			}
			m.status = errStyle.Render("Connect the device before mirroring.")
		}
	case "e":
		if n > 0 {
			m.startAddEditForm(m.cursor)
			return m, m.focusFirst()
		}
	case "x":
		if n > 0 {
			d := m.cfg.Devices[m.cursor]
			// Disconnect the actual connected serial, which may be on an
			// ephemeral port rather than the saved default port.
			if serial, ok := serialForIP(m.connected, d.IP); ok {
				m.status = "⏳ Disconnecting " + serial
				return m, disconnectCmd(serial)
			}
			m.status = "Not connected."
		}
	case "d":
		if n > 0 {
			removed := m.cfg.Devices[m.cursor].displayName()
			m.cfg.Remove(m.cursor)
			_ = m.cfg.Save()
			if m.cursor >= len(m.cfg.Devices) && m.cursor > 0 {
				m.cursor--
			}
			m.status = "Removed " + removed
		}
	}
	return m, nil
}

func (m model) updateForm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.screen = screenList
		m.formErr = ""
		return m, nil
	case "tab", "down":
		return m, m.setFocus(m.focusIdx + 1)
	case "shift+tab", "up":
		return m, m.setFocus(m.focusIdx - 1)
	case "enter":
		return m.submitForm()
	}
	cmd := m.updateInputs(msg)
	return m, cmd
}

func (m *model) submitForm() (tea.Model, tea.Cmd) {
	val := func(i int) string { return strings.TrimSpace(m.inputs[i].Value()) }

	switch m.formKind {
	case formAddEdit:
		name, ip, port := val(0), val(1), val(2)
		if ip == "" {
			m.formErr = "IP address is required."
			return m, nil
		}
		if port == "" {
			port = "5555"
		}
		if name == "" {
			name = ip
		}
		d := Device{Name: name, IP: ip, Port: port}
		// If editing changed the IP, drop the old entry first.
		if m.editIndex >= 0 && m.editIndex < len(m.cfg.Devices) {
			old := m.cfg.Devices[m.editIndex]
			if old.IP != ip {
				m.cfg.Remove(m.editIndex)
			}
		}
		m.cfg.Upsert(d)
		_ = m.cfg.Save()
		m.status = "Saved " + d.displayName()
		m.screen = screenList
		return m, nil

	case formConnect:
		d := m.cfg.Devices[m.editIndex]
		port := val(0)
		if port == "" {
			port = "5555"
		}
		d.Port = port
		m.cfg.Upsert(d)
		_ = m.cfg.Save()
		host := hostFor(d.IP, port)
		m.status = "⏳ Connecting to " + host
		m.screen = screenList
		return m, connectCmd(host)

	case formPair:
		d := m.cfg.Devices[m.editIndex]
		port, code := val(0), val(1)
		if port == "" || code == "" {
			m.formErr = "Pairing port and code are both required."
			return m, nil
		}
		host := hostFor(d.IP, port)
		m.status = "⏳ Pairing with " + host
		m.screen = screenList
		return m, pairCmd(host, code)

	case formPairManual:
		hostport, code := val(0), val(1)
		if hostport == "" || code == "" {
			m.formErr = "ip:port and pairing code are both required."
			return m, nil
		}
		if !strings.Contains(hostport, ":") {
			m.formErr = "Enter the full ip:port shown on the phone."
			return m, nil
		}
		m.pendingSaveIP = ipPart(hostport)
		m.status = "⏳ Pairing with " + hostport
		m.screen = screenList
		return m, pairCmd(hostport, code)
	}
	return m, nil
}

// ---- form builders ----

func (m *model) startAddEditForm(idx int) {
	m.editIndex = idx
	m.formKind = formAddEdit
	m.labels = []string{"Name", "IP address", "Default port"}
	var d Device
	if idx >= 0 {
		d = m.cfg.Devices[idx]
		m.formTitle = "Edit device"
	} else {
		m.formTitle = "Add device"
	}
	m.inputs = []textinput.Model{
		newInput("My phone", d.Name),
		newInput("192.168.1.42", d.IP),
		newInput("5555", d.Port),
	}
	m.beginForm()
}

func (m *model) startConnectForm(idx int) {
	m.editIndex = idx
	m.formKind = formConnect
	d := m.cfg.Devices[idx]
	m.formTitle = "Connect to " + d.displayName()
	port := d.Port
	if port == "" {
		port = "5555"
	}
	m.labels = []string{"Port"}
	m.inputs = []textinput.Model{newInput("5555", port)}
	m.beginForm()
}

func (m *model) startPairForm(idx int) {
	m.editIndex = idx
	m.formKind = formPair
	d := m.cfg.Devices[idx]
	m.formTitle = "Pair with " + d.displayName()
	m.labels = []string{"Pairing port", "Pairing code"}
	m.inputs = []textinput.Model{
		newInput("37123", ""),
		newInput("123456", ""),
	}
	m.beginForm()
}

func (m *model) startPairManualForm() {
	m.editIndex = -1
	m.formKind = formPairManual
	m.formTitle = "Pair (manual entry)"
	m.labels = []string{"ip:port", "Pairing code"}
	m.inputs = []textinput.Model{
		newInput("192.168.1.42:37123", ""),
		newInput("123456", ""),
	}
	m.beginForm()
}

func (m *model) beginForm() {
	m.screen = screenForm
	m.focusIdx = 0
	m.formErr = ""
}

// ---- input helpers ----

func newInput(placeholder, value string) textinput.Model {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.SetValue(value)
	ti.CharLimit = 64
	ti.Width = 32
	return ti
}

func (m *model) focusFirst() tea.Cmd {
	return m.setFocus(0)
}

func (m *model) setFocus(i int) tea.Cmd {
	if len(m.inputs) == 0 {
		return nil
	}
	if i < 0 {
		i = len(m.inputs) - 1
	}
	if i >= len(m.inputs) {
		i = 0
	}
	m.focusIdx = i
	var cmd tea.Cmd
	for j := range m.inputs {
		if j == i {
			cmd = m.inputs[j].Focus()
		} else {
			m.inputs[j].Blur()
		}
	}
	return cmd
}

func (m *model) updateInputs(msg tea.Msg) tea.Cmd {
	cmds := make([]tea.Cmd, len(m.inputs))
	for i := range m.inputs {
		m.inputs[i], cmds[i] = m.inputs[i].Update(msg)
	}
	return tea.Batch(cmds...)
}

// ---- view ----

func (m model) View() string {
	if m.quitting {
		return ""
	}
	switch m.screen {
	case screenForm:
		return m.viewForm()
	case screenResult:
		return m.viewResult()
	default:
		return m.viewList()
	}
}

func (m model) viewList() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(" adbc — adb device manager "))
	b.WriteString("\n\n")

	if len(m.cfg.Devices) == 0 {
		b.WriteString(dimStyle.Render("  No saved devices yet.\n"))
		b.WriteString(dimStyle.Render("  Press [a] to add one, or [m] to pair a new device manually.\n"))
	} else {
		for i, d := range m.cfg.Devices {
			prefix := "  "
			line := fmt.Sprintf("%-18s %-22s", d.displayName(), d.IP+":"+portOr(d.Port))
			if i == m.cursor {
				prefix = selectStyle.Render("▌ ")
				line = selectStyle.Render(line)
			}
			b.WriteString(prefix + line + "  " + m.badge(d.IP) + "\n")
		}
	}

	b.WriteString("\n")
	if m.status != "" {
		b.WriteString("  " + m.status + "\n\n")
	}
	help := "↑/↓ move · [enter] connect · [p] pair · [s] mirror · [a] add · [m] manual pair · [e] edit · [x] disconnect · [d] delete · [r] refresh · [q] quit"
	b.WriteString(helpStyle.Render(help))
	return appStyle.Render(b.String())
}

func (m model) badge(ip string) string {
	st, ok := stateForIP(m.connected, ip)
	if !ok {
		return dimStyle.Render("○ offline")
	}
	if st == "device" {
		return okStyle.Render("● connected")
	}
	return warnStyle.Render("● " + st)
}

func (m model) viewForm() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(" " + m.formTitle + " "))
	b.WriteString("\n\n")
	for i, in := range m.inputs {
		label := m.labels[i]
		if i == m.focusIdx {
			label = selectStyle.Render("▌ " + label)
		} else {
			label = "  " + dimStyle.Render(label)
		}
		b.WriteString(label + "\n  " + in.View() + "\n\n")
	}
	if m.formErr != "" {
		b.WriteString("  " + errStyle.Render(m.formErr) + "\n\n")
	}
	b.WriteString(helpStyle.Render("[tab] next field · [enter] submit · [esc] cancel"))
	return appStyle.Render(b.String())
}

func (m model) viewResult() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render(" " + m.result.title + " "))
	b.WriteString("\n\n")
	box := okBoxStyle
	status := okStyle.Render("✔ success")
	if m.result.failed {
		box = errBoxStyle
		status = errStyle.Render("✗ failed")
	}
	b.WriteString("  " + status + "\n\n")
	out := m.result.output
	if out == "" {
		out = "(no output)"
	}
	b.WriteString(box.Render(out) + "\n\n")
	b.WriteString(helpStyle.Render("press any key to return"))
	return appStyle.Render(b.String())
}

// ---- small helpers ----

func (d Device) displayName() string {
	if d.Name != "" {
		return d.Name
	}
	return d.IP
}

func hostFor(ip, port string) string {
	if port == "" {
		port = "5555"
	}
	return ip + ":" + port
}

func portOr(p string) string {
	if p == "" {
		return "5555"
	}
	return p
}

func ipPart(hostport string) string {
	if i := strings.LastIndex(hostport, ":"); i >= 0 {
		return hostport[:i]
	}
	return hostport
}

// ---- styles ----

var (
	appStyle    = lipgloss.NewStyle().Padding(1, 2)
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("0")).Background(lipgloss.Color("12"))
	selectStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	helpStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	okBoxStyle  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("10")).Padding(0, 1)
	errBoxStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("9")).Padding(0, 1)
)
