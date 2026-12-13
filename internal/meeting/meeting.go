package meeting

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

var (
	ErrMeetingFull         = errors.New("meeting is full")
	ErrInvalidName         = errors.New("name must be between 1 and 32 characters")
	ErrParticipantNotFound = errors.New("participant not found")
)

type Participant struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	JoinedAt   time.Time `json:"joined_at"`
	RaisedHand bool      `json:"raised_hand"`
	HandOrder  int       `json:"hand_order,omitempty"`
	// HandVersion stamps the newest change to this participant's hand record
	// (raise, lower, or a queue renumber caused by someone else). It is only
	// sent on hand_state messages, never in roster snapshots.
	HandVersion int64 `json:"-"`
}

type Meeting struct {
	mu            sync.RWMutex
	max           int
	participants  map[string]Participant
	raisedHandIDs []string
	// handVersion is the meeting-wide hand counter. Each stamped change takes
	// the next value; versions are compared per participant, never room-wide.
	handVersion int64
}

func New(maxParticipants int) *Meeting {
	return &Meeting{max: maxParticipants, participants: make(map[string]Participant)}
}

// maxNameRunes is the longest display name, counted in characters.
const maxNameRunes = 32

// Join adds a participant. A name someone in the room already uses gets
// "-2", "-3", ... appended, so the returned name can differ from the request.
func (m *Meeting) Join(name string) (Participant, error) {
	return m.JoinIgnoring(name, nil)
}

// JoinIgnoring is Join, except that the names of the participants ignore
// reports do not count as taken. The hub passes the seats held for a
// reconnect: someone who reloads the page joins again while the old seat is
// still held, and must keep the name instead of becoming "name-2".
func (m *Meeting) JoinIgnoring(name string, ignore func(id string) bool) (Participant, error) {
	name = strings.TrimSpace(name)
	if !validName(name) {
		return Participant{}, ErrInvalidName
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.participants) >= m.max {
		return Participant{}, ErrMeetingFull
	}
	participant := Participant{ID: uuid.NewString(), Name: m.freeNameLocked(name, ignore), JoinedAt: time.Now().UTC()}
	m.participants[participant.ID] = participant
	return participant, nil
}

// freeNameLocked returns name, or name with the lowest numeric suffix from
// "-2" up that no counted participant uses. Names differing only in letter
// case count as the same.
func (m *Meeting) freeNameLocked(name string, ignore func(id string) bool) string {
	taken := func(candidate string) bool {
		for id, participant := range m.participants {
			if strings.EqualFold(participant.Name, candidate) && (ignore == nil || !ignore(id)) {
				return true
			}
		}
		return false
	}
	candidate := name
	// Each participant rules out at most one candidate, so this ends within
	// len(m.participants)+1 rounds.
	for n := 2; taken(candidate); n++ {
		candidate = suffixedName(name, n)
	}
	return candidate
}

// suffixedName appends "-n" to name, shortening name first when the result
// would pass the length limit.
func suffixedName(name string, n int) string {
	suffix := "-" + strconv.Itoa(n)
	if room := maxNameRunes - len(suffix); utf8.RuneCountInString(name) > room {
		name = string([]rune(name)[:room])
		// The cut can leave a space or a joiner that now joins nothing.
		name = strings.TrimRightFunc(name, func(char rune) bool {
			return unicode.IsSpace(char) || char == '‌' || char == '‍'
		})
	}
	return name + suffix
}

