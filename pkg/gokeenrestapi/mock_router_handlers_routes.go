package gokeenrestapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/go-version"
	"github.com/noksa/gokeenapi/pkg/gokeenrestapimodels"
	"gopkg.in/ini.v1"
)

func (m *MockRouter) handleRoutes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	interfaceFilter := r.URL.Query().Get("interface")

	routes := make([]gokeenrestapimodels.RciIpRoute, 0, len(m.routes))
	for _, route := range m.routes {
		if interfaceFilter != "" && route.Interface != interfaceFilter {
			continue
		}
		routes = append(routes, gokeenrestapimodels.RciIpRoute{
			Network:   route.Network,
			Host:      route.Host,
			Mask:      route.Mask,
			Interface: route.Interface,
			Auto:      route.Auto,
		})
	}
	m.encodeJSON(w, routes)
}

func (m *MockRouter) handleShowIpRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	routes := make([]gokeenrestapimodels.RciShowIpRoute, 0, len(m.routes))
	for _, route := range m.routes {
		ip := route.Network
		if route.Host != "" {
			ip = route.Host
		}
		cidr := maskToCIDRString(route.Mask)
		routes = append(routes, gokeenrestapimodels.RciShowIpRoute{
			Destination: fmt.Sprintf("%s/%s", ip, cidr),
			Interface:   route.Interface,
		})
	}
	m.encodeJSON(w, routes)
}

