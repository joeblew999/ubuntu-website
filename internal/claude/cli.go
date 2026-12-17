// Package claude provides unified Claude Code management.
//
// This includes:
// - Claude CLI binary detection and version management
// - Migration from npm/bun to native binary
package claude

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Actor represents who is running the CLI (affects behavior and messaging)
type Actor string

const (
	ActorUser Actor = "user" // Regular user who wants things to just work
	ActorDev  Actor = "dev"  // Developer who may be testing migrations
	ActorCI   Actor = "ci"   // Automated system (minimal output, machine-readable)
)

// CLI provides the unified command-line interface for Claude management
type CLI struct {
	version  string
	stdout   io.Writer
	stderr   io.Writer
	detector *Detector
	actor    Actor
}

// NewCLI creates a new CLI instance
func NewCLI(version string, stdout, stderr io.Writer) *CLI {
	return &CLI{
		version:  version,
		stdout:   stdout,
		stderr:   stderr,
		detector: NewDetector(),
		actor:    ActorUser,
	}
}

// Run executes a CLI command
func (c *CLI) Run(args []string) int {
	if len(args) < 1 {
		c.printUsage()
		return 0
	}

	// Check for global flags first
	args = c.parseGlobalFlags(args)

	if len(args) < 1 {
		c.printUsage()
		return 0
	}

	switch args[0] {
	// CLI management commands
	case "status":
		return c.cmdStatus(args[1:])
	case "check":
		return c.cmdCheck(args[1:])
	case "detect":
		return c.cmdDetect(args[1:])
	case "cleanup":
		return c.cmdCleanup(args[1:])
	case "version-check":
		return c.cmdVersionCheck(args[1:])
	case "ensure":
		return c.cmdEnsure(args[1:])


	// Meta commands
	case "version", "--version", "-v":
		fmt.Fprintf(c.stdout, "claude %s\n", c.version)
		return 0
	case "help", "--help", "-h":
		c.printUsage()
		return 0
	default:
		fmt.Fprintf(c.stderr, "Unknown command: %s\n", args[0])
		c.printUsage()
		return 1
	}
}

func (c *CLI) parseGlobalFlags(args []string) []string {
	var remaining []string
	for _, arg := range args {
		switch arg {
		case "--dev":
			c.actor = ActorDev
		case "--ci":
			c.actor = ActorCI
		case "--user":
			c.actor = ActorUser
		default:
			remaining = append(remaining, arg)
		}
	}
	return remaining
}

func (c *CLI) printUsage() {
	fmt.Fprintln(c.stdout, `Usage: claude [--dev|--ci|--user] <command> [options]

CLI Management:
  status              Show Claude CLI installation status
  check               Check if native binary is installed (exit 0 if yes)
  detect              List all detected installations
  cleanup             Show what needs to be cleaned up
  version-check MIN   Check if installed version >= MIN (e.g., 2.0.0)
  ensure MIN          Ensure native CLI is installed and meets version


Meta:
  version             Show version
  help                Show this help

Global Flags:
  --dev     Developer mode (verbose, shows test commands)
  --ci      CI mode (minimal output, machine-readable)
  --user    User mode (friendly messages, default)

Options:
  --json    Output as JSON where applicable

Examples:
  claude status                      # Show CLI status
  claude --dev status                # Developer mode with extra info
  claude --ci ensure 2.0.0           # CI mode, auto-fix`)
}

// ============================================================================
// CLI Management Commands
// ============================================================================

