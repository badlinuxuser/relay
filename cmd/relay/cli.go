package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"relay/internal/browser"
	"relay/internal/client"
	"relay/internal/config"
	"relay/internal/proto"
)

func cmdKeys() int {
	cl, err := client.Connect(true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay:", err)
		return 1
	}
	if cl.Spawned {
		fmt.Println("Backend started in the background (stop it with: relay stop)")
	}
	page := cl.Base + "/ui/keys"
	full := page + "#token=" + cl.Token
	if err := browser.Open(full); err != nil {
		fmt.Println("Could not open the browser. Open it manually:")
		fmt.Println(full)
		return 0
	}
	fmt.Println("Opened the keys page:", page)
	return 0
}

func cmdStatus() int {
	cl, err := client.Connect(false)
	if err != nil {
		fmt.Println("The backend is not running. Start the interface with: relay")
		return 1
	}
	st, err := cl.Status()
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay:", err)
		return 1
	}
	fmt.Printf("Relay %s · backend %s · folder %s\n\n", st.Version, cl.Base, st.Workspace)

	if st.DefaultModel != "" {
		fmt.Printf("Default model: %s", st.DefaultModel)
		if len(st.DefaultChain) > 1 {
			fmt.Printf(" (if it fails: %s)", strings.Join(st.DefaultChain[1:], ", "))
		}
		fmt.Println()
	} else {
		fmt.Println("Default model: none that can be used now (add a key: relay keys, or start a local server)")
	}
	fmt.Println("\nModes (how deeply the model thinks; Relay's own interface only):")
	for _, m := range st.Modes {
		fmt.Printf("  %-8s reasoning %-6s up to %d agent steps\n", m.Name, m.Effort, m.MaxSteps)
	}

	fmt.Println("\nProviders:")
	for _, p := range st.Providers {
		state := ""
		switch {
		case !p.NeedsKey && p.Keys == 0:
			state = "local, no key needed"
		case p.Keys == 0:
			state = "no key (relay keys)"
		default:
			state = fmt.Sprintf("keys: %d (available %d)", p.Keys, p.KeysAvailable)
		}
		fmt.Printf("  %-12s %-10s %s\n", p.Name, p.Kind, state)
	}

	if len(st.Processes) > 0 {
		fmt.Println("\nProcesses:")
		for _, p := range st.Processes {
			state := p.State
			if p.External {
				state = "running (external)"
			}
			fmt.Printf("  %-12s %s\n", p.Name, state)
		}
	}
	if len(st.MCPServers) > 0 {
		fmt.Println("\nMCP servers (relay mcp list):")
		for _, s := range st.MCPServers {
			fmt.Printf("  %-14s %-14s %s\n", s.ID, s.State, oneLine(s.Target, 50))
		}
	}
	if len(st.Skills) > 0 {
		on := 0
		for _, s := range st.Skills {
			if s.Enabled {
				on++
			}
		}
		fmt.Printf("\nSkills: %d installed, %d on (relay skill list)\n", len(st.Skills), on)
	}
	printUsage(st.Usage)
	return 0
}

func printUsage(u map[string]proto.UsageEntry) {
	if len(u) == 0 {
		return
	}
	names := make([]string, 0, len(u))
	for n := range u {
		names = append(names, n)
	}
	sort.Strings(names)
	fmt.Println("\nUsage:")
	for _, n := range names {
		e := u[n]
		fmt.Printf("  %-14s requests %-5d tokens %d / %d  $%.4f\n", n, e.Requests, e.In, e.Out, e.Cost)
	}
}

func cmdStop() int {
	cl, err := client.Connect(false)
	if err != nil {
		fmt.Println("The backend is not running")
		return 0
	}
	cl.Shutdown()
	fmt.Println("Backend stopped")
	return 0
}

func cmdConfig(args []string) int {
	if len(args) > 0 && args[0] == "--example" {
		fmt.Print(config.ExampleTOML)
		return 0
	}
	home, err := config.Home()
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay:", err)
		return 1
	}
	path, err := config.Ensure(home)
	if err != nil {
		fmt.Fprintln(os.Stderr, "relay:", err)
		return 1
	}
	fmt.Println(path)
	return 0
}
