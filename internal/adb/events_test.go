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
		{ID: 2, Type: 2, Body: "sent message"},
		{ID: 3, Type: 5, Body: "failed outgoing message"},
	}

	got := incomingSMSEvents(events)
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("incoming SMS events = %+v, want only ID 1", got)
	}
}
