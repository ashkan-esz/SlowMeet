package turnserver

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
)

// allocationQuota limits how many relay allocations the holders of one
// credential subject keep at once. Every new client 5-tuple (a new UDP source
// port, a new TCP connection) can make an allocation, each binds a port of the
// relay range, and a client can keep it with Refresh; without a limit one
// participant could take every port and leave the rest of the room without a
// relay.
//
// The count is keyed on the subject, the username without its "<expiry>:"
// prefix. The expiry changes every second, so a count per whole username
// would be escaped by asking for credentials again a second later. The
// username as a whole is still what the auth handler returns as the user ID,
// so an allocation answers only to the credential that made it.
//
// The library asks allow before it creates an allocation and reports the
// allocation afterwards (pion/turn/v5 internal/server/turn.go:212-218 and
// internal/allocation/allocation_manager.go:243-245), so Allocates that race
// on separate connections can overshoot the limit by a few. The limit is
// generous enough that this does not matter.
type allocationQuota struct {
	limit  int
	logger *slog.Logger

	mu sync.Mutex
	// held is the live allocation count per subject; a subject is removed
	// once it holds none.
	held map[string]int

	rejections atomic.Uint64
}

func newAllocationQuota(limit int, logger *slog.Logger) *allocationQuota {
	return &allocationQuota{limit: limit, logger: logger, held: make(map[string]int)}
}

// credentialSubject returns the subject of a username "<expiry>:<subject>",
// or the whole username when it has no expiry prefix.
func credentialSubject(username string) string {
	if _, subject, ok := strings.Cut(username, ":"); ok {
		return subject
	}
	return username
}

// allow is the library's QuotaHandler: it reports whether userID's subject may
// make one more allocation. A refusal is answered with 486 (Allocation Quota
// Reached).
func (q *allocationQuota) allow(userID, _ string, source net.Addr) bool {
	subject := credentialSubject(userID)
	q.mu.Lock()
	held := q.held[subject]
	q.mu.Unlock()
	if held < q.limit {
		return true
	}
	q.rejections.Add(1)
	if q.logger.Enabled(context.Background(), slog.LevelDebug) {
		// The subject is a hash for browsers and a participant ID for the
		// SFU's own peers, so it names no one outside this server.
		q.logger.Debug("turn_server_allocation_quota_reached",
			"subject", subject, "held", held, "quota", q.limit, "remote", addrString(source))
	}
	return false
}

// created and deleted are the library's OnAllocationCreated and
// OnAllocationDeleted callbacks; both receive the user ID the auth handler
// returned for the allocation.
func (q *allocationQuota) created(_, _ net.Addr, _, userID, _ string, _ net.Addr, _ int) {
	subject := credentialSubject(userID)
	q.mu.Lock()
	q.held[subject]++
	q.mu.Unlock()
}

func (q *allocationQuota) deleted(_, _ net.Addr, _, userID, _ string) {
	subject := credentialSubject(userID)
	q.mu.Lock()
	if q.held[subject] <= 1 {
		delete(q.held, subject)
	} else {
		q.held[subject]--
	}
	q.mu.Unlock()
}

// rejected returns how many allocations were refused for the quota.
func (q *allocationQuota) rejected() uint64 {
	if q == nil {
		return 0
	}
	return q.rejections.Load()
}
