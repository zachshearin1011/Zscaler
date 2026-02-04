# Quick Start Guide

## Building and Running

1. **Build and start the service:**
   ```bash
   docker-compose up --build
   ```

2. **The service will be available at:**
   ```
   http://localhost:8080
   ```

## Testing

1. **Using the test script:**
   ```bash
   ./test.sh
   ```

2. **Or manually with curl:**
   ```bash
   curl -X POST http://localhost:8080/ \
     -H "Content-Type: application/x-ndjson" \
     --data-binary @initial-dataset-01.ndjson
   ```

## Output

- CSV files are written to the `output/` directory
- Files are named based on the first event's timestamp in each 5-minute interval
- Files remain open until their 5-minute interval has passed
- Multiple requests can contribute to the same CSV file if they fall within the same interval

## How It Works

1. The service receives POST requests with newline-delimited JSON (NDJSON) payloads
2. Events are streamed and parsed line-by-line (handles large payloads efficiently)
3. Events are grouped into 5-minute intervals based on their `time` field
4. Each interval starts when the first event in that interval is encountered
5. CSV files are created with headers and events are appended as they arrive
6. Files are automatically closed 30 seconds after their interval ends
7. The service responds with 200 OK immediately after reading the request payload

## Example

If you send events with timestamps:
- `2024-07-01T02:03:04Z` → Creates interval starting at 02:03:04
- `2024-07-01T02:08:04Z` → Creates new interval starting at 02:08:04 (5 minutes later)
- `2024-07-01T02:13:04Z` → Creates new interval starting at 02:13:04 (5 minutes later)

Each CSV file will contain events within its 5-minute window.
