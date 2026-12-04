package devices

import (
	"context"
	"io"
	"log"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sergereinov/mdns"
)

const serviceType = "_dirsync._tcp"

var discoveryLog = log.New(io.Discard, "", 0)

func localIPs(bound *net.TCPAddr) []net.IP {
	if len(bound.IP) != 0 && !bound.IP.IsUnspecified() {
		return []net.IP{bound.IP}
	}
	addrs, _ := net.InterfaceAddrs()
	var ips []net.IP
	for _, addr := range addrs {
		if ip, ok := addr.(*net.IPNet); ok && ip.IP.IsGlobalUnicast() && (bound.IP.To4() == nil || ip.IP.To4() != nil) {
			ips = append(ips, ip.IP)
		}
	}
	return ips
}

func localAddresses(bound *net.TCPAddr) []string {
	addresses := []string{}
	for _, ip := range localIPs(bound) {
		host := ip.String()
		if bound.Zone != "" {
			host += "%" + bound.Zone
		}
		addresses = append(addresses, net.JoinHostPort(host, strconv.Itoa(bound.Port)))
	}
	slices.Sort(addresses)
	return slices.Compact(addresses)
}

type discoveryLink struct {
	iface net.Interface
	ip4   net.IP
	ip6   net.IP
}

func discoveryLinks(bound *net.TCPAddr) []discoveryLink {
	interfaces, _ := net.Interfaces()
	var links []discoveryLink
	for _, iface := range interfaces {
		if iface.Flags&(net.FlagUp|net.FlagMulticast) != net.FlagUp|net.FlagMulticast {
			continue
		}
		if (iface.Flags&net.FlagLoopback != 0) != bound.IP.IsLoopback() {
			continue
		}
		addresses, _ := iface.Addrs()
		link := discoveryLink{iface: iface}
		for _, address := range addresses {
			addr, ok := address.(*net.IPNet)
			if !ok || (!addr.IP.IsGlobalUnicast() && !addr.IP.IsLoopback()) {
				continue
			}
			if len(bound.IP) != 0 && !bound.IP.IsUnspecified() && !bound.IP.Equal(addr.IP) {
				continue
			}
			if addr.IP.To4() != nil {
				if link.ip4 == nil {
					link.ip4 = addr.IP
				}
			} else if bound.IP.To4() == nil && link.ip6 == nil {
				link.ip6 = addr.IP
			}
		}
		if link.ip4 != nil || link.ip6 != nil {
			links = append(links, link)
		}
	}
	return links
}

func (s *Service) discover(on *availability) {
	bound := on.listener.Addr().(*net.TCPAddr)
	links := discoveryLinks(bound)
	if len(links) == 0 {
		s.updateDiscovery(on, nil, "LAN discovery needs an active network interface. You can still connect manually.")
		return
	}
	instance := "dirsync-" + on.identity.id[:16]
	fields := []string{
		"id=" + on.identity.id, "name=" + on.hello.Name,
		"os=" + on.hello.OS, "version=" + on.hello.Version,
	}
	var advertised bool
	for i := range links {
		link := &links[i]
		var ips []net.IP
		for _, ip := range []net.IP{link.ip4, link.ip6} {
			if ip != nil {
				ips = append(ips, ip)
			}
		}
		zone, err := mdns.NewMDNSService(instance, serviceType, "local.", instance+".local.", bound.Port, ips, fields)
		if err != nil {
			continue
		}
		server, err := mdns.NewServer(&mdns.Config{
			Zone: zone, Iface: &link.iface, IpMulticastLoop: true, Logger: discoveryLog,
		})
		if err == nil {
			advertised = true
			defer server.Shutdown()
		}
	}

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		peers, foundInterface := findPeers(on.ctx, on.identity.id, links)
		if on.ctx.Err() != nil {
			return
		}
		note := ""
		if !advertised || !foundInterface {
			note = "Discovery is limited on this network. You can still connect manually."
		}
		s.updateDiscovery(on, peers, note)
		select {
		case <-on.ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) updateDiscovery(on *availability, peers []Peer, note string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.on == on {
		s.discovered, s.discovery = peers, note
	}
}

func findPeers(ctx context.Context, ownID string, links []discoveryLink) ([]Peer, bool) {
	type answer struct {
		peers []Peer
		ok    bool
	}
	answers := make(chan answer, 2*len(links))
	count := 0
	for _, link := range links {
		for _, ip := range []net.IP{link.ip4, link.ip6} {
			if ip == nil {
				continue
			}
			count++
			go func() {
				peers, err := queryLink(ctx, &link.iface, ip)
				answers <- answer{peers, err == nil}
			}()
		}
	}
	seen := make(map[string]Peer)
	var foundInterface bool
	for range count {
		result := <-answers
		foundInterface = foundInterface || result.ok
		for _, peer := range result.peers {
			if peer.ID == ownID {
				continue
			}
			// Prefer IPv4 when both families found this identity.
			if known, exists := seen[peer.ID]; !exists || strings.HasPrefix(known.Address, "[") {
				seen[peer.ID] = peer
			}
		}
	}
	peers := make([]Peer, 0, len(seen))
	for _, peer := range seen {
		peers = append(peers, peer)
	}
	slices.SortFunc(peers, func(a, b Peer) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	return peers, foundInterface
}

func queryLink(ctx context.Context, iface *net.Interface, ip net.IP) ([]Peer, error) {
	entries := make(chan *mdns.ServiceEntry, 128)
	query := mdns.DefaultParams(serviceType)
	query.Entries = entries
	query.Interface = iface
	query.IpMulticastLoop = true
	query.WantUnicastResponse = true
	query.Logger = discoveryLog
	if ip.To4() != nil {
		query.DisableIPv6, query.BindToIPv4 = true, &ip
	} else {
		query.DisableIPv4, query.BindToIPv6 = true, &ip
	}
	if err := mdns.QueryContext(ctx, query); err != nil {
		return nil, err
	}
	close(entries)
	var peers []Peer
	for entry := range entries {
		if peer, ok := discoveryPeer(entry, ip.IsLoopback()); ok {
			peers = append(peers, peer)
		}
	}
	return peers, nil
}

func discoveryPeer(entry *mdns.ServiceEntry, allowLoopback bool) (Peer, bool) {
	var host string
	if entry.AddrV4.IsGlobalUnicast() || allowLoopback && entry.AddrV4.IsLoopback() {
		host = entry.AddrV4.String()
	} else if address := entry.AddrV6IPAddr; address != nil &&
		(address.IP.IsGlobalUnicast() || address.IP.IsLinkLocalUnicast() && address.Zone != "" || allowLoopback && address.IP.IsLoopback()) {
		host = address.String()
	}
	if host == "" || entry.Port < 1 || entry.Port > 65535 {
		return Peer{}, false
	}
	peer := Peer{Address: net.JoinHostPort(host, strconv.Itoa(entry.Port))}
	for _, field := range entry.InfoFields {
		key, value, _ := strings.Cut(field, "=")
		switch key {
		case "id":
			peer.ID = value
		case "name":
			peer.Name = value
		case "os":
			peer.OS = value
		case "version":
			peer.Version = value
		}
	}
	return peer, validID(peer.ID) && validLabel(peer.Name, 100) && validLabel(peer.OS, 20) && validLabel(peer.Version, 30)
}
