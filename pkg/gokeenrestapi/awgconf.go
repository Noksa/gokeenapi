package gokeenrestapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/fatih/color"
	"github.com/hashicorp/go-version"
	"github.com/noksa/gokeenapi/internal/gokeencache"
	"github.com/noksa/gokeenapi/internal/gokeenlog"
	"github.com/noksa/gokeenapi/internal/gokeenspinner"
	"github.com/noksa/gokeenapi/pkg/gokeenrestapimodels"
	"github.com/pmezard/go-difflib/difflib"
	"go.uber.org/multierr"
	"gopkg.in/ini.v1"
)

var (
	// AwgConf provides WireGuard (AWG) configuration management functionality
	AwgConf keeneticAwgconf
)

type keeneticAwgconf struct{}

const (
	minAWG2Version = "5.1"
	minAWG3Version = "5.2"
)

// routerFirmwareBelow reports whether the connected router's firmware is older than minimum.
// It returns false when the firmware version is unknown.
func routerFirmwareBelow(minimum string) (firmware string, below bool) {
	firmware = gokeencache.GetRuntimeConfig().RouterInfo.Version.Title
	current, err := version.NewVersion(versionNumericRe.FindString(firmware))
	if err != nil {
		return firmware, false
	}
	minVer, err := version.NewVersion(minimum)
	if err != nil {
		return firmware, false
	}
	return firmware, current.LessThan(minVer)
}

// warnIfAWG2Unsupported logs a warning if the router firmware is below 5.1
// and AWG 2.0 parameters are present in the conf file.
func warnIfAWG2Unsupported(asc ascParams) {
	if !asc.hasAWG2() {
		return
	}
	if routerVersion, below := routerFirmwareBelow(minAWG2Version); below {
		gokeenlog.Infof("⚠️  %s: AWG 2.0 parameters (S3, S4, I1-I5) require KeeneticOS %s+. Current firmware: %s. These parameters may be ignored by the router.",
			color.YellowString("WARNING"), minAWG2Version, routerVersion)
	}
}

// checkAWG3Supported refuses AWG 3.1 fields and PersistentKeepalive ranges on firmware older than 5.2.
// KeeneticOS 5.1 reports such an import as successful, but drops the AWG 3.1 fields and stores a
// different keepalive, so the file must not be sent.
func checkAWG3Supported(asc ascParams, peer peerParams) error {
	var fields []string
	for _, field := range []struct{ name, value string }{
		{"HeaderProtectionKey", asc.HeaderProtectionKey},
		{"ContentPaddingAddition", asc.ContentPaddingAddition},
		{"RekeyAfterTime", asc.RekeyAfterTime},
		{"RekeyTimeout", asc.RekeyTimeout},
		{"RejectAfterTime", asc.RejectAfterTime},
		{"KeepaliveTimeout", asc.KeepaliveTimeout},
		{"MaxHandshakeAttempts", asc.MaxHandshakeAttempts},
		{"RandomTrailers", asc.RandomTrailers},
		{"DisableCookies", asc.DisableCookies},
	} {
		if field.value != "" {
			fields = append(fields, field.name)
		}
	}
	if strings.Contains(peer.PersistentKeepalive, "-") {
		fields = append(fields, "PersistentKeepalive range "+peer.PersistentKeepalive)
	}
	if len(fields) == 0 {
		return nil
	}
	firmware, below := routerFirmwareBelow(minAWG3Version)
	if !below {
		return nil
	}
	return fmt.Errorf("%s need KeeneticOS %s or later, the router runs %s; it would drop them while reporting success. "+
		"Remove them from the file or pass --ignore", strings.Join(fields, ", "), minAWG3Version, firmware)
}

// ascParams holds parsed ASC obfuscation parameters from a .conf file.
// All fields are optional — standard WireGuard configs won't have any of these.
type ascParams struct {
	Jc   string
	Jmin string
	Jmax string
	S1   string
	S2   string
	H1   string
	H2   string
	H3   string
	H4   string
	// AWG 2.0
	S3 string
	S4 string
	I1 string
	I2 string
	I3 string
	I4 string
	I5 string
	// AWG 3.1 (KeeneticOS 5.2+). Ranges are normalized to "start-end", or "start" when both are equal;
	// flags are normalized to "1" or "0".
	HeaderProtectionKey    string
	ContentPaddingAddition string
	RekeyAfterTime         string
	RekeyTimeout           string
	RejectAfterTime        string
	KeepaliveTimeout       string
	MaxHandshakeAttempts   string
	RandomTrailers         string
	DisableCookies         string
}

