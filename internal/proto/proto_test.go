package proto

import (
	"encoding/json"
	"testing"
)

func TestEventContextIsSerialized(t *testing.T) {
	got, err := json.Marshal(Event{Type: "team_usage", Model: "worker", In: 120, Out: 40, Context: 120})
	if err != nil {
		t.Fatal(err)
	}
	var decoded Event
	if err := json.Unmarshal(got, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Context != 120 {
		t.Fatalf("context = %d, want 120", decoded.Context)
	}
}
