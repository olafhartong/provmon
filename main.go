package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/0xrawsec/golang-etw/etw"
	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/eventlog"
)

// Windows API constants and structures
const (
	PROCESS_QUERY_INFORMATION = 0x0400
	PROCESS_VM_READ           = 0x0010
)

type PROCESSENTRY32 struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

// getProcessInfo retrieves process name and command line for a given PID
func getProcessInfo(pid uint32, debug bool) (processName string) {
	// Try multiple approaches to get process information

	// Approach 1: Try with PROCESS_QUERY_LIMITED_INFORMATION (works for more processes)
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err == nil {
		defer windows.CloseHandle(handle)

		// Get process name using GetModuleFileNameEx
		var size uint32 = 260
		buf := make([]uint16, size)
		err = windows.GetModuleFileNameEx(handle, 0, &buf[0], size)
		if err == nil {
			// Find the null terminator to get the actual length
			var length int
			for i, char := range buf {
				if char == 0 {
					length = i
					break
				}
			}
			if length > 0 {
				processName = windows.UTF16ToString(buf[:length])
				if debug {
					log.Printf("[DEBUG] Successfully got process name: %s for PID %d", processName, pid)
				}
			}
		} else if debug {
			log.Printf("[DEBUG] GetModuleFileNameEx failed for PID %d: %v", pid, err)
		}
	} else if debug {
		log.Printf("[DEBUG] OpenProcess with LIMITED_INFORMATION failed for PID %d: %v", pid, err)
	}

	// If first approach failed, try with full permissions
	if processName == "" {
		handle, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, pid)
		if err == nil {
			defer windows.CloseHandle(handle)

			var size uint32 = 260
			buf := make([]uint16, size)
			err = windows.GetModuleFileNameEx(handle, 0, &buf[0], size)
			if err == nil {
				var length int
				for i, char := range buf {
					if char == 0 {
						length = i
						break
					}
				}
				if length > 0 {
					processName = windows.UTF16ToString(buf[:length])
					if debug {
						log.Printf("[DEBUG] Successfully got process name with full permissions: %s for PID %d", processName, pid)
					}
				}
			} else if debug {
				log.Printf("[DEBUG] GetModuleFileNameEx with full permissions failed for PID %d: %v", pid, err)
			}
		} else if debug {
			log.Printf("[DEBUG] OpenProcess with full permissions failed for PID %d: %v", pid, err)
		}
	}

	return processName
}

// resolveProviderName attempts to resolve a provider GUID to its name
func resolveProviderName(providerGuid string) string {
	// Try to parse and resolve the provider using ETW
	if providerGuid != "" {
		// Remove braces if present
		guid := providerGuid
		if len(guid) > 2 && guid[0] == '{' && guid[len(guid)-1] == '}' {
			guid = guid[1 : len(guid)-1]
		}

		// Try to parse the provider
		provider, err := etw.ParseProvider(guid)
		if err == nil && provider.Name != "" {
			return provider.Name
		}

		// If that fails, try with the full GUID format
		provider, err = etw.ParseProvider(providerGuid)
		if err == nil && provider.Name != "" {
			return provider.Name
		}
	}

	return ""
}

// createEventLogSource creates the Provmon event log source if it doesn't exist
func createEventLogSource() error {
	// Try to open the event log source first
	_, err := eventlog.Open("Provmon")
	if err == nil {
		// Source already exists
		return nil
	}

	// Source doesn't exist, create it
	err = eventlog.InstallAsEventCreate("Provmon", eventlog.Info|eventlog.Warning|eventlog.Error)
	if err != nil {
		return fmt.Errorf("failed to create event log source: %v", err)
	}

	return nil
}

// writeToEventLog writes an event to the Windows Event Log
func writeToEventLog(providerGuid, providerName string, processID uint32, processName, registeredAt string) error {
	// Open the event log
	elog, err := eventlog.Open("Provmon")
	if err != nil {
		return fmt.Errorf("failed to open event log: %v", err)
	}
	defer elog.Close()

	// Format the event message as XML-compatible structured data
	eventData := fmt.Sprintf(
		"<Data Name=\"ProviderGuid\">%s</Data>"+
			"<Data Name=\"ProviderName\">%s</Data>"+
			"<Data Name=\"ProcessID\">%d</Data>"+
			"<Data Name=\"ProcessName\">%s</Data>"+
			"<Data Name=\"RegisteredAt\">%s</Data>",
		providerGuid, providerName, processID, processName, registeredAt)

	// Write the event with Event ID 1
	err = elog.Info(1, eventData)
	if err != nil {
		return fmt.Errorf("failed to write event: %v", err)
	}

	return nil
}

