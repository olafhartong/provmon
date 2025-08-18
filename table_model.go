package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// EventData represents a single event row
type EventData struct {
	ProviderGuid string
	ProviderName string
	ProcessID    uint32
	ProcessName  string
	RegisteredAt time.Time
}

// AddEventMsg is a message to add an event to the table
type AddEventMsg EventData

// TableModel represents the table UI model
type TableModel struct {
	table          table.Model
	events         []EventData
	filteredEvents []EventData
	searchInput    string
	searching      bool
	width          int
	height         int
	eventChan      chan EventData
	autoScroll     bool
}

// NewTableModel creates a new table model
func NewTableModel(eventChan chan EventData) TableModel {
	columns := []table.Column{
		{Title: "Time", Width: 10},
		{Title: "Provider Name", Width: 40},
		{Title: "Provider GUID", Width: 40},
		{Title: "Process ID", Width: 6},
		{Title: "Process Name", Width: 65},
	}

	t := table.New(
		table.WithColumns(columns),
		table.WithFocused(true),
		table.WithHeight(20),
	)

	s := table.DefaultStyles()
	s.Header = s.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("240")).
		BorderBottom(true).
		Bold(true)
	s.Selected = s.Selected.
		Foreground(lipgloss.Color("229")).
		Background(lipgloss.Color("57")).
		Bold(false)
	t.SetStyles(s)

	return TableModel{
		table:          t,
		events:         make([]EventData, 0),
		filteredEvents: make([]EventData, 0),
		searchInput:    "",
		searching:      false,
		eventChan:      eventChan,
		autoScroll:     true,
	}
}

// AddEventCmd creates a command to add an event to the table
func AddEventCmd(event EventData) tea.Cmd {
	return func() tea.Msg {
		return AddEventMsg(event)
	}
}

// updateTableRows updates the table with current events (filtered if searching)
func (m *TableModel) updateTableRows() {
	eventsToShow := m.events
	if m.searching && m.searchInput != "" {
		eventsToShow = m.filteredEvents
	}

	rows := make([]table.Row, len(eventsToShow))
	for i, event := range eventsToShow {
		rows[i] = table.Row{
			event.RegisteredAt.Format("15:04:05"),
			truncateString(event.ProviderName, 42),
			truncateString(event.ProviderGuid, 38),
			fmt.Sprintf("%d", event.ProcessID),
			truncateString(event.ProcessName, 62),
		}
	}
	m.table.SetRows(rows)

	// Auto-scroll to the bottom if enabled and not searching
	if m.autoScroll && !m.searching && len(rows) > 0 {
		m.table.SetCursor(len(rows) - 1)
	}
}

// filterEvents filters events based on search input
func (m *TableModel) filterEvents() {
	if m.searchInput == "" {
		m.filteredEvents = m.events
		return
	}

	searchLower := strings.ToLower(m.searchInput)
	filtered := make([]EventData, 0)

	for _, event := range m.events {
		if strings.Contains(strings.ToLower(event.ProviderName), searchLower) ||
			strings.Contains(strings.ToLower(event.ProviderGuid), searchLower) ||
			strings.Contains(strings.ToLower(event.ProcessName), searchLower) ||
			strings.Contains(fmt.Sprintf("%d", event.ProcessID), searchLower) {
			filtered = append(filtered, event)
		}
	}

	m.filteredEvents = filtered
}

// truncateString truncates a string to the specified length
func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

// tickMsg is a message sent by the ticker
type tickMsg time.Time

// tick returns a command that sends a tick message every 10ms
func tick() tea.Cmd {
	return tea.Tick(10*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// Init initializes the table model
func (m TableModel) Init() tea.Cmd {
	return tick()
}

// Update handles messages and updates the model
func (m TableModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tickMsg:
		// Check for new events from the channel - consume multiple events per tick
		eventsAdded := false
		for {
			select {
			case event := <-m.eventChan:
				m.events = append(m.events, event)
				eventsAdded = true
			default:
				// No more events available
				if eventsAdded {
					m.updateTableRows()
				}
				return m, tick()
			}
		}
	case AddEventMsg:
		// Add the event to the model
		event := EventData(msg)
		m.events = append(m.events, event)
		m.updateTableRows()
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "/":
			m.searching = true
			return m, nil
		case ",":
			// Toggle auto-scroll
			m.autoScroll = !m.autoScroll
			return m, nil
		case "esc":
			if m.searching {
				m.searching = false
				m.searchInput = ""
				m.filteredEvents = m.events
				m.updateTableRows()
			}
			return m, nil
		case "enter":
			if m.searching {
				m.searching = false
				m.filterEvents()
				m.updateTableRows()
			}
			return m, nil
		case "backspace":
			if m.searching && len(m.searchInput) > 0 {
				m.searchInput = m.searchInput[:len(m.searchInput)-1]
				m.filterEvents()
				m.updateTableRows()
			}
			return m, nil
		default:
			if m.searching && len(msg.String()) == 1 {
				m.searchInput += msg.String()
				m.filterEvents()
				m.updateTableRows()
				return m, nil
			}
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.table.SetHeight(msg.Height - 4) // Leave room for search bar and status
	}

	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

// View renders the table
func (m TableModel) View() string {
	var s strings.Builder

	// Title
	s.WriteString(lipgloss.NewStyle().Bold(true).Render("ProvMon - Provider Monitor\n\n"))

	// Search bar
	if m.searching {
		searchStyle := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("62")).
			Padding(0, 1)
		s.WriteString(searchStyle.Render(fmt.Sprintf("Search: %s_", m.searchInput)))
		s.WriteString("\n\n")
	} else {
		helpText := "Press '/' to search, ',' to toggle auto-scroll, 'q' to quit"
		if m.autoScroll {
			helpText += " | Auto-scroll: ON"
		} else {
			helpText += " | Auto-scroll: OFF"
		}
		s.WriteString(lipgloss.NewStyle().Faint(true).Render(helpText + "\n\n"))
	}

	// Table
	s.WriteString(m.table.View())

	// Status bar
	status := fmt.Sprintf("Events: %d", len(m.events))
	if m.searching && m.searchInput != "" {
		status += fmt.Sprintf(" | Filtered: %d", len(m.filteredEvents))
	}
	if m.autoScroll {
		status += " | Auto-scroll: ON"
	} else {
		status += " | Auto-scroll: OFF"
	}
	s.WriteString("\n" + lipgloss.NewStyle().Faint(true).Render(status))

	return s.String()
}
