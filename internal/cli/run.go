package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"racomi/internal/buildinfo"
	"racomi/internal/cliapi"
	"racomi/internal/cliskill"
)

type caller func(context.Context, string, string, []json.RawMessage) (json.RawMessage, error)

// Run writes successful results to stdout and diagnostics to stderr. Exit 2 is
// a usage/input error; exit 1 is a service or output error; exit 0 is success.
func Run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) int {
	return run(ctx, args, in, out, errOut, cliapi.Call)
}

func commandName() string {
	if buildinfo.DataDirectoryName() == "racomi-dev" {
		return "racomi-dev"
	}
	return "racomi"
}

func run(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer, call caller) int {
	fail := func(code int, err error) int {
		fmt.Fprintln(errOut, commandName()+":", err)
		return code
	}
	// Skill installation is local, works without the desktop, and owns its
	// confirmation and target flags. Global data profiles do not affect it.
	if len(args) > 0 && args[0] == "skill" {
		if err := cliskill.Run(args[1:], in, out); err != nil {
			return fail(1, err)
		}
		return 0
	}
	positionals, options, err := splitOptions(args)
	if err != nil {
		return fail(2, err)
	}
	if _, ok := options["version"]; ok {
		if len(positionals) != 0 || len(options) != 1 {
			return fail(2, errors.New("--version cannot be combined with a command"))
		}
		return writeResult(out, errOut, mustJSON(buildinfo.Current()), false)
	}
	help := len(positionals) == 0
	if _, ok := options["help"]; ok {
		help = true
	}
	if len(positionals) > 0 && positionals[0] == "help" {
		help, positionals = true, positionals[1:]
	}
	if help {
		if err := printHelp(out, strings.Join(positionals, " ")); err != nil {
			return fail(2, err)
		}
		return 0
	}
	var command *Command
	for i := range Commands {
		words := strings.Fields(Commands[i].Name)
		if len(positionals) >= len(words) && strings.Join(positionals[:len(words)], " ") == Commands[i].Name {
			command = &Commands[i]
			positionals = positionals[len(words):]
			break
		}
	}
	if command == nil {
		return fail(2, fmt.Errorf("unknown command %q; run %s --help", strings.Join(positionals, " "), commandName()))
	}
	root := take(options, "data-dir")
	if root == "" {
		root = os.Getenv("RACOMI_DATA_DIR")
	}
	if root == "" {
		root, err = cliapi.DefaultRoot()
	} else {
		root, err = absolutePath(root)
	}
	if err != nil {
		return fail(2, err)
	}
	timeout := 10 * time.Minute
	if value := take(options, "timeout"); value != "" {
		timeout, err = time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return fail(2, errors.New("--timeout must be a positive duration, such as 2m"))
		}
	}
	_, yes := options["yes"]
	_, raw := options["raw"]
	delete(options, "yes")
	delete(options, "raw")
	delete(options, "json") // JSON is the default; keep explicit automation usage convenient.
	if raw && command.Method != "ReadSkillDocument" && command.Method != "ExportBackup" && command.Method != "DefaultSkillsManagerPath" {
		return fail(2, errors.New("--raw is supported by skills document, backup export and migration default-path"))
	}
	if command.Confirm && !yes {
		return fail(2, fmt.Errorf("%s requires --yes after reviewing its effects; run %s %s --help", command.Name, commandName(), command.Name))
	}
	parameters, err := bindParameters(*command, positionals, options, in)
	if err != nil {
		return fail(2, fmt.Errorf("%s: %w", command.Name, err))
	}
	lookup := ""
	if command.Lookup != "" {
		_ = json.Unmarshal(parameters[0], &lookup)
		parameters = nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result, err := call(ctx, root, command.Method, parameters)
	if err != nil {
		return fail(1, err)
	}
	if command.Select != "" {
		result, err = projectResult(result, command.Select, command.Lookup, lookup)
		if err != nil {
			return fail(1, err)
		}
	}
	return writeResult(out, errOut, result, raw)
}