// hasAnyASC returns true if at least one AWG 1.0, 2.0 or 3.1 ASC parameter is present
func (a *ascParams) hasAnyASC() bool {
	return a.Jc != "" || a.Jmin != "" || a.Jmax != "" ||
		a.S1 != "" || a.S2 != "" ||
		a.H1 != "" || a.H2 != "" || a.H3 != "" || a.H4 != "" ||
		a.hasAWG2() || a.hasAWG3()
}

// hasAWG3 returns true if any AWG 3.1 parameter is present
func (a *ascParams) hasAWG3() bool {
	return a.HeaderProtectionKey != "" || a.ContentPaddingAddition != "" || a.RekeyAfterTime != "" ||
		a.RekeyTimeout != "" || a.RejectAfterTime != "" || a.KeepaliveTimeout != "" ||
		a.MaxHandshakeAttempts != "" || a.RandomTrailers != "" || a.DisableCookies != ""
}

// hasAWG2 returns true if any AWG 2.0 parameter is present
func (a *ascParams) hasAWG2() bool {
	return a.S3 != "" || a.S4 != "" ||
		a.I1 != "" || a.I2 != "" || a.I3 != "" || a.I4 != "" || a.I5 != ""
}

// peerParams holds parsed peer parameters from a .conf file
type peerParams struct {
	PublicKey  string
	Endpoint   string
	AllowedIPs []string
	// PersistentKeepalive is "25", or "25-35" for a range (KeeneticOS 5.2+)
	PersistentKeepalive string
	PresharedKey        string
}

// parseConfBytes parses a WireGuard .conf payload, returning ASC and peer parameters.
// ASC parameters are optional (standard WireGuard won't have them).
func parseConfBytes(body []byte) (ascParams, peerParams, error) {
	var asc ascParams
	var peer peerParams

	cfg, err := ini.Load(body)
	if err != nil {
		return asc, peer, err
	}

	// Parse [Interface] section — ASC params are optional
	interfaceSection, err := cfg.GetSection("Interface")
	if err != nil {
		return asc, peer, fmt.Errorf("conf file missing [Interface] section: %w", err)
	}

	// AWG 1.0 params (all optional)
	if key, err := interfaceSection.GetKey("Jc"); err == nil {
		asc.Jc = key.String()
	}
	if key, err := interfaceSection.GetKey("Jmin"); err == nil {
		asc.Jmin = key.String()
	}
	if key, err := interfaceSection.GetKey("Jmax"); err == nil {
		asc.Jmax = key.String()
	}
	if key, err := interfaceSection.GetKey("S1"); err == nil {
		asc.S1 = key.String()
	}
	if key, err := interfaceSection.GetKey("S2"); err == nil {
		asc.S2 = key.String()
	}
	if key, err := interfaceSection.GetKey("H1"); err == nil {
		asc.H1 = key.String()
	}
	if key, err := interfaceSection.GetKey("H2"); err == nil {
		asc.H2 = key.String()
	}
	if key, err := interfaceSection.GetKey("H3"); err == nil {
		asc.H3 = key.String()
	}
	if key, err := interfaceSection.GetKey("H4"); err == nil {
		asc.H4 = key.String()
	}

	// AWG 2.0 params (optional, KeeneticOS 5.1+)
	if key, err := interfaceSection.GetKey("S3"); err == nil {
		asc.S3 = key.String()
	}
	if key, err := interfaceSection.GetKey("S4"); err == nil {
		asc.S4 = key.String()
	}
	if key, err := interfaceSection.GetKey("I1"); err == nil {
		asc.I1 = key.String()
	}
	if key, err := interfaceSection.GetKey("I2"); err == nil {
		asc.I2 = key.String()
	}
	if key, err := interfaceSection.GetKey("I3"); err == nil {
		asc.I3 = key.String()
	}
	if key, err := interfaceSection.GetKey("I4"); err == nil {
		asc.I4 = key.String()
	}
	if key, err := interfaceSection.GetKey("I5"); err == nil {
		asc.I5 = key.String()
	}

	// AWG 3.1 params (optional, KeeneticOS 5.2+)
	if key, err := interfaceSection.GetKey("HeaderProtectionKey"); err == nil {
		asc.HeaderProtectionKey = strings.TrimSpace(key.String())
	}
	for _, field := range []struct {
		name string
		dst  *string
	}{
		{"ContentPaddingAddition", &asc.ContentPaddingAddition},
		{"RekeyAfterTime", &asc.RekeyAfterTime},
		{"RekeyTimeout", &asc.RekeyTimeout},
		{"RejectAfterTime", &asc.RejectAfterTime},
		{"KeepaliveTimeout", &asc.KeepaliveTimeout},
		{"MaxHandshakeAttempts", &asc.MaxHandshakeAttempts},
	} {
		if key, err := interfaceSection.GetKey(field.name); err == nil {
			*field.dst = normalizeRange(key.String())
		}
	}
	if key, err := interfaceSection.GetKey("RandomTrailers"); err == nil {
		asc.RandomTrailers = normalizeFlag(key.String())
	}
	if key, err := interfaceSection.GetKey("DisableCookies"); err == nil {
		asc.DisableCookies = normalizeFlag(key.String())
	}

	// Parse [Peer] section
	peerSection, err := cfg.GetSection("Peer")
	if err != nil {
		return asc, peer, fmt.Errorf("conf file missing [Peer] section: %w", err)
	}

	if key, err := peerSection.GetKey("PublicKey"); err == nil {
		peer.PublicKey = key.String()
	}
	if key, err := peerSection.GetKey("Endpoint"); err == nil {
		peer.Endpoint = key.String()
	}
	if key, err := peerSection.GetKey("PresharedKey"); err == nil {
		peer.PresharedKey = key.String()
	}
	if key, err := peerSection.GetKey("PersistentKeepalive"); err == nil {
		peer.PersistentKeepalive = normalizeRange(key.String())
	}
	if key, err := peerSection.GetKey("AllowedIPs"); err == nil {
		raw := key.String()
		for cidr := range strings.SplitSeq(raw, ",") {
			cidr = strings.TrimSpace(cidr)
			if cidr != "" {
				peer.AllowedIPs = append(peer.AllowedIPs, cidr)
			}
		}
	}

	return asc, peer, nil
}

