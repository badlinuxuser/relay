// relay: launcher and router for AI models. Один исполняемый файл:
// интерфейс в терминале, фоновый бэкенд, управление ключами, установка в PATH.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"relay/internal/daemon"
	"relay/internal/proto"
	"relay/internal/tui"
)

const usage = `relay: launcher and router for AI models

Usage:
  relay                     start the interface (the backend starts by itself)
  relay keys                open the API keys page in your browser
  relay status              backend status: default model, providers, keys, processes, usage
  relay mcp ...             MCP servers: list, add, remove, test, trust, connect (relay mcp help)
  relay skill ...           skills: list, add, remove, info, validate (relay skill help)
  relay stop                stop the background backend
  relay start <command>     run a supported launcher or any program through Relay (relay help start)
  relay start --list        list known launchers and available models
                             opencode, openclaw, aider, claude, codex, or your own command
  relay gateway [client]    address, key and setup to use your models from any program or app
  relay models              the models a program can use through the gateway
  relay daemon              run the backend in this terminal
  relay install [--dir D]   install to PATH (Linux: ~/.local/bin, Windows: %LOCALAPPDATA%\Programs\relay)
  relay uninstall           remove from PATH
  relay config [--example]  config path, or an example config
  relay version
  relay help [command]      detailed help and examples

Examples:
  relay
  relay start opencode
  relay start opencode -- --model relay/ollama/granite4.1:3b
  relay start openclaw --configure
  relay status
  relay config --example

Interface flags:
  --no-spawn   do not start the backend automatically
  --keep       do not stop the backend on exit
`

func main() {
	restore := setupConsole() // Windows: UTF-8 console, so box lines and Cyrillic are not garbled
	code := run(os.Args[1:])
	restore()
	os.Exit(code)
}

func run(args []string) int {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return dispatch(args[0], args[1:])
	}
	return runTUI(args)
}

func dispatch(cmd string, args []string) int {
	switch cmd {
	case "daemon":
		return daemon.Run(args)
	case "start":
		return cmdStart(args)
	case "gateway", "connect":
		return cmdGateway(args)
	case "models":
		return cmdModels()
	case "keys":
		return cmdKeys()
	case "status":
		return cmdStatus()
	case "mcp":
		return cmdMCP(args)
	case "skill", "skills":
		return cmdSkill(args)
	case "stop":
		return cmdStop()
	case "install":
		return cmdInstall(args)
	case "uninstall":
		return cmdUninstall(args)
	case "config":
		return cmdConfig(args)
	case "version":
		fmt.Println("relay", proto.Version)
		return 0
	case "help":
		if len(args) == 0 {
			fmt.Print(usage)
			return 0
		}
		switch args[0] {
		case "start":
			fmt.Print(startHelp)
		case "gateway", "connect":
			fmt.Print(gatewayHelp)
		case "daemon":
			fmt.Print("relay daemon — run the Relay backend in the foreground.\n\nOptions:\n  --config PATH   use a specific config.toml\n  --listen ADDR   override the configured listen address\n")
		case "config":
			fmt.Print("relay config — print the active config.toml path. Use `relay config --example` to print the embedded example configuration.\n")
		case "mcp":
			fmt.Print("relay mcp — manage MCP servers. Run `relay mcp help` for subcommands.\n")
		case "skill", "skills":
			fmt.Print("relay skill — manage Skills. Run `relay skill help` for subcommands.\n")
		default:
			fmt.Printf("No detailed help page for %q. Run `relay help` for the command overview.\n", args[0])
		}
		return 0
	}
	fmt.Fprintf(os.Stderr, "relay: unknown command %q\n\n%s", cmd, usage)
	return 2
}

func runTUI(args []string) int {
	fs := flag.NewFlagSet("relay", flag.ContinueOnError)
	fs.Usage = func() { fmt.Print(usage) }
	noSpawn := fs.Bool("no-spawn", false, "do not start the backend automatically")
	keep := fs.Bool("keep", false, "keep the backend running after exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	p := tea.NewProgram(tui.New(!*noSpawn, *keep), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "relay:", err)
		return 1
	}
	return 0
}
