package gokeenrestapimodels

import (
	"encoding/json"
	"strconv"
)

// Address wraps an IP address with optional mask.
type Address struct {
	// Address is the IP address value
	Address string `json:"address"`
	// Mask is the subnet mask in dotted notation (e.g., "255.255.255.255")
	Mask string `json:"mask,omitempty"`
}

// IP contains IP address configuration for an interface.
type IP struct {
	// Address contains the interface IP address
	Address Address `json:"address"`
	// Mtu is the interface MTU setting
	Mtu string `json:"mtu,omitempty"`
}

// Asc contains AmneziaWG (AWG) specific parameters for WireGuard interfaces.
// These parameters provide additional obfuscation for WireGuard traffic.
// AWG 1.0 parameters: Jc, Jmin, Jmax, S1, S2, H1-H4
// AWG 2.0 parameters (KeeneticOS 5.1+): S3, S4, I1-I5 (optional, for CPS traffic disguise)
// AWG 3.1 parameters (KeeneticOS 5.2+): header protection key, ranges and flags; the router omits them when unset.
// KeeneticOS 5.2 sends jc, jmin, jmax and s1-s4 as JSON numbers; they are decoded into strings.
type Asc struct {
	// Jc is the junk packet count parameter
	Jc string `json:"jc"`
	// Jmin is the minimum junk packet size
	Jmin string `json:"jmin"`
	// Jmax is the maximum junk packet size
	Jmax string `json:"jmax"`
	// S1 is the first obfuscation seed
	S1 string `json:"s1"`
	// S2 is the second obfuscation seed
	S2 string `json:"s2"`
	// H1 is the first header modification parameter
	H1 string `json:"h1"`
	// H2 is the second header modification parameter
	H2 string `json:"h2"`
	// H3 is the third header modification parameter
	H3 string `json:"h3"`
	// H4 is the fourth header modification parameter
	H4 string `json:"h4"`
	// S3 is the third obfuscation seed (AWG 2.0, KeeneticOS 5.1+)
	S3 string `json:"s3,omitempty"`
	// S4 is the fourth obfuscation seed (AWG 2.0, KeeneticOS 5.1+)
	S4 string `json:"s4,omitempty"`
	// I1 is the first CPS (Cover Protocol Signature) parameter (AWG 2.0, KeeneticOS 5.1+)
	I1 string `json:"i1,omitempty"`
	// I2 is the second CPS parameter (AWG 2.0, KeeneticOS 5.1+)
	I2 string `json:"i2,omitempty"`
	// I3 is the third CPS parameter (AWG 2.0, KeeneticOS 5.1+)
	I3 string `json:"i3,omitempty"`
	// I4 is the fourth CPS parameter (AWG 2.0, KeeneticOS 5.1+)
	I4 string `json:"i4,omitempty"`
	// I5 is the fifth CPS parameter (AWG 2.0, KeeneticOS 5.1+)
	I5 string `json:"i5,omitempty"`
	// HeaderProtectionKey is the base64 header protection key (AWG 3.1, KeeneticOS 5.2+)
	HeaderProtectionKey string `json:"header-protection-key,omitempty"`
	// ContentPaddingAdditionStart and ContentPaddingAdditionEnd bound the extra padding (AWG 3.1)
	ContentPaddingAdditionStart int `json:"content-padding-addition-start,omitempty"`
	ContentPaddingAdditionEnd   int `json:"content-padding-addition-end,omitempty"`
	// RekeyAfterTimeStart and RekeyAfterTimeEnd bound the rekey interval in seconds (AWG 3.1)
	RekeyAfterTimeStart int `json:"rekey-after-time-start,omitempty"`
	RekeyAfterTimeEnd   int `json:"rekey-after-time-end,omitempty"`
	// RekeyTimeoutStart and RekeyTimeoutEnd bound the rekey timeout in seconds (AWG 3.1)
	RekeyTimeoutStart int `json:"rekey-timeout-start,omitempty"`
	RekeyTimeoutEnd   int `json:"rekey-timeout-end,omitempty"`
	// RejectAfterTimeStart and RejectAfterTimeEnd bound the session reject time in seconds (AWG 3.1)
	RejectAfterTimeStart int `json:"reject-after-time-start,omitempty"`
	RejectAfterTimeEnd   int `json:"reject-after-time-end,omitempty"`
	// KeepaliveTimeoutStart and KeepaliveTimeoutEnd bound the keepalive timeout in seconds (AWG 3.1)
	KeepaliveTimeoutStart int `json:"keepalive-timeout-start,omitempty"`
	KeepaliveTimeoutEnd   int `json:"keepalive-timeout-end,omitempty"`
	// MaxHandshakeAttemptsStart and MaxHandshakeAttemptsEnd bound the handshake attempts (AWG 3.1)
	MaxHandshakeAttemptsStart int `json:"max-handshake-attempts-start,omitempty"`
	MaxHandshakeAttemptsEnd   int `json:"max-handshake-attempts-end,omitempty"`
	// RandomTrailers is 1 when random trailers are enabled (AWG 3.1)
	RandomTrailers int `json:"random-trailers,omitempty"`
	// DisableCookies is 1 when cookie replies are disabled (AWG 3.1)
	DisableCookies int `json:"disable-cookies,omitempty"`
}