// ConfigureOrUpdateInterface replaces an existing WireGuard interface from a .conf file.
// Keenetic imports the file in one step, including the private key, address, MTU, ASC and peers.
func (*keeneticAwgconf) ConfigureOrUpdateInterface(confPath, interfaceId string, ignore ...string) error {
	request, err := AwgConf.PlanUpdate(confPath, interfaceId, ignore...)
	if err != nil {
		return err
	}

	return gokeenspinner.WrapWithSpinner(fmt.Sprintf("Updating %v interface configuration", color.CyanString(interfaceId)), func() error {
		body, err := Common.ExecutePostSubPath("/rci/", request)
		if err != nil {
			return err
		}
		if err := checkWireguardImportResponse(body, interfaceId); err != nil {
			return err
		}
		return Common.SaveConfig()
	})
}

// checkWireguardImportResponse returns the router's error statuses for the import of interfaceId.
func checkWireguardImportResponse(body []byte, interfaceId string) error {
	var response gokeenrestapimodels.WireguardImportResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return fmt.Errorf("unexpected wireguard import response: %s", string(body))
	}
	result, ok := response.Interface[interfaceId]
	if !ok || len(result.Wireguard.Import.Status) == 0 {
		return fmt.Errorf("router returned no wireguard import status for %s: %s", interfaceId, string(body))
	}
	var err error
	for _, status := range result.Wireguard.Import.Status {
		if status.Status == StatusError {
			err = multierr.Append(err, fmt.Errorf("%v - %v - %v - %v", status.Status, status.Code, status.Ident, status.Message))
		}
	}
	return err
}