// parseAddRoute handles "ip route <network> <mask> <interface> [auto]" commands.
func (m *MockRouter) parseAddRoute(tokens []string) gokeenrestapimodels.ParseResponse {
	if len(tokens) < 3 {
		return m.errorResponse("Invalid route command: expected 'ip route <network> <mask> <interface> [auto]'")
	}

	network := tokens[0]
	mask := tokens[1]
	interfaceID := tokens[2]
	auto := len(tokens) >= 4 && tokens[3] == "auto"

	m.mu.RLock()
	_, exists := m.interfaces[interfaceID]
	m.mu.RUnlock()

	if !exists {
		return m.errorResponse(fmt.Sprintf("Interface '%s' does not exist", interfaceID))
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.routes = append(m.routes, MockRoute{
		Network:   network,
		Host:      network,
		Mask:      mask,
		Interface: interfaceID,
		Auto:      auto,
	})

	return m.successResponse(fmt.Sprintf("Route %s %s added to interface %s", network, mask, interfaceID))
}

// parseDeleteRoute handles "no ip route <network> <mask> <interface>" commands.
func (m *MockRouter) parseDeleteRoute(tokens []string) gokeenrestapimodels.ParseResponse {
	if len(tokens) < 3 {
		return m.errorResponse("Invalid route deletion command: expected 'no ip route <network> <mask> <interface>'")
	}

	network := tokens[0]
	mask := tokens[1]
	interfaceID := tokens[2]

	m.mu.Lock()
	defer m.mu.Unlock()

	found := false
	newRoutes := make([]MockRoute, 0, len(m.routes))
	for _, route := range m.routes {
		if route.Network == network && route.Mask == mask && route.Interface == interfaceID {
			found = true
			continue
		}
		newRoutes = append(newRoutes, route)
	}
	m.routes = newRoutes

	if found {
		return m.successResponse(fmt.Sprintf("Route %s %s removed from interface %s", network, mask, interfaceID))
	}
	return m.successResponse(fmt.Sprintf("Route %s %s on interface %s (not found, but command accepted)", network, mask, interfaceID))
}

// parseWireguardImport mirrors KeeneticOS 5.2, which rejects the parse form
// "interface <id> wireguard import <data>" whatever the argument is.
// Importing onto an existing interface works only through structured RCI (see handleStructuredRci).
func (m *MockRouter) parseWireguardImport(_ string, _ []string) gokeenrestapimodels.ParseResponse {
	return m.errorResponse("argument parse error.")
}

// parseAwgConfig handles "interface <id> wireguard asc ..." commands.
// Supports AWG 1.0 (Jc–H4) and AWG 2.0 (S3, S4, I1–I5).
func (m *MockRouter) parseAwgConfig(interfaceID string, tokens []string) gokeenrestapimodels.ParseResponse {
	if len(tokens) < 2 || tokens[0] != "asc" {
		return m.errorResponse("Invalid AWG config command: expected 'interface <id> wireguard asc <values...>'")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	scIface, exists := m.scInterfaces[interfaceID]
	if !exists {
		return m.errorResponse(fmt.Sprintf("SC interface '%s' does not exist", interfaceID))
	}

	v := tokens[1:]
	set := func(idx int, dst *string) {
		if len(v) > idx {
			*dst = v[idx]
		}
	}

	set(0, &scIface.Wireguard.Asc.Jc)
	set(1, &scIface.Wireguard.Asc.Jmin)
	set(2, &scIface.Wireguard.Asc.Jmax)
	set(3, &scIface.Wireguard.Asc.S1)
	set(4, &scIface.Wireguard.Asc.S2)
	set(5, &scIface.Wireguard.Asc.H1)
	set(6, &scIface.Wireguard.Asc.H2)
	set(7, &scIface.Wireguard.Asc.H3)
	set(8, &scIface.Wireguard.Asc.H4)
	set(9, &scIface.Wireguard.Asc.S3)
	set(10, &scIface.Wireguard.Asc.S4)
	set(11, &scIface.Wireguard.Asc.I1)
	set(12, &scIface.Wireguard.Asc.I2)
	set(13, &scIface.Wireguard.Asc.I3)
	set(14, &scIface.Wireguard.Asc.I4)
	set(15, &scIface.Wireguard.Asc.I5)

	return m.successResponse(fmt.Sprintf("AWG parameters updated for interface %s", interfaceID))
}

// parseWireguardPeer handles "interface <id> wireguard peer <key> <subcommand> <value>" commands.
// Supported subcommands: endpoint, keepalive-interval, preshared-key, allow-ips.
func (m *MockRouter) parseWireguardPeer(interfaceID string, tokens []string) gokeenrestapimodels.ParseResponse {
	if len(tokens) < 3 {
		return m.errorResponse("Invalid wireguard peer command: expected '<key> <subcommand> <value>'")
	}

	publicKey := tokens[0]
	subcommand := tokens[1]
	value := tokens[2]

	m.mu.Lock()
	defer m.mu.Unlock()

	scIface, exists := m.scInterfaces[interfaceID]
	if !exists {
		return m.errorResponse(fmt.Sprintf("SC interface '%s' does not exist", interfaceID))
	}

	var peer *MockPeer
	for i := range scIface.Wireguard.Peer {
		if scIface.Wireguard.Peer[i].Key == publicKey {
			peer = &scIface.Wireguard.Peer[i]
			break
		}
	}
	if peer == nil {
		scIface.Wireguard.Peer = append(scIface.Wireguard.Peer, MockPeer{Key: publicKey})
		peer = &scIface.Wireguard.Peer[len(scIface.Wireguard.Peer)-1]
	}

	switch subcommand {
	case "endpoint":
		peer.Endpoint = value
	case "keepalive-interval":
		interval, err := strconv.Atoi(value)
		if err != nil {
			return m.errorResponse(fmt.Sprintf("Invalid keepalive-interval value: %s", value))
		}
		peer.KeepaliveInterval = interval
	case "preshared-key":
		peer.PresharedKey = value
	case "allow-ips":
		peer.AllowedIPs = append(peer.AllowedIPs, parseCIDRToAllowedIP(value))
	default:
		return m.errorResponse(fmt.Sprintf("Unknown wireguard peer subcommand: %s", subcommand))
	}

	return m.successResponse(fmt.Sprintf("Wireguard peer %s %s updated for interface %s", publicKey, subcommand, interfaceID))
}

// parseNoWireguardPeer handles "no interface <id> wireguard peer <key> allow-ips <cidr>" commands.
func (m *MockRouter) parseNoWireguardPeer(interfaceID string, tokens []string) gokeenrestapimodels.ParseResponse {
	if len(tokens) < 3 {
		return m.errorResponse("Invalid no wireguard peer command: expected '<key> allow-ips <cidr>'")
	}

	publicKey := tokens[0]
	subcommand := tokens[1]
	value := tokens[2]

	if subcommand != "allow-ips" {
		return m.errorResponse(fmt.Sprintf("Unsupported no wireguard peer subcommand: %s", subcommand))
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	scIface, exists := m.scInterfaces[interfaceID]
	if !exists {
		return m.errorResponse(fmt.Sprintf("SC interface '%s' does not exist", interfaceID))
	}

	for i := range scIface.Wireguard.Peer {
		if scIface.Wireguard.Peer[i].Key == publicKey {
			target := parseCIDRToAllowedIP(value)
			newIPs := make([]MockAllowedIP, 0, len(scIface.Wireguard.Peer[i].AllowedIPs))
			for _, allowIP := range scIface.Wireguard.Peer[i].AllowedIPs {
				if allowIP.Address != target.Address || allowIP.Mask != target.Mask {
					newIPs = append(newIPs, allowIP)
				}
			}
			scIface.Wireguard.Peer[i].AllowedIPs = newIPs
			return m.successResponse(fmt.Sprintf("Allow-ips %s removed from peer %s on interface %s", value, publicKey, interfaceID))
		}
	}

	return m.successResponse(fmt.Sprintf("Peer %s not found on interface %s (command accepted)", publicKey, interfaceID))
}

// parseCIDRToAllowedIP converts a CIDR string to MockAllowedIP (address + dotted mask).
func parseCIDRToAllowedIP(cidr string) MockAllowedIP {
	_, ipNet, err := net.ParseCIDR(cidr)
	if err != nil {
		parts := strings.SplitN(cidr, "/", 2)
		if len(parts) == 2 {
			return MockAllowedIP{Address: parts[0], Mask: parts[1]}
		}
		return MockAllowedIP{Address: cidr, Mask: "255.255.255.255"}
	}
	return MockAllowedIP{Address: ipNet.IP.String(), Mask: net.IP(ipNet.Mask).String()}
}

// handleStructuredRci handles a structured RCI object posted to /rci/.
// It supports the KeeneticOS 5.2 import onto an existing interface:
//
//	{"interface":{"<id>":{"wireguard":{"import":{"import":"<base64 conf>","filename":"x.conf"}}}}}
//
// The router replaces the address, ASC block and peers with the file's values; fields the file omits are cleared.
func (m *MockRouter) handleStructuredRci(w http.ResponseWriter, body json.RawMessage) {
	var request struct {
		Interface map[string]struct {
			Wireguard struct {
				Import json.RawMessage `json:"import"`
			} `json:"wireguard"`
		} `json:"interface"`
	}
	if err := json.Unmarshal(body, &request); err != nil || len(request.Interface) == 0 {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	response := map[string]any{}
	for id, data := range request.Interface {
		response[id] = map[string]any{"wireguard": map[string]any{"import": map[string]any{
			"status": []gokeenrestapimodels.Status{m.importConf(id, data.Wireguard.Import)},
		}}}
	}
	m.encodeJSON(w, map[string]any{"interface": response})
}

func (m *MockRouter) importConf(interfaceID string, raw json.RawMessage) gokeenrestapimodels.Status {
	fail := func(message string) gokeenrestapimodels.Status {
		return gokeenrestapimodels.Status{Status: StatusError, Code: "7471107", Ident: "Command::Root", Message: message}
	}
	var args struct {
		Import   string  `json:"import"`
		Filename *string `json:"filename"`
	}
	// KeeneticOS 5.2 answers "no input" when filename is absent; an empty one keeps the description.
	if err := json.Unmarshal(raw, &args); err != nil || args.Import == "" || args.Filename == nil {
		return fail("no input.")
	}
	contents, err := base64.StdEncoding.DecodeString(args.Import)
	if err != nil {
		return fail("unable to decode settings file.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	scIface, exists := m.scInterfaces[interfaceID]
	if !exists {
		return fail(fmt.Sprintf("unable to find %s.", interfaceID))
	}
	if err := applyImportedConf(scIface, contents); err != nil {
		return fail(err.Error())
	}
	m.dropUnsupportedAWG3Locked(scIface)
	if *args.Filename != "" {
		m.setDescriptionLocked(interfaceID, importedDescription(*args.Filename))
	}
	return gokeenrestapimodels.Status{
		Status: "message", Code: "75507472", Ident: "Wireguard::Interface",
		Message: fmt.Sprintf("%q: imported settings.", interfaceID),
	}
}

// dropUnsupportedAWG3Locked mirrors KeeneticOS 5.1, which reports a successful import
// but stores no AWG 3.1 field. Callers hold m.mu.
func (m *MockRouter) dropUnsupportedAWG3Locked(scIface *MockScInterface) {
	current, err := version.NewVersion(versionNumericRe.FindString(m.version))
	if err != nil || !current.LessThan(version.Must(version.NewVersion("5.2"))) {
		return
	}
	asc := &scIface.Wireguard.Asc
	asc.HeaderProtectionKey = ""
	asc.ContentPaddingAddition, asc.RekeyAfterTime, asc.RekeyTimeout = MockRange{}, MockRange{}, MockRange{}
	asc.RejectAfterTime, asc.KeepaliveTimeout, asc.MaxHandshakeAttempts = MockRange{}, MockRange{}, MockRange{}
	asc.RandomTrailers, asc.DisableCookies = false, false
}

// importedDescription mirrors the router: an imported file names the interface without ".conf".
func importedDescription(filename string) string {
	return strings.TrimSuffix(filename, ".conf")
}

// setDescriptionLocked sets the interface description in both views. Callers hold m.mu.
func (m *MockRouter) setDescriptionLocked(interfaceID, description string) {
	if scIface, ok := m.scInterfaces[interfaceID]; ok {
		scIface.Description = description
	}
	if iface, ok := m.interfaces[interfaceID]; ok {
		iface.Description = description
	}
}

// handleWireguardImportCreate handles POST /rci/interface/wireguard/import (add-awg):
// it creates the next free WireguardN, named after filename, from the .conf file.
func (m *MockRouter) handleWireguardImportCreate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var request gokeenrestapimodels.Import
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	fail := func(message string) {
		m.encodeJSON(w, map[string]any{"status": []gokeenrestapimodels.Status{
			{Status: StatusError, Code: "7471107", Ident: "Command::Root", Message: message},
		}})
	}
	contents, err := base64.StdEncoding.DecodeString(request.Import)
	if err != nil || request.Import == "" {
		fail("no input.")
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	id := ""
	for n := 0; id == ""; n++ {
		candidate := fmt.Sprintf("Wireguard%d", n)
		_, inShow := m.interfaces[candidate]
		_, inSc := m.scInterfaces[candidate]
		if !inShow && !inSc {
			id = candidate
		}
	}
	scIface := &MockScInterface{Wireguard: MockWireguard{Peer: []MockPeer{}}}
	if err := applyImportedConf(scIface, contents); err != nil {
		fail(err.Error())
		return
	}
	m.dropUnsupportedAWG3Locked(scIface)
	description := importedDescription(request.Filename)
	scIface.Description = description
	m.scInterfaces[id] = scIface
	m.interfaces[id] = &MockInterface{
		ID: id, Type: InterfaceTypeWireguard, Description: description, Address: scIface.IP.Address,
		Connected: StateDisconnected, Link: StateDown, State: StateDown,
	}
	m.encodeJSON(w, map[string]any{
		"created": id,
		"status": []gokeenrestapimodels.Status{{
			Status: "message", Code: "75507472", Ident: "Wireguard::Interface",
			Message: fmt.Sprintf("%q: imported settings.", id),
		}},
	})
}

func applyImportedConf(scIface *MockScInterface, contents []byte) error {
	cfg, err := ini.Load(contents)
	if err != nil {
		return err
	}
	iface, err := cfg.GetSection("Interface")
	if err != nil {
		return err
	}
	value := func(section *ini.Section, name string) string {
		if key, err := section.GetKey(name); err == nil {
			return key.String()
		}
		return ""
	}
	if address := value(iface, "Address"); address != "" {
		scIface.IP.Address = address
	}
	asc := MockAsc{
		Jc: value(iface, "Jc"), Jmin: value(iface, "Jmin"), Jmax: value(iface, "Jmax"),
		S1: value(iface, "S1"), S2: value(iface, "S2"), S3: value(iface, "S3"), S4: value(iface, "S4"),
		H1: value(iface, "H1"), H2: value(iface, "H2"), H3: value(iface, "H3"), H4: value(iface, "H4"),
		I1: value(iface, "I1"), I2: value(iface, "I2"), I3: value(iface, "I3"), I4: value(iface, "I4"), I5: value(iface, "I5"),
		HeaderProtectionKey: value(iface, "HeaderProtectionKey"),
	}
	for _, field := range []struct {
		name string
		dst  *MockRange
	}{
		{"ContentPaddingAddition", &asc.ContentPaddingAddition},
		{"RekeyAfterTime", &asc.RekeyAfterTime},
		{"RekeyTimeout", &asc.RekeyTimeout},
		{"RejectAfterTime", &asc.RejectAfterTime},
		{"KeepaliveTimeout", &asc.KeepaliveTimeout},
		{"MaxHandshakeAttempts", &asc.MaxHandshakeAttempts},
	} {
		if raw := value(iface, field.name); raw != "" {
			start, end, err := parseMockRange(raw)
			if err != nil {
				return fmt.Errorf("invalid %s value", field.name)
			}
			*field.dst = MockRange{Start: start, End: end}
		}
	}
	asc.RandomTrailers = mockFlag(value(iface, "RandomTrailers"))
	asc.DisableCookies = mockFlag(value(iface, "DisableCookies"))
	// The router replaces the whole ASC block, unless the file has no AWG field at all:
	// then the current obfuscation stays.
	if confHasAnyASC(iface) {
		scIface.Wireguard.Asc = asc
	}

	peers := []MockPeer{}
	for _, section := range cfg.Sections() {
		if section.Name() != "Peer" {
			continue
		}
		peer := MockPeer{
			Key:          value(section, "PublicKey"),
			Endpoint:     value(section, "Endpoint"),
			PresharedKey: value(section, "PresharedKey"),
		}
		if raw := value(section, "PersistentKeepalive"); raw != "" {
			start, end, err := parseMockRange(raw)
			if err != nil {
				return fmt.Errorf("invalid PersistentKeepalive value")
			}
			peer.KeepaliveInterval = start
			if end != start {
				peer.KeepaliveIntervalEnd = end
			}
		}
		for cidr := range strings.SplitSeq(value(section, "AllowedIPs"), ",") {
			if cidr = strings.TrimSpace(cidr); cidr != "" {
				peer.AllowedIPs = append(peer.AllowedIPs, parseCIDRToAllowedIP(cidr))
			}
		}
		peers = append(peers, peer)
	}
	scIface.Wireguard.Peer = peers
	return nil
}

func confHasAnyASC(iface *ini.Section) bool {
	return slices.ContainsFunc([]string{
		"Jc", "Jmin", "Jmax", "S1", "S2", "S3", "S4", "H1", "H2", "H3", "H4", "I1", "I2", "I3", "I4", "I5",
		"HeaderProtectionKey", "ContentPaddingAddition", "RekeyAfterTime", "RekeyTimeout", "RejectAfterTime",
		"KeepaliveTimeout", "MaxHandshakeAttempts", "RandomTrailers", "DisableCookies",
	}, iface.HasKey)
}

func parseMockRange(raw string) (int, int, error) {
	first, second, isRange := strings.Cut(raw, "-")
	start, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil {
		return 0, 0, err
	}
	if !isRange {
		return start, start, nil
	}
	end, err := strconv.Atoi(strings.TrimSpace(second))
	return start, end, err
}

func mockFlag(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}
