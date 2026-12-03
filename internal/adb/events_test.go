package adb

import "testing"

func TestPhoneEventsAfterSortsAndAppliesDateIDCursor(t *testing.T) {
	events := []PhoneEvent{
		{ID: 9, Date: 2000, Body: "newest"},
		{ID: 4, Date: 1000, Body: "already sent"},
		{ID: 6, Date: 1000, Body: "same millisecond"},
		{ID: 8, Date: 1500, Body: "middle"},
	}

	got := phoneEventsAfter(events, 1000, 4)
	wantIDs := []int64{6, 8, 9}
	if len(got) != len(wantIDs) {
		t.Fatalf("filtered events = %v, want IDs %v", got, wantIDs)
	}
	for index, wantID := range wantIDs {
		if got[index].ID != wantID {
			t.Fatalf("event %d ID = %d, want %d", index, got[index].ID, wantID)
		}
	}
}

func TestParsePhoneEventsHandlesSMSRows(t *testing.T) {
	output := "Row: 1 _id=42, address=10086, date=1733200000000, body=验证码 123456, type=1\n" +
		"Row: 0 _id=41, address=10690000, date=1733199999000, body=通知内容, type=1\n"

	events := phoneEventsAfter(incomingSMSEvents(parsePhoneEvents(output, "address")), 0, 0)
	if len(events) != 2 {
		t.Fatalf("parsed %d SMS rows, want 2", len(events))
	}
	if events[0].ID != 41 || events[0].Address != "10690000" || events[0].Body != "通知内容" {
		t.Fatalf("first SMS = %+v", events[0])
	}
	if events[1].ID != 42 || events[1].Body != "验证码 123456" {
		t.Fatalf("second SMS = %+v", events[1])
	}
}

func TestIncomingSMSEventsRejectsOutgoingRows(t *testing.T) {
	events := []PhoneEvent{
		{ID: 1, Type: 1, Body: "received notification"},
		{ID: 2, Type: 0, Body: "unspecified notification"},
		{ID: 3, Type: 20, Body: "OEM notification category"},
		{ID: 4, Type: 2, Body: "sent message"},
		{ID: 5, Type: 3, Body: "draft message"},
		{ID: 6, Type: 4, Body: "outbox message"},
		{ID: 7, Type: 5, Body: "failed outgoing message"},
		{ID: 8, Type: 6, Body: "queued outgoing message"},
	}

	got := incomingSMSEvents(events)
	if len(got) != 3 || got[0].ID != 1 || got[1].ID != 2 || got[2].ID != 3 {
		t.Fatalf("incoming SMS events = %+v, want inbox and OEM notification IDs 1, 2, and 3", got)
	}
}

func TestParseSMSNotificationEventsReadsOnlyRecentMessageRecords(t *testing.T) {
	output := `NotificationRecord(0x1: pkg=com.android.mms user=UserHandle{0} id=0 tag=com.android.mms:sms::31 importance=4 key=k: Notification(channel=messages category=msg actions=2)
            when=2000/2000
            extras={
                android.title=String (Service)
                android.text=String (A recent preview)
                android.bigText=String (Full first line,
full second line of the complete SMS.
)
            }
NotificationRecord(0x2: pkg=com.android.mms user=UserHandle{0} id=0 tag=0|com.android.mms|g:Aggregate_AlertingSection importance=4 key=k: Notification(channel=messages)
            when=3000/3000
            extras={
                android.title=String (Messages)
                android.text=String (Summary)
            }
NotificationRecord(0x3: pkg=com.other.app user=UserHandle{0} id=0 tag=other importance=4 key=k: Notification(channel=messages category=msg)
            when=4000/4000
            extras={
                android.title=String (Other)
                android.text=String (Not an SMS)
            }
`

	got := parseSMSNotificationEvents(output, "com.android.mms", 1000, 0)
	if len(got) != 1 {
		t.Fatalf("notification events = %+v, want one recent SMS notification", got)
	}
	if got[0].Date != 2000 || got[0].Address != "Service" || got[0].Body != "Full first line,\nfull second line of the complete SMS." {
		t.Fatalf("notification event = %+v", got[0])
	}
	if got[0].ID <= 0 {
		t.Fatalf("notification event ID = %d, want a positive stable ID", got[0].ID)
	}
	if again := parseSMSNotificationEvents(output, "com.android.mms", 1000, 0); again[0].ID != got[0].ID {
		t.Fatalf("notification ID changed between polls: %d then %d", got[0].ID, again[0].ID)
	}
}
