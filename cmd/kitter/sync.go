package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/what1f/kitter/internal/domain"
)

func (a *appCtx) cmdSync(args []string) error {
	if len(args) == 0 {
		return a.cmdSyncStatus(nil)
	}
	if strings.HasPrefix(args[0], "-") {
		if wantsHelp(args) {
			printSyncHelp(a.stdout)
			return errHelpRequested
		}
		return a.cmdSyncStatus(args)
	}

	action, rest := args[0], args[1:]
	switch action {
	case "status":
		return a.cmdSyncStatus(rest)
	case "plugins", "plugin":
		return a.cmdSyncPlugins(rest)
	case "add-plugin":
		return a.cmdSyncAddPlugin(rest)
	case "remove-plugin", "rm-plugin":
		return a.cmdSyncRemovePlugin(rest)
	case "connect":
		return a.cmdSyncConnect(rest)
	case "disconnect":
		return a.cmdSyncDisconnect(rest)
	case "now":
		return a.cmdSyncNow(rest)
	case "snapshot":
		return a.cmdSyncSnapshot(rest)
	case "versions", "version":
		return a.cmdSyncVersions(rest)
	case "restore":
		return a.cmdSyncRestore(rest)
	case "conflicts":
		return a.cmdSyncConflicts(rest)
	case "resolve":
		return a.cmdSyncResolve(rest)
	case "auto":
		return a.cmdSyncAuto(rest)
	case "device":
		return a.cmdSyncDevice(rest)
	default:
		return fmt.Errorf("unknown sync subcommand %q: %w", action, domain.ErrInvalidArgument)
	}
}

func printSyncHelp(w io.Writer) {
	fmt.Fprint(w, `Usage:
  kitter sync [status] [--json]
  kitter sync plugins [--json]
  kitter sync add-plugin <path-or-git-url> [--subpath <dir>] [--json]
  kitter sync remove-plugin <id> [--json]
  kitter sync connect <plugin-id> [--set key=val...] [--remote <url>] [--branch <name>] [--token <tok>] [--json]
  kitter sync disconnect [<plugin-id>] [--json]
  kitter sync now [--json]
  kitter sync snapshot [<message>] [--json]
  kitter sync versions [--json]
  kitter sync restore <version-id> [--json]
  kitter sync conflicts [--json]
  kitter sync resolve <skill-storage> --choice <local|remote|both> [--json]
  kitter sync auto <on|off> [--json]
  kitter sync device <name> [--json]
`)
}

func (a *appCtx) parseSyncJSON(args []string, usage string, minPos, maxPos int) ([]string, bool, error) {
	jsonOut := a.jsonOut
	p := newArgParser()
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: "+usage)
		return nil, jsonOut, errHelpRequested
	}
	if err != nil {
		return nil, jsonOut, err
	}
	if len(pos) < minPos || (maxPos >= 0 && len(pos) > maxPos) {
		return nil, jsonOut, fmt.Errorf("usage: %s: %w", usage, domain.ErrInvalidArgument)
	}
	return pos, jsonOut, nil
}

func (a *appCtx) cmdSyncStatus(args []string) error {
	_, jsonOut, err := a.parseSyncJSON(args, "kitter sync status [--json]", 0, 0)
	if err != nil {
		return err
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	st, err := svc.SyncStatus(a.ctx)
	if err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(st)
	}
	fmt.Fprintf(a.stdout, "State:     %s\n", st.State)
	if st.PluginID != "" {
		fmt.Fprintf(a.stdout, "Plugin:    %s (%s)\n", st.PluginID, st.PluginName)
	}
	if st.RemoteLabel != "" {
		fmt.Fprintf(a.stdout, "Remote:    %s\n", st.RemoteLabel)
	}
	if st.DeviceName != "" {
		fmt.Fprintf(a.stdout, "Device:    %s\n", st.DeviceName)
	}
	fmt.Fprintf(a.stdout, "Auto-sync: %v\n", st.AutoSync)
	if st.LastSyncAt > 0 {
		fmt.Fprintf(a.stdout, "Last sync: %s\n", formatUnixTime(st.LastSyncAt))
	}
	if st.PendingConflicts > 0 {
		fmt.Fprintf(a.stdout, "Conflicts: %d\n", st.PendingConflicts)
	}
	if st.LastError != "" {
		fmt.Fprintf(a.stdout, "Error:     %s\n", st.LastError)
	}
	return nil
}

