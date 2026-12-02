package adb

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type PhoneEvent struct {
	ID      int64
	Date    int64
	Address string
	Body    string
}

var eventFieldPattern = regexp.MustCompile(`(?:^|, )([A-Za-z_]+)=`)
var rowIndexPattern = regexp.MustCompile(`^\d+\s+`)

// RecentMissedCalls reads missed calls newer than afterMillis through the ADB shell identity.
func (c *Client) RecentMissedCalls(ctx context.Context, serial string, afterMillis int64) ([]PhoneEvent, error) {
	return c.RecentMissedCallsAfter(ctx, serial, afterMillis, 0)
}

// RecentMissedCallsAfter reads only records after the persisted date/id cursor.
func (c *Client) RecentMissedCallsAfter(ctx context.Context, serial string, afterMillis, afterID int64) ([]PhoneEvent, error) {
	if afterMillis < 0 {
		return nil, fmt.Errorf("invalid phone event cursor")
	}
	if afterID < 0 {
		return nil, fmt.Errorf("invalid phone event ID")
	}
	after := strconv.FormatInt(afterMillis, 10)
	id := strconv.FormatInt(afterID, 10)
	callsOutput, err := c.contentQuery(ctx, serial,
		"content", "query", "--uri", "content://call_log/calls",
		"--projection", "_id:number:date:type",
		"--where", "type=3 AND (date > "+after+" OR (date = "+after+" AND _id > "+id+"))",
		"--sort", "date ASC")
	if err != nil {
		return nil, fmt.Errorf("read missed call log: %w", err)
	}
	return parsePhoneEvents(string(callsOutput), "number"), nil
}

// RecentSMS reads received SMS newer than afterMillis through the ADB shell identity.
func (c *Client) RecentSMS(ctx context.Context, serial string, afterMillis int64) ([]PhoneEvent, error) {
	return c.RecentSMSAfter(ctx, serial, afterMillis, 0)
}

// RecentSMSAfter reads only records after the persisted date/id cursor.
func (c *Client) RecentSMSAfter(ctx context.Context, serial string, afterMillis, afterID int64) ([]PhoneEvent, error) {
	if afterMillis < 0 {
		return nil, fmt.Errorf("invalid phone event cursor")
	}
	if afterID < 0 {
		return nil, fmt.Errorf("invalid phone event ID")
	}
	after := strconv.FormatInt(afterMillis, 10)
	id := strconv.FormatInt(afterID, 10)
	smsOutput, err := c.contentQuery(ctx, serial,
		"content", "query", "--uri", "content://sms/inbox",
		"--projection", "_id:address:date:body",
		"--where", "date > "+after+" OR (date = "+after+" AND _id > "+id+")",
		"--sort", "date ASC")
	if err != nil {
		return nil, fmt.Errorf("read SMS inbox: %w", err)
	}
	return parsePhoneEvents(string(smsOutput), "address"), nil
}

// RecentPhoneEvents reads both event types. Independent methods allow callers to
// isolate provider timeouts and preserve successful results when one provider fails.
func (c *Client) RecentPhoneEvents(ctx context.Context, serial string, afterMillis int64) ([]PhoneEvent, []PhoneEvent, error) {
	calls, callErr := c.RecentMissedCalls(ctx, serial, afterMillis)
	sms, smsErr := c.RecentSMS(ctx, serial, afterMillis)
	if callErr != nil {
		return calls, sms, callErr
	}
	if smsErr != nil {
		return calls, sms, smsErr
	}
	return calls, sms, nil
}

type contentQueryChunk struct {
	data []byte
	err  error
}

func (c *Client) contentQuery(ctx context.Context, serial string, args ...string) ([]byte, error) {
	if serial == "" || strings.ContainsAny(serial, "\x00\r\n") {
		return nil, fmt.Errorf("invalid ADB serial")
	}
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = shellQuote(arg)
	}
	command := exec.CommandContext(ctx, c.path, "-s", serial, "shell", strings.Join(quoted, " "))
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("open ADB content query output: %w", err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return nil, fmt.Errorf("start ADB content query: %w", err)
	}

	chunks := make(chan contentQueryChunk, 4)
	readerDone := make(chan struct{})
	defer close(readerDone)
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, readErr := stdout.Read(buffer)
			if n > 0 {
				data := append([]byte(nil), buffer[:n]...)
				select {
				case chunks <- contentQueryChunk{data: data}:
				case <-readerDone:
					return
				}
			}
			if readErr != nil {
				select {
				case chunks <- contentQueryChunk{err: readErr}:
				case <-readerDone:
				}
				return
			}
		}
	}()

	var output bytes.Buffer
	var settleTimer *time.Timer
	var settled <-chan time.Time
	stopTimer := func() {
		if settleTimer != nil && !settleTimer.Stop() {
			select {
			case <-settleTimer.C:
			default:
			}
		}
	}
	defer stopTimer()
	for {
		select {
		case chunk := <-chunks:
			if len(chunk.data) > 0 {
				output.Write(chunk.data)
				if contentQueryComplete(output.Bytes()) {
					stopTimer()
					settleTimer = time.NewTimer(250 * time.Millisecond)
					settled = settleTimer.C
				}
			}
			if chunk.err != nil {
				waitErr := command.Wait()
				if contentQueryComplete(output.Bytes()) {
					return output.Bytes(), nil
				}
				if waitErr == nil {
					waitErr = chunk.err
				}
				return nil, fmt.Errorf("ADB content query failed: %w: %s", waitErr, strings.TrimSpace(stderr.String()))
			}
		case <-settled:
			_ = command.Process.Kill()
			_ = command.Wait()
			return output.Bytes(), nil
		case <-ctx.Done():
			_ = command.Process.Kill()
			_ = command.Wait()
			return nil, fmt.Errorf("ADB content query timed out: %w: %s", ctx.Err(), strings.TrimSpace(stderr.String()))
		}
	}
}

func contentQueryComplete(output []byte) bool {
	text := string(output)
	return strings.Contains(text, "Row:") || strings.Contains(text, "No result found")
}

func parsePhoneEvents(output, addressField string) []PhoneEvent {
	rows := strings.Split(output, "Row:")
	events := make([]PhoneEvent, 0, len(rows))
	for _, row := range rows {
		row = strings.TrimSpace(row)
		if row == "" || strings.HasPrefix(row, "No result found") {
			continue
		}
		// Android prefixes each result with "Row: <index> "; remove the index so
		// the first projected field (normally _id) is parsed like later fields.
		row = rowIndexPattern.ReplaceAllString(row, "")
		fields := make(map[string]string)
		matches := eventFieldPattern.FindAllStringSubmatchIndex(row, -1)
		for i, match := range matches {
			key := row[match[2]:match[3]]
			valueStart := match[1]
			valueEnd := len(row)
			if i+1 < len(matches) {
				valueEnd = matches[i+1][0]
			}
			fields[key] = strings.TrimSpace(strings.TrimSuffix(row[valueStart:valueEnd], ","))
		}
		id, idErr := strconv.ParseInt(fields["_id"], 10, 64)
		date, dateErr := strconv.ParseInt(fields["date"], 10, 64)
		if idErr != nil || dateErr != nil {
			continue
		}
		events = append(events, PhoneEvent{ID: id, Date: date, Address: fields[addressField], Body: fields["body"]})
	}
	return events
}