// PlanUpdate returns the structured RCI request that imports the .conf file into an existing interface.
// KeeneticOS applies private key, address, MTU, ASC and peers from that file.
// The request is returned even when the visible fields already match: the private key is not readable back.
func (*keeneticAwgconf) PlanUpdate(confPath, interfaceId string, ignore ...string) (gokeenrestapimodels.WireguardImportRequest, error) {
	var request gokeenrestapimodels.WireguardImportRequest
	if confPath == "" {
		return request, fmt.Errorf("conf-file flag is required")
	}
	if err := Checks.CheckInterfaceId(interfaceId); err != nil {
		return request, err
	}
	if err := Checks.CheckInterfaceExists(interfaceId); err != nil {
		return request, err
	}

	var err error
	confPath, err = filepath.Abs(confPath)
	if err != nil {
		return request, err
	}

	body, err := os.ReadFile(confPath)
	if err != nil {
		return request, err
	}
	body, err = stripConfFields(body, ignore)
	if err != nil {
		return request, err
	}
	asc, peer, err := parseConfBytes(body)
	if err != nil {
		return request, err
	}
	if err := checkAWG3Supported(asc, peer); err != nil {
		return request, err
	}
	warnIfAWG2Unsupported(asc)

	request.Interface = map[string]gokeenrestapimodels.WireguardImportTarget{
		interfaceId: {Wireguard: gokeenrestapimodels.WireguardImportCommand{Import: gokeenrestapimodels.WireguardImportArgs{
			Import: base64.StdEncoding.EncodeToString(body),
			// The router renames the interface after a non-empty filename; empty keeps its description.
			Filename: "",
		}}},
	}
	return request, nil
}

// AddInterface creates a new WireGuard interface from a .conf file
func (*keeneticAwgconf) AddInterface(confFile string, name string) (gokeenrestapimodels.CreatedInterface, error) {
	b, err := os.ReadFile(confFile)
	if err != nil {
		return gokeenrestapimodels.CreatedInterface{}, err
	}
	if name == "" {
		name = filepath.Base(confFile)
	}
	// A file the parser cannot read is left for the router to reject.
	if asc, peer, parseErr := parseConfBytes(b); parseErr == nil {
		if err := checkAWG3Supported(asc, peer); err != nil {
			return gokeenrestapimodels.CreatedInterface{}, err
		}
	}

	importData := gokeenrestapimodels.Import{Import: base64.StdEncoding.EncodeToString(b), Name: "", Filename: name}

	var createdInterface gokeenrestapimodels.CreatedInterface
	err = gokeenspinner.WrapWithSpinner("Adding interface from the config file", func() error {
		response, err := Common.ExecutePostSubPath("/rci/interface/wireguard/import", importData)
		if err != nil {
			return err
		}
		err = json.Unmarshal(response, &createdInterface)
		if err != nil {
			if response != nil {
				return fmt.Errorf("parsing json error: %v", string(response))
			}
			return err
		}
		for _, status := range createdInterface.Status {
			if status.Status == StatusError {
				err = multierr.Append(err, fmt.Errorf("%v - %v - %v - %v", status.Status, status.Code, status.Ident, status.Message))
			}
		}
		return err
	})
	return createdInterface, err
}

// DiffUpdate returns a unified diff string between current interface state (rendered as .conf)
// and the new conf file (also normalized). Returns empty string if no differences.
func (*keeneticAwgconf) DiffUpdate(confPath, interfaceId string, ignore ...string) (string, error) {
	if confPath == "" {
		return "", fmt.Errorf("conf-file flag is required")
	}
	if err := Checks.CheckInterfaceId(interfaceId); err != nil {
		return "", err
	}
	if err := Checks.CheckInterfaceExists(interfaceId); err != nil {
		return "", err
	}

	confPath, err := filepath.Abs(confPath)
	if err != nil {
		return "", err
	}

	body, err := os.ReadFile(confPath)
	if err != nil {
		return "", err
	}
	body, err = stripConfFields(body, ignore)
	if err != nil {
		return "", err
	}

	// Parse the new conf file into structured params
	asc, peer, err := parseConfBytes(body)
	if err != nil {
		return "", err
	}
	if err := checkAWG3Supported(asc, peer); err != nil {
		return "", err
	}

	warnIfAWG2Unsupported(asc)

	newMtu := extractInterfaceValueFrom(body, "MTU")
	newAddress := extractInterfaceValueFrom(body, "Address")

	// Get current state
	interfaceDetails, err := Interface.GetInterfaceViaRciShowScInterfaces(interfaceId)
	if err != nil {
		return "", err
	}

	// Render both sides in canonical .conf format
	currentConf := renderCanonicalConf(interfaceDetails)
	newConf := renderCanonicalConfFromParams(interfaceDetails, asc, peer, newMtu, newAddress)

	if currentConf == newConf {
		return "", nil
	}

	diff := difflib.UnifiedDiff{
		A:        difflib.SplitLines(currentConf),
		B:        difflib.SplitLines(newConf),
		FromFile: interfaceId + " (current)",
		ToFile:   filepath.Base(confPath) + " (new)",
		Context:  3,
	}

	return difflib.GetUnifiedDiffString(diff)
}

