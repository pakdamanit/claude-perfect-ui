package app

import "testing"

func TestPendingQueue(t *testing.T) {
	op := func(o, c string) string {
		return `{"type":"queue-operation","operation":"` + o + `","content":"` + c + `"}` + "\n"
	}
	log := op("enqueue", "first") + op("enqueue", "second") + op("enqueue", "<task-notification>x</task-notification>") +
		op("enqueue", "third") + op("remove", "first") + op("dequeue", "") + `{"type":"user","message":{}}` + "\n"
	got := pendingQueue(log)
	// first: removed; dequeue without content takes the oldest left (second); the notification is hidden
	if len(got) != 1 || got[0]["text"] != "third" || got[0]["terminal"] != true {
		t.Fatalf("got %v", got)
	}
	if got := pendingQueue(op("enqueue", "a") + op("dequeue", "a")); len(got) != 0 {
		t.Fatalf("delivered message still listed: %v", got)
	}
}
