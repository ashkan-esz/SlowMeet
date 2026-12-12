// Command e2e-turn-server is a loopback TURN-over-TCP server for browser
// end-to-end tests (scripts/test-relay-rotation-e2e.js). It stands in for an
// external TURN server: it accepts the time-limited shared-secret credentials
// SlowMeet issues, so a local SlowMeet started with TURN_SHARED_SECRET set to
// -secret can hand browsers working TURN/TCP credentials for it. The test
// needs two TURN servers, which is why it does not use the relay built into
// SlowMeet (internal/turnserver; scripts/test-builtin-turn-e2e.js covers that).
//
// With -gate-file the server can be made to stop serving new connections
// while the established ones keep working, which is what a rotating TURN
// method meets when its fresh connection cannot be set up: the file's content
// is read for every accepted connection, "refuse" closes it at once, "stall"
// keeps it open without ever answering, and anything else serves it.
//
// It is a test fixture: never expose it beyond loopback.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"

	"github.com/pion/logging"
	"github.com/pion/turn/v5"
)

func main() {
	address := flag.String("listen", "127.0.0.1:0", "loopback TCP address to listen on")
	secret := flag.String("secret", "", "shared secret (matches SlowMeet's TURN_SHARED_SECRET)")
	realm := flag.String("realm", "slowmeet-e2e.local", "TURN realm")
	gateFile := flag.String("gate-file", "", "file whose content (refuse, stall) gates new connections")
	flag.Parse()
	if *secret == "" {
		log.Fatal("-secret is required")
	}
	tcpListener, err := net.Listen("tcp4", *address)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	listener := net.Listener(tcpListener)
	if *gateFile != "" {
		listener = &gatedListener{Listener: tcpListener, gateFile: *gateFile}
	}
	host, _, err := net.SplitHostPort(listener.Addr().String())
	if err != nil || !net.ParseIP(host).IsLoopback() {
		log.Fatalf("refusing to serve on non-loopback address %s", listener.Addr())
	}
	loggerFactory := logging.NewDefaultLoggerFactory()
	loggerFactory.DefaultLogLevel = logging.LogLevelError
	server, err := turn.NewServer(turn.ServerConfig{
		Realm:         *realm,
		AuthHandler:   turn.LongTermTURNRESTAuthHandler(*secret, loggerFactory.NewLogger("auth")),
		LoggerFactory: loggerFactory,
		ListenerConfigs: []turn.ListenerConfig{{
			Listener: listener,
			RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{
				RelayAddress: net.ParseIP(host),
				Address:      host,
			},
		}},
	})
	if err != nil {
		log.Fatalf("start TURN server: %v", err)
	}
	// The test harness reads this line to learn the chosen port.
	fmt.Printf("turn-server listening %s\n", listener.Addr())

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	<-signals
	if err := server.Close(); err != nil {
		log.Printf("close: %v", err)
	}
}

// gatedListener hands a new connection to the TURN server only while the gate
// file does not say otherwise. Connections accepted earlier are not touched.
type gatedListener struct {
	net.Listener
	gateFile string

	mu      sync.Mutex
	stalled []net.Conn // kept referenced so they stay open and silent
}

func (l *gatedListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		content, _ := os.ReadFile(l.gateFile)
		switch strings.TrimSpace(string(content)) {
		case "refuse":
			_ = conn.Close()
		case "stall":
			l.mu.Lock()
			l.stalled = append(l.stalled, conn)
			l.mu.Unlock()
		default:
			return conn, nil
		}
	}
}

func (l *gatedListener) Close() error {
	l.mu.Lock()
	for _, conn := range l.stalled {
		_ = conn.Close()
	}
	l.stalled = nil
	l.mu.Unlock()
	return l.Listener.Close()
}