// extractInterfaceValueFrom reads one [Interface] field from conf bytes.
func extractInterfaceValueFrom(body []byte, name string) string {
	cfg, err := ini.Load(body)
	if err != nil {
		return ""
	}
	section, err := cfg.GetSection("Interface")
	if err != nil {
		return ""
	}
	if key, err := section.GetKey(name); err == nil {
		return key.String()
	}
	return ""
}

// stripConfFields removes named keys from [Interface] and [Peer].
// Names are case-insensitive. A comma-separated entry is split.
// Omitted keys are not sent to the router, so an import does not overwrite them.
func stripConfFields(body []byte, ignore []string) ([]byte, error) {
	drop := map[string]struct{}{}
	for _, name := range ignore {
		for part := range strings.SplitSeq(name, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				drop[strings.ToLower(part)] = struct{}{}
			}
		}
	}
	if len(drop) == 0 {
		return body, nil
	}

	cfg, err := ini.Load(body)
	if err != nil {
		return nil, err
	}
	for _, sectionName := range []string{"Interface", "Peer"} {
		section, err := cfg.GetSection(sectionName)
		if err != nil {
			continue
		}
		var names []string
		for _, key := range section.Keys() {
			if _, ok := drop[strings.ToLower(key.Name())]; ok {
				names = append(names, key.Name())
			}
		}
		for _, name := range names {
			section.DeleteKey(name)
		}
	}
	var buf bytes.Buffer
	if _, err := cfg.WriteTo(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// renderCanonicalConf renders current router state as a canonical .conf string
func renderCanonicalConf(sc gokeenrestapimodels.RciShowScInterface) string {
	var b strings.Builder

	b.WriteString("[Interface]\n")
	b.WriteString(fmt.Sprintf("Address = %s\n", addressToCIDR(sc.IP.Address)))
	if sc.IP.Mtu != "" && sc.IP.Mtu != "0" {
		b.WriteString(fmt.Sprintf("MTU = %s\n", sc.IP.Mtu))
	}

	asc := sc.Wireguard.Asc
	writeASCBlock(&b, asc)

	for _, peer := range sc.Wireguard.Peer {
		writePeerBlock(&b, peer)
	}

	return b.String()
}

// renderCanonicalConfFromParams renders the desired state from the conf file.
// Address and MTU stay at the current values when the file omits them.
func renderCanonicalConfFromParams(current gokeenrestapimodels.RciShowScInterface, asc ascParams, peer peerParams, mtu, address string) string {
	var b strings.Builder

	b.WriteString("[Interface]\n")
	effectiveAddress := addressToCIDR(current.IP.Address)
	if address != "" {
		effectiveAddress = address
	}
	b.WriteString(fmt.Sprintf("Address = %s\n", effectiveAddress))
	// MTU: use new if specified, otherwise keep current
	effectiveMtu := current.IP.Mtu
	if mtu != "" {
		effectiveMtu = mtu
	}
	if effectiveMtu != "" && effectiveMtu != "0" {
		b.WriteString(fmt.Sprintf("MTU = %s\n", effectiveMtu))
	}

	// ASC: use new params if present, otherwise current
	if asc.hasAnyASC() {
		writeASCParamsBlock(&b, asc)
	} else {
		writeASCBlock(&b, current.Wireguard.Asc)
	}

	// Peer: use new params if present, otherwise current
	if peer.PublicKey != "" {
		writePeerParamsBlock(&b, peer)
	} else {
		for _, p := range current.Wireguard.Peer {
			writePeerBlock(&b, p)
		}
	}

	return b.String()
}

// addressToCIDR converts Address model (address + dotted mask) to CIDR notation
func addressToCIDR(addr gokeenrestapimodels.Address) string {
	if addr.Mask == "" {
		return addr.Address
	}
	mask := net.IPMask(net.ParseIP(addr.Mask).To4())
	if mask == nil {
		return addr.Address
	}
	ones, _ := mask.Size()
	return fmt.Sprintf("%s/%d", addr.Address, ones)
}

// writeASCBlock writes ASC parameters from current state in canonical order
func writeASCBlock(b *strings.Builder, asc gokeenrestapimodels.Asc) {
	writeNonZero(b, "Jc", asc.Jc)
	writeNonZero(b, "Jmin", asc.Jmin)
	writeNonZero(b, "Jmax", asc.Jmax)
	writeNonZero(b, "S1", asc.S1)
	writeNonZero(b, "S2", asc.S2)
	writeNonZero(b, "H1", asc.H1)
	writeNonZero(b, "H2", asc.H2)
	writeNonZero(b, "H3", asc.H3)
	writeNonZero(b, "H4", asc.H4)
	writeNonZero(b, "S3", asc.S3)
	writeNonZero(b, "S4", asc.S4)
	writeNonZero(b, "I1", asc.I1)
	writeNonZero(b, "I2", asc.I2)
	writeNonZero(b, "I3", asc.I3)
	writeNonZero(b, "I4", asc.I4)
	writeNonZero(b, "I5", asc.I5)
	writeNonZero(b, "HeaderProtectionKey", secretFingerprint(asc.HeaderProtectionKey))
	writeNonZero(b, "ContentPaddingAddition", formatRange(asc.ContentPaddingAdditionStart, asc.ContentPaddingAdditionEnd))
	writeNonZero(b, "RekeyAfterTime", formatRange(asc.RekeyAfterTimeStart, asc.RekeyAfterTimeEnd))
	writeNonZero(b, "RekeyTimeout", formatRange(asc.RekeyTimeoutStart, asc.RekeyTimeoutEnd))
	writeNonZero(b, "RejectAfterTime", formatRange(asc.RejectAfterTimeStart, asc.RejectAfterTimeEnd))
	writeNonZero(b, "KeepaliveTimeout", formatRange(asc.KeepaliveTimeoutStart, asc.KeepaliveTimeoutEnd))
	writeNonZero(b, "MaxHandshakeAttempts", formatRange(asc.MaxHandshakeAttemptsStart, asc.MaxHandshakeAttemptsEnd))
	writeNonZero(b, "RandomTrailers", strconv.Itoa(asc.RandomTrailers))
	writeNonZero(b, "DisableCookies", strconv.Itoa(asc.DisableCookies))
}

// writeASCParamsBlock writes ASC parameters from parsed conf params in canonical order
func writeASCParamsBlock(b *strings.Builder, asc ascParams) {
	writeNonZero(b, "Jc", asc.Jc)
	writeNonZero(b, "Jmin", asc.Jmin)
	writeNonZero(b, "Jmax", asc.Jmax)
	writeNonZero(b, "S1", asc.S1)
	writeNonZero(b, "S2", asc.S2)
	writeNonZero(b, "H1", asc.H1)
	writeNonZero(b, "H2", asc.H2)
	writeNonZero(b, "H3", asc.H3)
	writeNonZero(b, "H4", asc.H4)
	writeNonZero(b, "S3", asc.S3)
	writeNonZero(b, "S4", asc.S4)
	writeNonZero(b, "I1", asc.I1)
	writeNonZero(b, "I2", asc.I2)
	writeNonZero(b, "I3", asc.I3)
	writeNonZero(b, "I4", asc.I4)
	writeNonZero(b, "I5", asc.I5)
	writeNonZero(b, "HeaderProtectionKey", secretFingerprint(asc.HeaderProtectionKey))
	writeNonZero(b, "ContentPaddingAddition", asc.ContentPaddingAddition)
	writeNonZero(b, "RekeyAfterTime", asc.RekeyAfterTime)
	writeNonZero(b, "RekeyTimeout", asc.RekeyTimeout)
	writeNonZero(b, "RejectAfterTime", asc.RejectAfterTime)
	writeNonZero(b, "KeepaliveTimeout", asc.KeepaliveTimeout)
	writeNonZero(b, "MaxHandshakeAttempts", asc.MaxHandshakeAttempts)
	writeNonZero(b, "RandomTrailers", asc.RandomTrailers)
	writeNonZero(b, "DisableCookies", asc.DisableCookies)
}

// secretFingerprint hides a secret (header protection key, preshared key) behind a short SHA-256 prefix.
func secretFingerprint(key string) string {
	if key == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(key))
	return fmt.Sprintf("sha256:%x", digest[:4])
}

