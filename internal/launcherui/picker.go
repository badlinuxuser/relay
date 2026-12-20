// Package launcherui is the small full-screen interface that `relay start` shows before it runs a
// program: the model picker of Claude Code and Codex. It looks like the lists of Relay's own interface
// (green accent, a quiet full-width highlight on the chosen row) and sits in the middle of the screen.
package launcherui

import (
	"errors"
	"fmt"
	"math"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	colText  = "#E6E8EA"
	colDim   = "#5C6168"
	colSelFg = "#F1F4F6"
)


// ErrCancelled is returned when the user leaves the picker with esc or ctrl+c.
var ErrCancelled = errors.New("model selection cancelled")

// Options describe one choice.
type Options struct {
	Title   string   // what is chosen: "Claude Code · Default model"
	Step    string   // shown at the right of the title: "1/4"; may be empty
	Models  []string // ids, in the order to show them
	Current string   // the id to start on (the default model of Relay); may be empty
	Theme   Theme    // colours; the zero value is the green of the small mode
}

func (o Options) theme() Theme {
	if o.Theme.Accent == "" {
		return ThemeFor("small")
	}
	return o.Theme
}

type pickerModel struct {
	o         Options
	query     []rune
	shown     []string
	sel, top  int
	w, h      int
	selected  string
	cancelled bool
}

func newPicker(o Options) pickerModel {
	m := pickerModel{o: o}
	m.refilter()
	for i, id := range m.shown {
		if id == o.Current {
			m.sel = i
			break
		}
	}
	return m.fix()
}

func (m *pickerModel) refilter() {
	words := strings.Fields(strings.ToLower(string(m.query)))
	var out []string
	for _, id := range m.o.Models {
		low := strings.ToLower(id)
		ok := true
		for _, w := range words {
			if !strings.Contains(low, w) {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, id)
		}
	}
	m.shown = out
}

func (m pickerModel) boxWidth() int { return min(max(m.w-4, 36), 86) }

func (m pickerModel) visibleRows() int { return min(max(m.h-11, 3), 12) }

// fix keeps the chosen row inside the visible part of the list.
func (m pickerModel) fix() pickerModel {
	n := len(m.shown)
	if n == 0 {
		m.sel, m.top = 0, 0
		return m
	}
	if m.sel >= n {
		m.sel = n - 1
	}
	if m.sel < 0 {
		m.sel = 0
	}
	rows := m.visibleRows()
	if m.sel < m.top {
		m.top = m.sel
	}
	if m.sel >= m.top+rows {
		m.top = m.sel - rows + 1
	}
	if m.top < 0 {
		m.top = 0
	}
	return m
}

func (m pickerModel) Init() tea.Cmd { return nil }

func (m pickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m.fix(), nil
	case tea.MouseMsg:
		switch {
		case msg.Button == tea.MouseButtonWheelUp:
			m.sel--
			return m.fix(), nil
		case msg.Button == tea.MouseButtonWheelDown:
			m.sel++
			return m.fix(), nil
		case msg.Button == tea.MouseButtonLeft && msg.Action == tea.MouseActionPress:
			if i, ok := m.rowAt(msg.X, msg.Y); ok {
				m.selected = m.shown[i]
				return m, tea.Quit
			}
		}
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "enter":
			if len(m.shown) > 0 {
				m.selected = m.shown[m.sel]
				return m, tea.Quit
			}
			return m, nil
		case "esc", "ctrl+c":
			m.cancelled = true
			return m, tea.Quit
		case "up", "ctrl+p", "shift+tab":
			m.sel--
		case "down", "ctrl+n", "tab":
			m.sel++
		case "pgup":
			m.sel -= m.visibleRows()
		case "pgdown":
			m.sel += m.visibleRows()
		case "home":
			m.sel = 0
		case "end":
			m.sel = len(m.shown) - 1
		case "backspace":
			if n := len(m.query); n > 0 {
				m.query = m.query[:n-1]
				m.refilter()
				m.sel, m.top = 0, 0
			}
		case "ctrl+u":
			m.query = nil
			m.refilter()
			m.sel, m.top = 0, 0
		default:
			if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
				add := msg.Runes
				if msg.Type == tea.KeySpace {
					add = []rune{' '}
				}
				m.query = append(append([]rune(nil), m.query...), add...)
				m.refilter()
				m.sel, m.top = 0, 0
			}
		}
		return m.fix(), nil
	}
	return m, nil
}

