package turnserver

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"hash"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/turn/v5"
)

// authFailures counts, since startup, the authenticated requests the relay
// refused for their credential, by reason. The reasons are a fixed set so the
// metric they feed carries no usernames or addresses.
type authFailures struct {
	// noExpiry: the username has no "<unix expiry>:" prefix, so this relay
	// did not issue it.
	noExpiry atomic.Uint64
	// expired: an Allocate with a credential whose lifetime is over.
	expired atomic.Uint64
	// integrity: the request was not signed with the key the username's
	// password gives, a credential made under another shared secret or a
	// wrong password.
	integrity atomic.Uint64
}

// onAuth is the library's OnAuth callback. The library calls it only after
// the auth handler accepted the username, with verdict false when the
// MESSAGE-INTEGRITY check then fails and true for every request that passes
// (pion/turn/v5 internal/server/util.go:108-130); a refusal by the auth
// handler itself returns before it. It runs for each authenticated request
// (Allocate, Refresh, CreatePermission, ChannelBind), never for relayed
// media, and the accepted case does nothing.
func (f *authFailures) onAuth(_, _ net.Addr, _, _, _, _ string, verdict bool) {
	if !verdict {
		f.integrity.Add(1)
	}
}

// newAuthHandler returns the credential check the TURN library runs on every
// authenticated request. It accepts what config.TURNCredentials issues: a
// username "<unix expiry>:<subject>" whose password is the base64 HMAC-SHA1 of
// that username under the shared secret. The handler only names the key such a
// request must be signed with; the library verifies the signature.
//
// The expiry limits when an allocation can be made, not how long it lives.
// The library runs this check again for every Refresh, CreatePermission and
// ChannelBind of an allocation; refusing an expired username there would cut
// each relayed call once its credential's lifetime is over, as a browser keeps
// the credential it joined with. Those requests reach only an allocation the
// same username made from the same client address, so they open nothing an
// expired credential could not already use.
//
// Each refusal is counted in failures.
func newAuthHandler(sharedSecret string, now func() time.Time, failures *authFailures, logger *slog.Logger) turn.AuthHandler {
	key := []byte(sharedSecret)
	// The key never changes for this handler, so HMAC states are pooled
	// instead of rebuilt for every request.
	macs := &sync.Pool{New: func() any { return hmac.New(sha1.New, key) }}
	return func(request *turn.RequestAttributes) (string, []byte, bool) {
		expiry, _, _ := strings.Cut(request.Username, ":")
		expiresAt, err := strconv.ParseInt(expiry, 10, 64)
		if err != nil {
			failures.noExpiry.Add(1)
			if logger.Enabled(context.Background(), slog.LevelDebug) {
				logger.Debug("turn_server_credential_rejected", "reason", "username carries no expiry time",
					"remote", addrString(request.SrcAddr))
			}
			return "", nil, false
		}
		if request.Method == stun.MethodAllocate && expiresAt < now().Unix() {
			failures.expired.Add(1)
			if logger.Enabled(context.Background(), slog.LevelDebug) {
				logger.Debug("turn_server_credential_rejected", "reason", "expired",
					"expiry", expiresAt, "remote", addrString(request.SrcAddr))
			}
			return "", nil, false
		}
		mac := macs.Get().(hash.Hash)
		mac.Reset()
		_, _ = mac.Write([]byte(request.Username))
		sum := mac.Sum(nil)
		macs.Put(mac)
		password := base64.StdEncoding.EncodeToString(sum)
		// The whole username identifies the user, so an allocation answers only
		// to the credential that made it.
		return request.Username, turn.GenerateAuthKey(request.Username, request.Realm, password), true
	}
}
