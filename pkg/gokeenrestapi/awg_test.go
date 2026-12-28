package gokeenrestapi

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"github.com/noksa/gokeenapi/internal/gokeencache"
	"github.com/noksa/gokeenapi/pkg/config"
	"github.com/noksa/gokeenapi/pkg/gokeenrestapimodels"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("AWG", func() {
	var server *httptest.Server

	BeforeEach(func() {
		server = SetupMockRouterForTest(
			WithVersion("5.1.0"),
			WithScInterfaces(map[string]MockScInterface{
				"Wireguard0": {
					Description: "Test WireGuard interface",
					IP:          MockIP{Address: "10.0.0.1/24"},
					Wireguard: MockWireguard{
						Asc: MockAsc{Jc: "40", Jmin: "5", Jmax: "95", S1: "10", S2: "20", H1: "1", H2: "2", H3: "3", H4: "4"},
						Peer: []MockPeer{
							{
								Key:               "gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=",
								Endpoint:          "old-server.com:51820",
								KeepaliveInterval: 15,
								AllowedIPs:        []MockAllowedIP{{Address: "0.0.0.0", Mask: "0.0.0.0"}},
							},
						},
					},
				},
			}),
		)
		previousVersion := gokeencache.GetRuntimeConfig().RouterInfo.Version
		DeferCleanup(func() {
			gokeencache.UpdateRuntimeConfig(func(runtime *config.Runtime) {
				runtime.RouterInfo.Version = previousVersion
			})
		})
		Expect(Common.Auth()).To(Succeed())
	})

	AfterEach(func() {
		if server != nil {
			server.Close()
		}
	})

	createConfFile := func(content string) string {
		tmpDir := GinkgoT().TempDir()
		confPath := filepath.Join(tmpDir, "test.conf")
		Expect(os.WriteFile(confPath, []byte(content), 0644)).To(Succeed())
		return confPath
	}

	It("should update ASC and peer when both differ", func() {
		confPath := createConfFile(`[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 10.0.0.2/24
Jc = 50
Jmin = 5
Jmax = 95
S1 = 10
S2 = 20
H1 = 1
H2 = 2
H3 = 3
H4 = 4

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = example.com:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 25`)

		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())
	})

	It("should fail for non-existent interface", func() {
		confPath := createConfFile(`[Interface]
PrivateKey = abc
Address = 10.0.0.2/24
Jc = 1
Jmin = 2
Jmax = 3
S1 = 4
S2 = 5
H1 = 6
H2 = 7
H3 = 8
H4 = 9

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = x.com:51820
AllowedIPs = 0.0.0.0/0`)

		err := AwgConf.ConfigureOrUpdateInterface(confPath, "NonExistentInterface")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("doesn't have interface"))
	})

	It("should fail for empty path", func() {
		err := AwgConf.ConfigureOrUpdateInterface("", "Wireguard0")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(Equal("conf-file flag is required"))
	})

	It("should fail when conf file is missing required sections", func() {
		missingPeerPath := createConfFile(`[Interface]
PrivateKey = abc
Address = 10.0.0.2/24`)

		_, err := AwgConf.PlanUpdate(missingPeerPath, "Wireguard0")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("missing [Peer] section"))

		err = AwgConf.ConfigureOrUpdateInterface(missingPeerPath, "Wireguard0")
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("missing [Peer] section"))
	})

	It("should work with plain WireGuard conf without ASC", func() {
		confPath := createConfFile(`[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 10.0.0.2/24

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = new-server.com:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 30`)

		// No ASC in conf → only peer gets updated
		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())
	})

	It("should update peer endpoint and keepalive", func() {
		confPath := createConfFile(`[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 10.0.0.2/24
Jc = 40
Jmin = 5
Jmax = 95
S1 = 10
S2 = 20
H1 = 1
H2 = 2
H3 = 3
H4 = 4

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = new-endpoint.com:443
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 30`)

		// ASC matches, but peer endpoint+keepalive differ
		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())
	})

	It("should handle full AWG 2.0 parameters", func() {
		confPath := createConfFile(`[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 10.0.0.2/24
Jc = 40
Jmin = 5
Jmax = 95
S1 = 10
S2 = 20
H1 = 1
H2 = 2
H3 = 3
H4 = 4
S3 = 50
S4 = 60
I1 = 70
I2 = 80
I3 = 90
I4 = 100
I5 = 110

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = old-server.com:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 15`)

		// Peer unchanged, AWG 2.0 params are new → triggers ASC update
		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())
	})

	It("should handle partial AWG 2.0 — only I1 specified", func() {
		confPath := createConfFile(`[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 10.0.0.2/24
Jc = 40
Jmin = 5
Jmax = 95
S1 = 10
S2 = 20
H1 = 1
H2 = 2
H3 = 3
H4 = 4
I1 = 42

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = old-server.com:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 15`)

		// Only I1 present; S3, S4, I2-I5 default to "0" in the RCI command
		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())
	})

	It("should handle partial AWG 2.0 — only S3 and S4 specified", func() {
		confPath := createConfFile(`[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 10.0.0.2/24
Jc = 40
Jmin = 5
Jmax = 95
S1 = 10
S2 = 20
H1 = 1
H2 = 2
H3 = 3
H4 = 4
S3 = 77
S4 = 88

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = old-server.com:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 15`)

		// S3+S4 present; I1-I5 default to "0"
		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())
	})

	It("imports the file even when visible fields already match", func() {
		// Set up mock with exact same values as conf file
		if server != nil {
			server.Close()
		}
		server = SetupMockRouterForTest(
			WithScInterfaces(map[string]MockScInterface{
				"Wireguard0": {
					Description: "Test WireGuard interface",
					IP:          MockIP{Address: "10.0.0.1/24"},
					Wireguard: MockWireguard{
						Asc: MockAsc{Jc: "50", Jmin: "5", Jmax: "95", S1: "10", S2: "20", H1: "1", H2: "2", H3: "3", H4: "4"},
						Peer: []MockPeer{
							{
								Key:               "gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=",
								Endpoint:          "example.com:51820",
								KeepaliveInterval: 25,
								AllowedIPs:        []MockAllowedIP{{Address: "0.0.0.0", Mask: "0.0.0.0"}},
							},
						},
					},
				},
			}),
		)

		confPath := createConfFile(`[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 10.0.0.2/24
Jc = 50
Jmin = 5
Jmax = 95
S1 = 10
S2 = 20
H1 = 1
H2 = 2
H3 = 3
H4 = 4

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = example.com:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 25`)

		// Visible fields match. Apply still imports the file: the private key is not on the router.
		request, err := AwgConf.PlanUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		expectWireguardImport(request, "Wireguard0", confPath)
		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())
	})

	It("sends the conf file as one structured wireguard import", func() {
		content := `[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 172.20.5.67/32
MTU = 1280
Jc = 4
H1 = 1769539076-2032563308

[Peer]
PublicKey = M584Bt/ET0aVidl2Uq+6g++ZAbZup8s7xFfW2H6Zylc=
Endpoint = 193.233.101.10:64411
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 25
`
		confPath := createConfFile(content)
		request, err := AwgConf.PlanUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		expectWireguardImport(request, "Wireguard0", confPath)
		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())
	})

	It("omits ignored fields from the imported conf and from the diff", func() {
		content := `[Interface]
PrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=
Address = 10.0.0.2/32
MTU = 1280
Jc = 4

[Peer]
PublicKey = gN65BkIKy1eCE9pP1wdc8ROUunkiVXrBvGAKBEKdOQI=
Endpoint = example.com:51820
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 25
`
		confPath := createConfFile(content)
		request, err := AwgConf.PlanUpdate(confPath, "Wireguard0", "mtu")
		Expect(err).NotTo(HaveOccurred())
		Expect(request.Interface).To(HaveKey("Wireguard0"))
		decoded, err := base64.StdEncoding.DecodeString(request.Interface["Wireguard0"].Wireguard.Import.Import)
		Expect(err).NotTo(HaveOccurred())
		text := string(decoded)
		Expect(strings.ToLower(text)).NotTo(ContainSubstring("mtu"))
		Expect(text).To(ContainSubstring("10.0.0.2/32"))
		Expect(text).To(ContainSubstring("example.com:51820"))

		diff, err := AwgConf.DiffUpdate(confPath, "Wireguard0", "MTU")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).NotTo(ContainSubstring("MTU"))
		Expect(diff).To(ContainSubstring("Address"))
	})
})

