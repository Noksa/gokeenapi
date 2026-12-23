package cmd

import (
	"errors"
	"strings"

	"github.com/fatih/color"
	"github.com/noksa/gokeenapi/internal/gokeenlog"
	"github.com/noksa/gokeenapi/pkg/gokeenrestapi"
	"github.com/spf13/cobra"
)

func newUpdateAwgCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     CmdUpdateAwg,
		Aliases: AliasesUpdateAwg,
		Short:   "Update existing WireGuard VPN configuration",
		Long: `Replace an existing WireGuard (AWG) connection from a .conf file.

The router imports the file onto the selected interface in one step. That
includes the private key, address, MTU, obfuscation parameters and peers.
Routes, the interface description and connection policies stay in place.
DNS from the file is not applied.

Supports standard WireGuard, AmneziaWG 1.0 (Jc, Jmin, Jmax, S1, S2, H1-H4),
AWG 2.0 (S3, S4, I1-I5) and, on KeeneticOS 5.2+, AWG 3.1 parameters
(HeaderProtectionKey, ContentPaddingAddition, RekeyAfterTime, RekeyTimeout,
RejectAfterTime, KeepaliveTimeout, MaxHandshakeAttempts, RandomTrailers,
DisableCookies) and PersistentKeepalive ranges such as 25-35. The import
replaces the whole obfuscation block: AWG 3.1 fields missing from the file
are removed from the interface. A file with no obfuscation fields at all
leaves the current ones in place. On firmware before 5.2 the command stops
before importing AWG 3.1 fields or keepalive ranges, which that firmware
would silently drop; remove them or pass them to --ignore.

Use --dry-run to preview the visible diff without importing. The diff does
not include the private key and shows HeaderProtectionKey and PresharedKey
only as SHA-256 fingerprints. Applying still sends the whole file.

--ignore names fields that must stay as they are on the router. Those keys
are removed from the file before import. Example: --ignore MTU,DNS

Examples:
  # Update existing WireGuard interface
  gokeenapi update-awg --config config.yaml --conf-file /path/to/updated.conf --interface-id Wireguard0

  # Keep the current MTU
  gokeenapi update-awg --config config.yaml --conf-file /path/to/updated.conf --interface-id Wireguard0 --ignore MTU

  # Preview changes without applying
  gokeenapi update-awg --config config.yaml --conf-file /path/to/updated.conf --interface-id Wireguard0 --dry-run`,
	}
	var confFile, interfaceId string
	var ignore []string
	var dryRun bool
	cmd.Flags().StringVar(&confFile, "conf-file", "", "Path to WireGuard configuration file (.conf)")
	cmd.Flags().StringVar(&interfaceId, "interface-id", "", "ID of the existing WireGuard interface to update")
	cmd.Flags().StringSliceVar(&ignore, "ignore", nil, "Conf fields to leave unchanged, for example MTU,Address,DNS")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show what would be changed without applying")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if confFile == "" {
			return errors.New("--conf-file flag is required")
		}
		if interfaceId == "" {
			return errors.New("--interface-id flag is required")
		}
		if dryRun {
			diff, err := gokeenrestapi.AwgConf.DiffUpdate(confFile, interfaceId, ignore...)
			if err != nil {
				return err
			}
			if diff == "" {
				gokeenlog.InfoSubStepf("Interface %v has no visible difference. Applying would still import the file, including the private key", color.CyanString(interfaceId))
				return nil
			}
			gokeenlog.Infof("Changes for %v:", color.CyanString(interfaceId))
			printColoredDiff(diff)
			return nil
		}
		return gokeenrestapi.AwgConf.ConfigureOrUpdateInterface(confFile, interfaceId, ignore...)
	}
	return cmd
}

// printColoredDiff prints a unified diff with colored output:
// red for removals, green for additions, cyan for hunk headers, bold for file headers.
func printColoredDiff(diff string) {
	for line := range strings.SplitSeq(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "---"), strings.HasPrefix(line, "+++"):
			gokeenlog.Info(color.New(color.Bold).Sprint(line))
		case strings.HasPrefix(line, "@@"):
			gokeenlog.Info(color.CyanString(line))
		case strings.HasPrefix(line, "-"):
			gokeenlog.Info(color.RedString(line))
		case strings.HasPrefix(line, "+"):
			gokeenlog.Info(color.GreenString(line))
		case line != "":
			gokeenlog.Info(line)
		}
	}
}
