//go:build !linux

package proxy

import (
	"net/http"
	"time"
)

const mihomoTunnelInterface = "baton-mihomo0"

func newSubscriptionTunnelHTTPClient(time.Duration) *http.Client {
	return nil
}