func expectWireguardImport(request gokeenrestapimodels.WireguardImportRequest, interfaceID, confPath string) {
	body, err := os.ReadFile(confPath)
	Expect(err).NotTo(HaveOccurred())
	Expect(request).To(Equal(gokeenrestapimodels.WireguardImportRequest{
		Interface: map[string]gokeenrestapimodels.WireguardImportTarget{
			interfaceID: {Wireguard: gokeenrestapimodels.WireguardImportCommand{Import: gokeenrestapimodels.WireguardImportArgs{
				Import:   base64.StdEncoding.EncodeToString(body),
				Filename: "",
			}}},
		},
	}))
	// An empty filename keeps the interface description; the key itself must be sent.
	raw, err := json.Marshal(request)
	Expect(err).NotTo(HaveOccurred())
	Expect(string(raw)).To(ContainSubstring(`"filename":""`))
}

var _ = Describe("AWG AddInterface", func() {
	It("returns error on permission denied reading conf file", func() {
		tmpDir := GinkgoT().TempDir()
		confPath := filepath.Join(tmpDir, "noperm.conf")
		Expect(os.WriteFile(confPath, []byte("[Interface]\n"), 0000)).To(Succeed())
		DeferCleanup(func() {
			_ = os.Chmod(confPath, 0644)
		})

		_, err := AwgConf.AddInterface(confPath, "test")
		Expect(err).To(HaveOccurred())
		Expect(os.IsPermission(err)).To(BeTrue())
	})

	It("returns error for non-existent conf file", func() {
		_, err := AwgConf.AddInterface("/nonexistent/path/awg.conf", "")
		Expect(err).To(HaveOccurred())
		Expect(os.IsNotExist(err)).To(BeTrue())
	})

	It("uses base filename when name is empty", func() {
		server := SetupMockRouterForTest()
		DeferCleanup(server.Close)
		DeferCleanup(CleanupTestConfig)

		confPath := filepath.Join(GinkgoT().TempDir(), "myawg.conf")
		Expect(os.WriteFile(confPath, []byte("[Interface]\nPrivateKey=abc\n"), 0o600)).To(Succeed())

		created, err := AwgConf.AddInterface(confPath, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(created.Created).NotTo(BeEmpty())

		iface, err := Interface.GetInterfaceViaRciShowInterfaces(created.Created)
		Expect(err).NotTo(HaveOccurred())
		Expect(iface.Description).To(Equal("myawg"))
	})
})

var _ = Describe("AWG DiffUpdate", func() {
	var server *httptest.Server

	BeforeEach(func() {
		server = SetupMockRouterForTest(
			WithVersion("5.1.0"),
			WithScInterfaces(map[string]MockScInterface{
				"Wireguard0": {
					Description: "Test WireGuard",
					IP:          MockIP{Address: "10.9.9.2/32"},
					Wireguard: MockWireguard{
						Asc: MockAsc{Jc: "3", Jmin: "41", Jmax: "115", S1: "110", S2: "52", H1: "100", H2: "200", H3: "300", H4: "400", S3: "52", S4: "19", I1: "56"},
						Peer: []MockPeer{
							{
								Key:               "ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=",
								Endpoint:          "148.253.214.56:1235",
								KeepaliveInterval: 33,
								AllowedIPs:        []MockAllowedIP{{Address: "0.0.0.0", Mask: "0.0.0.0"}},
							},
						},
					},
				},
			}),
		)
		previousVersion := gokeencache.GetRuntimeConfig().RouterInfo.Version
		DeferCleanup(func() {
			gokeencache.UpdateRuntimeConfig(func(runtime *config.Runtime) {
				runtime.RouterInfo.Version = previousVersion
			})
		})
		Expect(Common.Auth()).To(Succeed())
	})

	AfterEach(func() {
		if server != nil {
			server.Close()
		}
	})

	createConf := func(content string) string {
		tmpDir := GinkgoT().TempDir()
		confPath := filepath.Join(tmpDir, "test.conf")
		Expect(os.WriteFile(confPath, []byte(content), 0644)).To(Succeed())
		return confPath
	}

	It("should return empty diff when nothing changed", func() {
		confPath := createConf(`[Interface]
PrivateKey = abc
Address = 10.9.9.2/32
Jc = 3
Jmin = 41
Jmax = 115
S1 = 110
S2 = 52
H1 = 100
H2 = 200
H3 = 300
H4 = 400
S3 = 52
S4 = 19
I1 = 56

[Peer]
PublicKey = ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=
Endpoint = 148.253.214.56:1235
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 33`)

		diff, err := AwgConf.DiffUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).To(BeEmpty())
	})

	It("should show diff when endpoint changes", func() {
		confPath := createConf(`[Interface]
PrivateKey = abc
Address = 10.9.9.2/32
Jc = 3
Jmin = 41
Jmax = 115
S1 = 110
S2 = 52
H1 = 100
H2 = 200
H3 = 300
H4 = 400
S3 = 52
S4 = 19
I1 = 56

[Peer]
PublicKey = ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=
Endpoint = 999.999.999.999:5555
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 33`)

		diff, err := AwgConf.DiffUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).NotTo(BeEmpty())
		Expect(diff).To(ContainSubstring("-Endpoint = 148.253.214.56:1235"))
		Expect(diff).To(ContainSubstring("+Endpoint = 999.999.999.999:5555"))
	})

	It("should show diff when ASC changes", func() {
		confPath := createConf(`[Interface]
PrivateKey = abc
Address = 10.9.9.2/32
Jc = 99
Jmin = 41
Jmax = 115
S1 = 110
S2 = 52
H1 = 100
H2 = 200
H3 = 300
H4 = 400

[Peer]
PublicKey = ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=
Endpoint = 148.253.214.56:1235
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 33`)

		diff, err := AwgConf.DiffUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).NotTo(BeEmpty())
		Expect(diff).To(ContainSubstring("-Jc = 3"))
		Expect(diff).To(ContainSubstring("+Jc = 99"))
	})

	It("should show diff when only AWG 2.0 parameters are present in conf", func() {
		confPath := createConf(`[Interface]
PrivateKey = abc
Address = 10.9.9.2/32
S3 = 77
I1 = 88

[Peer]
PublicKey = ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=
Endpoint = 148.253.214.56:1235
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 33`)

		diff, err := AwgConf.DiffUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).NotTo(BeEmpty())
		Expect(diff).To(ContainSubstring("+S3 = 77"))
		Expect(diff).To(ContainSubstring("+I1 = 88"))
	})

	It("should not show address as changed when it matches", func() {
		confPath := createConf(`[Interface]
PrivateKey = abc
Address = 10.9.9.2/32
Jc = 3
Jmin = 41
Jmax = 115
S1 = 110
S2 = 52
H1 = 100
H2 = 200
H3 = 300
H4 = 400
S3 = 52
S4 = 19
I1 = 56

[Peer]
PublicKey = ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=
Endpoint = 148.253.214.56:1235
AllowedIPs = 10.0.0.0/8, 192.168.0.0/16
PersistentKeepalive = 33`)

		diff, err := AwgConf.DiffUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).NotTo(ContainSubstring("-Address"))
		Expect(diff).NotTo(ContainSubstring("+Address"))
	})

	It("should show diff when address changes", func() {
		confPath := createConf(`[Interface]
PrivateKey = abc
Address = 172.20.5.67/32
Jc = 3
Jmin = 41
Jmax = 115
S1 = 110
S2 = 52
H1 = 100
H2 = 200
H3 = 300
H4 = 400

[Peer]
PublicKey = ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=
Endpoint = 148.253.214.56:1235
AllowedIPs = 0.0.0.0/0
PersistentKeepalive = 33`)

		diff, err := AwgConf.DiffUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).To(ContainSubstring("-Address = 10.9.9.2/32"))
		Expect(diff).To(ContainSubstring("+Address = 172.20.5.67/32"))
	})

	It("shows preshared keys only as fingerprints", func() {
		const (
			pskOld = "6NXHbhgDn/BXFh1PH4DU3Yx5JrJePe38sYwJyd2YoXg="
			pskNew = "HxweHRwbGhkYFxYVFBMSERAPDg0MCwoJCAcGBQQDAgE="
		)
		if server != nil {
			server.Close()
		}
		server = SetupMockRouterForTest(
			WithScInterfaces(map[string]MockScInterface{
				"Wireguard0": {
					IP: MockIP{Address: "10.9.9.2/32"},
					Wireguard: MockWireguard{Peer: []MockPeer{{
						Key:          "ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=",
						Endpoint:     "148.253.214.56:1235",
						PresharedKey: pskOld,
						AllowedIPs:   []MockAllowedIP{{Address: "0.0.0.0", Mask: "0.0.0.0"}},
					}}},
				},
			}),
		)
		conf := func(psk string) string {
			return createConf(`[Interface]
PrivateKey = abc
Address = 10.9.9.2/32

[Peer]
PublicKey = ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs=
PresharedKey = ` + psk + `
Endpoint = 148.253.214.56:1235
AllowedIPs = 0.0.0.0/0`)
		}

		diff, err := AwgConf.DiffUpdate(conf(pskNew), "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).To(ContainSubstring("-PresharedKey = sha256:"))
		Expect(diff).To(ContainSubstring("+PresharedKey = sha256:"))
		Expect(diff).NotTo(ContainSubstring(pskOld))
		Expect(diff).NotTo(ContainSubstring(pskNew))

		diff, err = AwgConf.DiffUpdate(conf(pskOld), "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).To(BeEmpty())
	})

	It("should fail for non-existent interface", func() {
		confPath := createConf(`[Interface]
PrivateKey = abc
Address = 10.0.0.1/24

[Peer]
PublicKey = key
Endpoint = x:1`)

		_, err := AwgConf.DiffUpdate(confPath, "NonExistent")
		Expect(err).To(HaveOccurred())
	})

	It("should fail for empty conf path", func() {
		_, err := AwgConf.DiffUpdate("", "Wireguard0")
		Expect(err).To(HaveOccurred())
	})
})