// formatRange renders a router range as "start-end", or "start" when both are equal.
func formatRange(start, end int) string {
	if end == 0 || end == start {
		return strconv.Itoa(start)
	}
	return fmt.Sprintf("%d-%d", start, end)
}

// normalizeRange rewrites a .conf value such as "25 - 35" or "120-120" in the formatRange form.
// A value that is not a number or a range of numbers is kept as written; the router validates it.
func normalizeRange(raw string) string {
	raw = strings.TrimSpace(raw)
	first, second, isRange := strings.Cut(raw, "-")
	start, err := strconv.Atoi(strings.TrimSpace(first))
	if err != nil {
		return raw
	}
	if !isRange {
		return strconv.Itoa(start)
	}
	end, err := strconv.Atoi(strings.TrimSpace(second))
	if err != nil {
		return raw
	}
	return formatRange(start, end)
}

// normalizeFlag maps on/off spellings to "1" and "0". Other values are kept as written.
func normalizeFlag(raw string) string {
	raw = strings.TrimSpace(raw)
	switch strings.ToLower(raw) {
	case "1", "true", "on", "yes":
		return "1"
	case "0", "false", "off", "no":
		return "0"
	}
	return raw
}

// allowIPToCIDR converts a Keenetic AllowIps (address + mask) to CIDR notation.
func allowIPToCIDR(allowIP gokeenrestapimodels.AllowIps) string {
	if allowIP.Mask == "" {
		return allowIP.Address + "/32"
	}
	mask := net.IPMask(net.ParseIP(allowIP.Mask).To4())
	if mask == nil {
		return allowIP.Address + "/" + allowIP.Mask
	}
	ones, _ := mask.Size()
	return fmt.Sprintf("%s/%d", allowIP.Address, ones)
}