func splitOptions(args []string) ([]string, map[string]string, error) {
	options := map[string]string{}
	positionals := []string{}
	literal := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if literal {
			positionals = append(positionals, arg)
			continue
		}
		if arg == "--" {
			literal = true
			continue
		}
		if arg == "-h" {
			arg = "--help"
		}
		if !strings.HasPrefix(arg, "--") {
			if strings.HasPrefix(arg, "-") && arg != "-" {
				return nil, nil, fmt.Errorf("unknown option %s; use -- before literal values starting with -", arg)
			}
			positionals = append(positionals, arg)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(arg, "--"), "=")
		if _, exists := options[name]; exists {
			return nil, nil, fmt.Errorf("option --%s was supplied more than once", name)
		}
		switch name {
		case "yes", "raw", "json", "help", "version":
			if hasValue {
				return nil, nil, fmt.Errorf("--%s does not take a value", name)
			}
			value = "true"
		default:
			if !hasValue {
				if i+1 == len(args) {
					return nil, nil, fmt.Errorf("--%s requires a value", name)
				}
				i++
				value = args[i]
			}
		}
		options[name] = value
	}
	return positionals, options, nil
}

func take(options map[string]string, key string) string {
	value := options[key]
	delete(options, key)
	return value
}

func bindParameters(command Command, positionals []string, options map[string]string, in io.Reader) ([]json.RawMessage, error) {
	argsText, hasArgs := options["args"]
	argsFile, hasArgsFile := options["args-file"]
	input, hasInput := options["input"]
	delete(options, "args")
	delete(options, "args-file")
	delete(options, "input")
	if hasArgs || hasArgsFile {
		if hasArgs && hasArgsFile || hasInput || len(positionals) > 0 || len(options) > 0 {
			return nil, errors.New("--args / --args-file cannot be combined with other parameters")
		}
		data := []byte(argsText)
		var err error
		if hasArgsFile {
			data, err = readInput(argsFile, in)
			if err != nil {
				return nil, err
			}
		}
		var result []json.RawMessage
		if err := json.Unmarshal(data, &result); err != nil || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
			return nil, errors.New("arguments must be a JSON array")
		}
		if len(result) != len(command.Parameters) {
			return nil, fmt.Errorf("expected %d arguments in the JSON array", len(command.Parameters))
		}
		for i := range result {
			if err := validateJSON(command.Parameters[i], result[i]); err != nil {
				return nil, err
			}
			if command.Parameters[i].Kind == "path" {
				var value string
				_ = json.Unmarshal(result[i], &value)
				result[i], err = encodeParameter(command.Parameters[i], value)
				if err != nil {
					return nil, err
				}
			}
		}
		return result, nil
	}
	if hasInput {
		if command.Input == "" {
			return nil, errors.New("this command has no --input payload; use named flags or --args-file")
		}
		if _, exists := options[command.Input]; exists {
			return nil, fmt.Errorf("--input and --%s cannot be combined", command.Input)
		}
		data, err := readInput(input, in)
		if err != nil {
			return nil, err
		}
		options[command.Input] = string(data)
	}
	for name := range options {
		found := false
		for _, parameter := range command.Parameters {
			if parameter.Name == name {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown option --%s", name)
		}
	}
	result := make([]json.RawMessage, 0, len(command.Parameters))
	for index, parameter := range command.Parameters {
		value, named := options[parameter.Name]
		if !named && len(positionals) > 0 {
			if parameter.Kind == "array" && index == len(command.Parameters)-1 {
				// The last array accepts ordinary trailing IDs/paths; explicit JSON
				// arrays remain available for empty selections and unusual names.
				if len(positionals) == 1 && strings.HasPrefix(positionals[0], "[") {
					value = positionals[0]
				} else {
					value = string(mustJSON(positionals))
				}
				positionals = nil
			} else {
				value, positionals = positionals[0], positionals[1:]
			}
			named = true
		}
		if !named {
			if parameter.Default == "" {
				return nil, fmt.Errorf("missing %s; run %s %s --help", parameter.Name, commandName(), command.Name)
			}
			result = append(result, json.RawMessage(parameter.Default))
			continue
		}
		encoded, err := encodeParameter(parameter, value)
		if err != nil {
			return nil, err
		}
		result = append(result, encoded)
	}
	if len(positionals) > 0 {
		return nil, errors.New("too many positional arguments")
	}
	return result, nil
}