func (c *CLI) cmdStatus(args []string) int {
	jsonOutput := hasFlag(args, "--json")

	minVersion, _ := ParseVersion("2.0.0")
	status := c.detector.GetStatus(minVersion)

	if jsonOutput {
		data, _ := json.MarshalIndent(status, "", "  ")
		fmt.Fprintln(c.stdout, string(data))
		return 0
	}

	// CI mode: minimal output
	if c.actor == ActorCI {
		if !status.Installed {
			fmt.Fprintln(c.stdout, "not-installed")
			return 1
		}
		if status.NativeInstalled && !status.NeedsMigration && !status.NeedsUpgrade {
			fmt.Fprintf(c.stdout, "ok:%s\n", status.ActiveVersion.String())
			return 0
		}
		if status.NeedsMigration {
			fmt.Fprintln(c.stdout, "needs-migration")
		}
		if status.NeedsUpgrade {
			fmt.Fprintln(c.stdout, "needs-upgrade")
		}
		if !status.NativeInstalled {
			fmt.Fprintln(c.stdout, "needs-install")
		}
		return 1
	}

	// Human-readable output
	fmt.Fprintln(c.stdout, "Claude CLI Status")
	fmt.Fprintln(c.stdout, "=================")
	if c.actor == ActorDev {
		fmt.Fprintf(c.stdout, "(mode: developer)\n")
	}
	fmt.Fprintln(c.stdout)

	if !status.Installed {
		fmt.Fprintln(c.stdout, "❌ Claude CLI is not installed")
		fmt.Fprintln(c.stdout)
		fmt.Fprintln(c.stdout, "Install with: mise run claude-cli:ensure")
		return 1
	}

	fmt.Fprintln(c.stdout, "Installations found:")
	for _, inst := range status.Installations {
		icon := "📦"
		note := ""

		switch inst.Type {
		case InstallTypeNative:
			icon = "✅"
			if inst.Recommended {
				note = " [RECOMMENDED]"
			}
		case InstallTypeNPM:
			icon = "⚠️"
			note = " [npm - should remove]"
		case InstallTypeBun:
			icon = "⚠️"
			note = " [bun - should remove]"
		}

		version := inst.Version
		if version == "" {
			version = "unknown version"
		}

		fmt.Fprintf(c.stdout, "  %s %s (%s)%s\n", icon, inst.Path, version, note)

		if inst.IsSymlink && inst.Target != "" {
			fmt.Fprintf(c.stdout, "      → %s\n", inst.Target)
		}
	}

	fmt.Fprintln(c.stdout)

	if status.ActivePath != "" {
		fmt.Fprintf(c.stdout, "Active (in PATH): %s\n", status.ActivePath)
		if status.ActiveVersion != nil {
			fmt.Fprintf(c.stdout, "Active version: %s\n", status.ActiveVersion.String())
		}
	}

	fmt.Fprintln(c.stdout)

	if status.NeedsMigration {
		fmt.Fprintln(c.stdout, "⚠️  Migration needed: Run 'mise run claude-cli:cleanup' to remove npm/bun versions")
	}
	if status.NeedsUpgrade {
		fmt.Fprintln(c.stdout, "⚠️  Upgrade needed: Run 'mise run claude-cli:ensure' to update")
	}
	if !status.NativeInstalled {
		fmt.Fprintln(c.stdout, "⚠️  Native binary not installed: Run 'mise run claude-cli:ensure'")
	}
	if status.NativeInstalled && !status.NeedsMigration && !status.NeedsUpgrade {
		fmt.Fprintln(c.stdout, "✅ All good! Native binary installed and up to date.")
	}

	if c.actor == ActorDev {
		fmt.Fprintln(c.stdout)
		fmt.Fprintln(c.stdout, "Developer Commands:")
		fmt.Fprintln(c.stdout, "  mise run claude-cli:detect --json   # Every installation, as JSON, for debugging")
	}

	return 0
}

func (c *CLI) cmdCheck(args []string) int {
	native := c.detector.GetRecommended()
	if native == nil {
		fmt.Fprintln(c.stderr, "native-not-installed")
		return 1
	}

	if native.Type != InstallTypeNative {
		fmt.Fprintln(c.stderr, "not-native")
		return 1
	}

	fmt.Fprintf(c.stdout, "native:%s:%s\n", native.Version, native.Path)
	return 0
}

func (c *CLI) cmdDetect(args []string) int {
	jsonOutput := hasFlag(args, "--json")

	installations := c.detector.DetectAll()

	if jsonOutput {
		data, _ := json.MarshalIndent(installations, "", "  ")
		fmt.Fprintln(c.stdout, string(data))
		return 0
	}

	if len(installations) == 0 {
		fmt.Fprintln(c.stdout, "No Claude CLI installations found")
		return 0
	}

	for _, inst := range installations {
		fmt.Fprintf(c.stdout, "%s|%s|%s|%v\n", inst.Path, inst.Type, inst.Version, inst.Recommended)
	}

	return 0
}

