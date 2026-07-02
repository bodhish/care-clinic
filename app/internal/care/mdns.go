package care

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/ipv4"
)

// MDNSResponder advertises <hostname>.local -> the server's LAN IP on the local
// network, so phones/laptops can reach the clinic by name without the operator
// renaming their computer. It runs inside the desktop-app process and coexists
// with the OS's own mDNS responder (macOS mDNSResponder, Windows dnscache,
// Linux avahi) by sharing UDP 5353 with SO_REUSEADDR/SO_REUSEPORT.
//
// Cross-platform: the only per-OS bit is the socket reuse option (see
// mdns_reuse_*.go). Everything else is portable.
//
// Caveat: the name resolves only while the app is running (the responder lives
// in this process). With "Start at login" on, that's whenever the machine is up.
type MDNSResponder struct {
	name string // FQDN, e.g. "care.local."
	conn *ipv4.PacketConn
	dst  *net.UDPAddr
	done chan struct{}
	once sync.Once
}

const (
	mdnsGroupIP = "224.0.0.251"
	mdnsPort    = 5353
)

// StartMDNS begins advertising <hostname>.local -> the current LAN IP. hostname
// is the bare label (e.g. "care"). The responder re-resolves the LAN IP on each
// announce, so a DHCP address change is picked up automatically. Returns an error
// if the multicast socket can't be opened (naming just won't work; callers treat
// it as best-effort).
func StartMDNS(hostname string) (*MDNSResponder, error) {
	name := dns.Fqdn(strings.TrimSuffix(hostname, ".local") + ".local")

	lc := net.ListenConfig{Control: mdnsReuseControl}
	pc, err := lc.ListenPacket(context.Background(), "udp4", fmt.Sprintf("%s:%d", mdnsGroupIP, mdnsPort))
	if err != nil {
		return nil, err
	}
	conn := ipv4.NewPacketConn(pc.(*net.UDPConn))

	group := &net.UDPAddr{IP: net.ParseIP(mdnsGroupIP)}
	joined := 0
	ifaces, _ := net.Interfaces()
	for i := range ifaces {
		ifi := ifaces[i]
		if ifi.Flags&net.FlagMulticast == 0 || ifi.Flags&net.FlagUp == 0 {
			continue
		}
		if err := conn.JoinGroup(&ifi, group); err == nil {
			joined++
		}
	}
	if joined == 0 {
		_ = pc.Close()
		return nil, fmt.Errorf("no multicast-capable network interface")
	}
	_ = conn.SetMulticastLoopback(true)

	r := &MDNSResponder{
		name: name,
		conn: conn,
		dst:  &net.UDPAddr{IP: net.ParseIP(mdnsGroupIP), Port: mdnsPort},
		done: make(chan struct{}),
	}
	go r.serve()
	go r.announceLoop()
	return r, nil
}

// announce multicasts an authoritative A record for the name -> current LAN IP,
// with the cache-flush bit set so resolvers replace any stale value immediately.
func (r *MDNSResponder) announce() {
	ip := LANIP()
	if ip == "" {
		return
	}
	m := new(dns.Msg)
	m.Response = true
	m.Authoritative = true
	m.Answer = []dns.RR{&dns.A{
		Hdr: dns.RR_Header{Name: r.name, Rrtype: dns.TypeA, Class: dns.ClassINET | 0x8000, Ttl: 120},
		A:   net.ParseIP(ip).To4(),
	}}
	if out, err := m.Pack(); err == nil {
		_, _ = r.conn.WriteTo(out, nil, r.dst)
	}
}

// announceLoop sends an initial burst (so caches learn the name fast) then
// refreshes every 60s (which also republishes a changed DHCP IP).
func (r *MDNSResponder) announceLoop() {
	for i := 0; i < 3; i++ {
		r.announce()
		select {
		case <-r.done:
			return
		case <-time.After(time.Second):
		}
	}
	t := time.NewTicker(60 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
			r.announce()
		}
	}
}

// serve answers live A/ANY queries for the name (for resolvers that query rather
// than rely on the cached announcement).
func (r *MDNSResponder) serve() {
	buf := make([]byte, 1500)
	for {
		select {
		case <-r.done:
			return
		default:
		}
		n, _, _, err := r.conn.ReadFrom(buf)
		if err != nil {
			select {
			case <-r.done:
				return
			default:
				continue
			}
		}
		var msg dns.Msg
		if msg.Unpack(buf[:n]) != nil || msg.Response {
			continue
		}
		for _, q := range msg.Question {
			if strings.EqualFold(q.Name, r.name) && (q.Qtype == dns.TypeA || q.Qtype == dns.TypeANY) {
				r.announce()
				break
			}
		}
	}
}

// Stop ends advertising and releases the socket. Safe to call more than once.
func (r *MDNSResponder) Stop() {
	if r == nil {
		return
	}
	r.once.Do(func() {
		close(r.done)
		_ = r.conn.Close()
	})
}