func encodeParameter(parameter Parameter, value string) (json.RawMessage, error) {
	switch parameter.Kind {
	case "string", "path":
		if parameter.Kind == "path" {
			var err error
			value, err = absolutePath(value)
			if err != nil {
				return nil, err
			}
		}
		return mustJSON(value), nil
	default:
		data := json.RawMessage(value)
		if err := validateJSON(parameter, data); err != nil {
			return nil, err
		}
		return data, nil
	}
}

func validateJSON(parameter Parameter, data json.RawMessage) error {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("%s must be valid JSON of type %s", parameter.Name, parameter.Kind)
	}
	valid := false
	switch parameter.Kind {
	case "string", "path":
		_, valid = value.(string)
	case "object":
		_, valid = value.(map[string]any)
	case "nullable-object":
		_, valid = value.(map[string]any)
		valid = valid || value == nil
	case "array":
		if array, ok := value.([]any); ok {
			valid = true
			for _, item := range array {
				if _, ok := item.(string); !ok {
					valid = false
				}
			}
		}
	case "bool":
		_, valid = value.(bool)
	case "int":
		_, err := strconv.Atoi(string(data))
		valid = err == nil
	}
	if !valid {
		return fmt.Errorf("%s must be JSON of type %s", parameter.Name, parameter.Kind)
	}
	return nil
}

const maxInputBytes = 4 << 20

func readInput(path string, in io.Reader) ([]byte, error) {
	reader := in
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("read input: %w", err)
		}
		defer file.Close()
		reader = file
	}
	if reader == nil {
		return nil, errors.New("stdin is unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxInputBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read input: %w", err)
	}
	if len(data) > maxInputBytes {
		return nil, errors.New("input exceeds 4 MiB")
	}
	return data, nil
}

func absolutePath(value string) (string, error) {
	if value == "" {
		return "", errors.New("path must not be empty")
	}
	if value == "~" || strings.HasPrefix(value, "~/") || strings.HasPrefix(value, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		value = filepath.Join(home, strings.TrimLeft(strings.TrimPrefix(value, "~"), `/\`))
	}
	return filepath.Abs(value)
}

func projectResult(data json.RawMessage, selector, key, lookup string) (json.RawMessage, error) {
	for _, part := range strings.Split(selector, ".") {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(data, &object); err != nil {
			return nil, errors.New("unexpected response from desktop; update the app and CLI together")
		}
		value, ok := object[part]
		if !ok {
			return nil, fmt.Errorf("desktop response is missing %s; update the app and CLI together", selector)
		}
		data = value
	}
	if key == "" {
		return data, nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, errors.New("unexpected list response from desktop")
	}
	for _, item := range items {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(item, &object); err != nil {
			return nil, errors.New("unexpected item response from desktop")
		}
		var id string
		if json.Unmarshal(object[key], &id) == nil && id == lookup {
			return item, nil
		}
	}
	return nil, fmt.Errorf("%s %q was not found", key, lookup)
}

func mustJSON(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err) // Only concrete strings, lists and build info are passed here.
	}
	return data
}

func writeResult(out, errOut io.Writer, data json.RawMessage, raw bool) int {
	var err error
	if len(data) == 0 {
		data = json.RawMessage("null")
	}
	if raw {
		var value string
		if decodeErr := json.Unmarshal(data, &value); decodeErr != nil {
			fmt.Fprintln(errOut, commandName()+": --raw requires a string result")
			return 2
		}
		_, err = io.WriteString(out, value)
		if err == nil && !strings.HasSuffix(value, "\n") {
			_, err = io.WriteString(out, "\n")
		}
	} else {
		var formatted bytes.Buffer
		err = json.Indent(&formatted, data, "", "  ")
		if err == nil {
			formatted.WriteByte('\n')
			_, err = out.Write(formatted.Bytes())
		}
	}
	if err != nil {
		fmt.Fprintln(errOut, commandName()+":", err)
		return 1
	}
	return 0
}