func (c *CLI) cmdCleanup(args []string) int {
	jsonOutput := hasFlag(args, "--json")

	type CleanupItem struct {
		Path   string `json:"path"`
		Type   string `json:"type"`
		Reason string `json:"reason"`
	}

	var items []CleanupItem

	for _, inst := range c.detector.DetectAll() {
		if inst.Type == InstallTypeNPM || inst.Type == InstallTypeBun {
			items = append(items, CleanupItem{
				Path:   inst.Path,
				Type:   string(inst.Type),
				Reason: "non-native installation",
			})
		}
	}

	for _, nm := range c.detector.FindNodeModules() {
		if nm.Exists {
			items = append(items, CleanupItem{
				Path:   nm.Path,
				Type:   "node_modules",
				Reason: "leftover npm/bun package",
			})
		}
	}

	if jsonOutput {
		data, _ := json.MarshalIndent(items, "", "  ")
		fmt.Fprintln(c.stdout, string(data))
		return 0
	}

	if len(items) == 0 {
		fmt.Fprintln(c.stdout, "✅ No cleanup needed")
		return 0
	}

	fmt.Fprintln(c.stdout, "Items to clean up:")
	for _, item := range items {
		fmt.Fprintf(c.stdout, "  ⚠️  %s (%s)\n", item.Path, item.Reason)
	}

	return 1
}

func (c *CLI) cmdVersionCheck(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(c.stderr, "Usage: claude version-check <minimum-version>")
		return 1
	}

	minVersion, err := ParseVersion(args[0])
	if err != nil {
		fmt.Fprintf(c.stderr, "Invalid version format: %s\n", args[0])
		return 1
	}

	native := c.detector.GetRecommended()
	if native == nil || native.VersionInfo == nil {
		fmt.Fprintln(c.stderr, "not-installed")
		return 1
	}

	if native.VersionInfo.Compare(minVersion) < 0 {
		fmt.Fprintf(c.stdout, "upgrade-needed:%s:%s\n", native.Version, minVersion.String())
		return 1
	}

	fmt.Fprintf(c.stdout, "ok:%s\n", native.Version)
	return 0
}

func (c *CLI) cmdEnsure(args []string) int {
	minVersionStr := "2.0.0"
	if len(args) > 0 {
		minVersionStr = args[0]
	}

	minVersion, err := ParseVersion(minVersionStr)
	if err != nil {
		fmt.Fprintf(c.stderr, "Invalid version format: %s\n", minVersionStr)
		return 1
	}

	status := c.detector.GetStatus(minVersion)

	if status.NativeInstalled && !status.NeedsMigration && !status.NeedsUpgrade {
		if c.actor != ActorCI {
			fmt.Fprintf(c.stdout, "✅ Claude CLI %s is ready\n", status.ActiveVersion.String())
		} else {
			fmt.Fprintf(c.stdout, "ok:%s\n", status.ActiveVersion.String())
		}
		return 0
	}

	if c.actor != ActorCI {
		fmt.Fprintln(c.stdout, "🔧 Claude CLI needs setup...")
		fmt.Fprintln(c.stdout)
	}

	if status.NeedsMigration {
		if c.actor != ActorCI {
			fmt.Fprintln(c.stdout, "Step 1: Cleaning up old installations...")
		}
		c.doCleanup()
	}

	if !status.NativeInstalled {
		if c.actor != ActorCI {
			fmt.Fprintln(c.stdout, "Step 2: Installing native binary...")
		}
		if err := c.doInstall(); err != nil {
			fmt.Fprintf(c.stderr, "Installation failed: %v\n", err)
			return 1
		}
	}

	if status.NeedsUpgrade {
		if c.actor != ActorCI {
			fmt.Fprintln(c.stdout, "Step 3: Upgrading to latest version...")
		}
		if err := c.doUpgrade(); err != nil {
			fmt.Fprintf(c.stderr, "Upgrade failed: %v\n", err)
			return 1
		}
	}

	newStatus := c.detector.GetStatus(minVersion)
	if newStatus.NativeInstalled && !newStatus.NeedsMigration && !newStatus.NeedsUpgrade {
		if c.actor != ActorCI {
			fmt.Fprintln(c.stdout)
			fmt.Fprintf(c.stdout, "✅ Claude CLI %s is ready\n", newStatus.ActiveVersion.String())
		} else {
			fmt.Fprintf(c.stdout, "ok:%s\n", newStatus.ActiveVersion.String())
		}
		return 0
	}

	fmt.Fprintln(c.stderr, "❌ Setup failed - please check manually")
	return 1
}

