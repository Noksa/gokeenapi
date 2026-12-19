package gokeenrestapimodels

// RciShowInterface represents network interface information from /rci/show/interface endpoint.
type RciShowInterface struct {
	// Id is the unique interface identifier (e.g., "Wireguard0", "ISP")
	Id string `json:"id"`
	// Type indicates the interface type (e.g., "Wireguard", "PPPoE", "Bridge")
	Type string `json:"type"`
	// Description is the user-friendly interface name
	Description string `json:"description"`
	// Address is the IP address assigned to the interface
	Address string `json:"address"`
	// Connected indicates connection status (e.g., "yes", "no")
	Connected string `json:"connected"`
	// Link indicates physical link status (e.g., "up", "down")
	Link string `json:"link"`
	// State indicates administrative state (e.g., "up", "down")
	State string `json:"state"`
	// DefaultGw indicates if this interface is the default gateway
	DefaultGw bool `json:"defaultgw,omitempty"`
}

// Import represents an interface import configuration.
type Import struct {
	// Import is the import type identifier
	Import string `json:"import"`
	// Name is the import name
	Name string `json:"name"`
	// Filename is the associated configuration file
	Filename string `json:"filename"`
}

// WireguardImportRequest imports a .conf file onto an existing WireGuard interface through structured RCI.
// KeeneticOS 5.2 rejects the parse form "interface <id> wireguard import <data>".
type WireguardImportRequest struct {
	// Interface maps the interface ID to its import command
	Interface map[string]WireguardImportTarget `json:"interface"`
}

// WireguardImportTarget holds the wireguard command for one interface.
type WireguardImportTarget struct {
	Wireguard WireguardImportCommand `json:"wireguard"`
}

// WireguardImportCommand holds the import arguments.
type WireguardImportCommand struct {
	Import WireguardImportArgs `json:"import"`
}

// WireguardImportArgs carries the base64-encoded .conf file and its name.
type WireguardImportArgs struct {
	// Import is the base64-encoded .conf file
	Import string `json:"import"`
	// Filename names the interface after the file (without ".conf"); an empty value keeps
	// the current description. KeeneticOS 5.2 answers "no input" if the key is absent,
	// so it must not be omitempty.
	Filename string `json:"filename"`
}

// WireguardImportResponse is the router's reply to a WireguardImportRequest.
type WireguardImportResponse struct {
	Interface map[string]struct {
		Wireguard struct {
			Import struct {
				Status []Status `json:"status"`
			} `json:"import"`
		} `json:"wireguard"`
	} `json:"interface"`
}

// CreatedInterface represents the response when a new interface is created.
type CreatedInterface struct {
	// Created contains the ID of the newly created interface
	Created string `json:"created"`
	// Status contains execution status messages
	Status []struct {
		Status  string `json:"status"`
		Code    string `json:"code"`
		Ident   string `json:"ident"`
		Message string `json:"message"`
	} `json:"status"`
}
