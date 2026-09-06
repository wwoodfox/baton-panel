//go:build linux

package proxy

import (
	"context"
	"net"
	"net/http"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const mihomoTunnelInterface = "baton-mihomo0"

// newSubscriptionTunnelHTTPClient sends only a fallback subscription request
// through Mihomo's TUN device. The panel runs as root on the stick, which is
// required for SO_BINDTODEVICE.
func newSubscriptionTunnelHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(_ string, _ string, rawConn syscall.RawConn) error {
			var bindErr error
			if err := rawConn.Control(func(fd uintptr) {
				bindErr = unix.SetsockoptString(int(fd), unix.SOL_SOCKET, unix.SO_BINDTODEVICE, mihomoTunnelInterface)
			}); err != nil {
				return err
			}
			return bindErr
		},
	}
	transport := newSubscriptionTransport()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, network, address)
	}
	return &http.Client{Transport: transport, Timeout: timeout}
}