// UnmarshalJSON accepts numeric or string values for jc, jmin, jmax, s1-s4 and h1-h4.
func (a *Asc) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for _, name := range []string{"jc", "jmin", "jmax", "s1", "s2", "s3", "s4", "h1", "h2", "h3", "h4"} {
		value, ok := fields[name]
		if !ok || len(value) == 0 || value[0] == '"' || string(value) == "null" {
			continue
		}
		fields[name] = json.RawMessage(strconv.Quote(string(value)))
	}
	normalized, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	type plainAsc Asc
	var decoded plainAsc
	if err := json.Unmarshal(normalized, &decoded); err != nil {
		return err
	}
	*a = Asc(decoded)
	return nil
}

// Endpoint contains the WireGuard peer endpoint address.
type Endpoint struct {
	// Address is the peer endpoint in "host:port" format
	Address string `json:"address"`
}

// KeepaliveInterval contains the WireGuard persistent keepalive setting.
type KeepaliveInterval struct {
	// Interval is the keepalive interval in seconds
	Interval int `json:"interval"`
	// EndInterval is the upper bound of a keepalive range (KeeneticOS 5.2+); 0 means a single interval
	EndInterval int `json:"end-interval,omitempty"`
}

// AllowIps represents an allowed IP range for a WireGuard peer.
type AllowIps struct {
	// Address is the network address
	Address string `json:"address"`
	// Mask is the subnet mask
	Mask string `json:"mask"`
}

// Peer represents a WireGuard peer configuration.
type Peer struct {
	// Key is the peer's public key
	Key string `json:"key"`
	// Comment is an optional description for the peer
	Comment string `json:"comment,omitempty"`
	// Endpoint is the peer's endpoint address
	Endpoint Endpoint `json:"endpoint"`
	// KeepaliveInterval is the persistent keepalive setting
	KeepaliveInterval KeepaliveInterval `json:"keepalive-interval"`
	// PresharedKey is the optional pre-shared key for additional security
	PresharedKey string `json:"preshared-key"`
	// AllowIps lists the allowed IP ranges for this peer
	AllowIps []AllowIps `json:"allow-ips"`
}

// Wireguard contains WireGuard-specific interface configuration.
type Wireguard struct {
	// Asc contains AmneziaWG obfuscation parameters
	Asc Asc `json:"asc"`
	// Peer contains the list of WireGuard peers
	Peer []Peer `json:"peer"`
}

// RciShowScInterface represents system configuration for an interface from /rci/show/sc/interface endpoint.
type RciShowScInterface struct {
	// Description is the interface description
	Description string `json:"description,omitempty"`
	// IP contains IP address configuration
	IP IP `json:"ip"`
	// Wireguard contains WireGuard-specific configuration (if applicable)
	Wireguard Wireguard `json:"wireguard"`
}
