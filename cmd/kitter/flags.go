package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/what1f/kitter/internal/domain"
)

// errHelpRequested is returned by argParser when -h or --help is encountered.
var errHelpRequested = errors.New("help requested")

type flagKind int

const (
	flagBool flagKind = iota
	flagString
	flagStringSlice
)

type flagDef struct {
	name    string
	short   string
	kind    flagKind
	boolPtr *bool
	strPtr  *string
	listPtr *[]string
}

// argParser parses GNU/clap-style flags and positional arguments in any order.
// Unknown flags return an error; "--" ends flag parsing.
type argParser struct {
	byLong  map[string]*flagDef
	byShort map[string]*flagDef
	pos     []string
}

func newArgParser() *argParser {
	return &argParser{
		byLong:  map[string]*flagDef{},
		byShort: map[string]*flagDef{},
	}
}

func (p *argParser) boolFlag(name, short string, dst *bool) {
	def := &flagDef{name: name, short: short, kind: flagBool, boolPtr: dst}
	p.register(def)
}

func (p *argParser) stringFlag(name, short string, dst *string) {
	def := &flagDef{name: name, short: short, kind: flagString, strPtr: dst}
	p.register(def)
}

func (p *argParser) stringSliceFlag(name, short string, dst *[]string) {
	def := &flagDef{name: name, short: short, kind: flagStringSlice, listPtr: dst}
	p.register(def)
}

func (p *argParser) register(def *flagDef) {
	if def.name != "" {
		p.byLong[def.name] = def
	}
	if def.short != "" {
		p.byShort[def.short] = def
	}
}

func (p *argParser) parse(args []string) ([]string, error) {
	p.pos = nil
	endOfFlags := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if endOfFlags {
			p.pos = append(p.pos, arg)
			continue
		}
		if arg == "--" {
			endOfFlags = true
			continue
		}
		if arg == "-h" || arg == "--help" {
			return nil, errHelpRequested
		}
		if strings.HasPrefix(arg, "--") {
			raw := strings.TrimPrefix(arg, "--")
			name, eqVal, hasEq := strings.Cut(raw, "=")
			def, ok := p.byLong[name]
			if !ok {
				return nil, fmt.Errorf("unknown flag: --%s", name)
			}
			if err := p.apply(def, eqVal, hasEq, args, &i, "--"+name); err != nil {
				return nil, err
			}
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			short := arg[1:]
			// Support -x=val or single-char -x val
			if eqName, eqVal, hasEq := strings.Cut(short, "="); hasEq {
				def, ok := p.byShort[eqName]
				if !ok {
					return nil, fmt.Errorf("unknown flag: -%s", eqName)
				}
				if err := p.apply(def, eqVal, true, args, &i, "-"+eqName); err != nil {
					return nil, err
				}
				continue
			}
			if def, ok := p.byShort[short]; ok {
				if err := p.apply(def, "", false, args, &i, "-"+short); err != nil {
					return nil, err
				}
				continue
			}
			// Combined short bool flags like -yj
			if len(short) > 1 {
				allKnown := true
				for _, ch := range short {
					c := string(ch)
					if c == "h" {
						return nil, errHelpRequested
					}
					d, ok := p.byShort[c]
					if !ok || d.kind != flagBool {
						allKnown = false
						break
					}
				}
				if allKnown {
					for _, ch := range short {
						d := p.byShort[string(ch)]
						*d.boolPtr = true
					}
					continue
				}
			}
			return nil, fmt.Errorf("unknown flag: %s", arg)
		}
		p.pos = append(p.pos, arg)
	}
	return p.pos, nil
}

func (p *argParser) apply(def *flagDef, eqVal string, hasEq bool, args []string, idx *int, label string) error {
	switch def.kind {
	case flagBool:
		if hasEq {
			switch strings.ToLower(eqVal) {
			case "true", "1", "yes":
				*def.boolPtr = true
			case "false", "0", "no":
				*def.boolPtr = false
			default:
				return fmt.Errorf("invalid boolean value %q for %s", eqVal, label)
			}
		} else {
			*def.boolPtr = true
		}
		return nil
	case flagString:
		val, err := nextFlagValue(eqVal, hasEq, args, idx, label)
		if err != nil {
			return err
		}
		*def.strPtr = val
		return nil
	case flagStringSlice:
		val, err := nextFlagValue(eqVal, hasEq, args, idx, label)
		if err != nil {
			return err
		}
		*def.listPtr = append(*def.listPtr, val)
		return nil
	default:
		return nil
	}
}

func nextFlagValue(eqVal string, hasEq bool, args []string, idx *int, label string) (string, error) {
	if hasEq {
		return eqVal, nil
	}
	if *idx+1 >= len(args) {
		return "", fmt.Errorf("missing value for %s", label)
	}
	*idx++
	return args[*idx], nil
}

type globalFlags struct {
	jsonOut       bool
	showVersion   bool
	showHelp      bool
	skillsRoot    string
	hasSkillsRoot bool
}

// extractGlobalFlags strips global --json / --skills-root / --version / --help flags
// while preserving the remaining subcommand tokens in order.
func extractGlobalFlags(args []string) ([]string, globalFlags, error) {
	var gf globalFlags
	rest := make([]string, 0, len(args))
	endOfFlags := false
	seenCmd := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if endOfFlags {
			rest = append(rest, arg)
			continue
		}
		if arg == "--" {
			endOfFlags = true
			rest = append(rest, arg)
			continue
		}
		if arg == "--json" {
			gf.jsonOut = true
			continue
		}
		if strings.HasPrefix(arg, "--json=") {
			val := strings.TrimPrefix(arg, "--json=")
			switch strings.ToLower(val) {
			case "true", "1", "yes":
				gf.jsonOut = true
			case "false", "0", "no":
				gf.jsonOut = false
			default:
				return nil, gf, fmt.Errorf("invalid boolean value %q for --json: %w", val, domain.ErrInvalidArgument)
			}
			continue
		}
		if arg == "--skills-root" {
			if i+1 >= len(args) {
				return nil, gf, fmt.Errorf("missing value for --skills-root: %w", domain.ErrInvalidArgument)
			}
			i++
			gf.skillsRoot = args[i]
			gf.hasSkillsRoot = true
			continue
		}
		if strings.HasPrefix(arg, "--skills-root=") {
			gf.skillsRoot = strings.TrimPrefix(arg, "--skills-root=")
			gf.hasSkillsRoot = true
			continue
		}
		if !seenCmd {
			switch arg {
			case "-h", "--help":
				gf.showHelp = true
				continue
			case "-V", "--version":
				gf.showVersion = true
				continue
			}
			if !strings.HasPrefix(arg, "-") {
				seenCmd = true
			}
		}
		rest = append(rest, arg)
	}
	return rest, gf, nil
}

// hasJSONFlag reports whether --json appears before "--" in args.
func hasJSONFlag(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "--json" || strings.EqualFold(arg, "--json=true") || arg == "--json=1" {
			return true
		}
	}
	return false
}

// wantsHelp reports whether any token before "--" is -h or --help.
func wantsHelp(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "-h" || arg == "--help" {
			return true
		}
	}
	return false
}
