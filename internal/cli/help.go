package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

func printHelp(out io.Writer, prefix string) error {
	name := commandName()
	if prefix == "skill" || strings.HasPrefix(prefix, "skill ") {
		_, err := fmt.Fprintf(out, "%s skill install|update|status [--agent shared|codex|claude|cursor] [--dir PATH] [--yes]\nInstall/update the bundled racomi agent skill explicitly. See `%s skill --help`.\n", name, name)
		return err
	}
	if prefix != "" {
		for _, command := range Commands {
			if command.Name == prefix {
				fmt.Fprintf(out, "Usage: %s %s", name, command.Name)
				for _, parameter := range command.Parameters {
					if parameter.Default != "" {
						fmt.Fprintf(out, " [%s]", parameter.Name)
					} else {
						fmt.Fprintf(out, " <%s>", parameter.Name)
					}
				}
				fmt.Fprintf(out, " [options]\n\n%s\n\n", command.Description)
				for _, parameter := range command.Parameters {
					fmt.Fprintf(out, "  --%-18s %s", parameter.Name, parameter.Kind)
					if parameter.Default != "" {
						fmt.Fprintf(out, " (default: %s)", parameter.Default)
					}
					fmt.Fprintln(out)
				}
				if command.Input != "" {
					fmt.Fprintf(out, "  --input FILE           Read %s JSON from FILE or stdin (-)\n", command.Input)
				}
				if command.Confirm {
					fmt.Fprintln(out, "  --yes                  Required: acknowledge the operation's effects")
				}
				fmt.Fprintln(out, "\nNamed flags and positional values can be mixed. Arrays use JSON strings (e.g. '[\"id\"]');\nthe final array can also be supplied as trailing IDs or paths. --args-file FILE reads\nthe complete ordered JSON argument array; --args JSON supplies it inline.\nUse --input or --args-file with '-' for sensitive configuration, avoiding shell history.")
				return printGlobalHelp(out)
			}
		}
	}
	selected := []Command{}
	for _, command := range Commands {
		if prefix == "" || strings.HasPrefix(command.Name, prefix+" ") {
			selected = append(selected, command)
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("unknown help topic %q", prefix)
	}
	fmt.Fprintf(out, "%s — terminal access to the running racomi desktop application\n\nUsage: %s <group> <command> [parameters] [options]\n\n", name, name)
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	for _, command := range selected {
		fmt.Fprintf(w, "  %s\t%s\n", command.Name, command.Description)
	}
	if prefix == "" {
		fmt.Fprintln(w, "  skill install|update|status\tManage the bundled racomi skill (desktop not required)")
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "\nRun `%s <group> <command> --help` for parameter types and payload options.\n", name)
	return printGlobalHelp(out)
}

func printGlobalHelp(out io.Writer) error {
	_, err := fmt.Fprintln(out, `
Global options:
  --data-dir PATH   Connect to this desktop data profile (or RACOMI_DATA_DIR)
  --timeout 10m     Maximum request duration
  --json           JSON output (the default)
  --raw            Print a string result without JSON quotes
  --help, -h       Show help without connecting to the app
  --version        Show this CLI's build identity without connecting

Open racomi and explicitly install the CLI from Settings before use.
The app owns all library writes. Selecting/updating skills does not deploy them;
review a plan and apply explicitly. Force apply requires the saved reviewed plan
and --yes; a changed plan is rejected. JSON goes to stdout, errors to stderr.
Exit codes: 0 success, 1 operation failure, 2 invalid usage or missing confirmation.`)
	return err
}
