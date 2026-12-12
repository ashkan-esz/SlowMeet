package signaling

import (
	"encoding/json"
	"strings"
	"testing"

	"SlowMeet/internal/meeting"
)

func TestHandStateValidateRejectsNegativeVersion(t *testing.T) {
	raised := true
	base := Message{Version: ProtocolVersion, Type: TypeHandState, ParticipantID: "p1", HandRaised: &raised}

	for _, version := range []int64{0, 1, 42} {
		msg := base
		msg.HandVersion = version
		if err := msg.Validate(); err != nil {
			t.Fatalf("hand_version %d rejected: %v", version, err)
		}
	}
	msg := base
	msg.HandVersion = -1
	if err := msg.Validate(); err == nil {
		t.Fatal("negative hand_version accepted")
	}
}

func TestHandVersionIsOmittedFromRosterAndWhenAbsent(t *testing.T) {
	participant := meeting.Participant{ID: "p1", Name: "A", HandVersion: 9}
	roster, err := json.Marshal(participant)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(roster), "hand_version") {
		t.Fatalf("roster participant leaked hand_version: %s", roster)
	}

	raised := false
	unversioned, err := json.Marshal(Message{Version: ProtocolVersion, Type: TypeHandState, ParticipantID: "p1", HandRaised: &raised})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(unversioned), "hand_version") {
		t.Fatalf("zero version must stay absent on the wire: %s", unversioned)
	}

	versioned, err := json.Marshal(Message{Version: ProtocolVersion, Type: TypeHandState, ParticipantID: "p1", HandRaised: &raised, HandVersion: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(versioned), `"hand_version":7`) {
		t.Fatalf("hand_state missing hand_version: %s", versioned)
	}
}
