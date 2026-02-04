package main

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// UserEvent represents a single user event from the NDJSON payload
type UserEvent struct {
	Time        string  `json:"time"`
	UUID        string  `json:"uuid"`
	ID          int64   `json:"id"`
	Active      bool    `json:"active"`
	Email       string  `json:"email"`
	Phone       string  `json:"phone"`
	Description string  `json:"description"`
	Credits     float64 `json:"credits"`
}

// FileManager manages open CSV files for different 5-minute intervals
type FileManager struct {
	files map[string]*OpenFile
	mu    sync.RWMutex
	dir   string
}

// OpenFile represents an open CSV file with its writer
type OpenFile struct {
	file        *os.File
	writer      *csv.Writer
	start       time.Time
	end         time.Time
	firstEvent  time.Time // First event time for filename
	mu          sync.Mutex
}

var fileManager *FileManager

func init() {
	// Create output directory if it doesn't exist
	outputDir := "output"
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		log.Fatalf("Failed to create output directory: %v", err)
	}

	fileManager = &FileManager{
		files: make(map[string]*OpenFile),
		dir:   outputDir,
	}

	// Start background goroutine to close expired files
	go fileManager.closeExpiredFiles()
}

// findOrCreateFile finds an existing file that can contain this event, or creates a new one
// An event fits into an interval if: intervalStart <= eventTime < intervalEnd
func (fm *FileManager) findOrCreateFile(eventTime time.Time) (*OpenFile, error) {
	fm.mu.RLock()
	// Check if event fits into any existing interval
	for _, openFile := range fm.files {
		openFile.mu.Lock()
		if !eventTime.Before(openFile.start) && eventTime.Before(openFile.end) {
			openFile.mu.Unlock()
			fm.mu.RUnlock()
			return openFile, nil
		}
		openFile.mu.Unlock()
	}
	fm.mu.RUnlock()

	// No existing interval fits, create a new one
	fm.mu.Lock()
	defer fm.mu.Unlock()

	// Double-check after acquiring write lock (another goroutine might have created it)
	for _, openFile := range fm.files {
		openFile.mu.Lock()
		if !eventTime.Before(openFile.start) && eventTime.Before(openFile.end) {
			openFile.mu.Unlock()
			return openFile, nil
		}
		openFile.mu.Unlock()
	}

	// Create new interval starting at this event's time
	intervalStart := eventTime
	intervalEnd := intervalStart.Add(5 * time.Minute)
	key := intervalStart.Format(time.RFC3339Nano)

	// Create filename based on first data point (the event time itself)
	filename := fmt.Sprintf("%s.csv", eventTime.Format("2006-01-02T15-04-05Z"))
	filepath := filepath.Join(fm.dir, filename)

	file, err := os.OpenFile(filepath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to create file: %w", err)
	}

	writer := csv.NewWriter(file)

	// Write header if file is new (empty)
	fileInfo, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("failed to stat file: %w", err)
	}

	if fileInfo.Size() == 0 {
		header := []string{"time", "uuid", "id", "active", "email", "phone", "description", "credits"}
		if err := writer.Write(header); err != nil {
			file.Close()
			return nil, fmt.Errorf("failed to write header: %w", err)
		}
		writer.Flush()
	}

	openFile = &OpenFile{
		file:       file,
		writer:     writer,
		start:      intervalStart,
		end:        intervalEnd,
		firstEvent: eventTime,
	}

	fm.files[key] = openFile
	return openFile, nil
}

// writeEvent writes an event to the appropriate CSV file
func (fm *FileManager) writeEvent(event UserEvent) error {
	eventTime, err := time.Parse(time.RFC3339Nano, event.Time)
	if err != nil {
		// Try parsing without nanoseconds
		eventTime, err = time.Parse(time.RFC3339, event.Time)
		if err != nil {
			return fmt.Errorf("failed to parse time: %w", err)
		}
	}

	openFile, err := fm.findOrCreateFile(eventTime)
	if err != nil {
		return err
	}

	openFile.mu.Lock()
	defer openFile.mu.Unlock()

	record := []string{
		event.Time,
		event.UUID,
		fmt.Sprintf("%d", event.ID),
		fmt.Sprintf("%t", event.Active),
		event.Email,
		event.Phone,
		event.Description,
		fmt.Sprintf("%f", event.Credits),
	}

	if err := openFile.writer.Write(record); err != nil {
		return fmt.Errorf("failed to write record: %w", err)
	}

	openFile.writer.Flush()
	if err := openFile.writer.Error(); err != nil {
		return fmt.Errorf("failed to flush writer: %w", err)
	}

	return nil
}

// closeExpiredFiles periodically checks and closes files whose intervals have passed
func (fm *FileManager) closeExpiredFiles() {
	ticker := time.NewTicker(30 * time.Second) // Check every 30 seconds
	defer ticker.Stop()

	for range ticker.C {
		now := time.Now()
		var keysToClose []string

		fm.mu.RLock()
		for key, openFile := range fm.files {
			openFile.mu.Lock()
			if now.After(openFile.end) {
				keysToClose = append(keysToClose, key)
			}
			openFile.mu.Unlock()
		}
		fm.mu.RUnlock()

		if len(keysToClose) > 0 {
			fm.mu.Lock()
			for _, key := range keysToClose {
				if openFile, exists := fm.files[key]; exists {
					openFile.mu.Lock()
					openFile.writer.Flush()
					openFile.file.Close()
					openFile.mu.Unlock()
					delete(fm.files, key)
				}
			}
			fm.mu.Unlock()
		}
	}
}

// handlePost processes incoming POST requests with NDJSON payloads
func handlePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Create a scanner to read the request body line by line
	scanner := bufio.NewScanner(r.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024) // Increase buffer size for large lines

	lineCount := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}

		var event UserEvent
		if err := json.Unmarshal(line, &event); err != nil {
			log.Printf("Error unmarshaling JSON line %d: %v", lineCount+1, err)
			continue
		}

		if err := fileManager.writeEvent(event); err != nil {
			log.Printf("Error writing event: %v", err)
			// Continue processing other events
		}

		lineCount++
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Error reading request body: %v", err)
		http.Error(w, "Error reading request body", http.StatusInternalServerError)
		return
	}

	// Respond with 200 OK as soon as we finish reading
	w.WriteHeader(http.StatusOK)
	io.WriteString(w, fmt.Sprintf("Processed %d events\n", lineCount))
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	http.HandleFunc("/", handlePost)

	log.Printf("Server starting on port %s", port)
	log.Printf("Output directory: %s", fileManager.dir)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatalf("Server failed: %v", err)
	}
}