// writePeerBlock writes a peer section from current state model
func writePeerBlock(b *strings.Builder, peer gokeenrestapimodels.Peer) {
	b.WriteString("\n[Peer]\n")
	if peer.Key != "" {
		b.WriteString(fmt.Sprintf("PublicKey = %s\n", peer.Key))
	}
	writeNonZero(b, "PresharedKey", secretFingerprint(peer.PresharedKey))
	if peer.Endpoint.Address != "" {
		b.WriteString(fmt.Sprintf("Endpoint = %s\n", peer.Endpoint.Address))
	}
	if len(peer.AllowIps) > 0 {
		cidrs := make([]string, 0, len(peer.AllowIps))
		for _, allowIP := range peer.AllowIps {
			cidrs = append(cidrs, allowIPToCIDR(allowIP))
		}
		b.WriteString(fmt.Sprintf("AllowedIPs = %s\n", strings.Join(cidrs, ", ")))
	}
	if peer.KeepaliveInterval.Interval > 0 {
		b.WriteString(fmt.Sprintf("PersistentKeepalive = %s\n", formatRange(peer.KeepaliveInterval.Interval, peer.KeepaliveInterval.EndInterval)))
	}
}

// writePeerParamsBlock writes a peer section from parsed conf params
func writePeerParamsBlock(b *strings.Builder, peer peerParams) {
	b.WriteString("\n[Peer]\n")
	b.WriteString(fmt.Sprintf("PublicKey = %s\n", peer.PublicKey))
	writeNonZero(b, "PresharedKey", secretFingerprint(peer.PresharedKey))
	if peer.Endpoint != "" {
		b.WriteString(fmt.Sprintf("Endpoint = %s\n", peer.Endpoint))
	}
	if len(peer.AllowedIPs) > 0 {
		b.WriteString(fmt.Sprintf("AllowedIPs = %s\n", strings.Join(peer.AllowedIPs, ", ")))
	}
	writeNonZero(b, "PersistentKeepalive", peer.PersistentKeepalive)
}

// writeNonZero writes a key=value line if value is non-empty and not "0"
func writeNonZero(b *strings.Builder, name, value string) {
	if value != "" && value != "0" {
		b.WriteString(fmt.Sprintf("%s = %s\n", name, value))
	}
}