func (a *appCtx) cmdSyncConnect(args []string) error {
	var setPairs []string
	var remoteURL, branch, token string
	jsonOut := a.jsonOut
	p := newArgParser()
	p.stringSliceFlag("set", "", &setPairs)
	p.stringFlag("remote", "", &remoteURL)
	p.stringFlag("branch", "", &branch)
	p.stringFlag("token", "", &token)
	p.boolFlag("json", "", &jsonOut)
	pos, err := p.parse(args)
	if errors.Is(err, errHelpRequested) {
		fmt.Fprintln(a.stdout, "Usage: kitter sync connect <plugin-id> [--set key=val...] [--remote <url>] [--branch <name>] [--token <tok>] [--json]")
		return errHelpRequested
	}
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: kitter sync connect <plugin-id> [--set key=val...] [--remote <url>] [--branch <name>] [--token <tok>]: %w", domain.ErrInvalidArgument)
	}
	cfg := make(map[string]string, len(setPairs)+3)
	for _, raw := range setPairs {
		k, v, ok := strings.Cut(raw, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return fmt.Errorf("invalid --set %q (expected key=value): %w", raw, domain.ErrInvalidArgument)
		}
		cfg[k] = v
	}
	if remoteURL != "" {
		cfg["remote_url"] = remoteURL
	}
	if branch != "" {
		cfg["branch"] = branch
	}
	if token != "" {
		cfg["token"] = token
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	st, err := svc.ConnectSync(a.ctx, pos[0], cfg)
	if err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(st)
	}
	if st.RemoteLabel != "" {
		fmt.Fprintf(a.stdout, "Connected sync plugin %s (%s)\n", st.PluginID, st.RemoteLabel)
	} else {
		fmt.Fprintf(a.stdout, "Connected sync plugin %s\n", st.PluginID)
	}
	return nil
}

func (a *appCtx) cmdSyncDisconnect(args []string) error {
	pos, jsonOut, err := a.parseSyncJSON(args, "kitter sync disconnect [<plugin-id>] [--json]", 0, 1)
	if err != nil {
		return err
	}
	pluginID := ""
	if len(pos) == 1 {
		pluginID = pos[0]
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.DisconnectSync(a.ctx, pluginID); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"disconnected": true, "plugin_id": pluginID})
	}
	if pluginID != "" {
		fmt.Fprintf(a.stdout, "Disconnected sync plugin %s\n", pluginID)
	} else {
		fmt.Fprintln(a.stdout, "Disconnected active sync plugin")
	}
	return nil
}

func (a *appCtx) cmdSyncNow(args []string) error {
	_, jsonOut, err := a.parseSyncJSON(args, "kitter sync now [--json]", 0, 0)
	if err != nil {
		return err
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	res, err := svc.SyncNow(a.ctx)
	if err != nil {
		return err
	}
	if res.Conflicts == nil {
		res.Conflicts = []domain.SyncConflict{}
	}
	if jsonOut {
		return a.writeJSON(res)
	}
	fmt.Fprintf(a.stdout, "Synced: pulled=%d merged=%d deleted=%d pushed=%v conflicts=%d\n",
		res.Pulled, res.Merged, res.Deleted, res.Pushed, len(res.Conflicts))
	for _, c := range res.Conflicts {
		fmt.Fprintf(a.stderr, "conflict: %s (%s)\n", c.StorageName, c.SkillName)
	}
	return nil
}

func (a *appCtx) cmdSyncAuto(args []string) error {
	pos, jsonOut, err := a.parseSyncJSON(args, "kitter sync auto <on|off> [--json]", 1, 1)
	if err != nil {
		return err
	}
	var enabled bool
	switch strings.ToLower(strings.TrimSpace(pos[0])) {
	case "on", "true", "1", "enable":
		enabled = true
	case "off", "false", "0", "disable":
		enabled = false
	default:
		return fmt.Errorf("invalid auto-sync value %q (expected on or off): %w", pos[0], domain.ErrInvalidArgument)
	}
	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.SetSyncAutoSync(enabled); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"auto_sync": enabled})
	}
	if enabled {
		fmt.Fprintln(a.stdout, "Auto-sync enabled")
	} else {
		fmt.Fprintln(a.stdout, "Auto-sync disabled")
	}
	return nil
}

func (a *appCtx) cmdSyncDevice(args []string) error {
	pos, jsonOut, err := a.parseSyncJSON(args, "kitter sync device <name> [--json]", 1, -1)
	if err != nil {
		return err
	}
	name := strings.TrimSpace(strings.Join(pos, " "))
	svc, err := a.service()
	if err != nil {
		return err
	}
	if err := svc.SetSyncDeviceName(name); err != nil {
		return err
	}
	if jsonOut {
		return a.writeJSON(map[string]any{"device_name": name})
	}
	fmt.Fprintf(a.stdout, "Set sync device name to %s\n", name)
	return nil
}

func formatUnixTime(ts uint64) string {
	if ts == 0 {
		return "-"
	}
	return time.Unix(int64(ts), 0).UTC().Format(time.RFC3339)
}