func validName(name string) bool {
	if !utf8.ValidString(name) {
		return false
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > maxNameRunes {
		return false
	}
	for _, char := range name {
		if unicode.IsControl(char) {
			return false
		}
		// Format characters (bidi overrides and isolates, zero-width spaces)
		// make the stored name render differently from how it reads. Zero-width
		// joiners stay allowed because they glue emoji sequences together, and
		// the tag block (U+E0020-U+E007F) stays allowed because subdivision flags
		// such as England or Scotland are built from it.
		if unicode.Is(unicode.Cf, char) && char != '‌' && char != '‍' && !isEmojiTagChar(char) {
			return false
		}
	}
	return true
}

// isEmojiTagChar reports whether char is in the Unicode tag block used by
// emoji tag sequences (subdivision flags and the cancel tag U+E007F).
func isEmojiTagChar(char rune) bool {
	return char >= 0xE0020 && char <= 0xE007F
}

func (m *Meeting) Leave(id string) bool {
	left, _ := m.LeaveWithHandChanges(id)
	return left
}

// LeaveWithHandChanges removes a participant and returns the remaining
// participants whose raised-hand queue position changed as a result.
func (m *Meeting) LeaveWithHandChanges(id string) (bool, []Participant) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.participants[id]; !ok {
		return false, nil
	}
	delete(m.participants, id)
	for index, participantID := range m.raisedHandIDs {
		if participantID == id {
			m.raisedHandIDs = append(m.raisedHandIDs[:index], m.raisedHandIDs[index+1:]...)
			return true, m.reindexRaisedHandsLocked(index)
		}
	}
	return true, nil
}

// SetRaisedHand updates a participant's hand state and returns the participant
// states whose visible queue position changed.
func (m *Meeting) SetRaisedHand(id string, raised bool) ([]Participant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	participant, ok := m.participants[id]
	if !ok {
		return nil, ErrParticipantNotFound
	}
	if participant.RaisedHand == raised {
		return nil, nil
	}

	participant.RaisedHand = raised
	if raised {
		m.raisedHandIDs = append(m.raisedHandIDs, id)
		participant.HandOrder = len(m.raisedHandIDs)
		participant.HandVersion = m.nextHandVersionLocked()
		m.participants[id] = participant
		return []Participant{participant}, nil
	}

	participant.HandOrder = 0
	participant.HandVersion = m.nextHandVersionLocked()
	m.participants[id] = participant
	for index, participantID := range m.raisedHandIDs {
		if participantID == id {
			m.raisedHandIDs = append(m.raisedHandIDs[:index], m.raisedHandIDs[index+1:]...)
			break
		}
	}

	changed := make([]Participant, 1, len(m.raisedHandIDs)+1)
	changed[0] = participant
	for index, participantID := range m.raisedHandIDs {
		queued := m.participants[participantID]
		if queued.HandOrder != index+1 {
			queued.HandOrder = index + 1
			queued.HandVersion = m.nextHandVersionLocked()
			m.participants[participantID] = queued
		}
		changed = append(changed, queued)
	}
	return changed, nil
}

// nextHandVersionLocked advances the meeting-wide hand counter and returns the
// value to stamp on a participant's hand record. The caller must hold m.mu.
func (m *Meeting) nextHandVersionLocked() int64 {
	m.handVersion++
	return m.handVersion
}

// reindexRaisedHandsLocked renumbers the queue from position from onward and
// returns the participants whose HandOrder actually changed, each stamped with
// a new hand version. The caller must hold m.mu.
func (m *Meeting) reindexRaisedHandsLocked(from int) []Participant {
	var changed []Participant
	for index := from; index < len(m.raisedHandIDs); index++ {
		participantID := m.raisedHandIDs[index]
		participant := m.participants[participantID]
		if participant.HandOrder == index+1 {
			continue
		}
		participant.HandOrder = index + 1
		participant.HandVersion = m.nextHandVersionLocked()
		m.participants[participantID] = participant
		changed = append(changed, participant)
	}
	return changed
}

func (m *Meeting) SetMaxParticipants(max int) {
	if max < 1 {
		return
	}
	m.mu.Lock()
	m.max = max
	m.mu.Unlock()
}

func (m *Meeting) List() []Participant {
	m.mu.RLock()
	result := make([]Participant, 0, len(m.participants))
	for _, participant := range m.participants {
		result = append(result, participant)
	}
	m.mu.RUnlock()
	// Map iteration is random; order by join time so roster replays are stable.
	slices.SortFunc(result, func(a, b Participant) int {
		if order := a.JoinedAt.Compare(b.JoinedAt); order != 0 {
			return order
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return result
}

func (m *Meeting) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.participants)
}

// Get returns the current record of a participant, including its raised-hand
// queue position, and false if the participant is no longer in the meeting.
func (m *Meeting) Get(id string) (Participant, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	participant, ok := m.participants[id]
	return participant, ok
}