var _ = Describe("AWG on KeeneticOS 5.2", func() {
	const (
		peerKey = "ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs="
		hpkOld  = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
		hpkNew  = "HxweHRwbGhkYFxYVFBMSERAPDg0MCwoJCAcGBQQDAgE="
	)
	var server *httptest.Server

	awg31Asc := MockAsc{
		Jc: "4", Jmin: "40", Jmax: "70", S1: "20", S2: "30", S3: "15", S4: "13",
		H1: "100000-200000", H2: "300000-400000", H3: "500000-600000", H4: "700000-800000",
		I1:                     "<r 50>",
		HeaderProtectionKey:    hpkOld,
		ContentPaddingAddition: MockRange{Start: 0, End: 16},
		RekeyAfterTime:         MockRange{Start: 110, End: 130},
		RekeyTimeout:           MockRange{Start: 5, End: 5},
		RejectAfterTime:        MockRange{Start: 170, End: 190},
		KeepaliveTimeout:       MockRange{Start: 9, End: 11},
		MaxHandshakeAttempts:   MockRange{Start: 18, End: 22},
		RandomTrailers:         true,
	}

	BeforeEach(func() {
		server = SetupMockRouterForTest(
			WithVersion("5.2.2"),
			WithScInterfaces(map[string]MockScInterface{
				"Wireguard0": {
					Description: "AWG 3.1",
					IP:          MockIP{Address: "10.254.254.2/32"},
					Wireguard: MockWireguard{
						Asc: awg31Asc,
						Peer: []MockPeer{{
							Key:                  peerKey,
							Endpoint:             "192.0.2.1:51820",
							KeepaliveInterval:    25,
							KeepaliveIntervalEnd: 35,
							AllowedIPs:           []MockAllowedIP{{Address: "192.0.2.1", Mask: "255.255.255.255"}},
						}},
					},
				},
			}),
		)
		Expect(Common.Auth()).To(Succeed())
	})

	AfterEach(func() {
		if server != nil {
			server.Close()
		}
		gokeencache.UpdateRuntimeConfig(func(runtime *config.Runtime) {
			runtime.RouterInfo.Version = gokeenrestapimodels.Version{}
		})
	})

	confWith := func(interfaceLines, keepalive string) string {
		content := "[Interface]\nPrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=\nAddress = 10.254.254.2/32\n" +
			interfaceLines +
			"\n[Peer]\nPublicKey = " + peerKey + "\nEndpoint = 192.0.2.1:51820\nAllowedIPs = 192.0.2.1/32\nPersistentKeepalive = " + keepalive + "\n"
		path := filepath.Join(GinkgoT().TempDir(), "awg31.conf")
		Expect(os.WriteFile(path, []byte(content), 0o600)).To(Succeed())
		return path
	}

	awg2Lines := `Jc = 4
Jmin = 40
Jmax = 70
S1 = 20
S2 = 30
S3 = 15
S4 = 13
H1 = 100000-200000
H2 = 300000-400000
H3 = 500000-600000
H4 = 700000-800000
I1 = <r 50>
`
	awg31Lines := awg2Lines + `HeaderProtectionKey = ` + hpkOld + `
ContentPaddingAddition = 0-16
RekeyAfterTime = 110-130
RekeyTimeout = 5
RejectAfterTime = 170-190
KeepaliveTimeout = 9-11
MaxHandshakeAttempts = 18-22
RandomTrailers = 1
DisableCookies = 0
`

	readRawAsc := func() (map[string]any, map[string]any) {
		body, err := Common.ExecuteGetSubPath("/rci/show/sc/interface/Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		var sc struct {
			Wireguard struct {
				Asc  map[string]any   `json:"asc"`
				Peer []map[string]any `json:"peer"`
			} `json:"wireguard"`
		}
		Expect(json.Unmarshal(body, &sc)).To(Succeed())
		Expect(sc.Wireguard.Peer).To(HaveLen(1))
		keepalive, _ := sc.Wireguard.Peer[0]["keepalive-interval"].(map[string]any)
		return sc.Wireguard.Asc, keepalive
	}

	readDescription := func(interfaceID string) string {
		body, err := Common.ExecuteGetSubPath("/rci/show/sc/interface/" + interfaceID)
		Expect(err).NotTo(HaveOccurred())
		var sc struct {
			Description string `json:"description"`
		}
		Expect(json.Unmarshal(body, &sc)).To(Succeed())
		return sc.Description
	}

	It("keeps the interface description when importing a conf file", func() {
		Expect(AwgConf.ConfigureOrUpdateInterface(confWith(awg31Lines, "25-35"), "Wireguard0")).To(Succeed())

		Expect(readDescription("Wireguard0")).To(Equal("AWG 3.1"))
	})

	It("keeps the name given to a new interface after configuring it", func() {
		confPath := confWith(awg31Lines, "25-35")
		created, err := AwgConf.AddInterface(confPath, "MyVPN")
		Expect(err).NotTo(HaveOccurred())
		Expect(created.Created).To(Equal("Wireguard1"))

		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, created.Created)).To(Succeed())

		Expect(readDescription(created.Created)).To(Equal("MyVPN"))
	})

	It("names a new interface after the conf file when no name is given", func() {
		created, err := AwgConf.AddInterface(confWith(awg31Lines, "25-35"), "")
		Expect(err).NotTo(HaveOccurred())

		Expect(readDescription(created.Created)).To(Equal("awg31"))
	})

	It("keeps the current obfuscation when the conf has no AWG fields", func() {
		confPath := confWith("", "25-35")
		diff, err := AwgConf.DiffUpdate(confPath, "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).To(BeEmpty())

		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())

		asc, _ := readRawAsc()
		Expect(asc).To(HaveKeyWithValue("jc", BeNumerically("==", 4)))
		Expect(asc).To(HaveKeyWithValue("header-protection-key", hpkOld))
	})

	It("imports an AWG 3.1 conf onto an existing interface", func() {
		updated := strings.ReplaceAll(awg31Lines, "Jc = 4", "Jc = 5")
		updated = strings.ReplaceAll(updated, "RekeyAfterTime = 110-130", "RekeyAfterTime = 115-135")
		updated = strings.ReplaceAll(updated, hpkOld, hpkNew)
		confPath := confWith(updated, "25-40")

		Expect(AwgConf.ConfigureOrUpdateInterface(confPath, "Wireguard0")).To(Succeed())

		asc, keepalive := readRawAsc()
		Expect(asc).To(HaveKeyWithValue("jc", BeNumerically("==", 5)))
		Expect(asc).To(HaveKeyWithValue("header-protection-key", hpkNew))
		Expect(asc).To(HaveKeyWithValue("rekey-after-time-start", BeNumerically("==", 115)))
		Expect(asc).To(HaveKeyWithValue("rekey-after-time-end", BeNumerically("==", 135)))
		Expect(keepalive).To(HaveKeyWithValue("interval", BeNumerically("==", 25)))
		Expect(keepalive).To(HaveKeyWithValue("end-interval", BeNumerically("==", 40)))
	})

	It("returns the router's message when it rejects the import", func() {
		if server != nil {
			server.Close()
		}
		server = SetupMockRouterForTest(
			WithScInterfaces(map[string]MockScInterface{"Wireguard0": {Wireguard: MockWireguard{Asc: awg31Asc}}}),
			WithRciBody([]byte(`{"interface":{"Wireguard0":{"wireguard":{"import":{"status":[{"status":"error","code":"7471107","ident":"Command::Root","message":"invalid ASC parameters."}]}}}}}`)),
		)
		err := AwgConf.ConfigureOrUpdateInterface(confWith(awg31Lines, "25"), "Wireguard0")
		Expect(err).To(MatchError(ContainSubstring("invalid ASC parameters")))
	})

	It("reads numeric ASC values and finds no change when the conf matches", func() {
		diff, err := AwgConf.DiffUpdate(confWith(awg31Lines, "25-35"), "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).To(BeEmpty())
	})

	It("shows AWG 3.1 fields and keepalive ranges in the diff without the raw header key", func() {
		updated := strings.ReplaceAll(awg31Lines, "RekeyAfterTime = 110-130", "RekeyAfterTime = 115-135")
		updated = strings.ReplaceAll(updated, hpkOld, hpkNew)
		diff, err := AwgConf.DiffUpdate(confWith(updated, "25-40"), "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).To(ContainSubstring("-RekeyAfterTime = 110-130"))
		Expect(diff).To(ContainSubstring("+RekeyAfterTime = 115-135"))
		Expect(diff).To(ContainSubstring("-PersistentKeepalive = 25-35"))
		Expect(diff).To(ContainSubstring("+PersistentKeepalive = 25-40"))
		Expect(diff).To(ContainSubstring("-HeaderProtectionKey = sha256:"))
		Expect(diff).To(ContainSubstring("+HeaderProtectionKey = sha256:"))
		Expect(diff).NotTo(ContainSubstring(hpkOld))
		Expect(diff).NotTo(ContainSubstring(hpkNew))
		Expect(diff).NotTo(ContainSubstring("RandomTrailers"))
	})

	It("shows AWG 3.1 fields as removed when the conf has only AWG 2.0 fields", func() {
		diff, err := AwgConf.DiffUpdate(confWith(awg2Lines, "25-35"), "Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		Expect(diff).To(ContainSubstring("-RekeyAfterTime = 110-130"))
		Expect(diff).To(ContainSubstring("-RandomTrailers = 1"))
		Expect(diff).To(ContainSubstring("-HeaderProtectionKey = sha256:"))
		Expect(diff).NotTo(ContainSubstring("+RekeyAfterTime"))
	})
})

var _ = Describe("AWG 3.1 on firmware older than 5.2", func() {
	const peerKey = "ySQT/OAXa6htlgpxQLhFFjrVN/qlGoyEUNTAzYM9Fzs="
	var server *httptest.Server

	BeforeEach(func() {
		server = SetupMockRouterForTest(
			WithVersion("5.1.10"),
			WithScInterfaces(map[string]MockScInterface{
				"Wireguard0": {
					Description: "AWG 2.0",
					IP:          MockIP{Address: "10.254.253.2/32"},
					Wireguard: MockWireguard{
						Asc: MockAsc{Jc: "4", Jmin: "40", Jmax: "70", S1: "20", S2: "30", H1: "1", H2: "2", H3: "3", H4: "4"},
						Peer: []MockPeer{{
							Key: peerKey, Endpoint: "192.0.2.1:51820", KeepaliveInterval: 25,
							AllowedIPs: []MockAllowedIP{{Address: "192.0.2.1", Mask: "255.255.255.255"}},
						}},
					},
				},
			}),
		)
		Expect(Common.Auth()).To(Succeed())
	})

	AfterEach(func() {
		if server != nil {
			server.Close()
		}
		gokeencache.UpdateRuntimeConfig(func(runtime *config.Runtime) {
			runtime.RouterInfo.Version = gokeenrestapimodels.Version{}
		})
	})

	confWith := func(extra, keepalive string) string {
		content := "[Interface]\nPrivateKey = cOFA+3p5IjkzIjkzIjkzIjkzIjkzIjkzIjkzIjkzIjk=\nAddress = 10.254.253.2/32\n" +
			"Jc = 5\nJmin = 40\nJmax = 70\nS1 = 20\nS2 = 30\nH1 = 1\nH2 = 2\nH3 = 3\nH4 = 4\n" + extra +
			"\n[Peer]\nPublicKey = " + peerKey + "\nEndpoint = 192.0.2.1:51820\nAllowedIPs = 192.0.2.1/32\nPersistentKeepalive = " + keepalive + "\n"
		path := filepath.Join(GinkgoT().TempDir(), "awg.conf")
		Expect(os.WriteFile(path, []byte(content), 0o600)).To(Succeed())
		return path
	}
	awg31Fields := "HeaderProtectionKey = AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=\nRekeyAfterTime = 110-130\n"

	currentJc := func() any {
		body, err := Common.ExecuteGetSubPath("/rci/show/sc/interface/Wireguard0")
		Expect(err).NotTo(HaveOccurred())
		var sc struct {
			Wireguard struct {
				Asc map[string]any `json:"asc"`
			} `json:"wireguard"`
		}
		Expect(json.Unmarshal(body, &sc)).To(Succeed())
		return sc.Wireguard.Asc["jc"]
	}

	It("refuses AWG 3.1 fields before importing anything", func() {
		err := AwgConf.ConfigureOrUpdateInterface(confWith(awg31Fields, "25"), "Wireguard0")

		Expect(err).To(MatchError(And(
			ContainSubstring("KeeneticOS 5.2"), ContainSubstring("5.1.10"),
			ContainSubstring("HeaderProtectionKey"), ContainSubstring("RekeyAfterTime"),
		)))
		Expect(currentJc()).To(BeNumerically("==", 4))
	})

	It("refuses a PersistentKeepalive range", func() {
		err := AwgConf.ConfigureOrUpdateInterface(confWith("", "25-35"), "Wireguard0")

		Expect(err).To(MatchError(ContainSubstring("PersistentKeepalive range")))
		Expect(currentJc()).To(BeNumerically("==", 4))
	})

	It("refuses them in --dry-run too", func() {
		_, err := AwgConf.DiffUpdate(confWith(awg31Fields, "25-35"), "Wireguard0")

		Expect(err).To(MatchError(ContainSubstring("KeeneticOS 5.2")))
	})

	It("refuses them when adding a new interface", func() {
		_, err := AwgConf.AddInterface(confWith(awg31Fields, "25"), "MyVPN")

		Expect(err).To(MatchError(ContainSubstring("KeeneticOS 5.2")))
		_, err = Common.ExecuteGetSubPath("/rci/show/sc/interface/Wireguard1")
		Expect(err).To(HaveOccurred())
	})

	It("imports the file when --ignore drops the AWG 3.1 fields", func() {
		err := AwgConf.ConfigureOrUpdateInterface(confWith(awg31Fields, "25"), "Wireguard0", "HeaderProtectionKey", "RekeyAfterTime")

		Expect(err).NotTo(HaveOccurred())
		Expect(currentJc()).To(BeNumerically("==", 5))
	})

	It("imports AWG 2.0 files as before", func() {
		Expect(AwgConf.ConfigureOrUpdateInterface(confWith("S3 = 15\nS4 = 13\n", "25"), "Wireguard0")).To(Succeed())

		Expect(currentJc()).To(BeNumerically("==", 5))
	})
})
