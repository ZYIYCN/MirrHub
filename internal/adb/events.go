package adb

import (
	"bytes"
	"context"
	"fmt"
	"hash/fnv"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type PhoneEvent struct {
	ID      int64
	Date    int64
	Address string
	Body    string
	Type    int
}

var eventFieldPattern = regexp.MustCompile(`(?:^|, )([A-Za-z_]+)=`)
var rowIndexPattern = regexp.MustCompile(`^\d+\s+`)
var notificationWhenPattern = regexp.MustCompile(`(?m)^\s*when=(\d+)(?:/\d+)?\s*$`)
var notificationPackagePattern = regexp.MustCompile(`\bpkg=([^\s]+)`)
var notificationTagPattern = regexp.MustCompile(`\btag=(.*?)\s+importance=`)
var notificationCategoryPattern = regexp.MustCompile(`\bcategory=msg\b`)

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
	smsOutput, err := c.contentQuery(ctx, serial,
		"content", "query", "--uri", "content://sms",
		"--projection", "_id:address:date:body:type",
		"--where", "date >= "+after,
		"--sort", "date ASC")
	if err == nil {
		events := incomingSMSEvents(parsePhoneEvents(string(smsOutput), "address"))
		return phoneEventsAfter(events, afterMillis, afterID), nil
	}

	// AOSP exposes every received SMS through the root table, including messages
	// that OEM apps classify as notifications. Keep the inbox URI as a fallback
	// for ROMs that restrict root-table access to the shell user.
	inboxOutput, inboxErr := c.contentQuery(ctx, serial,
		"content", "query", "--uri", "content://sms/inbox",
		"--projection", "_id:address:date:body",
		"--where", "date >= "+after,
		"--sort", "date ASC")
	if inboxErr != nil {
		return nil, fmt.Errorf("read SMS table (%v) and inbox fallback: %w", err, inboxErr)
	}
	return phoneEventsAfter(parsePhoneEvents(string(inboxOutput), "address"), afterMillis, afterID), nil
}

// RecentSMSNotificationsAfter reads message text from active notifications
// published by the device's default SMS app. Some OEM messaging apps show
// service/verification messages in notifications without persisting them in
// the standard SMS provider, so this is used as a fallback source.
func (c *Client) RecentSMSNotificationsAfter(ctx context.Context, serial string, afterMillis, afterID int64) ([]PhoneEvent, error) {
	if afterMillis < 0 || afterID < 0 {
		return nil, fmt.Errorf("invalid phone event cursor")
	}
	packageName, err := c.defaultSMSPackage(ctx, serial)
	if err != nil {
		return nil, err
	}
	output, err := c.shell(ctx, serial, "dumpsys", "notification", "--noredact", "--package", packageName)
	if err != nil {
		return nil, fmt.Errorf("read SMS app notifications: %w", err)
	}
	return parseSMSNotificationEvents(string(output), packageName, afterMillis, afterID), nil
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
		eventType := -1
		if value, ok := fields["type"]; ok {
			if parsed, err := strconv.Atoi(value); err == nil {
				eventType = parsed
			}
		}
		events = append(events, PhoneEvent{ID: id, Date: date, Address: fields[addressField], Body: fields["body"], Type: eventType})
	}
	return events
}

func incomingSMSEvents(events []PhoneEvent) []PhoneEvent {
	filtered := events[:0]
	for _, event := range events {
		// AOSP uses 2-6 for sent, draft, outbox, failed, and queued messages.
		// Keep type 1 (inbox), type 0 (unspecified), and OEM-specific values so
		// vendor notification-message categories are not silently discarded.
		if event.Type == 0 || event.Type == 1 || event.Type > 6 {
			filtered = append(filtered, event)
		}
	}
	return filtered
}

// Some OEM SMS providers reject compound selections or ignore the requested
// sort order. Query the indexed date column with a simple predicate, then apply
// the exact date/id cursor locally so no message is skipped or duplicated.
func phoneEventsAfter(events []PhoneEvent, afterMillis, afterID int64) []PhoneEvent {
	sort.SliceStable(events, func(left, right int) bool {
		if events[left].Date == events[right].Date {
			return events[left].ID < events[right].ID
		}
		return events[left].Date < events[right].Date
	})
	filtered := events[:0]
	for _, event := range events {
		if event.Date > afterMillis || event.Date == afterMillis && event.ID > afterID {
			filtered = append(filtered, event)
		}
	}
	return filtered
}

func parseSMSNotificationEvents(output, smsPackage string, afterMillis, afterID int64) []PhoneEvent {
	var events []PhoneEvent
	for _, record := range strings.Split(output, "NotificationRecord(") {
		if record == "" {
			continue
		}
		headerEnd := strings.IndexByte(record, '\n')
		if headerEnd < 0 {
			continue
		}
		header := record[:headerEnd]
		packageMatch := notificationPackagePattern.FindStringSubmatch(header)
		if len(packageMatch) != 2 || packageMatch[1] != smsPackage {
			continue
		}
		tagMatch := notificationTagPattern.FindStringSubmatch(header)
		if len(tagMatch) != 2 || strings.Contains(tagMatch[1], "Aggregate_") {
			continue
		}
		if !notificationCategoryPattern.MatchString(header) && !strings.Contains(tagMatch[1], "sms::") {
			continue
		}
		whenMatch := notificationWhenPattern.FindStringSubmatch(record)
		if len(whenMatch) != 2 {
			continue
		}
		date, err := strconv.ParseInt(whenMatch[1], 10, 64)
		if err != nil || date < afterMillis {
			continue
		}
		address := notificationStringField(record, "title")
		body := notificationStringField(record, "bigText")
		if body == "" {
			body = notificationStringField(record, "text")
		}
		if strings.TrimSpace(body) == "" {
			continue
		}
		event := PhoneEvent{Date: date, Address: address, Body: strings.TrimSpace(body), Type: 1}
		event.ID = smsNotificationEventID(smsPackage, tagMatch[1], event)
		events = append(events, event)
	}
	return phoneEventsAfter(events, afterMillis, afterID)
}

func notificationStringField(record, field string) string {
	fieldPattern := regexp.MustCompile(`(?m)^\s+android\.` + regexp.QuoteMeta(field) + `=(?:String|CharSequence) \(`)
	fieldLocation := fieldPattern.FindStringIndex(record)
	if fieldLocation == nil {
		return ""
	}
	valueStart := fieldLocation[1]
	valueEnd := len(record)
	for _, location := range regexp.MustCompile(`(?m)^\s+android\.[A-Za-z0-9_.]+=|(?m)^\s+\}\s*$`).FindAllStringIndex(record[valueStart:], -1) {
		valueEnd = valueStart + location[0]
		break
	}
	value := strings.TrimSpace(record[valueStart:valueEnd])
	value = strings.TrimSuffix(value, ")")
	return strings.TrimSpace(value)
}

func smsNotificationEventID(smsPackage, tag string, event PhoneEvent) int64 {
	hash := fnv.New64a()
	_, _ = fmt.Fprintf(hash, "%s\x00%s\x00%d\x00%s\x00%s", smsPackage, tag, event.Date, event.Address, event.Body)
	id := int64(hash.Sum64() & 0x7fffffffffffffff)
	if id == 0 {
		return 1
	}
	return id
}
