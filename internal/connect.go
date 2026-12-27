package internal

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"time"

	"github.com/Eyevinn/moqtransport"
	"github.com/Eyevinn/moqtransport/quicmoq"
	"github.com/quic-go/quic-go"
)

// clientKeepAlive is how often a dialed session is pinged while idle.
const clientKeepAlive = 10 * time.Second

// RunMoQClient dials addr over raw QUIC and runs one MoQ session on it,
// blocking until the session ends or ctx is cancelled.
//
// This is the mirror of [RunMoQServer], for peers that cannot be dialed into.
// A relay that only listens and never dials out -- moqtail's, for instance --
// cannot pull from a publisher that only listens, so the publisher has to
// make the connection instead. The session is identical once established;
// only who opened the socket differs.
//
// The handler still decides what the session does. A publisher handed a dialed
// connection must announce its namespaces (see pub.Handler.AnnounceNamespaces),
// since a listen-only relay has no way to ask what this peer serves.
func RunMoQClient(ctx context.Context, addr string, tlsConfig *tls.Config, handler SessionHandler) error {
	// Deliberately not derived from the caller's server TLS config: that one
	// carries our own certificate chain for inbound sessions, which says
	// nothing about how to verify the peer we are dialing.
	//
	// Verification is skipped because the peers this exists for are local test
	// relays with self-signed certificates. This is a testbed publisher, not a
	// production client.
	clientTLS := &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // self-signed local relays
		// Offer exactly the MOQT ALPNs this build speaks. The relay demuxes on
		// it: h3 would route us to its WebTransport path instead.
		NextProtos: moqtransport.SupportedALPNs(),
	}
	if tlsConfig != nil && tlsConfig.ServerName != "" {
		clientTLS.ServerName = tlsConfig.ServerName
	}

	slog.Info("dialing MoQ peer", "addr", addr, "alpn", clientTLS.NextProtos)
	conn, err := quic.DialAddr(ctx, addr, clientTLS, &quic.Config{
		EnableDatagrams:                  true,
		EnableStreamResetPartialDelivery: true,
		// Until someone subscribes, a publisher that dialed out sends nothing,
		// and quic-go closes the connection after 30 s of silence.
		KeepAlivePeriod: clientKeepAlive,
	})
	if err != nil {
		return fmt.Errorf("dial %s: %w", addr, err)
	}
	slog.Info("connected to MoQ peer", "addr", addr, "alpn", conn.ConnectionState().TLS.NegotiatedProtocol)

	handler.Handle(ctx, quicmoq.NewClient(conn))
	return nil
}