func (c *CLI) doCleanup() int {
	fmt.Fprintln(c.stdout, "🧹 Cleaning up old Claude CLI installations...")
	fmt.Fprintln(c.stdout)

	cleaned := 0

	fmt.Fprintln(c.stdout, "Removing via package managers...")

	if err := exec.Command("bun", "remove", "-g", "@anthropic-ai/claude-code").Run(); err == nil {
		fmt.Fprintln(c.stdout, "  ✓ Removed via bun")
		cleaned++
	}

	if err := exec.Command("npm", "uninstall", "-g", "@anthropic-ai/claude-code").Run(); err == nil {
		fmt.Fprintln(c.stdout, "  ✓ Removed via npm")
		cleaned++
	}

	binariesToRemove := []string{
		c.detector.ExpandPath("~/.bun/bin/claude"),
		"/opt/homebrew/bin/claude",
	}

	for _, path := range binariesToRemove {
		if info, err := os.Lstat(path); err == nil {
			if info.Mode()&os.ModeSymlink != 0 || info.Mode().IsRegular() {
				if err := os.Remove(path); err == nil {
					fmt.Fprintf(c.stdout, "  ✓ Removed %s\n", path)
					cleaned++
				}
			}
		}
	}

	for _, nm := range c.detector.FindNodeModules() {
		if nm.Exists {
			if err := os.RemoveAll(nm.Path); err == nil {
				fmt.Fprintf(c.stdout, "  ✓ Removed %s\n", nm.Path)
				cleaned++
			}
		}
	}

	usrLocalClaude := "/usr/local/bin/claude"
	if info, err := os.Lstat(usrLocalClaude); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if target, err := os.Readlink(usrLocalClaude); err == nil {
			if strings.Contains(target, "node_modules") {
				fmt.Fprintf(c.stdout, "  ⚠️  %s → %s (run: sudo rm %s)\n", usrLocalClaude, target, usrLocalClaude)
			}
		}
	}

	fmt.Fprintln(c.stdout)
	if cleaned > 0 {
		fmt.Fprintf(c.stdout, "✅ Cleaned up %d item(s)\n", cleaned)
	} else {
		fmt.Fprintln(c.stdout, "✅ Nothing to clean up")
	}

	return 0
}

// doInstall runs Anthropic's installer for the native Claude CLI: install.sh on macOS and Linux, install.ps1 on Windows.
func (c *CLI) doInstall() error { return c.installer("") }

// doUpgrade runs Anthropic's installer for the latest native Claude CLI.
func (c *CLI) doUpgrade() error { return c.installer("latest") }

// installer runs Anthropic's installer for this OS, for version ("" its default, or latest).
func (c *CLI) installer(version string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		script := "irm https://claude.ai/install.ps1 | iex"
		if version != "" {
			script = "& ([scriptblock]::Create((irm https://claude.ai/install.ps1))) " + version
		}
		cmd = exec.Command("powershell", "-NoProfile", "-Command", script)
	} else {
		script := "curl -fsSL https://claude.ai/install.sh | bash"
		if version != "" {
			script += " -s " + version
		}
		cmd = exec.Command("bash", "-c", script)
	}
	cmd.Stdout = c.stdout
	cmd.Stderr = c.stderr
	return cmd.Run()
}

// ============================================================================
// Helpers
// ============================================================================

func hasFlag(args []string, flag string) bool {
	for _, arg := range args {
		if arg == flag {
			return true
		}
	}
	return false
}