func main() {
	// Define command-line parameters
	outputFile := flag.String("output", "", "File to write the trace output")
	debug := flag.Bool("debug", false, "Enable debug output")
	eventLog := flag.Bool("eventlog", false, "Write events to Windows Event Log")
	flag.Parse()

	fmt.Printf("\n░       ░░░       ░░░░      ░░░  ░░░░  ░░  ░░░░  ░░░      ░░░   ░░░  ░\n")
	fmt.Printf("▒  ▒▒▒▒  ▒▒  ▒▒▒▒  ▒▒  ▒▒▒▒  ▒▒  ▒▒▒▒  ▒▒   ▒▒   ▒▒  ▒▒▒▒  ▒▒    ▒▒  ▒\n")
	fmt.Printf("▓       ▓▓▓       ▓▓▓  ▓▓▓▓  ▓▓▓  ▓▓  ▓▓▓        ▓▓  ▓▓▓▓  ▓▓  ▓  ▓  ▓\n")
	fmt.Printf("█  ████████  ███  ███  ████  ████    ████  █  █  ██  ████  ██  ██    █\n")
	fmt.Printf("█  ████████  ████  ███      ██████  █████  ████  ███      ███  ███   █\n\n")
	fmt.Printf("Provider Monitor v0.1 - by @olafhartong - /? help \n")

	// Fixed provider configuration for Microsoft-Windows-Kernel-EventTracing
	providerGUID := "{b675ec37-bdb6-4648-bc92-f3fdc74d3ca2}"
	providerName := "Microsoft-Windows-Kernel-EventTracing"
	targetEventID := uint16(8)

	// Creating the trace (producer part)
	s := etw.NewRealTimeSession("provmon")
	defer s.Stop()

	// Create provider with the specific GUID
	providerID := etw.Provider{
		GUID: providerGUID,
	}

	// Enable the provider with maximum capture settings
	if err := s.EnableProvider(providerID); err != nil {
		log.Fatalf("[!] Failed to enable provider: %v", err)
	}

	log.Printf("[i] Provider Monitor started")
	log.Printf("[i] Provider: %s (%s)", providerName, providerGUID)
	log.Printf("[i] Monitoring Event ID: %d", targetEventID)
	log.Printf("[i] Note: If you're not seeing all events, try running with elevated privileges\n")

	// Initialize event log if requested
	if *eventLog {
		if err := createEventLogSource(); err != nil {
			log.Printf("[!] Failed to create event log source: %v", err)
			log.Printf("[!] Event log functionality will be disabled")
		} else {
			log.Printf("[i] Event log source 'Provmon' created/verified")
		}
	}

	// Consuming from the trace
	c := etw.NewRealTimeConsumer(context.Background())
	defer c.Stop()
	log.Printf("[i] Started consuming events ... (Ctrl-c to end)")

	c.FromSessions(s)

	// Open file if outputFile is specified
	var file *os.File
	var err error
	var tableModel *TableModel
	var eventChan chan EventData

	if *outputFile != "" || *eventLog {
		if *outputFile != "" {
			file, err = os.Create(*outputFile)
			if err != nil {
				log.Fatalf("[!] Failed to create output file: %v", err)
			}
			defer file.Close()
		}
		// When eventlog is enabled, we'll output to console instead of TUI
	} else {
		// Initialize table interface for console output
		eventChan = make(chan EventData, 1000) // Larger buffer for events
		model := NewTableModel(eventChan)
		tableModel = &model
	}

	// Process events
	go func() {
		for e := range c.Events {
			// Only process Event ID 8
			if e.System.EventID != targetEventID {
				continue
			}

			// Extract the required fields
			providerGuid := ""
			providerName := ""
			if e.EventData != nil {
				// Access ProviderName from EventData directly (this contains the GUID)
				if name, exists := e.EventData["ProviderName"]; exists {
					if nameStr, ok := name.(string); ok {
						providerGuid = nameStr
					}
				}
			}

			// Resolve the provider name from the GUID
			providerName = resolveProviderName(providerGuid)

			processID := e.System.Execution.ProcessID
			systemTime := e.System.TimeCreated.SystemTime

			// Get process information
			processName := getProcessInfo(processID, *debug)

			// Add debug info if process name is empty
			if processName == "" && *debug {
				log.Printf("[DEBUG] Could not resolve process name for PID %d", processID)
			}

			// Create output data
			outputData := map[string]interface{}{
				"ProviderGuid": providerGuid,
				"ProviderName": providerName,
				"ProcessID":    processID,
				"ProcessName":  processName,
				"RegisteredAt": systemTime,
			}

			// Convert to JSON
			eventJSON, err := json.MarshalIndent(outputData, "", "  ")
			if err != nil {
				log.Printf("[!] Failed to marshal event: %v", err)
				continue
			}

			// Output event in JSON to file or console
			if file != nil {
				file.WriteString(string(eventJSON) + "\n")
				file.Sync()
			} else if eventChan != nil {
				// Send event to table interface
				eventData := EventData{
					ProviderGuid: providerGuid,
					ProviderName: providerName,
					ProcessID:    processID,
					ProcessName:  processName,
					RegisteredAt: systemTime,
				}
				select {
				case eventChan <- eventData:
					// Event sent successfully
				default:
					// Channel is full, drop the event
					log.Printf("[WARN] Event channel full, dropping event")
				}
			}

			// Write to event log if enabled
			if *eventLog {
				if err := writeToEventLog(providerGuid, providerName, processID, processName, systemTime.String()); err != nil {
					log.Printf("[!] Failed to write to event log: %v", err)
				}
			}
		}
	}()

	if err := c.Start(); err != nil {
		log.Fatalf("[!] Failed to start consumer: %v", err)
	}

	// Handle exit signals to clean up
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Start the appropriate interface
	if file != nil || *eventLog {
		// File output mode or eventlog mode - wait for signal
		<-sigChan
		log.Println("[~] Shutting down... Bye! 👋")
	} else {
		// Table interface mode - start Bubble Tea
		p := tea.NewProgram(*tableModel)
		if _, err := p.Run(); err != nil {
			log.Fatalf("[!] Failed to start table interface: %v", err)
		}
	}
}