// rowAt is the row of the list under the mouse, if any.
func (m pickerModel) rowAt(x, y int) (int, bool) {
	box := m.render()
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	left := int(math.Round(float64(m.w-bw) / 2))
	top := int(math.Round(float64(m.h-bh) / 2))
	if x < left+1 || x >= left+bw-1 {
		return 0, false
	}
	row := y - (top + 1 + 4) // the border, then the title, a blank line, the search and a blank line
	if row < 0 || row >= m.visibleRows() {
		return 0, false
	}
	i := m.top + row
	if i >= len(m.shown) {
		return 0, false
	}
	return i, true
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return "…"
	}
	return string(r[:n-1]) + "…"
}

func providerName(id string) string {
	if i := strings.Index(id, "/"); i > 0 {
		return id[:i]
	}
	return "Relay"
}

func (m pickerModel) row(id string, selected bool, inner int) string {
	prov := providerName(id)
	if id == m.o.Current {
		prov += " ★"
	}
	provW := lipgloss.Width(prov)
	idW := inner - 2 - provW - 2
	if idW < 8 {
		prov, provW = "", 0
		idW = inner - 2
	}
	name := truncate(id, idW)
	pad := max(0, inner-2-lipgloss.Width(name)-provW)
	th := m.o.theme()
	if selected {
		bg := lipgloss.Color(th.Highlight())
		mark := lipgloss.NewStyle().Foreground(lipgloss.Color(th.Accent)).Background(bg).Bold(true).Render("❯ ")
		body := lipgloss.NewStyle().Foreground(lipgloss.Color(colSelFg)).Background(bg).Bold(true).
			Width(inner - 2).MaxWidth(inner - 2).Render(name + strings.Repeat(" ", pad) + prov)
		return mark + body
	}
	text := lipgloss.NewStyle().Foreground(lipgloss.Color(colText))
	dim := lipgloss.NewStyle().Foreground(lipgloss.Color(colDim))
	return "  " + text.Render(name) + strings.Repeat(" ", pad) + dim.Render(prov)
}

// render draws the box without placing it on the screen.
func (m pickerModel) render() string {
	bw := m.boxWidth()
	inner := bw - 4
	fg := func(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }
	th := m.o.theme()
	accent, text, dim := fg(th.Accent), fg(colText), fg(colDim)

	title := accent.Bold(true).Render("◆ Relay") + "  " + text.Bold(true).Render(truncate(m.o.Title, max(8, inner-14)))
	if m.o.Step != "" {
		right := dim.Render(m.o.Step)
		title += strings.Repeat(" ", max(1, inner-lipgloss.Width(title)-lipgloss.Width(right))) + right
	}
	search := accent.Render("❯ ") + dim.Render("type to search…")
	if len(m.query) > 0 {
		search = accent.Render("❯ ") + text.Render(string(m.query)) + accent.Render("▏")
	}
	lines := []string{title, "", search, ""}
	rows := m.visibleRows()
	for i := 0; i < rows; i++ {
		idx := m.top + i
		switch {
		case idx < len(m.shown):
			lines = append(lines, m.row(m.shown[idx], idx == m.sel, inner))
		case len(m.shown) == 0 && i == 0:
			lines = append(lines, dim.Render("  no models match"))
		default:
			lines = append(lines, "")
		}
	}
	pos := 0
	if len(m.shown) > 0 {
		pos = m.sel + 1
	}
	count := dim.Render(fmt.Sprintf("%d/%d", pos, len(m.shown)))
	help := dim.Render("↑↓ select · enter choose · esc cancel")
	if inner < 52 {
		help = dim.Render("enter choose · esc cancel")
	}
	lines = append(lines, "", help+strings.Repeat(" ", max(1, inner-lipgloss.Width(help)-lipgloss.Width(count)))+count)
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color(th.Soft)).
		Padding(0, 1).Width(bw - 2).Render(strings.Join(lines, "\n"))
}

func (m pickerModel) View() string {
	if m.w == 0 || m.h == 0 {
		return ""
	}
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, m.render())
}

// Pick shows the picker and returns the chosen id.
func Pick(o Options) (string, error) {
	if len(o.Models) == 0 {
		return "", errors.New("Relay has no models to choose from")
	}
	p := tea.NewProgram(newPicker(o), tea.WithAltScreen(), tea.WithMouseCellMotion())
	result, err := p.Run()
	if err != nil {
		return "", err
	}
	picked, ok := result.(pickerModel)
	if !ok || picked.cancelled || picked.selected == "" {
		return "", ErrCancelled
	}
	return picked.selected, nil
}

// PickModel is Pick with just a title.
func PickModel(title string, models []string) (string, error) {
	return Pick(Options{Title: title, Models: models})
}
